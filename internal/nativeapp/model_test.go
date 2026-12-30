package nativeapp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/nativeapp/core"
	"catdb/internal/services"
	"catdb/internal/storage"
)

type fakeTrace struct {
	traces map[string]string
}

func (f *fakeTrace) ListTraceSessions(context.Context) ([]services.TraceSession, error) {
	var sessions []services.TraceSession
	for _, session := range []services.TraceSession{
		{SessionID: "old-session"},
		{SessionID: "s1", Title: "Chat"},
	} {
		if _, ok := f.traces[session.SessionID]; ok {
			sessions = append(sessions, session)
		}
	}
	return sessions, nil
}

func (f *fakeTrace) GetTrace(_ context.Context, id string) (string, error) {
	return f.traces[id], nil
}

func (f *fakeTrace) ClearTraces(context.Context) error {
	clear(f.traces)
	return nil
}

type fakeConnections struct {
	mu         sync.Mutex
	secret     storage.Secret
	drivers    []services.DriverInfo
	conns      []storage.ConnectionProfile
	groups     []storage.Group
	live       []string
	server     dbdriver.ServerInfo
	connect    func(id string) error
	testErr    error
	saved      []services.ConnectionDraft
	deleted    []string
	savedGrp   []storage.Group
	deletedGrp []string
}

func fakeDrivers() []services.DriverInfo {
	return []services.DriverInfo{{
		Name:         "mysql",
		Capabilities: dbdriver.Capabilities{Views: true},
		UI: dbdriver.UIDialect{
			HasUnsigned: true,
			AutoIncrement: dbdriver.UIAutoIncrement{
				Supported: true, BaseTypes: []string{"INT", "BIGINT"}, MaxPerTable: 1,
			},
			PrimaryKeyForcesNotNull: true,
			TableOptions:            []string{"engine", "charset", "collation"},
			Comments:                true,
			IndexComments:           true,
			TypeGroups: []dbdriver.UITypeGroup{
				{Key: "string", Types: []string{"VARCHAR", "TEXT"}},
				{Key: "integer", Types: []string{"INT", "BIGINT"}},
			},
			TypeFormats: map[string]dbdriver.UITypeFormat{
				"VARCHAR": {Kind: "length", ParamsRequired: true},
				"INT":     {Kind: "displayWidth", SupportsUnsigned: true},
				"BIGINT":  {Kind: "displayWidth", SupportsUnsigned: true},
			},
		},
		Schema: []dbdriver.ConnParamField{
			{Key: "host", Label: "Host", Type: "text", Default: "127.0.0.1", Required: true, Group: "general"},
			{Key: "port", Label: "Port", Type: "number", Default: "3306", Required: true, Group: "general"},
			{Key: "user", Label: "User", Type: "text", Default: "root", Required: true, Group: "general"},
			{Key: "password", Label: "Password", Type: "password", Group: "general"},
			{Key: "database", Label: "Database", Type: "text", Group: "general"},
			{Key: "ssl.mode", Label: "SSL mode", Type: "select", Default: "disable", Options: []string{"disable", "require"}, Group: "ssl"},
			{Key: "ssl.caCert", Label: "CA certificate (PEM)", Type: "text", Group: "ssl"},
		},
	}}
}

func (f *fakeConnections) ListDrivers(context.Context) []services.DriverInfo {
	if f.drivers == nil {
		return fakeDrivers()
	}
	return f.drivers
}

func (f *fakeConnections) ListConnections(context.Context) ([]storage.ConnectionProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.conns), nil
}

func (f *fakeConnections) GetConnectionSecret(context.Context, string) (storage.Secret, error) {
	return f.secret, nil
}

func (f *fakeConnections) GetConnection(_ context.Context, id string) (storage.ConnectionProfile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.conns {
		if c.ID == id {
			return c, nil
		}
	}
	return storage.ConnectionProfile{}, storage.ErrNotFound
}

