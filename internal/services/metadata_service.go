package services

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"catdb/internal/core/schemadiff"
	"catdb/internal/core/session"
	"catdb/internal/core/sqlscript"
	"catdb/internal/dbdriver"
	"catdb/internal/registry"
)

// MetadataService is the Wails Service that drives the object tree, the
// structure viewer, and autocomplete. It stays THIN: validates input and
// forwards to the driver's Metadata.
type MetadataService struct {
	mgr *session.Manager
}

// NewMetadataService wires the session manager dependency.
func NewMetadataService(mgr *session.Manager) *MetadataService {
	return &MetadataService{mgr: mgr}
}

func (s *MetadataService) ServiceName() string { return "MetadataService" }

// resolveMeta makes sure the connection is open and gives back its Metadata.
// All Service methods funnel through here so the error story stays one place.
func (s *MetadataService) resolveMeta(ctx context.Context, connID string) (dbdriver.Metadata, error) {
	if connID == "" {
		return nil, fmt.Errorf("MetadataService: connID is required")
	}
	conn, err := s.mgr.Get(connID)
	if err != nil {
		conn, err = s.mgr.Open(ctx, connID)
		if err != nil {
			return nil, err
		}
	}
	m := conn.Metadata()
	if m == nil {
		return nil, fmt.Errorf("MetadataService: connection has no metadata adapter")
	}
	return m, nil
}

func (s *MetadataService) resolveDriver(ctx context.Context, connID string) (dbdriver.Driver, error) {
	name, err := s.mgr.DriverName(ctx, connID)
	if err != nil {
		return nil, err
	}
	return registry.Get(name)
}

// resolveDialect returns the dialect of the connection's driver.
func (s *MetadataService) resolveDialect(ctx context.Context, connID string) (dbdriver.Dialect, error) {
	d, err := s.resolveDriver(ctx, connID)
	if err != nil {
		return nil, err
	}
	return d.Dialect(), nil
}

// Dialect returns the connection's SQL dialect, which the UI uses to render
// statements it shows, such as Copy as INSERT / UPDATE.
func (s *MetadataService) Dialect(ctx context.Context, connID string) (dbdriver.Dialect, error) {
	return s.resolveDialect(ctx, connID)
}

// RowKeys returns the columns the UI matches a row by in statements it shows,
// such as Copy as UPDATE: the primary key, else a unique key. Unlike
// GetPrimaryKey (the row-editing key), a unique key whose columns allow NULL
// qualifies here — a NULL value identifies no row, and the caller skips that
// row.
func (s *MetadataService) RowKeys(ctx context.Context, connID, db, schema, table string) ([]string, error) {
	if connID == "" || table == "" || (db == "" && schema == "") {
		return nil, nil
	}
	conn, err := s.mgr.Get(connID)
	if err != nil {
		conn, err = s.mgr.Open(ctx, connID)
		if err != nil {
			return nil, err
		}
	}
	ed := conn.Editor()
	if ed == nil {
		return nil, nil
	}
	if rk, ok := ed.(dbdriver.RowKeys); ok {
		return rk.RowKeyColumns(ctx, db, schema, table)
	}
	return ed.PrimaryKeys(ctx, db, schema, table)
}

// GetTableComment returns table's comment via the driver's metadata — the
// structure editor used to regex it out of the native CREATE TABLE text,
// which only worked for MySQL.
func (s *MetadataService) GetTableComment(ctx context.Context, connID, db, schema, table string) (string, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return "", err
	}
	tables, err := m.ListTables(ctx, db, schema)
	if err != nil {
		return "", err
	}
	for _, t := range tables {
		if t.Name == table {
			return t.Comment, nil
		}
	}
	return "", nil
}

// resolveDBEditor probes the connection's Metadata for the optional
// DatabaseEditor extension. A stable "not-supported" slug reaches the
// front-end when the driver doesn't implement it.
func (s *MetadataService) resolveDBEditor(ctx context.Context, connID string) (dbdriver.DatabaseEditor, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return nil, err
	}
	ed, ok := m.(dbdriver.DatabaseEditor)
	if !ok {
		return nil, fmt.Errorf("database-editor-unsupported")
	}
	return ed, nil
}

