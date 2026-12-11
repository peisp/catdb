package nativeapp

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
	"catdb/internal/sqlformat"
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
	nsPick *ui.Signal[string]
	// nsOptions is the connection's database list, loaded from metadata so a
	// tab opened before the tree is ready still offers them; nsSchemas and
	// nsSchemaPick are the selected database's schemas.
	nsOptions    *ui.Signal[[]string]
	nsSchemas    *ui.Signal[[]string]
	nsSchemaPick *ui.Signal[string]

	buffer *editor.Buffer
	state  *editor.State

	savedID   string
	savedName string

	status    *ui.Signal[int]
	message   *ui.Signal[string]
	elapsed   *ui.Signal[int64]
	lastSQL   *ui.Signal[string]
	stmtCount *ui.Signal[int]
	insertID  *ui.Signal[int64]
	columns   *ui.Signal[[]dbdriver.ColumnMeta]
	rows      *ui.Signal[[]queryRow]
	total     *ui.Signal[int]
	// page, pageSize and sizeName page the loaded rows; exactTotal is -1
	// until Count rows asks the server.
	page       *ui.Signal[int]
	pageText   *ui.Signal[string]
	pageSize   *ui.Signal[int]
	sizeName   *ui.Signal[string]
	exactTotal *ui.Signal[int64]
	counting   *ui.Signal[bool]
	truncated  *ui.Signal[bool]
	more       *ui.Signal[bool]
	affected   *ui.Signal[int64]
	isResult   *ui.Signal[bool]
	fetching   *ui.Signal[bool]
	shape      *ui.Signal[int]
	// picked and cells are what the result grid has chosen: rows, and the
	// columns of the block (ui.CellSelect).
	picked *ui.Set[int]
	cells  *ui.Signal[ui.ColumnRange]
	// sort orders the rows fetched: ui.SortOrder.Column names a column of
	// the grid, and the sort stays local to the rows loaded. aligns keeps
	// the columns the user placed themselves, for this result only.
	sort   *ui.Signal[ui.SortOrder]
	aligns *ui.Signal[map[string]s.Alignment]
	// layout keeps the column order of this result while it shows; the grid
	// rebuilds it as a column move ends, and its headers with it. colPick
	// names the column whose header was clicked.
	layout  *ui.Signal[ui.TableLayout]
	colPick *ui.Signal[string]
	// resultTable is the result grid made last, for its chosen columns.
	resultTable *ui.TableElement[queryRow, int]
	dirtyRev    *ui.Signal[int]

	editTable      *services.TableRef
	editDialect    dbdriver.Dialect
	editPK         []string
	editCells      map[string]*resultCell
	editKey        *ui.Signal[string]
	editDraft      *ui.Signal[string]
	pendingRev     *ui.Signal[int]
	resultApplying *ui.Signal[bool]
	handle         string
	cancel         context.CancelFunc
	fetchCancel    context.CancelFunc

	completionTables  []string
	completionCols    map[string][]string
	completionLoading map[string]bool
	txnID             string
	txOn              *ui.Signal[bool]
	txBusy            *ui.Signal[bool]

	// Table tabs keep their browsing and structure state here; a database's
	// overview tab keeps its table list.
	table  *tableState
	tables *tablesState
}

const queryMaxRows = 50000