func (f *fakeConnections) SaveConnection(_ context.Context, d services.ConnectionDraft) (storage.ConnectionProfile, error) {
	f.saved = append(f.saved, d)
	if d.Name == "" {
		return storage.ConnectionProfile{}, errors.New("name required")
	}
	p := storage.ConnectionProfile{
		ID: d.ID, Name: d.Name, Driver: d.Driver, GroupID: d.GroupID, Environment: d.Environment,
		Host: d.Host, Port: d.Port, User: d.User, Database: d.Database, Params: d.Params,
		SSL: d.SSL, SSHTunnel: d.SSHTunnel,
	}
	if p.ID == "" {
		p.ID = "saved"
	}
	return p, nil
}

func (f *fakeConnections) DeleteConnection(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, id)
	out := f.conns[:0]
	for _, c := range f.conns {
		if c.ID != id {
			out = append(out, c)
		}
	}
	f.conns = out
	return nil
}

func (f *fakeConnections) TestConnection(context.Context, services.ConnectionDraft) error {
	return f.testErr
}

func (f *fakeConnections) ListGroups(context.Context) ([]storage.Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.groups), nil
}

func (f *fakeConnections) SaveGroup(_ context.Context, g storage.Group) (storage.Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g.ID == "" {
		g.ID = "g" + strconv.Itoa(len(f.groups)+1)
	}
	f.savedGrp = append(f.savedGrp, g)
	found := false
	for i := range f.groups {
		if f.groups[i].ID == g.ID {
			f.groups[i] = g
			found = true
		}
	}
	if !found {
		f.groups = append(f.groups, g)
	}
	return g, nil
}

func (f *fakeConnections) MoveConnection(_ context.Context, id, groupID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.conns {
		if f.conns[i].ID == id {
			f.conns[i].GroupID = groupID
			return nil
		}
	}
	return nil
}

func (f *fakeConnections) DeleteGroup(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedGrp = append(f.deletedGrp, id)
	out := f.groups[:0]
	for _, g := range f.groups {
		if g.ID != id {
			out = append(out, g)
		}
	}
	f.groups = out
	return nil
}

func (f *fakeConnections) ConnectedIDs(context.Context) []string { return f.live }

func (f *fakeConnections) Connect(_ context.Context, id string) error {
	if f.connect != nil {
		return f.connect(id)
	}
	return nil
}

func (f *fakeConnections) Disconnect(context.Context, string) error { return nil }

func (f *fakeConnections) GetServerInfo(context.Context, string) (dbdriver.ServerInfo, error) {
	return f.server, nil
}

// recordedValue publishes the latest complete request or response.
type recordedValue[T any] struct {
	mu    sync.Mutex
	value T
}

func (r *recordedValue[T]) load() T {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.value
}

func (r *recordedValue[T]) store(value T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.value = value
}

type databaseAlterCall struct {
	name    string
	options map[string]string
}

type tableRenameCall struct {
	from, to string
}

type fakeMetadata struct {
	dbs     []string
	schemas map[string][]string
	tables  map[string][]dbdriver.TableInfo
	views   map[string][]dbdriver.ViewInfo
	err     error

	browse       services.BrowseResult
	browseErr    error
	count        int64
	summary      services.TableSummary
	ddl          string
	ddlErr       error
	alterReq     recordedValue[*services.AlterPlanRequest]
	alterPlan    recordedValue[services.AlterPlanResult]
	alterErr     error
	createReq    recordedValue[*services.CreateTableRequest]
	createSQL    string
	rename       recordedValue[tableRenameCall]
	droppedTable recordedValue[string]
	truncatedTbl recordedValue[string]

	dbFields    []dbdriver.DatabaseOptionField
	dbValues    map[string]string
	dbBuild     string
	dbCreateReq recordedValue[string]
	dbAlter     callLog[databaseAlterCall]
	whereSeen   string
	sortsSeen   []services.BrowseSort
	sortSeen    string
	dirSeen     string
	orderSeen   string
	columns     func(string) []dbdriver.ColumnMeta
	tablesWait  chan struct{} // when set, ListTables waits for it
	limitSeen   int
	offsetSeen  int
	rowKeys     []string
}