// ListDatabaseOptionFields returns the driver's create/alter-database form
// descriptor (choices resolved server-side). Errors with the stable
// "database-editor-unsupported" slug when the driver has no editor support.
func (s *MetadataService) ListDatabaseOptionFields(ctx context.Context, connID string) ([]dbdriver.DatabaseOptionField, error) {
	ed, err := s.resolveDBEditor(ctx, connID)
	if err != nil {
		return nil, err
	}
	return ed.DatabaseOptionFields(ctx)
}

// GetDatabaseOptions returns db's current options (edit mode prefill).
func (s *MetadataService) GetDatabaseOptions(ctx context.Context, connID, db string) (map[string]string, error) {
	ed, err := s.resolveDBEditor(ctx, connID)
	if err != nil {
		return nil, err
	}
	return ed.GetDatabaseOptions(ctx, db)
}

// BuildCreateDatabase renders the CREATE DATABASE statement (preview + run).
func (s *MetadataService) BuildCreateDatabase(ctx context.Context, connID, name string, opts map[string]string) (string, error) {
	ed, err := s.resolveDBEditor(ctx, connID)
	if err != nil {
		return "", err
	}
	return ed.CreateDatabaseSQL(name, opts)
}

// BuildAlterDatabase renders the ALTER DATABASE statement(s) from the
// CHANGED options only (preview + run).
func (s *MetadataService) BuildAlterDatabase(ctx context.Context, connID, name string, opts map[string]string) (string, error) {
	ed, err := s.resolveDBEditor(ctx, connID)
	if err != nil {
		return "", err
	}
	return ed.AlterDatabaseSQL(name, opts)
}

// CreateDatabase renders the driver's CREATE DATABASE statement and runs it.
// The database does not exist yet, so no namespace routing is involved.
func (s *MetadataService) CreateDatabase(ctx context.Context, connID, name string, opts map[string]string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("create-database: name is required")
	}
	ed, err := s.resolveDBEditor(ctx, connID)
	if err != nil {
		return "", err
	}
	stmt, err := ed.CreateDatabaseSQL(name, opts)
	if err != nil {
		return "", err
	}
	if err := s.execDetachedDDL(ctx, connID, stmt); err != nil {
		return "", err
	}
	return stmt, nil
}

// AlterDatabase renders the ALTER DATABASE statements from the changed
// options and runs them in order. Drivers may render more than one statement
// (Postgres owner + tablespace), so the script is split by the dialect rules.
func (s *MetadataService) AlterDatabase(ctx context.Context, connID, name string, opts map[string]string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("alter-database: name is required")
	}
	if len(opts) == 0 {
		return "", fmt.Errorf("alter-database: no options changed")
	}
	ed, err := s.resolveDBEditor(ctx, connID)
	if err != nil {
		return "", err
	}
	d, err := s.resolveDialect(ctx, connID)
	if err != nil {
		return "", err
	}
	stmt, err := ed.AlterDatabaseSQL(name, opts)
	if err != nil {
		return "", err
	}
	conn, err := s.openConn(ctx, connID)
	if err != nil {
		return "", err
	}
	q := conn.Querier()
	if q == nil {
		return "", fmt.Errorf("alter-database: connection has no querier")
	}
	for _, one := range sqlscript.Split(stmt, d.ScriptRules()) {
		if _, err := q.Exec(ctx, one); err != nil {
			return "", err
		}
	}
	return stmt, nil
}

// TruncateTable removes every row of a table and returns the statement that
// ran. Unlike the data editor this needs no unique key.
func (s *MetadataService) TruncateTable(ctx context.Context, connID, db, schema, table string) (string, error) {
	if strings.TrimSpace(table) == "" {
		return "", fmt.Errorf("truncate-table: table is required")
	}
	d, err := s.resolveDialect(ctx, connID)
	if err != nil {
		return "", err
	}
	stmt := d.TruncateTableSQL(dbdriver.QualifyTable(d, db, schema, table))
	if err := s.execDDL(ctx, connID, db, stmt); err != nil {
		return "", err
	}
	return stmt, nil
}

