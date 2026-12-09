package nativeapp

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
	"catdb/internal/storage"
)

// The query workspace: one editor, one result set and one service handle per
// tab, kept across tab switches.
type tabKind uint8

const (
	tabQuery tabKind = iota
	tabTable
	tabTables
)

type queryStatus int

const (
	queryIdle queryStatus = iota
	queryRunning
	queryDone
	queryError
	queryCanceled
)

type queryRow struct {
	index int
	cells []any
}

type workspaceTab struct {
	kind   tabKind
	id     string
	connID string
	title  *ui.Signal[string]
	db     string
	schema string

	buffer *editor.Buffer
	state  *editor.State

	savedID   string
	savedName string

	status    *ui.Signal[int]
	message   *ui.Signal[string]
	elapsed   *ui.Signal[int64]
	columns   *ui.Signal[[]dbdriver.ColumnMeta]
	rows      *ui.Signal[[]queryRow]
	total     *ui.Signal[int]
	truncated *ui.Signal[bool]
	more      *ui.Signal[bool]
	affected  *ui.Signal[int64]
	isResult  *ui.Signal[bool]
	fetching  *ui.Signal[bool]
	shape     *ui.Signal[int]
	selected  *ui.Signal[int]
	dirtyRev  *ui.Signal[int]

	handle string
	cancel context.CancelFunc

	// Table tabs keep their browsing and structure state here; a database's
	// overview tab keeps its table list.
	table  *tableState
	tables *tablesState
}

const queryMaxRows = 50000

// catdbEditorTheme overrides the default code colors with DESIGN.md's: SQL
// keywords in the accent, muted strings/numbers, and italic comments. Colors
// left zero fall back to the editor's default theme, which follows the window.
func catdbEditorTheme() *editor.Theme {
	t := &editor.Theme{}
	tok := func(k editor.TokenKind, c s.Color, italic bool) {
		t.Tokens[k] = editor.TokenStyle{Color: c, Italic: italic}
	}
	tok(editor.TokenKeyword, colorAccent, false)
	tok(editor.TokenOperator, colorAccent, false)
	tok(editor.TokenString, s.LightDark(s.Hex("#2f7d4f"), s.Hex("#8bc9a4")), false)
	tok(editor.TokenNumber, s.LightDark(s.Hex("#8a5a00"), s.Hex("#d7b26b")), false)
	tok(editor.TokenConstant, s.LightDark(s.Hex("#8a5a00"), s.Hex("#d7b26b")), false)
	tok(editor.TokenComment, colorTextSecondary, true)
	tok(editor.TokenType, s.LightDark(s.Hex("#5b4b8a"), s.Hex("#b4a7e0")), false)
	tok(editor.TokenFunction, s.LightDark(s.Hex("#5b4b8a"), s.Hex("#b4a7e0")), false)
	return t
}

func (a *App) newQueryTab(connID, sql, title, db, schema, savedID, savedName string) *workspaceTab {
	a.tabSeq++
	buf := editor.NewBuffer(sql)
	buf.SetLanguage(editor.LanguageFor("query.sql"))
	buf.MarkSaved()
	st := &editor.State{
		Buffer:      buf,
		Placeholder: bridge.Tr("workspace.sqlPlaceholder"),
		Theme:       catdbEditorTheme(),
		// The editor's defaults make Cmd+Enter a newline; yield both run
		// shortcuts to the window.
		Bindings: []editor.Binding{
			{Mods: ui.Cmd, Key: ui.KeyEnter, Command: editor.NoCommand},
			{Mods: ui.Cmd | ui.Shift, Key: ui.KeyEnter, Command: editor.NoCommand},
		},
	}
	if title == "" {
		title = tr("workspace.queryN", "n", strconv.Itoa(len(a.tabsForConn(connID))+1))
	}
	tab := &workspaceTab{
		kind:      tabQuery,
		id:        "tab-" + strconv.Itoa(a.tabSeq),
		connID:    connID,
		title:     ui.NewSignal(title),
		db:        db,
		schema:    schema,
		buffer:    buf,
		state:     st,
		savedID:   savedID,
		savedName: savedName,
		status:    ui.NewSignal(int(queryIdle)),
		message:   ui.NewSignal(""),
		elapsed:   ui.NewSignal(int64(0)),
		columns:   ui.NewSignalFunc[[]dbdriver.ColumnMeta](nil, func(a, b []dbdriver.ColumnMeta) bool { return reflect.DeepEqual(a, b) }),
		rows:      ui.NewSignalFunc[[]queryRow](nil, func(x, y []queryRow) bool { return len(x) == len(y) }),
		total:     ui.NewSignal(0),
		truncated: ui.NewSignal(false),
		more:      ui.NewSignal(false),
		affected:  ui.NewSignal(int64(0)),
		isResult:  ui.NewSignal(true),
		fetching:  ui.NewSignal(false),
		shape:     ui.NewSignal(0),
		selected:  ui.NewSignal(-1),
		dirtyRev:  ui.NewSignal(0),
	}
	tabs := append(append([]*workspaceTab(nil), a.tabs.Peek()...), tab)
	a.tabs.Set(tabs)
	a.activateTab(tab.id)
	return tab
}