func (f *fakeMetadata) BrowseTable(_ context.Context, _, _, _, _ string, opts services.BrowseOptions) (services.BrowseResult, error) {
	f.limitSeen, f.offsetSeen, f.whereSeen = opts.Limit, opts.Offset, opts.Where
	f.sortsSeen, f.orderSeen = opts.Sorts, opts.OrderBy
	f.sortSeen, f.dirSeen = "", ""
	if len(opts.Sorts) > 0 {
		f.sortSeen = opts.Sorts[0].Column
		f.dirSeen = "ASC"
		if opts.Sorts[0].Desc {
			f.dirSeen = "DESC"
		}
	}
	return f.browse, f.browseErr
}

func (f *fakeMetadata) CountTableRows(context.Context, string, string, string, string, string) (int64, error) {
	return f.count, f.err
}

// fakeDialect quotes as MySQL does, for the statements the grid copies.
type fakeDialect struct{ dbdriver.Dialect }

func (fakeDialect) QuoteIdentifier(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func (fakeDialect) QuoteString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func (fakeDialect) QuoteBytes(b []byte) string { return "X'" + fmt.Sprintf("%x", b) + "'" }

func (f *fakeMetadata) Dialect(context.Context, string) (dbdriver.Dialect, error) {
	return fakeDialect{}, nil
}

func (f *fakeMetadata) RowKeys(context.Context, string, string, string, string) ([]string, error) {
	if f.rowKeys != nil {
		return f.rowKeys, nil
	}
	return f.browse.PrimaryKey, nil
}

func (f *fakeMetadata) GetTableSummary(context.Context, string, string, string, string) (services.TableSummary, error) {
	return f.summary, f.err
}

func (f *fakeMetadata) GetCreateTable(context.Context, string, string, string, string) (string, error) {
	return f.ddl, f.ddlErr
}

func (f *fakeMetadata) BuildAlterPlan(_ context.Context, _ string, req services.AlterPlanRequest) (services.AlterPlanResult, error) {
	f.alterReq.store(&req)
	return f.alterPlan.load(), f.alterErr
}

func (f *fakeMetadata) BuildCreateTable(_ context.Context, _ string, req services.CreateTableRequest) (string, error) {
	f.createReq.store(&req)
	return f.createSQL, f.alterErr
}
func (f *fakeMetadata) RenameTable(_ context.Context, _, _, _, table, newName string) (string, error) {
	f.rename.store(tableRenameCall{from: table, to: newName})
	return "RENAME TABLE " + table + " TO " + newName, f.err
}

func (f *fakeMetadata) DropTable(_ context.Context, _, _, _, table string) (string, error) {
	f.droppedTable.store(table)
	return "DROP TABLE " + table, f.err
}

func (f *fakeMetadata) TruncateTable(_ context.Context, _, _, _, table string) (string, error) {
	f.truncatedTbl.store(table)
	return "TRUNCATE TABLE " + table, f.err
}

func (f *fakeMetadata) ListDatabaseOptionFields(context.Context, string) ([]dbdriver.DatabaseOptionField, error) {
	return f.dbFields, f.err
}

func (f *fakeMetadata) GetDatabaseOptions(context.Context, string, string) (map[string]string, error) {
	return f.dbValues, f.err
}

func (f *fakeMetadata) BuildCreateDatabase(_ context.Context, _, name string, opts map[string]string) (string, error) {
	return f.dbBuild, f.err
}

func (f *fakeMetadata) BuildAlterDatabase(_ context.Context, _, name string, opts map[string]string) (string, error) {
	return f.dbBuild, f.err
}

func (f *fakeMetadata) CreateDatabase(_ context.Context, _, name string, _ map[string]string) (string, error) {
	f.dbCreateReq.store(name)
	return f.dbBuild, f.err
}

func (f *fakeMetadata) AlterDatabase(_ context.Context, _, name string, opts map[string]string) (string, error) {
	f.dbAlter.record(databaseAlterCall{name: name, options: maps.Clone(opts)})
	return f.dbBuild, f.err
}

type fakeTransfer struct {
	tableExports callLog[services.ExportOptions]
	queryExports callLog[services.ExportOptions]
	imports      callLog[services.ImportOptions]
	exportRes    services.ExportResult
	importRes    services.ImportResult
	transferReq  callLog[services.DataTransferRequest]
	transferRes  services.DataTransferResult
	err          error
}

func (f *fakeTransfer) ExportTable(_ context.Context, _, _, _, _ string, opts services.ExportOptions) (services.ExportResult, error) {
	f.tableExports.record(opts)
	return f.exportRes, f.err
}

func (f *fakeTransfer) ExportQuery(_ context.Context, _, _ string, opts services.ExportOptions) (services.ExportResult, error) {
	f.queryExports.record(opts)
	return f.exportRes, f.err
}

func (f *fakeTransfer) ImportFile(_ context.Context, _ string, opts services.ImportOptions) (services.ImportResult, error) {
	f.imports.record(opts)
	return f.importRes, f.err
}

func (f *fakeTransfer) StartTransfer(_ context.Context, req services.DataTransferRequest) (services.DataTransferResult, error) {
	f.transferReq.record(req)
	return f.transferRes, f.err
}

type fakeAgent struct {
	sessions   []storage.AgentSession
	scopes     []string
	mentions   [][]string
	grants     []string
	edits      []string
	messages   map[string][]storage.AgentMessage
	sent       []string
	approved   []string
	rejected   []string
	modes      []string
	tx         []string
	pending    []services.AgentTxStmt
	compacted  []string
	clearedAll bool
}

func (f *fakeAgent) CreateSession(_ context.Context, connID, mode string) (storage.AgentSession, error) {
	sess := storage.AgentSession{ID: "s" + strconv.Itoa(len(f.sessions)+1), ConnID: connID, Mode: mode, Title: "Chat"}
	f.sessions = append(f.sessions, sess)
	return sess, nil
}

func (f *fakeAgent) ListSessions(context.Context, string) ([]storage.AgentSession, error) {
	return f.sessions, nil
}

func (f *fakeAgent) GetMessages(_ context.Context, sessID string) ([]storage.AgentMessage, error) {
	return f.messages[sessID], nil
}

func (f *fakeAgent) SendMessage(_ context.Context, sessID, text string, mentions []string) error {
	f.sent = append(f.sent, text)
	f.mentions = append(f.mentions, mentions)
	f.messages[sessID] = append(f.messages[sessID],
		storage.AgentMessage{ID: "u" + strconv.Itoa(len(f.messages[sessID])+1), SessionID: sessID, Role: "user", Content: `{"text":"` + text + `"}`},
		storage.AgentMessage{ID: "a" + strconv.Itoa(len(f.messages[sessID])+2), SessionID: sessID, Role: "assistant", Content: `{"text":"ok"}`},
	)
	return nil
}

func (f *fakeAgent) EditResend(_ context.Context, sessID, msgID, text string, mentions []string) error {
	f.edits = append(f.edits, msgID+":"+text)
	f.mentions = append(f.mentions, mentions)
	return nil
}

func (f *fakeAgent) Cancel(context.Context, string) error { return nil }

func (f *fakeAgent) Compact(_ context.Context, sessID string) error {
	f.compacted = append(f.compacted, sessID)
	return nil
}

func (f *fakeAgent) ClearSessions(context.Context) error {
	f.sessions = nil
	f.messages = nil
	f.clearedAll = true
	return nil
}

func (f *fakeAgent) Approve(_ context.Context, id, scope string) error {
	f.approved = append(f.approved, id+":"+scope)
	return nil
}

func (f *fakeAgent) Reject(_ context.Context, id, _ string) error {
	f.rejected = append(f.rejected, id)
	return nil
}

func (f *fakeAgent) PendingTx(string) []services.AgentTxStmt { return f.pending }

func (f *fakeAgent) CommitTx(_ context.Context, id string) error {
	f.pending = nil
	f.tx = append(f.tx, "commit:"+id)
	return nil
}

func (f *fakeAgent) RollbackTx(_ context.Context, id string) error {
	f.pending = nil
	f.tx = append(f.tx, "rollback:"+id)
	return nil
}

func (f *fakeAgent) SetMode(_ context.Context, _, mode string) error {
	f.modes = append(f.modes, mode)
	return nil
}

func (f *fakeAgent) RenameSession(_ context.Context, id, title string) error {
	for i := range f.sessions {
		if f.sessions[i].ID == id {
			f.sessions[i].Title = title
		}
	}
	return nil
}

func (f *fakeAgent) DeleteSession(_ context.Context, id string) error {
	out := f.sessions[:0]
	for _, s := range f.sessions {
		if s.ID != id {
			out = append(out, s)
		}
	}
	f.sessions = out
	return nil
}

func (f *fakeAgent) SetGrants(_ context.Context, id string, grants []string) error {
	f.grants = append(f.grants, id+":"+strings.Join(grants, ","))
	for i := range f.sessions {
		if f.sessions[i].ID == id {
			f.sessions[i].Grants = append([]string(nil), grants...)
		}
	}
	return nil
}

func (f *fakeAgent) SetNamespace(_ context.Context, id, db, schema string) error {
	f.scopes = append(f.scopes, id+":"+db+"/"+schema)
	for i := range f.sessions {
		if f.sessions[i].ID == id {
			f.sessions[i].CurrentDB = db
			f.sessions[i].CurrentSchema = schema
		}
	}
	return nil
}

func (f *fakeAgent) SetSessionModel(_ context.Context, id, providerID, model string) error {
	for i := range f.sessions {
		if f.sessions[i].ID == id {
			f.sessions[i].ProviderID = providerID
			f.sessions[i].Model = model
		}
	}
	return nil
}

type fakeAgentSettings struct {
	providers    []llmconfig.ProviderConfig
	defaults     services.AgentDefaults
	storedKeys   sync.Map
	saved        []llmconfig.ProviderConfig
	keys         []string
	tested       int
	testErr      error
	deleted      []string
	runtime      llmconfig.AgentSettings
	runtimeSaved bool
	err          error
	models       []llm.ModelInfo
	fetchErr     error
	auditQueries []services.AuditQuery
	auditPages   []services.AuditPage
	exports      []string
	exportRows   int
}

func (f *fakeAgentSettings) ListProviders(context.Context) ([]llmconfig.ProviderConfig, error) {
	return append([]llmconfig.ProviderConfig(nil), f.providers...), nil
}

func (f *fakeAgentSettings) SaveProvider(_ context.Context, p llmconfig.ProviderConfig) (llmconfig.ProviderConfig, error) {
	if p.ID == "" {
		p.ID = "p" + strconv.Itoa(len(f.providers)+1)
	}
	f.saved = append(f.saved, p)
	for i, prev := range f.providers {
		if prev.ID == p.ID {
			f.providers[i] = p
			return p, nil
		}
	}
	f.providers = append(f.providers, p)
	return p, nil
}

func (f *fakeAgentSettings) SetProviderKey(_ context.Context, id, key string) error {
	f.keys = append(f.keys, id+":"+key)
	f.storedKeys.Store(id, key)
	return nil
}

func (f *fakeAgentSettings) GetProviderKey(_ context.Context, id string) (string, error) {
	key, _ := f.storedKeys.Load(id)
	value, _ := key.(string)
	return value, nil
}

func (f *fakeAgentSettings) GetDefaults(context.Context) (services.AgentDefaults, error) {
	return f.defaults, nil
}

func (f *fakeAgentSettings) SetDefaults(_ context.Context, providerID, model string) error {
	f.defaults = services.AgentDefaults{ProviderID: providerID, Model: model}
	return nil
}

func (f *fakeAgentSettings) DeleteProvider(_ context.Context, id string) error {
	out := f.providers[:0]
	for _, p := range f.providers {
		if p.ID != id {
			out = append(out, p)
		}
	}
	f.providers = out
	f.deleted = append(f.deleted, id)
	return f.err
}

func (f *fakeAgentSettings) GetAgentSettings(context.Context) (llmconfig.AgentSettings, error) {
	return f.runtime, f.err
}

func (f *fakeAgentSettings) SetAgentSettings(_ context.Context, settings llmconfig.AgentSettings) error {
	f.runtime = settings
	f.runtimeSaved = true
	return f.err
}

func (f *fakeAgentSettings) ListAudit(_ context.Context, q services.AuditQuery) (services.AuditPage, error) {
	f.auditQueries = append(f.auditQueries, q)
	if len(f.auditPages) == 0 {
		return services.AuditPage{}, f.err
	}
	page := f.auditPages[0]
	if len(f.auditPages) > 1 {
		f.auditPages = f.auditPages[1:]
	}
	return page, f.err
}

func (f *fakeAgentSettings) ExportAudit(_ context.Context, q services.AuditQuery, format, path string) (services.AuditExportResult, error) {
	f.auditQueries = append(f.auditQueries, q)
	f.exports = append(f.exports, format+":"+path)
	return services.AuditExportResult{Path: path, Rows: f.exportRows}, f.err
}

func (f *fakeAgentSettings) FetchProviderModels(context.Context, services.FetchModelsRequest) ([]llm.ModelInfo, error) {
	return f.models, f.fetchErr
}

func (f *fakeAgentSettings) TestProvider(context.Context, string, string) error {
	f.tested++
	return f.testErr
}

type fakeSync struct {
	schemaReq     services.SchemaCompareRequest
	schemaRes     services.SchemaCompareResult
	execSchemaReq callLog[services.SchemaSyncExecRequest]
	execSchemaRes services.SchemaSyncExecResult
	dataReq       services.DataCompareRequest
	dataRes       services.DataCompareResult
	execDataReq   callLog[services.DataSyncExecRequest]
	execDataRes   services.DataSyncExecResult
	err           error
}

func (f *fakeSync) CompareSchemas(_ context.Context, req services.SchemaCompareRequest) (services.SchemaCompareResult, error) {
	f.schemaReq = req
	return f.schemaRes, f.err
}

func (f *fakeSync) ExecuteSchemaSync(_ context.Context, req services.SchemaSyncExecRequest) (services.SchemaSyncExecResult, error) {
	f.execSchemaReq.record(req)
	return f.execSchemaRes, f.err
}

func (f *fakeSync) CompareData(_ context.Context, req services.DataCompareRequest) (services.DataCompareResult, error) {
	f.dataReq = req
	return f.dataRes, f.err
}

func (f *fakeSync) ExecuteDataSync(_ context.Context, req services.DataSyncExecRequest) (services.DataSyncExecResult, error) {
	f.execDataReq.record(req)
	return f.execDataRes, f.err
}

// callLog publishes complete service calls to assertions on the UI thread.
type callLog[T any] struct {
	mu    sync.Mutex
	calls []T
}

func (l *callLog[T]) record(call T) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call)
}