// openConn returns the live connection, opening it when needed.
func (s *MetadataService) openConn(ctx context.Context, connID string) (dbdriver.Connection, error) {
	conn, err := s.mgr.Get(connID)
	if err != nil {
		conn, err = s.mgr.Open(ctx, connID)
		if err != nil {
			return nil, err
		}
	}
	return conn, nil
}

// execDetachedDDL runs a server-level statement (CREATE DATABASE) with no
// default-namespace routing: the target namespace does not exist yet.
func (s *MetadataService) execDetachedDDL(ctx context.Context, connID, stmt string) error {
	conn, err := s.openConn(ctx, connID)
	if err != nil {
		return err
	}
	q := conn.Querier()
	if q == nil {
		return fmt.Errorf("exec-ddl: connection has no querier")
	}
	_, err = q.Exec(ctx, stmt)
	return err
}

func (s *MetadataService) ListDatabases(ctx context.Context, connID string) ([]string, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return nil, err
	}
	return m.ListDatabases(ctx)
}

// ListSchemas returns the schemas under db. Empty for databases without a
// schema level (Capabilities.Schemas == false, e.g. MySQL).
func (s *MetadataService) ListSchemas(ctx context.Context, connID, db string) ([]string, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return nil, err
	}
	return m.ListSchemas(ctx, db)
}

func (s *MetadataService) ListTables(ctx context.Context, connID, db, schema string) ([]dbdriver.TableInfo, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return nil, err
	}
	return m.ListTables(ctx, db, schema)
}

func (s *MetadataService) ListViews(ctx context.Context, connID, db, schema string) ([]dbdriver.ViewInfo, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return nil, err
	}
	return m.ListViews(ctx, db, schema)
}

func (s *MetadataService) ListColumns(ctx context.Context, connID, db, schema, table string) ([]dbdriver.ColumnMeta, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return nil, err
	}
	return m.ListColumns(ctx, db, schema, table)
}

func (s *MetadataService) ListIndexes(ctx context.Context, connID, db, schema, table string) ([]dbdriver.IndexInfo, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return nil, err
	}
	return m.ListIndexes(ctx, db, schema, table)
}

func (s *MetadataService) ListForeignKeys(ctx context.Context, connID, db, schema, table string) ([]dbdriver.ForeignKeyInfo, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return nil, err
	}
	return m.ListForeignKeys(ctx, db, schema, table)
}

func (s *MetadataService) ListRoutines(ctx context.Context, connID, db, schema string) ([]dbdriver.RoutineInfo, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return nil, err
	}
	return m.ListRoutines(ctx, db, schema)
}

func (s *MetadataService) GetCreateTable(ctx context.Context, connID, db, schema, table string) (string, error) {
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return "", err
	}
	return m.GetCreateTable(ctx, db, schema, table)
}

// RenameTable renames a table in place and returns the statement that ran.
// The new name lives in the same namespace; drivers that need the target
// qualified (MySQL) build it themselves.
func (s *MetadataService) RenameTable(ctx context.Context, connID, db, schema, table, newName string) (string, error) {
	table = strings.TrimSpace(table)
	newName = strings.TrimSpace(newName)
	if table == "" || newName == "" {
		return "", fmt.Errorf("rename-table: table and new name are required")
	}
	d, err := s.resolveDialect(ctx, connID)
	if err != nil {
		return "", err
	}
	stmt := d.RenameTableSQL(db, schema, table, newName)
	if err := s.execDDL(ctx, connID, db, stmt); err != nil {
		return "", err
	}
	return stmt, nil
}