func (a *App) newQueryTab(connID, sql, title, db, schema, savedID, savedName string) *workspaceTab {
	a.tabSeq++
	buf := editor.NewBuffer(sql)
	buf.SetLanguage(editor.LanguageFor("query.sql"))
	buf.MarkSaved()
	st := &editor.State{
		Buffer:      buf,
		Placeholder: bridge.Tr("workspace.sqlPlaceholder"),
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
		kind:           tabQuery,
		id:             "tab-" + strconv.Itoa(a.tabSeq),
		connID:         connID,
		title:          ui.NewSignal(title),
		db:             db,
		schema:         schema,
		buffer:         buf,
		state:          st,
		savedID:        savedID,
		savedName:      savedName,
		status:         ui.NewSignal(int(queryIdle)),
		message:        ui.NewSignal(""),
		elapsed:        ui.NewSignal(int64(0)),
		lastSQL:        ui.NewSignal(""),
		stmtCount:      ui.NewSignal(0),
		insertID:       ui.NewSignal(int64(0)),
		columns:        ui.NewSignalFunc[[]dbdriver.ColumnMeta](nil, func(a, b []dbdriver.ColumnMeta) bool { return reflect.DeepEqual(a, b) }),
		rows:           ui.NewSignalFunc[[]queryRow](nil, func(x, y []queryRow) bool { return len(x) == len(y) }),
		total:          ui.NewSignal(0),
		page:           ui.NewSignal(1),
		pageText:       ui.NewSignal("1"),
		pageSize:       ui.NewSignal(500),
		sizeName:       ui.NewSignal("500"),
		exactTotal:     ui.NewSignal(int64(-1)),
		counting:       ui.NewSignal(false),
		truncated:      ui.NewSignal(false),
		more:           ui.NewSignal(false),
		affected:       ui.NewSignal(int64(0)),
		isResult:       ui.NewSignal(true),
		fetching:       ui.NewSignal(false),
		shape:          ui.NewSignal(0),
		picked:         ui.NewSet[int](),
		cells:          ui.NewSignal(ui.ColumnRange{}),
		sort:           ui.NewSignal(ui.SortOrder{}),
		aligns:         ui.NewSignalFunc[map[string]s.Alignment](nil, equalAligns),
		layout:         ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal),
		colPick:        ui.NewSignal(""),
		dirtyRev:       ui.NewSignal(0),
		editKey:        ui.NewSignal(""),
		editDraft:      ui.NewSignal(""),
		pendingRev:     ui.NewSignal(0),
		resultApplying: ui.NewSignal(false),
		txOn:           ui.NewSignal(false),
		txBusy:         ui.NewSignal(false),
	}
	tab.nsPick = ui.NewSignal(tab.db)
	if tab.db == "" {
		tab.nsPick.Set(bridge.Tr("workspace.defaultDb"))
	}
	tab.nsOptions = ui.NewSignalFunc[[]string](nil, func(a, b []string) bool { return reflect.DeepEqual(a, b) })
	tab.nsSchemas = ui.NewSignalFunc[[]string](nil, func(a, b []string) bool { return reflect.DeepEqual(a, b) })
	tab.nsSchemaPick = ui.NewSignal(bridge.Tr("workspace.defaultSchema"))
	a.installCompletion(tab)
	a.loadNamespaceOptions(tab)
	a.loadNamespaceSchemas(tab)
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
		a.toastError(tr("launch.fileFailed", "name", filepath.Base(path), "error", err.Error()))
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
	t.lastSQL.Set(sql)

	t.status.Set(int(queryRunning))
	t.message.Set(bridge.Tr("workspace.running"))
	t.elapsed.Set(0)
	t.affected.Set(0)
	t.isResult.Set(true)
	t.editTable = nil
	t.editDialect = nil
	t.editPK = nil
	t.editCells = nil
	t.editKey.Set("")
	t.pendingRev.Update(func(v int) int { return v + 1 })
	t.columns.Set(nil)
	t.rows.Set(nil)
	t.total.Set(0)
	t.page.Set(1)
	t.pageText.Set("1")
	t.pageSize.Set(500)
	t.sizeName.Set("500")
	t.exactTotal.Set(-1)
	t.counting.Set(false)
	t.truncated.Set(false)
	t.more.Set(false)
	t.fetching.Set(false)
	t.picked.Clear()
	t.cells.Set(ui.ColumnRange{})
	t.sort.Set(ui.SortOrder{})
	t.aligns.Set(nil)
	t.layout.Set(ui.TableLayout{})
	t.colPick.Set("")
	t.shape.Update(func(v int) int { return v + 1 })

	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	connID := t.connID
	opts := services.QueryOptions{
		BatchSize:       500,
		MaxRows:         queryMaxRows,
		DefaultDatabase: t.db,
		DefaultSchema:   t.schema,
		TxnID:           t.txnID,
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
				t.message.Set(queryErrorText(err.Error()))
				return
			}
			a.applyRunResult(t, res)
			t.status.Set(int(queryDone))
		})
	}()
}