func (l *callLog[T]) snapshot() []T {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.calls)
}

func (l *callLog[T]) waitFor(t *testing.T, tt *ui.Tester, count int) []T {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		calls := l.snapshot()
		if len(calls) >= count {
			return calls
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %d service calls, waiting for %d", len(calls), count)
		}
		tt.Advance(2 * time.Millisecond)
	}
}

type fakeEdit struct {
	changes callLog[services.RowChange]
	result  services.RowChangeResult
	err     error
}

func (f *fakeEdit) ApplyChange(_ context.Context, _ string, ch services.RowChange) (services.RowChangeResult, error) {
	f.changes.record(ch)
	if f.err != nil {
		return services.RowChangeResult{}, f.err
	}
	return f.result, nil
}

func (f *fakeMetadata) ListDatabases(context.Context, string) ([]string, error) {
	return f.dbs, f.err
}

func (f *fakeMetadata) ListSchemas(_ context.Context, _, db string) ([]string, error) {
	return f.schemas[db], f.err
}

func (f *fakeMetadata) ListColumns(_ context.Context, _, _, _, table string) ([]dbdriver.ColumnMeta, error) {
	if f.columns == nil {
		return nil, f.err
	}
	return f.columns(table), f.err
}

func (f *fakeMetadata) ListTables(_ context.Context, _, db, schema string) ([]dbdriver.TableInfo, error) {
	if f.tablesWait != nil {
		<-f.tablesWait
	}
	return f.tables[scopeKey(db, schema)], f.err
}