// DropTable permanently drops a table and returns the statement that ran.
func (s *MetadataService) DropTable(ctx context.Context, connID, db, schema, table string) (string, error) {
	if strings.TrimSpace(table) == "" {
		return "", fmt.Errorf("drop-table: table is required")
	}
	d, err := s.resolveDialect(ctx, connID)
	if err != nil {
		return "", err
	}
	stmt := "DROP TABLE " + dbdriver.QualifyTable(d, db, schema, table)
	if err := s.execDDL(ctx, connID, db, stmt); err != nil {
		return "", err
	}
	return stmt, nil
}

// execDDL runs one namespace-addressed DDL statement. The statement qualifies
// the table itself, so only database routing is needed here.
func (s *MetadataService) execDDL(ctx context.Context, connID, db, stmt string) error {
	conn, err := s.openConn(ctx, connID)
	if err != nil {
		return err
	}
	q, err := dbdriver.RouteQuerier(ctx, conn, db)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, stmt)
	return err
}

// TableSummary bundles columns/indexes/FKs into one round-trip — handy for
// the structure viewer so it can render the whole panel without sequencing
// three calls from the front-end.
type TableSummary struct {
	Columns     []dbdriver.ColumnMeta     `json:"columns"`
	Indexes     []dbdriver.IndexInfo      `json:"indexes"`
	ForeignKeys []dbdriver.ForeignKeyInfo `json:"foreignKeys"`
	// Options and Comment are best-effort: a driver that cannot report them
	// leaves them zero, and the structure editor simply shows no options.
	Options map[string]string `json:"options,omitempty"`
	Comment string            `json:"comment,omitempty"`
}

func (s *MetadataService) GetTableSummary(ctx context.Context, connID, db, schema, table string) (TableSummary, error) {
	var empty TableSummary
	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return empty, err
	}
	cols, err := m.ListColumns(ctx, db, schema, table)
	if err != nil {
		return empty, err
	}
	ix, err := m.ListIndexes(ctx, db, schema, table)
	if err != nil {
		return empty, err
	}
	fk, err := m.ListForeignKeys(ctx, db, schema, table)
	if err != nil {
		return empty, err
	}
	summary := TableSummary{Columns: cols, Indexes: ix, ForeignKeys: fk}
	// Table options and the comment come from the table list; a driver that
	// cannot list tables (or a view) leaves them empty instead of failing.
	if tables, terr := m.ListTables(ctx, db, schema); terr == nil {
		for _, ti := range tables {
			if ti.Name == table {
				summary.Options = ti.Options
				summary.Comment = ti.Comment
				break
			}
		}
	}
	return summary, nil
}

// AlterPlanRequest carries the original table snapshot (what the structure
// editor loaded) and the user-edited draft. The diff runs backend-side in
// internal/core/schemadiff; the connection is only consulted for its Dialect,
// so this is a pure computation — no queries hit the database.
type AlterPlanRequest struct {
	DB          string           `json:"db"`
	Schema      string           `json:"schema"`
	Table       string           `json:"table"`
	Orig        TableSummary     `json:"orig"`
	OrigComment string           `json:"origComment"`
	Draft       schemadiff.Table `json:"draft"`
}

// AlterPlanResult groups the generated ALTER statements by structure-editor
// tab, plus the concatenation in safe execution order.
type AlterPlanResult struct {
	Columns     []string `json:"columns"`
	Indexes     []string `json:"indexes"`
	ForeignKeys []string `json:"foreignKeys"`
	Options     []string `json:"options"`
	All         []string `json:"all"`
}