// dirty reports whether the tab's SQL differs from what was last saved. It
// reads the editor version so bindings and effects follow edits.
func (t *workspaceTab) dirty() bool {
	if t.kind == tabTable {
		return t.table != nil && t.table.pendingCount() > 0
	}
	if t.buffer == nil || t.state == nil {
		return false
	}
	t.state.Version()
	t.dirtyRev.Get()
	return t.buffer.Modified()
}

func (a *App) tabByID(id string) *workspaceTab {
	for _, t := range a.tabs.Peek() {
		if t.id == id {
			return t
		}
	}
	return nil
}

func (a *App) tabsForConn(connID string) []*workspaceTab {
	var out []*workspaceTab
	for _, t := range a.tabs.Get() {
		if t.connID == connID {
			out = append(out, t)
		}
	}
	return out
}

// visibleTabs is the tab bar's list: the selected connection's tabs. It reads
// signals, so a For over it follows changes.
func (a *App) visibleTabs() []*workspaceTab {
	conn, ok := a.m.selected()
	if !ok {
		return nil
	}
	return a.tabsForConn(conn.ID)
}

// activeTab returns the tab showing in the workspace, if any.
func (a *App) activeTab() *workspaceTab {
	id := a.activeTabID.Get()
	if id == "" {
		return nil
	}
	t := a.tabByID(id)
	if t == nil {
		return nil
	}
	conn, ok := a.m.selected()
	if !ok || t.connID != conn.ID {
		return nil
	}
	return t
}

// activateTab makes a tab the visible one.
func (a *App) activateTab(id string) {
	t := a.tabByID(id)
	if t == nil {
		return
	}
	a.activeTabID.Set(id)
	a.lastTab[t.connID] = id
	if conn, ok := a.m.selected(); !ok || conn.ID != t.connID {
		a.selectConn(t.connID)
	}
}

// restoreActiveTab picks the connection's last active tab, else its first.
func (a *App) restoreActiveTab(connID string) {
	tabs := a.tabsForConn(connID)
	if len(tabs) == 0 {
		a.activeTabID.Set("")
		return
	}
	id := a.lastTab[connID]
	for _, t := range tabs {
		if t.id == id {
			a.activeTabID.Set(id)
			return
		}
	}
	a.activeTabID.Set(tabs[0].id)
	a.lastTab[connID] = tabs[0].id
}

// newQueryForSelected opens an empty query tab for the selected connection.
func (a *App) newQueryForSelected() {
	conn, ok := a.m.selected()
	if !ok {
		return
	}
	db, schema := a.treeScope()
	a.newQueryTab(conn.ID, "", "", db, schema, "", "")
}

// openLaunchFile opens a -f script in a query tab, against the current
// connection when one is selected.
func (a *App) openLaunchFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		a.toast(tr("launch.fileFailed", "name", filepath.Base(path), "error", err.Error()))
		return
	}
	connID := ""
	if conn, ok := a.m.selected(); ok {
		connID = conn.ID
	}
	db, schema := a.treeScope()
	a.newQueryTab(connID, string(data), filepath.Base(path), db, schema, "", "")
}

// treeScope returns the database/schema of the selected tree node, so a new
// tab runs and saves under the object the user was looking at.
func (a *App) treeScope() (string, string) {
	t := a.tree
	if t == nil || t.connID == "" {
		return "", ""
	}
	key := t.sel.Peek()
	if key == "" {
		return "", ""
	}
	if n := t.find(key); n != nil {
		return n.db, n.schema
	}
	return "", ""
}

// --- running queries ---------------------------------------------------------