func (f *fakeMetadata) ListViews(_ context.Context, _, db, schema string) ([]dbdriver.ViewInfo, error) {
	return f.views[scopeKey(db, schema)], f.err
}

func scopeKey(db, schema string) string {
	if schema == "" {
		return db
	}
	return db + "/" + schema
}

type fakeSavedQueries struct {
	items []storage.SavedQuery
	err   error
	saved []storage.SavedQuery
}

func (f *fakeSavedQueries) List(context.Context, string, string, string) ([]storage.SavedQuery, error) {
	return f.items, f.err
}

func (f *fakeSavedQueries) Delete(_ context.Context, id string) error {
	out := f.items[:0]
	for _, q := range f.items {
		if q.ID != id {
			out = append(out, q)
		}
	}
	f.items = out
	return nil
}

func (f *fakeSavedQueries) Save(_ context.Context, q storage.SavedQuery) (storage.SavedQuery, error) {
	if f.err != nil {
		return storage.SavedQuery{}, f.err
	}
	if q.ID == "" {
		q.ID = "sq" + strconv.Itoa(len(f.items)+1)
	}
	f.saved = append(f.saved, q)
	f.items = append(f.items, q)
	return q, nil
}

type queryCall struct {
	sql  string
	opts services.QueryOptions
}

