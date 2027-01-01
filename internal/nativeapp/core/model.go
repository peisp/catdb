package core

import (
	"context"
	"reflect"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

// connectionsService is the slice of *services.ConnectionService the shell
// needs. Declared here so the view can be tested with a fake.
type connectionsService interface {
	ListDrivers(ctx context.Context) []services.DriverInfo
	ListConnections(ctx context.Context) ([]storage.ConnectionProfile, error)
	GetConnectionSecret(ctx context.Context, id string) (storage.Secret, error)
	GetConnection(ctx context.Context, id string) (storage.ConnectionProfile, error)
	SaveConnection(ctx context.Context, d services.ConnectionDraft) (storage.ConnectionProfile, error)
	DeleteConnection(ctx context.Context, id string) error
	TestConnection(ctx context.Context, d services.ConnectionDraft) error
	ListGroups(ctx context.Context) ([]storage.Group, error)
	SaveGroup(ctx context.Context, g storage.Group) (storage.Group, error)
	DeleteGroup(ctx context.Context, id string) error
	MoveConnection(ctx context.Context, id, groupID string) error
	ConnectedIDs(ctx context.Context) []string
	Connect(ctx context.Context, id string) error
	Disconnect(ctx context.Context, id string) error
	GetServerInfo(ctx context.Context, id string) (dbdriver.ServerInfo, error)
}

// metadataService is the slice of *services.MetadataService the object tree
// needs.
type metadataService interface {
	ListDatabases(ctx context.Context, connID string) ([]string, error)
	ListSchemas(ctx context.Context, connID, db string) ([]string, error)
	ListTables(ctx context.Context, connID, db, schema string) ([]dbdriver.TableInfo, error)
	ListColumns(ctx context.Context, connID, db, schema, table string) ([]dbdriver.ColumnMeta, error)
	ListViews(ctx context.Context, connID, db, schema string) ([]dbdriver.ViewInfo, error)
	BrowseTable(ctx context.Context, connID, db, schema, table string, opts services.BrowseOptions) (services.BrowseResult, error)
	CountTableRows(ctx context.Context, connID, db, schema, table, whereClause string) (int64, error)
	Dialect(ctx context.Context, connID string) (dbdriver.Dialect, error)
	RowKeys(ctx context.Context, connID, db, schema, table string) ([]string, error)
	GetTableSummary(ctx context.Context, connID, db, schema, table string) (services.TableSummary, error)
	GetCreateTable(ctx context.Context, connID, db, schema, table string) (string, error)
	BuildAlterPlan(ctx context.Context, connID string, req services.AlterPlanRequest) (services.AlterPlanResult, error)
	BuildCreateTable(ctx context.Context, connID string, req services.CreateTableRequest) (string, error)
	RenameTable(ctx context.Context, connID, db, schema, table, newName string) (string, error)
	DropTable(ctx context.Context, connID, db, schema, table string) (string, error)
	TruncateTable(ctx context.Context, connID, db, schema, table string) (string, error)
	ListDatabaseOptionFields(ctx context.Context, connID string) ([]dbdriver.DatabaseOptionField, error)
	GetDatabaseOptions(ctx context.Context, connID, db string) (map[string]string, error)
	BuildCreateDatabase(ctx context.Context, connID, name string, opts map[string]string) (string, error)
	BuildAlterDatabase(ctx context.Context, connID, name string, opts map[string]string) (string, error)
	CreateDatabase(ctx context.Context, connID, name string, opts map[string]string) (string, error)
	AlterDatabase(ctx context.Context, connID, name string, opts map[string]string) (string, error)
}

// editService is the slice of *services.EditService that the table browser
// needs to write cell changes back.
type editService interface {
	ApplyChange(ctx context.Context, connID string, ch services.RowChange) (services.RowChangeResult, error)
}

// agentService is the slice of *services.AgentService the AI panel uses.
type agentService interface {
	CreateSession(ctx context.Context, connID, mode string) (storage.AgentSession, error)
	ListSessions(ctx context.Context, connID string) ([]storage.AgentSession, error)
	GetMessages(ctx context.Context, sessID string) ([]storage.AgentMessage, error)
	SendMessage(ctx context.Context, sessID, text string, mentions []string) error
	EditResend(ctx context.Context, sessID, msgID, text string, mentions []string) error
	Cancel(ctx context.Context, sessID string) error
	Compact(ctx context.Context, sessID string) error
	ClearSessions(ctx context.Context) error
	Approve(ctx context.Context, approvalID, scope string) error
	Reject(ctx context.Context, approvalID, reason string) error
	PendingTx(sessID string) []services.AgentTxStmt
	CommitTx(ctx context.Context, sessID string) error
	RollbackTx(ctx context.Context, sessID string) error
	SetMode(ctx context.Context, sessID, mode string) error
	RenameSession(ctx context.Context, sessID, title string) error
	DeleteSession(ctx context.Context, sessID string) error
	SetSessionModel(ctx context.Context, sessID, providerID, model string) error
	SetNamespace(ctx context.Context, sessID, db, schema string) error
	SetGrants(ctx context.Context, sessID string, grants []string) error
}

// traceService exposes the local agent traces to the panel's Trace inspector.
type traceService interface {
	ListTraceSessions(ctx context.Context) ([]services.TraceSession, error)
	GetTrace(ctx context.Context, sessID string) (string, error)
	ClearTraces(ctx context.Context) error
}

// agentSettingsService manages saved providers and runtime preferences.
type agentSettingsService interface {
	ListProviders(ctx context.Context) ([]llmconfig.ProviderConfig, error)
	SaveProvider(ctx context.Context, p llmconfig.ProviderConfig) (llmconfig.ProviderConfig, error)
	DeleteProvider(ctx context.Context, id string) error
	SetProviderKey(ctx context.Context, id, key string) error
	GetProviderKey(ctx context.Context, id string) (string, error)
	GetDefaults(ctx context.Context) (services.AgentDefaults, error)
	SetDefaults(ctx context.Context, providerID, model string) error
	TestProvider(ctx context.Context, id, model string) error
	FetchProviderModels(ctx context.Context, req services.FetchModelsRequest) ([]llm.ModelInfo, error)
	GetAgentSettings(ctx context.Context) (llmconfig.AgentSettings, error)
	SetAgentSettings(ctx context.Context, settings llmconfig.AgentSettings) error
	ListAudit(ctx context.Context, q services.AuditQuery) (services.AuditPage, error)
	ExportAudit(ctx context.Context, q services.AuditQuery, format, path string) (services.AuditExportResult, error)
}

var _ = llm.ModelInfo{}

// transferService is the slice of *services.TransferService the native UI
// uses to stream exports and imports.
type transferService interface {
	ExportTable(ctx context.Context, connID, db, schema, table string, opts services.ExportOptions) (services.ExportResult, error)
	ExportQuery(ctx context.Context, connID, sqlText string, opts services.ExportOptions) (services.ExportResult, error)
	ImportFile(ctx context.Context, connID string, opts services.ImportOptions) (services.ImportResult, error)
	StartTransfer(ctx context.Context, req services.DataTransferRequest) (services.DataTransferResult, error)
}

// syncService is the slice of *services.SyncService the data tools use.
type syncService interface {
	CompareSchemas(ctx context.Context, req services.SchemaCompareRequest) (services.SchemaCompareResult, error)
	ExecuteSchemaSync(ctx context.Context, req services.SchemaSyncExecRequest) (services.SchemaSyncExecResult, error)
	CompareData(ctx context.Context, req services.DataCompareRequest) (services.DataCompareResult, error)
	ExecuteDataSync(ctx context.Context, req services.DataSyncExecRequest) (services.DataSyncExecResult, error)
}

// savedQueryService is the slice of *services.SavedQueryService that the
// object tree and the SQL tabs need.
type savedQueryService interface {
	List(ctx context.Context, connID, db, schema string) ([]storage.SavedQuery, error)
	Save(ctx context.Context, draft storage.SavedQuery) (storage.SavedQuery, error)
	Delete(ctx context.Context, id string) error
}

// queryService is the slice of *services.QueryService that the query tabs need.
type queryService interface {
	RunQuery(ctx context.Context, connID, sqlText string, opts services.QueryOptions) (services.QueryRunResult, error)
	Explain(ctx context.Context, connID, sqlText string, opts services.QueryOptions) (services.QueryRunResult, error)
	BeginTransaction(ctx context.Context, connID, db string) (string, error)
	CommitTransaction(ctx context.Context, txnID string) error
	RollbackTransaction(ctx context.Context, txnID string) error
	FetchMore(ctx context.Context, handle string, batch int) (services.QueryBatchResult, error)
	CountQuery(ctx context.Context, connID, sqlText string, opts services.QueryOptions) (int64, error)
	Close(ctx context.Context, handle string) error
	PreviewTableSQL(ctx context.Context, connID, db, schema, table string, limit int) (string, error)
}

// launchAuthService answers a pending `connection:password-request` from the
// command-line launcher (the broker parks the launch until this returns).
type launchAuthService interface {
	Submit(requestID, password string, ok bool) bool
}

// settingsService is the slice of *services.SettingsService the shell needs.
type settingsService interface {
	GetTheme(ctx context.Context) (string, error)
	SetTheme(ctx context.Context, theme string) error
	GetUpdateChannel(ctx context.Context) (string, error)
	SetUpdateChannel(ctx context.Context, channel string) error
	GetLocale(ctx context.Context) (string, error)
	SetLocale(ctx context.Context, locale string) error
	GetWorkspace(ctx context.Context) (string, error)
	SetWorkspace(ctx context.Context, raw string) error
	ColumnLayout(ctx context.Context, key string) (string, error)
	SetColumnLayout(ctx context.Context, key, layout string) error
	FilterHistory(ctx context.Context, key string) (string, error)
	SetFilterHistory(ctx context.Context, key, raw string) error
	TreeDatabases(ctx context.Context, connID string) (string, error)
	SetTreeDatabases(ctx context.Context, connID, raw string) error
}

func EqualSlices[T any](a, b []T) bool { return reflect.DeepEqual(a, b) }

// Model is everything the window shows, in signals: only what changes runs
// bindings again.
type Model struct {
	Conns   *ui.Signal[[]storage.ConnectionProfile]
	Groups  *ui.Signal[[]storage.Group]
	Live    *ui.Set[string]
	Sel     *ui.Signal[string]
	Loading *ui.Signal[bool]
	LoadErr *ui.Signal[string]

	// The selected connection's live state.
	Server     *ui.Signal[*dbdriver.ServerInfo]
	Connecting *ui.Signal[bool]
	// ConnectingID names the connection being opened or closed, while
	// Connecting is true, so rows and panes can show it at work.
	ConnectingID *ui.Signal[string]
	ConnErr      *ui.Signal[string]
}

func NewModel() *Model {
	return &Model{
		Conns:        ui.NewSignalFunc[[]storage.ConnectionProfile](nil, EqualSlices[storage.ConnectionProfile]),
		Groups:       ui.NewSignalFunc[[]storage.Group](nil, EqualSlices[storage.Group]),
		Live:         ui.NewSet[string](),
		Sel:          ui.NewSignal(""),
		Loading:      ui.NewSignal(false),
		LoadErr:      ui.NewSignal(""),
		Server:       ui.NewSignal[*dbdriver.ServerInfo](nil),
		Connecting:   ui.NewSignal(false),
		ConnectingID: ui.NewSignal(""),
		ConnErr:      ui.NewSignal(""),
	}
}

// Set replaces the snapshot. Main thread only.
func (m *Model) Set(conns []storage.ConnectionProfile, groups []storage.Group, liveIDs []string) {
	m.Conns.Set(conns)
	m.Groups.Set(groups)
	m.Live.Replace(liveIDs...)
}

// Selected returns the selected connection profile. Bindings may read it.
func (m *Model) Selected() (storage.ConnectionProfile, bool) {
	return m.Lookup(m.Sel.Get())
}

// Lookup finds a connection by ID without following any signal, for a
// component body that is rebuilt by its caller.
func (m *Model) Lookup(id string) (storage.ConnectionProfile, bool) {
	if id == "" {
		return storage.ConnectionProfile{}, false
	}
	for _, c := range m.Conns.Peek() {
		if c.ID == id {
			return c, true
		}
	}
	return storage.ConnectionProfile{}, false
}

// GroupName returns the group's display name, or the ungrouped label.
func (m *Model) GroupName(id string) string {
	if id == "" {
		return locales.SidebarUngrouped()
	}
	for _, g := range m.Groups.Peek() {
		if g.ID == id {
			return g.Name
		}
	}
	return locales.SidebarUngrouped()
}

type rowKind uint8

const (
	RowGroup rowKind = iota
	rowConn
)

// SidebarRow is one line of the connection list: a group header or a
// connection.
type SidebarRow struct {
	Kind  rowKind
	Key   string
	Label string
	Count int
	Conn  storage.ConnectionProfile
}

// Rows flattens groups and connections for the sidebar. Ungrouped comes first,
// then the saved groups in their stored order.
func (m *Model) Rows() []SidebarRow {
	conns := m.Conns.Get()
	groups := m.Groups.Get()

	byGroup := make(map[string][]storage.ConnectionProfile, len(groups))
	var ungrouped []storage.ConnectionProfile
	known := make(map[string]bool, len(groups))
	for _, g := range groups {
		known[g.ID] = true
	}
	for _, c := range conns {
		if c.GroupID != "" && known[c.GroupID] {
			byGroup[c.GroupID] = append(byGroup[c.GroupID], c)
		} else {
			ungrouped = append(ungrouped, c)
		}
	}

	rows := make([]SidebarRow, 0, len(conns)+len(groups)+1)
	add := func(label, id string, items []storage.ConnectionProfile) {
		rows = append(rows, SidebarRow{Kind: RowGroup, Key: "g:" + id, Label: label, Count: len(items)})
		for _, c := range items {
			rows = append(rows, SidebarRow{Kind: rowConn, Key: "c:" + c.ID, Conn: c})
		}
	}
	add(locales.SidebarUngrouped(), "", ungrouped)
	for _, g := range groups {
		add(g.Name, g.ID, byGroup[g.ID])
	}
	return rows
}