func (a *App) runActiveQuery(selectionOnly bool) {
	a.runQuery(a.activeTab(), selectionOnly)
}

func (a *App) runQuery(t *workspaceTab, selectionOnly bool) {
	if t == nil || a.deps.Query == nil {
		return
	}
	if t.status.Peek() == int(queryRunning) {
		return
	}
	sql := t.buffer.String()
	if selectionOnly {
		if sel := t.state.SelectedText(); strings.TrimSpace(sel) != "" {
			sql = sel
		}
	}
	if strings.TrimSpace(sql) == "" {
		t.status.Set(int(queryError))
		t.message.Set(bridge.Tr("workspace.sqlEmpty"))
		return
	}
	a.stopQuery(t)

	t.status.Set(int(queryRunning))
	t.message.Set(bridge.Tr("workspace.running"))
	t.elapsed.Set(0)
	t.affected.Set(0)
	t.isResult.Set(true)
	t.columns.Set(nil)
	t.rows.Set(nil)
	t.total.Set(0)
	t.truncated.Set(false)
	t.more.Set(false)
	t.fetching.Set(false)
	t.selected.Set(-1)
	t.shape.Update(func(v int) int { return v + 1 })

	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	connID := t.connID
	opts := services.QueryOptions{
		BatchSize:       500,
		MaxRows:         queryMaxRows,
		DefaultDatabase: t.db,
		DefaultSchema:   t.schema,
	}
	go func() {
		res, err := a.deps.Query.RunQuery(ctx, connID, sql, opts)
		canceled := ctx.Err() != nil
		a.post(func() {
			t.cancel = nil
			if canceled {
				t.status.Set(int(queryCanceled))
				t.message.Set(bridge.Tr("workspace.canceled"))
				return
			}
			if err != nil {
				t.status.Set(int(queryError))
				t.message.Set(err.Error())
				return
			}
			a.applyRunResult(t, res)
			t.status.Set(int(queryDone))
		})
	}()
}

func (a *App) applyRunResult(t *workspaceTab, res services.QueryRunResult) {
	t.elapsed.Set(res.ElapsedMs)
	if !res.IsResultSet {
		var affected int64
		if res.ExecResult != nil {
			affected = res.ExecResult.RowsAffected
		}
		t.isResult.Set(false)
		t.affected.Set(affected)
		t.columns.Set(nil)
		t.rows.Set(nil)
		t.total.Set(0)
		t.more.Set(false)
		t.truncated.Set(false)
		t.handle = ""
		t.shape.Update(func(v int) int { return v + 1 })
		return
	}
	t.isResult.Set(true)
	t.columns.Set(res.Columns)
	t.rows.Set(rowsFrom(0, res.Rows))
	t.total.Set(res.RowsTotal)
	t.truncated.Set(res.Truncated)
	t.handle = res.Handle
	t.more.Set(!res.Done && res.Handle != "")
	t.shape.Update(func(v int) int { return v + 1 })
}

func (a *App) fetchMore(t *workspaceTab) {
	if t == nil || a.deps.Query == nil || t.handle == "" || t.fetching.Peek() {
		return
	}
	handle := t.handle
	t.fetching.Set(true)
	go func() {
		batch, err := a.deps.Query.FetchMore(context.Background(), handle, 500)
		a.post(func() {
			t.fetching.Set(false)
			if err != nil {
				t.status.Set(int(queryError))
				t.message.Set(err.Error())
				return
			}
			start := len(t.rows.Peek())
			t.rows.Set(append(t.rows.Peek(), rowsFrom(start, batch.Rows)...))
			t.total.Set(batch.RowsTotal)
			t.truncated.Set(batch.Truncated)
			if batch.Done {
				t.handle = ""
				t.more.Set(false)
			} else {
				t.more.Set(true)
			}
		})
	}()
}

func rowsFrom(start int, data [][]any) []queryRow {
	out := make([]queryRow, len(data))
	for i, cells := range data {
		out[i] = queryRow{index: start + i, cells: cells}
	}
	return out
}

func (a *App) cancelActiveQuery() {
	t := a.activeTab()
	if t != nil && t.cancel != nil {
		t.cancel()
	}
}

// stopQuery cancels a running query and releases a streamed handle.
func (a *App) stopQuery(t *workspaceTab) {
	if t == nil {
		return
	}
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	if t.handle != "" && a.deps.Query != nil {
		handle := t.handle
		t.handle = ""
		go func() { _ = a.deps.Query.Close(context.Background(), handle) }()
	}
}