type fakeQuery struct {
	result     services.QueryRunResult
	countRes   int64
	countErr   error
	runErr     error
	batch      services.QueryBatchResult
	batches    []services.QueryBatchResult
	fetchCalls int
	fetchErr   error
	preview    string
	closed     []string
	runs       callLog[queryCall]
	explained  []string
	explainRes services.QueryRunResult
	explainErr error
	began      []string
	committed  []string
	rolledBack []string
	txErr      error
}

func (f *fakeQuery) RunQuery(_ context.Context, _, sql string, opts services.QueryOptions) (services.QueryRunResult, error) {
	f.runs.record(queryCall{sql: sql, opts: opts})
	if f.runErr != nil {
		return services.QueryRunResult{}, f.runErr
	}
	return f.result, nil
}

func (f *fakeQuery) Explain(_ context.Context, _, sqlText string, _ services.QueryOptions) (services.QueryRunResult, error) {
	f.explained = append(f.explained, sqlText)
	return f.explainRes, f.explainErr
}

func (f *fakeQuery) BeginTransaction(_ context.Context, connID, db string) (string, error) {
	if f.txErr != nil {
		return "", f.txErr
	}
	f.began = append(f.began, connID+"/"+db)
	return "tx-" + strconv.Itoa(len(f.began)), nil
}