// BuildAlterPlan diffs the draft against the original snapshot and renders
// ALTER statements through the connection's Dialect.
func (s *MetadataService) BuildAlterPlan(ctx context.Context, connID string, req AlterPlanRequest) (AlterPlanResult, error) {
	var empty AlterPlanResult
	if req.Table == "" {
		return empty, fmt.Errorf("MetadataService: table is required")
	}
	dia, err := s.resolveDialect(ctx, connID)
	if err != nil {
		return empty, err
	}
	origComment := req.OrigComment
	if origComment == "" {
		origComment = req.Orig.Comment
	}
	current := dbdriver.TableSchema{
		Name:        req.Table,
		Schema:      req.Schema,
		Columns:     req.Orig.Columns,
		Indexes:     req.Orig.Indexes,
		ForeignKeys: req.Orig.ForeignKeys,
		Options:     req.Orig.Options,
		Comment:     origComment,
	}
	cs := schemadiff.Diff(current, req.Draft, schemadiff.Options{NormalizeType: dia.NormalizeType})

	render := func(part dbdriver.ChangeSet) ([]string, error) {
		if part.Empty() {
			return []string{}, nil
		}
		return dia.GenerateAlterTable(req.DB, req.Schema, req.Table, part)
	}
	out := AlterPlanResult{}
	if out.Columns, err = render(dbdriver.ChangeSet{Columns: cs.Columns, PrimaryKey: cs.PrimaryKey}); err != nil {
		return empty, err
	}
	if out.Indexes, err = render(dbdriver.ChangeSet{Indexes: cs.Indexes}); err != nil {
		return empty, err
	}
	if out.ForeignKeys, err = render(dbdriver.ChangeSet{ForeignKeys: cs.ForeignKeys}); err != nil {
		return empty, err
	}
	if out.Options, err = render(dbdriver.ChangeSet{Options: cs.Options}); err != nil {
		return empty, err
	}
	// Safe execution order: columns + PK → indexes → FKs → options.
	out.All = append(append(append(append([]string{}, out.Columns...), out.Indexes...), out.ForeignKeys...), out.Options...)
	return out, nil
}

// CreateTableRequest is the "new table" flow's draft.
type CreateTableRequest struct {
	DB     string           `json:"db"`
	Schema string           `json:"schema"`
	Table  string           `json:"table"`
	Draft  schemadiff.Table `json:"draft"`
}

// BuildCreateTable renders a CREATE TABLE statement from a structure draft.
// Mirrors the editor's preview contract: an empty table name or a draft with
// no named columns yields "" (empty preview), not an error.
func (s *MetadataService) BuildCreateTable(ctx context.Context, connID string, req CreateTableRequest) (string, error) {
	dia, err := s.resolveDialect(ctx, connID)
	if err != nil {
		return "", err
	}
	// A missing schema falls back to the database name only for drivers where
	// the two are the same concept (MySQL). Schema-ful databases (Postgres)
	// must not get the db name as a schema qualifier — leave it empty and let
	// the dialect render an unqualified name (resolved via the session default).
	schemaName := req.Schema
	if schemaName == "" {
		if drv, derr := s.resolveDriver(ctx, connID); derr == nil && !drv.Capabilities().Schemas {
			schemaName = req.DB
		}
	}
	ts := req.Draft.ToTableSchema(req.Table, schemaName)
	if ts.Name == "" || len(ts.Columns) == 0 {
		return "", nil
	}
	return dia.GenerateCreateTable(ts)
}

// AutocompleteSnapshot is the cache the front-end hands to CodeMirror's
// schemaCompletionSource. We ship it as one big map per refresh — small in
// practice and cleaner than incremental updates.
type AutocompleteSnapshot struct {
	Database string              `json:"database"`
	Tables   []AutocompleteTable `json:"tables"`
}

type AutocompleteTable struct {
	Name string `json:"name"`
	// Kind is "table" or "view" — lets the editor render a distinct icon and
	// treat views as query-able relations in completion.
	Kind    string               `json:"kind"`
	Columns []AutocompleteColumn `json:"columns"`
}

// AutocompleteColumn carries the per-column detail the editor shows in the
// completion popup: native type (e.g. "VARCHAR(255)"), primary-key membership,
// NOT NULL, and the column comment.
type AutocompleteColumn struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	PK      bool   `json:"pk,omitempty"`
	NotNull bool   `json:"notNull,omitempty"`
	Comment string `json:"comment,omitempty"`
}