// explainQuery runs the driver's EXPLAIN for the selected text (or the whole
// buffer) and shows the plan in the result grid.
func (a *App) explainQuery(t *workspaceTab) {
	if t == nil || a.deps.Query == nil || t.status.Peek() == int(queryRunning) {
		return
	}
	sql := t.buffer.String()
	if sel := t.state.SelectedText(); strings.TrimSpace(sel) != "" {
		sql = sel
	}
	if strings.TrimSpace(sql) == "" {
		t.status.Set(int(queryError))
		t.message.Set(bridge.Tr("workspace.sqlEmpty"))
		return
	}
	a.stopQuery(t)
	t.lastSQL.Set(sql)
	t.status.Set(int(queryRunning))
	t.message.Set(bridge.Tr("workspace.explaining"))
	t.elapsed.Set(0)
	t.affected.Set(0)
	t.isResult.Set(true)
	t.editTable = nil
	t.editDialect = nil
	t.editPK = nil
	t.editCells = nil
	t.editKey.Set("")
	t.pendingRev.Update(func(v int) int { return v + 1 })
	t.columns.Set(nil)
	t.rows.Set(nil)
	t.total.Set(0)
	t.page.Set(1)
	t.pageText.Set("1")
	t.pageSize.Set(500)
	t.sizeName.Set("500")
	t.exactTotal.Set(-1)
	t.counting.Set(false)
	t.truncated.Set(false)
	t.more.Set(false)
	t.fetching.Set(false)
	t.picked.Clear()
	t.cells.Set(ui.ColumnRange{})
	t.sort.Set(ui.SortOrder{})
	t.aligns.Set(nil)
	t.layout.Set(ui.TableLayout{})
	t.colPick.Set("")
	t.shape.Update(func(v int) int { return v + 1 })

	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	connID := t.connID
	opts := services.QueryOptions{
		BatchSize:       500,
		MaxRows:         queryMaxRows,
		DefaultDatabase: t.db,
		DefaultSchema:   t.schema,
		TxnID:           t.txnID,
	}
	go func() {
		res, err := a.deps.Query.Explain(ctx, connID, sql, opts)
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
				t.message.Set(queryErrorText(err.Error()))
				return
			}
			a.applyRunResult(t, res)
			t.status.Set(int(queryDone))
		})
	}()
}

// formatQuery rewrites the tab's SQL with the local pretty-printer. The
// formatter never rejects a statement; strings and comments are preserved.
func (a *App) formatQuery(t *workspaceTab) {
	if t == nil || t.buffer == nil {
		return
	}
	sql := t.buffer.String()
	if strings.TrimSpace(sql) == "" {
		a.toast(bridge.Tr("workspace.sqlEmpty"))
		return
	}
	out := sqlformat.Format(sql)
	if out == "" || out == sql {
		return
	}
	t.buffer.Edit(editor.Edit{Start: 0, End: len(sql), Text: out})
}

// beginTransaction switches a query tab to a manual transaction: later
// statements run on the same physical connection until Commit/Rollback.
func (a *App) beginTransaction(t *workspaceTab) {
	if t == nil || a.deps.Query == nil || t.txBusy.Peek() || t.txnID != "" ||
		t.status.Peek() == int(queryRunning) {
		return
	}
	t.txBusy.Set(true)
	connID, db := t.connID, t.db
	go func() {
		id, err := a.deps.Query.BeginTransaction(context.Background(), connID, db)
		a.post(func() {
			t.txBusy.Set(false)
			if err != nil {
				a.toastError(tr("workspace.txFailed", "error", err.Error()))
				return
			}
			t.txnID = id
			t.txOn.Set(true)
			a.toast(bridge.Tr("workspace.txStarted"))
		})
	}()
}

func (a *App) commitTransaction(t *workspaceTab) {
	if t == nil || a.deps.Query == nil || t.txBusy.Peek() || t.txnID == "" ||
		t.status.Peek() == int(queryRunning) {
		return
	}
	t.txBusy.Set(true)
	id := t.txnID
	go func() {
		err := a.deps.Query.CommitTransaction(context.Background(), id)
		a.post(func() {
			t.txBusy.Set(false)
			if err != nil {
				a.toastError(tr("workspace.txFailed", "error", err.Error()))
				return
			}
			t.txnID = ""
			t.txOn.Set(false)
			a.toast(bridge.Tr("workspace.committed"))
		})
	}()
}