func (f *fakeQuery) CommitTransaction(_ context.Context, id string) error {
	if f.txErr != nil {
		return f.txErr
	}
	f.committed = append(f.committed, id)
	return nil
}

func (f *fakeQuery) RollbackTransaction(_ context.Context, id string) error {
	if f.txErr != nil {
		return f.txErr
	}
	f.rolledBack = append(f.rolledBack, id)
	return nil
}

func (f *fakeQuery) CountQuery(context.Context, string, string, services.QueryOptions) (int64, error) {
	return f.countRes, f.countErr
}

func (f *fakeQuery) FetchMore(context.Context, string, int) (services.QueryBatchResult, error) {
	f.fetchCalls++
	if len(f.batches) > 0 {
		b := f.batches[0]
		f.batches = f.batches[1:]
		return b, nil
	}
	return f.batch, f.fetchErr
}

func (f *fakeQuery) Close(_ context.Context, handle string) error {
	f.closed = append(f.closed, handle)
	return nil
}

func (f *fakeQuery) PreviewTableSQL(context.Context, string, string, string, string, int) (string, error) {
	return f.preview, nil
}

type fakeSettings struct {
	treeDBs   string
	theme     string
	locale    string
	channel   string
	workspace string
	mu        sync.Mutex
	layouts   map[string]string
	filters   map[string]string
}

// layout returns the saved layout of key, under the lock the service saves
// with.
func (f *fakeSettings) layout(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.layouts[key]
}

func (f *fakeSettings) GetTheme(context.Context) (string, error)  { return f.theme, nil }
func (f *fakeSettings) GetLocale(context.Context) (string, error) { return f.locale, nil }

func (f *fakeSettings) GetUpdateChannel(context.Context) (string, error) {
	if f.channel == "" {
		return "stable", nil
	}
	return f.channel, nil
}

func (f *fakeSettings) SetUpdateChannel(_ context.Context, channel string) error {
	f.channel = channel
	return nil
}