// --- tabs --------------------------------------------------------------------

func (a *App) requestCloseTab(t *workspaceTab) {
	if t == nil {
		return
	}
	if t.dirty() {
		a.closeTab.Set(t)
		return
	}
	a.closeTabNow(t)
}

func (a *App) closeTabNow(t *workspaceTab) {
	a.stopQuery(t)
	tabs := a.tabs.Peek()
	idx := -1
	out := make([]*workspaceTab, 0, len(tabs))
	for i, tab := range tabs {
		if tab == t {
			idx = i
			continue
		}
		out = append(out, tab)
	}
	if idx < 0 {
		return
	}
	a.tabs.Set(out)
	if a.activeTabID.Peek() == t.id {
		next := ""
		for i := idx - 1; i >= 0; i-- {
			if tabs[i].connID == t.connID {
				next = tabs[i].id
				break
			}
		}
		if next == "" {
			for i := idx + 1; i < len(tabs); i++ {
				if tabs[i].connID == t.connID {
					next = tabs[i].id
					break
				}
			}
		}
		a.activeTabID.Set(next)
	}
	if a.lastTab[t.connID] == t.id {
		delete(a.lastTab, t.connID)
		if active := a.activeTabID.Peek(); active != "" {
			a.lastTab[t.connID] = active
		}
	}
}

// dirtyTabCount is how many open tabs have unsaved SQL, for the close guard.
func (a *App) dirtyTabCount() int {
	n := 0
	for _, t := range a.tabs.Get() {
		if t.dirty() {
			n++
		}
	}
	return n
}

// --- saved SQL ---------------------------------------------------------------

func (a *App) saveActiveQuery() {
	t := a.activeTab()
	if t == nil || t.kind != tabQuery {
		return
	}
	if t.savedID != "" {
		a.saveQueryAs(t, t.savedName)
		return
	}
	a.saveSQL.Set(t)
}

func (a *App) saveQueryAs(t *workspaceTab, name string) {
	name = strings.TrimSpace(name)
	if t == nil || a.deps.SavedQueries == nil || name == "" {
		return
	}
	draft := storage.SavedQuery{
		ID:         t.savedID,
		ConnID:     t.connID,
		DBName:     t.db,
		SchemaName: t.schema,
		Name:       name,
		SQLText:    t.buffer.String(),
	}
	saved, err := a.deps.SavedQueries.Save(context.Background(), draft)
	if err != nil {
		a.toast(tr("workspace.saveFailed", "error", err.Error()))
		return
	}
	t.savedID = saved.ID
	t.savedName = saved.Name
	t.title.Set(saved.Name)
	t.buffer.MarkSaved()
	t.dirtyRev.Update(func(v int) int { return v + 1 })
	a.tabs.Set(append([]*workspaceTab(nil), a.tabs.Peek()...))
	a.saveSQL.Set(nil)
	a.toast(bridge.Tr("common.saved"))
	a.reloadQueriesTree(t.connID, t.db, t.schema)
}

// reloadQueriesTree refreshes the saved-query group of the tab's scope, if the
// tree has it loaded.
func (a *App) reloadQueriesTree(connID, db, schema string) {
	t := a.tree
	if t == nil || t.connID != connID {
		return
	}
	node := t.find("grp:q:" + nodeScope(db, schema))
	if node != nil && node.loaded {
		a.reloadNode(node)
	}
}

// --- opening objects from the tree ------------------------------------------

// openPreviewQuery opens a query tab with a paginated SELECT for a table.
func (a *App) openPreviewQuery(n *treeNode) {
	if n == nil || a.tree == nil || a.deps.Query == nil {
		return
	}
	connID, db, schema, table := a.tree.connID, n.db, n.schema, n.table
	go func() {
		sql, err := a.deps.Query.PreviewTableSQL(context.Background(), connID, db, schema, table, 200)
		a.post(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			t := a.newQueryTab(connID, sql, table, db, schema, "", "")
			a.runQuery(t, false)
		})
	}()
}

// openSavedQuery opens a saved query in a tab, keeping its identity for save.
func (a *App) openSavedQuery(n *treeNode) {
	if n == nil || a.tree == nil {
		return
	}
	a.newQueryTab(a.tree.connID, n.sql, n.label, n.db, n.schema, n.queryID, n.label)
}