func (a *App) rollbackTransaction(t *workspaceTab) {
	if t == nil || a.deps.Query == nil || t.txBusy.Peek() || t.txnID == "" ||
		t.status.Peek() == int(queryRunning) {
		return
	}
	t.txBusy.Set(true)
	id := t.txnID
	go func() {
		err := a.deps.Query.RollbackTransaction(context.Background(), id)
		a.post(func() {
			t.txBusy.Set(false)
			if err != nil {
				a.toastError(tr("workspace.txFailed", "error", err.Error()))
				return
			}
			t.txnID = ""
			t.txOn.Set(false)
			a.toast(bridge.Tr("workspace.rolledBack"))
		})
	}()
}

func (a *App) applyRunResult(t *workspaceTab, res services.QueryRunResult) {
	t.elapsed.Set(res.ElapsedMs)
	t.stmtCount.Set(res.StatementCount)
	if !res.IsResultSet {
		var affected, insertID int64
		if res.ExecResult != nil {
			affected = res.ExecResult.RowsAffected
			insertID = res.ExecResult.LastInsertID
		}
		t.isResult.Set(false)
		t.affected.Set(affected)
		t.insertID.Set(insertID)
		t.editTable = nil
		t.editPK = nil
		t.editCells = nil
		t.editKey.Set("")
		t.pendingRev.Update(func(v int) int { return v + 1 })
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
	t.insertID.Set(0)
	t.editTable = res.EditTable
	t.editDialect = nil
	t.editPK = nil
	t.editCells = nil
	t.editKey.Set("")
	t.columns.Set(res.Columns)
	t.rows.Set(rowsFrom(0, res.Rows))
	t.total.Set(res.RowsTotal)
	t.truncated.Set(res.Truncated)
	t.handle = res.Handle
	t.more.Set(!res.Done && res.Handle != "")
	t.shape.Update(func(v int) int { return v + 1 })
	if res.EditTable != nil {
		a.loadResultEditKey(t)
		a.loadResultDialect(t)
	}
}

func (a *App) fetchMore(t *workspaceTab) {
	if t == nil || a.deps.Query == nil || t.handle == "" || t.fetching.Peek() {
		return
	}
	handle := t.handle
	ctx, cancel := context.WithCancel(context.Background())
	t.fetchCancel = cancel
	t.fetching.Set(true)
	go func() {
		batch, err := a.deps.Query.FetchMore(ctx, handle, 500)
		canceled := ctx.Err() != nil
		a.post(func() {
			t.fetchCancel = nil
			t.fetching.Set(false)
			if canceled {
				return
			}
			if err != nil {
				t.status.Set(int(queryError))
				t.message.Set(queryErrorText(err.Error()))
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

// queryErrorText translates the service's canceled/timeout prefixes into
// user-facing copy, keeping SQL errors as the driver reported them.
func queryErrorText(msg string) string {
	if rest, ok := strings.CutPrefix(msg, "timeout: "); ok {
		return tr("workspace.timedOut", "error", rest)
	}
	if _, ok := strings.CutPrefix(msg, "canceled: "); ok {
		return bridge.Tr("workspace.canceled")
	}
	return msg
}

func rowsFrom(start int, data [][]any) []queryRow {
	out := make([]queryRow, len(data))
	for i, cells := range data {
		out[i] = queryRow{index: start + i, cells: cells}
	}
	return out
}

func (a *App) cancelActiveQuery() {
	a.cancelQueryWork(a.activeTab())
}

// cancelQueryWork stops a tab's running query and any in-flight fetch.
func (a *App) cancelQueryWork(t *workspaceTab) {
	if t == nil {
		return
	}
	if t.cancel != nil {
		t.cancel()
	}
	if t.fetchCancel != nil {
		t.fetchCancel()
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
	if t.fetchCancel != nil {
		t.fetchCancel()
		t.fetchCancel = nil
	}
	if t.handle != "" && a.deps.Query != nil {
		handle := t.handle
		t.handle = ""
		go func() { _ = a.deps.Query.Close(context.Background(), handle) }()
	}
}

// --- tabs --------------------------------------------------------------------

// closeOtherTabs closes every visible tab except keep, refusing when any of
// them has unsaved work (closing several tabs cannot show several dialogs).
func (a *App) closeOtherTabs(keep *workspaceTab) {
	a.closeTabsMatching(func(t *workspaceTab) bool { return t.id != keep.id })
}

// closeTabsLeft closes the visible tabs before t.
func (a *App) closeTabsLeft(t *workspaceTab) {
	left := true
	a.closeTabsMatching(func(other *workspaceTab) bool {
		if other.id == t.id {
			left = false
			return false
		}
		return left
	})
}

// closeTabsRight closes the visible tabs after t.
func (a *App) closeTabsRight(t *workspaceTab) {
	right := false
	a.closeTabsMatching(func(other *workspaceTab) bool {
		if other.id == t.id {
			right = true
			return false
		}
		return right
	})
}

// bulkCloseRequest is a pending close of several tabs, some with unsaved
// changes.
type bulkCloseRequest struct {
	tabs  []*workspaceTab
	dirty int
}

// closeTabsMatching closes the visible tabs which reports true. When any of
// them has unsaved work, it asks once before discarding all of it.
func (a *App) closeTabsMatching(which func(*workspaceTab) bool) {
	var victims []*workspaceTab
	dirty := 0
	for _, tab := range a.visibleTabs() {
		if which(tab) {
			victims = append(victims, tab)
			if tab.dirty() {
				dirty++
			}
		}
	}
	if len(victims) == 0 {
		return
	}
	if dirty > 0 {
		a.bulkClose.Set(&bulkCloseRequest{tabs: victims, dirty: dirty})
		return
	}
	for _, tab := range victims {
		a.closeTabNow(tab)
	}
}

// confirmBulkClose closes the tabs the sheet names, discarding their edits.
func (a *App) confirmBulkClose(r *bulkCloseRequest) {
	if r == nil {
		return
	}
	a.bulkClose.Set(nil)
	for _, tab := range r.tabs {
		a.closeTabNow(tab)
	}
}

// closeAllTabs closes every visible tab.
func (a *App) closeAllTabs() {
	a.closeTabsMatching(func(*workspaceTab) bool { return true })
}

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
	if a.saveThenClose == t {
		a.saveThenClose = nil
	}
	a.stopQuery(t)
	if t.txnID != "" {
		if a.deps.Query != nil {
			go a.deps.Query.RollbackTransaction(context.Background(), t.txnID)
		}
		t.txnID = ""
		t.txOn.Set(false)
	}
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

func (a *App) saveQueryAs(t *workspaceTab, name string) bool {
	name = strings.TrimSpace(name)
	if t == nil || a.deps.SavedQueries == nil || name == "" {
		return false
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
		a.saveThenClose = nil
		a.toastError(tr("workspace.saveFailed", "error", err.Error()))
		return false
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
	if a.saveThenClose == t {
		a.saveThenClose = nil
		a.closeTabNow(t)
	}
	return true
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
				a.toastError(err.Error())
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
	// A saved query opens once: its tab keeps the identity so a second open
	// focuses it instead of editing the same SQL in two places.
	for _, tab := range a.tabsForConn(a.tree.connID) {
		if tab.kind == tabQuery && tab.savedID != "" && tab.savedID == n.queryID {
			a.activateTab(tab.id)
			return
		}
	}
	a.newQueryTab(a.tree.connID, n.sql, n.label, n.db, n.schema, n.queryID, n.label)
}

// renameSavedQuery stores a new name for the tree's saved query and keeps
// open tabs of it in step.
func (a *App) renameSavedQuery(n *treeNode, name string) {
	name = strings.TrimSpace(name)
	if n == nil || a.deps.SavedQueries == nil || name == "" {
		return
	}
	saved, err := a.deps.SavedQueries.Save(context.Background(), storage.SavedQuery{
		ID: n.queryID, ConnID: a.tree.connID, DBName: n.db, SchemaName: n.schema,
		Name: name, SQLText: n.sql,
	})
	if err != nil {
		a.toastError(tr("common.saveFailed", "error", err.Error()))
		return
	}
	for _, tab := range a.tabsForConn(a.tree.connID) {
		if tab.kind == tabQuery && tab.savedID == saved.ID {
			tab.savedName = saved.Name
			tab.title.Set(saved.Name)
		}
	}
	a.tabs.Set(append([]*workspaceTab(nil), a.tabs.Peek()...))
	a.savedRename.Set(nil)
	a.toast(bridge.Tr("common.saved"))
	a.reloadQueriesTree(a.tree.connID, n.db, n.schema)
}

// deleteSavedQuery removes the tree's saved query; its open tabs keep their
// SQL but lose the link, so saving one later creates a new entry.
func (a *App) deleteSavedQuery(n *treeNode) {
	if n == nil || a.deps.SavedQueries == nil {
		return
	}
	if err := a.deps.SavedQueries.Delete(context.Background(), n.queryID); err != nil {
		a.toastError(tr("common.deleteFailed", "error", err.Error()))
		return
	}
	for _, tab := range a.tabsForConn(a.tree.connID) {
		if tab.kind == tabQuery && tab.savedID == n.queryID {
			tab.savedID = ""
			tab.savedName = ""
		}
	}
	a.tabs.Set(append([]*workspaceTab(nil), a.tabs.Peek()...))
	a.savedDelete.Set(nil)
	a.toast(bridge.Tr("common.deleted"))
	a.reloadQueriesTree(a.tree.connID, n.db, n.schema)
}

// namespaceOptions lists the connection's databases for a query tab's
// namespace picker; the first entry means the connection default.
func (a *App) namespaceOptions(t *workspaceTab) []string {
	out := []string{bridge.Tr("workspace.defaultDb")}
	seen := map[string]bool{"": true}
	add := func(db string) {
		if db == "" || seen[db] {
			return
		}
		seen[db] = true
		out = append(out, db)
	}
	// The object tree's database filter narrows this picker too. The tab's
	// current database stays when the filter hides it, so an open query keeps
	// a valid selection.
	var only []string
	if a.tree != nil && a.tree.connID == t.connID {
		only = a.tree.onlyDBs.Get()
	}
	keep := func(db string) bool {
		return len(only) == 0 || db == t.db || slices.Contains(only, db)
	}
	for _, db := range t.nsOptions.Get() {
		if keep(db) {
			add(db)
		}
	}
	if a.tree != nil && a.tree.connID == t.connID {
		for _, n := range a.tree.roots.Get() {
			if n.kind == treeDatabase && keep(n.db) {
				add(n.db)
			}
		}
	}
	add(t.db)
	return out
}

// loadNamespaceOptions reads the connection's databases once, so the picker
// does not depend on the object tree having loaded.
func (a *App) loadNamespaceOptions(t *workspaceTab) {
	if a.deps.Metadata == nil || t == nil || t.connID == "" {
		return
	}
	meta, connID := a.deps.Metadata, t.connID
	go func() {
		dbs, err := meta.ListDatabases(context.Background(), connID)
		if err != nil {
			return
		}
		a.post(func() { t.nsOptions.Set(dbs) })
	}()
}

// loadNamespaceSchemas reads the schemas of the tab's database for drivers
// with a schema level; other drivers leave the second picker hidden.
func (a *App) loadNamespaceSchemas(t *workspaceTab) {
	if a.deps.Metadata == nil || t == nil || t.db == "" ||
		!a.driverCaps(t.connID).Schemas {
		if t != nil {
			t.nsSchemas.Set(nil)
			t.nsSchemaPick.Set(bridge.Tr("workspace.defaultSchema"))
		}
		return
	}
	meta, connID, db := a.deps.Metadata, t.connID, t.db
	go func() {
		schemas, err := meta.ListSchemas(context.Background(), connID, db)
		if err != nil {
			return
		}
		a.post(func() { t.nsSchemas.Set(schemas) })
	}()
}

// schemaOptions is the schema picker's list, "default" first.
func (a *App) schemaOptions(t *workspaceTab) []string {
	out := []string{bridge.Tr("workspace.defaultSchema")}
	return append(out, t.nsSchemas.Peek()...)
}

// pickNamespace applies the namespace the user picked; an empty database
// means the connection default and clears the schema.
func (a *App) pickNamespace(t *workspaceTab) {
	label := t.nsPick.Peek()
	if label == bridge.Tr("workspace.defaultDb") {
		t.db, t.schema = "", ""
		t.nsSchemaPick.Set(bridge.Tr("workspace.defaultSchema"))
		t.nsSchemas.Set(nil)
	} else {
		t.db, t.schema = label, ""
		t.nsSchemaPick.Set(bridge.Tr("workspace.defaultSchema"))
		a.loadNamespaceSchemas(t)
	}
	a.loadCompletionTables(t)
}

// pickNamespaceSchema applies the chosen schema of the tab's database.
func (a *App) pickNamespaceSchema(t *workspaceTab) {
	label := t.nsSchemaPick.Peek()
	if label == bridge.Tr("workspace.defaultSchema") {
		t.schema = ""
	} else {
		t.schema = label
	}
	a.loadCompletionTables(t)
}

// savedQueryDialogs renames and deletes saved queries opened from the tree.
func (a *App) savedQueryDialogs() {
	ui.DialogFor(a.savedRename, func(n *treeNode, panel ui.Element) {
		panel.Style(s.Width(400))
		name := ui.NewSignal(n.label)
		close := func() { a.savedRename.Set(nil) }
		save := func() { a.renameSavedQuery(n, name.Peek()) }
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(bridge.Tr("savedQuery.renameTitle")).Style(fs(15), s.FontWeight(s.Semibold))
			input := ui.TextInput(name).Placeholder(bridge.Tr("savedQuery.name")).OnSubmit(save).
				Label(bridge.Tr("savedQuery.name"))
			input.Focus()
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("common.save")).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.savedDelete, func(n *treeNode, panel ui.Element) {
		panel.Style(s.Width(420))
		close := func() { a.savedDelete.Set(nil) }
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(bridge.Tr("savedQuery.deleteTitle")).Style(fs(15), s.FontWeight(s.Semibold))
			ui.Text(tr("savedQuery.deleteConfirm", "name", n.label)).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.Button(bridge.Tr("common.delete")).Style(s.TextColor(colorDanger)).OnClick(func() {
					a.deleteSavedQuery(n)
				})
			})
		})
	})
}

// newQueryAt opens an empty query tab anchored to a database/schema, for the
// object tree's New Query actions.
func (a *App) newQueryAt(connID, db, schema string) {
	if connID == "" {
		return
	}
	a.newQueryTab(connID, "", "", db, schema, "", "")
}

// --- result paging -----------------------------------------------------------

// pageRows is the sorted rows the result grid shows on the current page.
func (t *workspaceTab) pageRows() []queryRow {
	rows := sortQueryRows(t.rows.Get(), t.columns.Get(), t.sort.Get())
	size := t.pageSize.Get()
	if size <= 0 {
		return rows
	}
	start := (t.page.Get() - 1) * size
	if start >= len(rows) {
		if len(rows) == 0 {
			return nil
		}
		start = ((len(rows) - 1) / size) * size
	}
	end := start + size
	if end > len(rows) {
		end = len(rows)
	}
	return rows[start:end]
}

// hasNextResultPage reports whether another page may hold rows: from the
// counted total when known, else from rows already loaded and the open cursor.
func (t *workspaceTab) hasNextResultPage() bool {
	size := t.pageSize.Get()
	if size <= 0 {
		return false
	}
	if exact := t.exactTotal.Get(); exact >= 0 {
		return int64(t.page.Get()*size) < exact
	}
	if len(t.rows.Get()) > t.page.Get()*size {
		return true
	}
	return t.more.Get()
}

// goResultPage shows page n, fetching the rows it needs when the first batch
// did not reach it.
func (a *App) goResultPage(t *workspaceTab, n int) {
	if t == nil || n < 1 || t.pageSize.Peek() == tableAllRows {
		return
	}
	if exact := t.exactTotal.Peek(); exact >= 0 && int64(t.pageSize.Peek()) > 0 {
		last := int((exact + int64(t.pageSize.Peek()) - 1) / int64(t.pageSize.Peek()))
		if last < 1 {
			last = 1
		}
		if n > last {
			n = last
		}
	}
	if t.handle == "" {
		last := (len(t.rows.Peek()) + t.pageSize.Peek() - 1) / t.pageSize.Peek()
		if last < 1 {
			last = 1
		}
		if n > last {
			n = last
		}
	}
	t.page.Set(n)
	t.pageText.Set(strconv.Itoa(n))
	t.picked.Clear()
	t.cells.Set(ui.ColumnRange{})
	t.colPick.Set("")
	need := n * t.pageSize.Peek()
	if len(t.rows.Peek()) >= need || t.handle == "" {
		return
	}
	a.ensureResultRows(t, need)
}

// resultSizeChanged applies the page-size choice and returns to page one.
func (a *App) resultSizeChanged(t *workspaceTab) {
	if t == nil {
		return
	}
	size := 500
	if label := t.sizeName.Peek(); label == bridge.Tr("resultFooter.allRows") {
		size = tableAllRows
	} else if n, err := strconv.Atoi(label); err == nil && n > 0 {
		size = n
	}
	if size == t.pageSize.Peek() {
		return
	}
	t.pageSize.Set(size)
	t.page.Set(1)
	t.pageText.Set("1")
	t.picked.Clear()
	t.cells.Set(ui.ColumnRange{})
	t.colPick.Set("")
	if size > 0 && len(t.rows.Peek()) < size && t.handle != "" {
		a.ensureResultRows(t, size)
	}
}

// ensureResultRows fetches batches until the loaded rows reach need, while
// the cursor lasts. One request of the user's, one bounded fetch.
func (a *App) ensureResultRows(t *workspaceTab, need int) {
	if t == nil || a.deps.Query == nil || t.handle == "" || t.fetching.Peek() || len(t.rows.Peek()) >= need {
		return
	}
	handle := t.handle
	page, size := t.page.Peek(), t.pageSize.Peek()
	loaded := len(t.rows.Peek())
	total, truncated := t.total.Peek(), t.truncated.Peek()
	ctx, cancel := context.WithCancel(context.Background())
	t.fetchCancel = cancel
	t.fetching.Set(true)
	query := a.deps.Query
	go func() {
		var added [][]any
		done := false
		for loaded+len(added) < need {
			batch, err := query.FetchMore(ctx, handle, 1000)
			if err != nil {
				break
			}
			added = append(added, batch.Rows...)
			total, truncated = batch.RowsTotal, batch.Truncated
			if batch.Done {
				done = true
				break
			}
		}
		canceled := ctx.Err() != nil
		a.post(func() {
			t.fetchCancel = nil
			t.fetching.Set(false)
			if canceled {
				return
			}
			if len(added) > 0 {
				start := len(t.rows.Peek())
				t.rows.Set(append(t.rows.Peek(), rowsFrom(start, added)...))
			}
			t.total.Set(total)
			t.truncated.Set(truncated)
			if done {
				t.handle = ""
				t.more.Set(false)
			}
			// A page past the last one (because the result ended sooner)
			// falls back to the last page holding rows.
			if size > 0 {
				maxPage := (len(t.rows.Peek()) + size - 1) / size
				if maxPage < 1 {
					maxPage = 1
				}
				if page > maxPage {
					t.page.Set(maxPage)
					t.pageText.Set(strconv.Itoa(maxPage))
				}
			}
		})
	}()
}

// countResultRows asks the server for the exact size of the last SELECT, so
// the pager can show a total and the last page.
func (a *App) countResultRows(t *workspaceTab) {
	if t == nil || a.deps.Query == nil || t.counting.Peek() || t.lastSQL.Peek() == "" {
		return
	}
	sql := t.lastSQL.Peek()
	connID, db, schema := t.connID, t.db, t.schema
	t.counting.Set(true)
	query := a.deps.Query
	go func() {
		n, err := query.CountQuery(context.Background(), connID, sql, services.QueryOptions{
			DefaultDatabase: db, DefaultSchema: schema,
		})
		a.post(func() {
			t.counting.Set(false)
			if err != nil {
				a.toastError(tr("workspace.countFailed", "error", err.Error()))
				return
			}
			t.exactTotal.Set(n)
			if size := t.pageSize.Peek(); size > 0 && int64(t.page.Peek()*size) > n {
				last := int((n + int64(size) - 1) / int64(size))
				if last < 1 {
					last = 1
				}
				a.goResultPage(t, last)
			}
		})
	}()
}