func (f *fakeSettings) SetTheme(_ context.Context, theme string) error {
	f.theme = theme
	return nil
}

func (f *fakeSettings) SetLocale(_ context.Context, locale string) error {
	f.locale = locale
	return nil
}

func (f *fakeSettings) GetWorkspace(context.Context) (string, error) {
	return f.workspace, nil
}

func (f *fakeSettings) SetWorkspace(_ context.Context, raw string) error {
	f.workspace = raw
	return nil
}

func (f *fakeSettings) ColumnLayout(_ context.Context, key string) (string, error) {
	return f.layout(key), nil
}

func (f *fakeSettings) SetColumnLayout(_ context.Context, key, layout string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.layouts == nil {
		f.layouts = map[string]string{}
	}
	f.layouts[key] = layout
	return nil
}

func (f *fakeSettings) TreeDatabases(context.Context, string) (string, error) {
	return f.treeDBs, nil
}

func (f *fakeSettings) SetTreeDatabases(_ context.Context, _, raw string) error {
	f.treeDBs = raw
	return nil
}

func (f *fakeSettings) FilterHistory(_ context.Context, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.filters[key], nil
}

func (f *fakeSettings) SetFilterHistory(_ context.Context, key, raw string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.filters == nil {
		f.filters = map[string]string{}
	}
	f.filters[key] = raw
	return nil
}

func testConn(id, name, group string) storage.ConnectionProfile {
	return storage.ConnectionProfile{
		ID:      id,
		Name:    name,
		Driver:  "mysql",
		GroupID: group,
		Host:    "127.0.0.1",
		Port:    3306,
		User:    "root",
	}
}

func newTestApp(t *testing.T, conns *fakeConnections) *core.App {
	t.Helper()
	a := New(core.Deps{
		Connections:   conns,
		Metadata:      &fakeMetadata{},
		Query:         &fakeQuery{},
		Edit:          &fakeEdit{},
		Transfer:      &fakeTransfer{},
		Sync:          &fakeSync{},
		Agent:         &fakeAgent{},
		AgentSettings: &fakeAgentSettings{},
		SavedQueries:  &fakeSavedQueries{},
		Settings:      &fakeSettings{},
		Traces:        &fakeTrace{},
	})
	loadDrivers(a)
	profiles, _ := conns.ListConnections(t.Context())
	groups, _ := conns.ListGroups(t.Context())
	a.M.Set(profiles, groups, conns.live)
	return a
}

func TestSidebarRowsGroupOrder(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{
			testConn("1", "Alpha", ""),
			testConn("2", "Beta", "g1"),
			testConn("3", "Gamma", "missing"),
		},
		groups: []storage.Group{{ID: "g1", Name: "Work"}},
	})

	rows := a.M.Rows()
	var got []string
	for _, r := range rows {
		if r.Kind == core.RowGroup {
			got = append(got, "group:"+r.Label)
			continue
		}
		got = append(got, "conn:"+r.Conn.Name)
	}

	// Ungrouped first (Alpha and Gamma, whose group no longer exists), then
	// the saved group.
	want := []string{
		"group:Ungrouped", "conn:Alpha", "conn:Gamma",
		"group:Work", "conn:Beta",
	}
	if len(got) != len(want) {
		t.Fatalf("rows = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rows[%d] = %q, want %q (%v)", i, got[i], want[i], got)
		}
	}
}

func TestSelectedConnectionTracksLiveState(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local", "")},
		live:  []string{"1"},
	})

	if _, ok := a.M.Selected(); ok {
		t.Fatal("nothing selected yet")
	}
	selectConn(a, "1")
	conn, ok := a.M.Selected()
	if !ok || conn.Name != "Local" {
		t.Fatalf("selected = %+v, %v", conn, ok)
	}
	if !a.M.Live.Has("1") {
		t.Fatal("connection should be live")
	}
	if got := a.M.GroupName(""); got != "Ungrouped" {
		t.Fatalf("ungrouped label = %q", got)
	}
}

func dbServerInfo(version, user string) dbdriver.ServerInfo {
	return dbdriver.ServerInfo{Version: version, User: user}
}