// AutocompleteFor returns the table+column map for one database (tables first,
// then views). Column fetching is capped to a generous-but-finite number of
// relations so the IPC payload is bounded; relations past the cap fall back to
// "name only, no columns" — better than nothing for completion.
func (s *MetadataService) AutocompleteFor(ctx context.Context, connID, db, schema string) (AutocompleteSnapshot, error) {
	const maxColumnFetch = 500
	var snap AutocompleteSnapshot
	snap.Database = db

	m, err := s.resolveMeta(ctx, connID)
	if err != nil {
		return snap, err
	}

	fetched := 0
	addRelation := func(name, kind string) {
		entry := AutocompleteTable{Name: name, Kind: kind}
		if fetched < maxColumnFetch {
			if cols, err := m.ListColumns(ctx, db, schema, name); err == nil {
				entry.Columns = make([]AutocompleteColumn, len(cols))
				for j, c := range cols {
					entry.Columns[j] = AutocompleteColumn{
						Name:    c.Name,
						Type:    c.NativeType,
						PK:      c.IsPrimaryKey,
						NotNull: !c.Nullable,
						Comment: c.Comment,
					}
				}
			}
			fetched++
		}
		snap.Tables = append(snap.Tables, entry)
	}

	tables, err := m.ListTables(ctx, db, schema)
	if err != nil {
		return snap, err
	}
	for _, t := range tables {
		addRelation(t.Name, "table")
	}
	// Views are query-able like tables; include them so `SELECT … FROM <view>`
	// completes. Best-effort — a driver without views just returns nothing.
	if views, err := m.ListViews(ctx, db, schema); err == nil {
		for _, v := range views {
			addRelation(v.Name, "view")
		}
	}
	return snap, nil
}

// BrowseResult is the one-shot pageful BrowseTable returns.
type BrowseResult struct {
	Columns      []dbdriver.ColumnMeta `json:"columns"`
	Rows         [][]any               `json:"rows"`
	PrimaryKey   []string              `json:"primaryKey"`
	HasUniqueKey bool                  `json:"hasUniqueKey"`
	// SQL is the dialect-paginated statement that actually ran. Surfaced to
	// the UI so users can see/copy what catdb executed on their behalf.
	SQL string `json:"sql"`
}

// BrowseTable runs `SELECT * FROM db.table [WHERE …] [ORDER BY …] LIMIT … OFFSET …`
// and returns the rows + columns + primary-key info needed by the data browser.
//
// opts narrows the page: its Where and OrderBy are raw SQL snippets injected
// directly after WHERE and ORDER BY; its Sorts order the rows by columns the
// headers chose, quoted through the active Dialect, and take precedence over
// OrderBy. Pass opts.Limit < 0 to fetch all rows (no LIMIT/OFFSET clause);
// Limit == 0 is reserved as "use default" and resolves to 200.
func (s *MetadataService) BrowseTable(ctx context.Context, connID, db, schema, table string, opts BrowseOptions) (BrowseResult, error) {
	var empty BrowseResult
	if connID == "" || table == "" || (db == "" && schema == "") {
		return empty, fmt.Errorf("MetadataService: connID, table and db (or schema) are required")
	}
	unlimited := opts.Limit < 0
	limit, offset := opts.Limit, opts.Offset
	if limit == 0 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	conn, err := s.mgr.Get(connID)
	if err != nil {
		conn, err = s.mgr.Open(ctx, connID)
		if err != nil {
			return empty, err
		}
	}
	dia, err := s.resolveDialect(ctx, connID)
	if err != nil {
		return empty, err
	}
	q, err := dbdriver.RouteQuerier(ctx, conn, db)
	if err != nil {
		return empty, err
	}
	base := fmt.Sprintf("SELECT * FROM %s", dbdriver.QualifyTable(dia, db, schema, table))

	if where := strings.TrimSpace(opts.Where); where != "" {
		base = fmt.Sprintf("%s WHERE %s", base, where)
	}
	if order := browseOrder(dia, opts.Sorts, opts.OrderBy); order != "" {
		base = fmt.Sprintf("%s ORDER BY %s", base, order)
	}
	var paginated string
	if unlimited {
		paginated = base
	} else {
		paginated = dia.Paginate(base, limit, offset)
	}
	rs, err := q.Query(ctx, paginated)
	if err != nil {
		return empty, err
	}
	defer rs.Close()
	// Cap the in-memory fetch even when "all rows" is requested — a runaway
	// table would otherwise blow up the renderer.
	fetchN := limit
	if unlimited {
		fetchN = 1000000
	}
	rows, _, err := rs.Next(fetchN)
	if err != nil {
		return empty, err
	}
	out := BrowseResult{Columns: rs.Columns(), Rows: rows, SQL: paginated}

	// Enrich column metadata with the driver's full native types — the scanner
	// only gives bare DatabaseTypeName() which lacks precision/parameters,
	// while Metadata.ListColumns returns the precise type text.
	if len(out.Columns) > 0 {
		if m := conn.Metadata(); m != nil {
			if cols, cerr := m.ListColumns(ctx, db, schema, table); cerr == nil {
				out.Columns = mergeNativeTypes(out.Columns, cols)
			}
		}
	}

	if ed := conn.Editor(); ed != nil {
		if pk, perr := ed.PrimaryKeys(ctx, db, schema, table); perr == nil {
			out.PrimaryKey = pk
			out.HasUniqueKey = len(pk) > 0
		}
	}
	return out, nil
}

// mergeNativeTypes overlays the precise NativeType from Metadata.ListColumns
// onto the scanner-derived result columns, matched by name (case-insensitive).
func mergeNativeTypes(cols, meta []dbdriver.ColumnMeta) []dbdriver.ColumnMeta {
	typeMap := make(map[string]string, len(meta))
	for _, mc := range meta {
		if mc.NativeType != "" {
			typeMap[strings.ToLower(mc.Name)] = mc.NativeType
		}
	}
	for i := range cols {
		if ct, ok := typeMap[strings.ToLower(cols[i].Name)]; ok {
			cols[i].NativeType = ct
		}
	}
	return cols
}

// CountTableRows runs `SELECT COUNT(*) FROM db.table [WHERE …]` so the data
// browser can show the exact total on demand (it's a potentially slow scan,
// hence user-triggered rather than automatic). whereClause is the same raw
// FilterBar snippet BrowseTable accepts.
func (s *MetadataService) CountTableRows(ctx context.Context, connID, db, schema, table, whereClause string) (int64, error) {
	if connID == "" || table == "" || (db == "" && schema == "") {
		return 0, fmt.Errorf("MetadataService: connID, table and db (or schema) are required")
	}
	conn, err := s.mgr.Get(connID)
	if err != nil {
		conn, err = s.mgr.Open(ctx, connID)
		if err != nil {
			return 0, err
		}
	}
	dia, err := s.resolveDialect(ctx, connID)
	if err != nil {
		return 0, err
	}
	q, err := dbdriver.RouteQuerier(ctx, conn, db)
	if err != nil {
		return 0, err
	}
	stmt := fmt.Sprintf("SELECT COUNT(*) FROM %s", dbdriver.QualifyTable(dia, db, schema, table))
	if whereClause != "" {
		stmt = fmt.Sprintf("%s WHERE %s", stmt, whereClause)
	}
	rs, err := q.Query(ctx, stmt)
	if err != nil {
		return 0, err
	}
	defer rs.Close()
	rows, _, err := rs.Next(1)
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 || len(rows[0]) == 0 {
		return 0, fmt.Errorf("MetadataService: count returned no rows")
	}
	switch v := rows[0][0].(type) {
	case int64:
		return v, nil
	case uint64:
		return int64(v), nil
	case []byte:
		n, perr := strconv.ParseInt(string(v), 10, 64)
		if perr != nil {
			return 0, fmt.Errorf("MetadataService: parse count: %w", perr)
		}
		return n, nil
	case string:
		n, perr := strconv.ParseInt(v, 10, 64)
		if perr != nil {
			return 0, fmt.Errorf("MetadataService: parse count: %w", perr)
		}
		return n, nil
	default:
		return 0, fmt.Errorf("MetadataService: unexpected count type %T", v)
	}
}
