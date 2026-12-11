package nativeapp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
)

// tableAllRows is the page-size sentinel for "no LIMIT".
const tableAllRows = -1

// tableState is one table tab: the data browser, its pending inline edits,
// pagination and filters, and the read-only structure view.
type tableState struct {
	tab    *workspaceTab
	connID string
	db     string
	schema string
	table  string
	isView bool

	// dialect quotes the identifiers and literals of the statements the grid
	// copies (INSERT / UPDATE); nil until the driver's is loaded. rowKeys is
	// the key those statements match rows by when the table has no primary
	// key: a unique key, even one whose columns allow NULL.
	dialect      dbdriver.Dialect
	rowKeys      []string
	rowKeysAsked bool

	mode *ui.Signal[int] // 0 data, 1 structure

	page     *ui.Signal[int]
	pageText *ui.Signal[string]
	pageSize *ui.Signal[int]
	sizeName *ui.Signal[string]
	where    *ui.Signal[string]
	orderBy  *ui.Signal[string]
	// filterErr is what the last filter apply failed on, shown under the
	// filter bar while the rows stay; history keeps the table's recent
	// WHERE / ORDER BY pairs, newest first.
	filterErr *ui.Signal[string]
	history   *ui.Signal[[]tableFilterEntry]
	// The WHERE and ORDER BY inputs' completions.
	whereSuggest *sqlSuggestState
	orderSuggest *sqlSuggestState

	browse   *ui.Signal[*services.BrowseResult]
	loading  *ui.Signal[bool]
	err      *ui.Signal[string]
	total    *ui.Signal[int64] // -1 until counted
	counting *ui.Signal[bool]
	selected *ui.Signal[int]
	picked   *ui.Set[int]
	// block is the block of the grid chosen (ui.CellSelect); tableEl is the
	// grid made last, for its chosen columns.
	block   *ui.Signal[ui.ColumnRange]
	tableEl *ui.TableElement[browseRow, int]
	// sort orders the query (SELECT … ORDER BY), which a click on a column's
	// header asks for, in priority order; appliedSort is the order the query
	// shows.
	sort        *ui.Signal[[]ui.SortOrder]
	appliedSort []ui.SortOrder
	// appliedWhere is the WHERE the rows shown were loaded with; the count
	// uses it rather than the text typed but not applied.
	appliedWhere string
	// layout keeps the columns as the user arranged them: their order and
	// widths; hidden names the columns the user hid, and aligns those the
	// user placed themselves. All are saved per table in the settings.
	// colPick names the column whose header was clicked, highlighted apart
	// from the cells CellSelect chooses.
	layout      *ui.Signal[ui.TableLayout]
	hidden      *ui.Signal[[]string]
	aligns      *ui.Signal[map[string]s.Alignment]
	colPick     *ui.Signal[string]
	columnsOpen *ui.Signal[bool]
	colSearch   *ui.Signal[string]
	colChecks   map[string]*ui.Signal[bool]
	layoutKey   string
	savedLayout gridLayout

	gridRev    *ui.Signal[int]
	pendingRev *ui.Signal[int]
	editKey    *ui.Signal[string]
	editDraft  *ui.Signal[string]
	cells      map[string]*tableCell
	cellsRev   *ui.Signal[int]

	applying  *ui.Signal[bool]
	inserting *ui.Signal[bool]
	dml       *ui.Signal[string]

	deleted map[int]bool

	// creating marks a "new table" tab: no data, only the structure draft.
	creating bool
	name     *ui.Signal[string]

	structure     *ui.Signal[*services.TableSummary]
	ddl           *ui.Signal[string]
	ddlOpen       *ui.Signal[bool]
	ddlErr        *ui.Signal[string]
	structLoading *ui.Signal[bool]
	structErr     *ui.Signal[string]
	structLoaded  *ui.Signal[bool]

	// Structure editing: the column draft, its dialog, the generated ALTER
	// statements and the applying state.
	editingCols *ui.Signal[bool]
	// resumeDraft holds the other sections' drafts while a section is
	// applied and the structure reloads.
	resumeDraft *structureResume
	editTab     *ui.Signal[int]
	draftCols   *ui.Signal[[]draftColumn]
	draftIdx    *ui.Signal[[]draftIndex]
	draftFKs    *ui.Signal[[]draftFK]
	optEngine   *ui.Signal[string]
	optCharset  *ui.Signal[string]
	optCollate  *ui.Signal[string]
	optComment  *ui.Signal[string]
	colSeq      int
	idxSeq      int
	fkSeq       int
	planning    *ui.Signal[bool]
	altering    *ui.Signal[bool]
}

// tableCell is the EditableText state of one data cell. The original value is
// kept so the save pipeline can tell what changed without optimistic writes.
type tableCell struct {
	row, col int
	text     *ui.Signal[string]
	orig     any
	origText string
	editable bool
	null     *ui.Signal[bool]
}

type cellChange struct {
	row, col int
	column   string
	value    any
}

func newTableState(connID, db, schema, table string, isView bool) *tableState {
	return &tableState{
		connID:        connID,
		db:            db,
		schema:        schema,
		table:         table,
		isView:        isView,
		mode:          ui.NewSignal(0),
		page:          ui.NewSignal(1),
		pageText:      ui.NewSignal("1"),
		pageSize:      ui.NewSignal(200),
		sizeName:      ui.NewSignal("200"),
		where:         ui.NewSignal(""),
		orderBy:       ui.NewSignal(""),
		filterErr:     ui.NewSignal(""),
		history:       ui.NewSignalFunc[[]tableFilterEntry](nil, equalFilterHistory),
		whereSuggest:  newSQLSuggestState(),
		orderSuggest:  newSQLSuggestState(),
		browse:        ui.NewSignal[*services.BrowseResult](nil),
		loading:       ui.NewSignal(false),
		err:           ui.NewSignal(""),
		total:         ui.NewSignal(int64(-1)),
		counting:      ui.NewSignal(false),
		selected:      ui.NewSignal(-1),
		picked:        ui.NewSet[int](),
		block:         ui.NewSignal(ui.ColumnRange{}),
		sort:          ui.NewSignalFunc[[]ui.SortOrder](nil, equalSortOrders),
		layout:        ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal),
		hidden:        ui.NewSignalFunc[[]string](nil, equalSlices[string]),
		aligns:        ui.NewSignalFunc[map[string]s.Alignment](nil, equalAligns),
		colPick:       ui.NewSignal(""),
		columnsOpen:   ui.NewSignal(false),
		colSearch:     ui.NewSignal(""),
		gridRev:       ui.NewSignal(0),
		pendingRev:    ui.NewSignal(0),
		editKey:       ui.NewSignal(""),
		editDraft:     ui.NewSignal(""),
		cells:         map[string]*tableCell{},
		cellsRev:      ui.NewSignal(0),
		applying:      ui.NewSignal(false),
		inserting:     ui.NewSignal(false),
		dml:           ui.NewSignal(""),
		deleted:       map[int]bool{},
		structure:     ui.NewSignal[*services.TableSummary](nil),
		ddl:           ui.NewSignal(""),
		ddlOpen:       ui.NewSignal(false),
		ddlErr:        ui.NewSignal(""),
		structLoading: ui.NewSignal(false),
		structErr:     ui.NewSignal(""),
		structLoaded:  ui.NewSignal(false),
		editingCols:   ui.NewSignal(false),
		editTab:       ui.NewSignal(0),
		draftCols: ui.NewSignalFunc[[]draftColumn](nil, func(a, b []draftColumn) bool {
			return reflect.DeepEqual(a, b)
		}),
		draftIdx: ui.NewSignalFunc[[]draftIndex](nil, func(a, b []draftIndex) bool {
			return reflect.DeepEqual(a, b)
		}),
		draftFKs: ui.NewSignalFunc[[]draftFK](nil, func(a, b []draftFK) bool {
			return reflect.DeepEqual(a, b)
		}),
		optEngine:  ui.NewSignal(""),
		optCharset: ui.NewSignal(""),
		optCollate: ui.NewSignal(""),
		optComment: ui.NewSignal(""),
		name:       ui.NewSignal(""),
		planning:   ui.NewSignal(false),
		altering:   ui.NewSignal(false),
	}
}

func (a *App) newTableTab(connID, db, schema, table string, isView bool) *workspaceTab {
	a.tabSeq++
	ts := newTableState(connID, db, schema, table, isView)
	title := tableTitle(db, schema, table)
	tab := &workspaceTab{
		kind:   tabTable,
		id:     "tab-" + strconv.Itoa(a.tabSeq),
		connID: connID,
		title:  ui.NewSignal(title),
		table:  ts,
	}
	tab.table = ts
	ts.tab = tab
	ts.layoutKey = strings.Join([]string{connID, db, schema, table}, "\x1f")
	a.tabs.Set(append(append([]*workspaceTab(nil), a.tabs.Peek()...), tab))
	a.activateTab(tab.id)
	a.loadTableLayout(ts)
	a.loadTableHistory(ts)
	a.loadTableDialect(ts)
	a.loadTableData(ts)
	return tab
}

// loadTableDialect reads the connection's dialect once, for the statements
// the grid copies; until it arrives those menu items stay out of the menus.
func (a *App) loadTableDialect(t *tableState) {
	if t == nil || a.deps.Metadata == nil {
		return
	}
	meta, connID := a.deps.Metadata, t.connID
	go func() {
		dia, err := meta.Dialect(context.Background(), connID)
		if err != nil || dia == nil {
			return
		}
		a.post(func() { t.dialect = dia })
	}()
}

// loadTableRowKeys reads the key Copy as UPDATE matches rows by when the
// table has no primary key: the driver's unique key, NULL columns included.
func (a *App) loadTableRowKeys(t *tableState) {
	if t == nil || a.deps.Metadata == nil || t.table == "" {
		return
	}
	meta, connID := a.deps.Metadata, t.connID
	db, schema, table := t.db, t.schema, t.table
	go func() {
		keys, err := meta.RowKeys(context.Background(), connID, db, schema, table)
		if err != nil || len(keys) == 0 {
			return
		}
		a.post(func() { t.rowKeys = keys })
	}()
}

// newCreateTableTab opens a tab that holds only a structure draft for a new
// table; nothing is loaded or written until the CREATE preview is applied.
func (a *App) newCreateTableTab(connID, db, schema string) *workspaceTab {
	a.tabSeq++
	ts := newTableState(connID, db, schema, "", false)
	ts.creating = true
	ts.mode.Set(1)
	ts.editingCols.Set(true)
	ts.structLoaded.Set(true)
	ts.structure.Set(&services.TableSummary{})
	title := bridge.Tr("structure.newTable")
	scope := db
	if scope == "" {
		scope = schema
	}
	if scope != "" {
		title = scope + " · " + title
	}
	tab := &workspaceTab{
		kind:   tabTable,
		id:     "tab-" + strconv.Itoa(a.tabSeq),
		connID: connID,
		title:  ui.NewSignal(title),
		table:  ts,
	}
	tab.table = ts
	ts.tab = tab
	a.tabs.Set(append(append([]*workspaceTab(nil), a.tabs.Peek()...), tab))
	a.activateTab(tab.id)
	return tab
}

// openCreateTableTab opens a new-table draft for a database / schema node.
func (a *App) openCreateTableTab(n *treeNode) {
	if n == nil || a.tree == nil {
		return
	}
	a.newCreateTableTab(a.tree.connID, n.db, n.schema)
}

// tableTabState focuses (or opens) a table's tab and returns its state.
func (a *App) tableTabState(connID, db, schema, table string) *tableState {
	a.openTableTabAt(connID, db, schema, table, false)
	for _, tab := range a.tabsForConn(connID) {
		if tab.kind != tabTable || tab.table == nil {
			continue
		}
		if tab.table.db == db && tab.table.schema == schema && tab.table.table == table {
			return tab.table
		}
	}
	return nil
}

// tableRenameRequest names the table being renamed and, when the dialog was
// opened from its table tab, that tab. open controls whether the renamed table
// is opened afterwards (false for the overview, which stays put).
type tableRenameRequest struct {
	connID, db, schema, table string
	tab                       *workspaceTab
	open                      bool
	name                      *ui.Signal[string]
}

// askRenameTable opens the rename dialog seeded with the current name.
func (a *App) askRenameTable(t *tableState) {
	if t == nil || t.isView || t.creating {
		return
	}
	a.tableRename.Set(&tableRenameRequest{
		connID: t.connID, db: t.db, schema: t.schema, table: t.table,
		tab: t.tab, open: true, name: ui.NewSignal(t.table),
	})
}

// askRenameTableAt opens the rename dialog for a table that has no live tab
// of its own (the database overview).
func (a *App) askRenameTableAt(connID, db, schema, table string) {
	if table == "" {
		return
	}
	a.tableRename.Set(&tableRenameRequest{
		connID: connID, db: db, schema: schema, table: table,
		name: ui.NewSignal(table),
	})
}

// renameTable runs the rename and reopens the tab under the new name.
func (a *App) renameTable(req *tableRenameRequest) {
	if req == nil || a.deps.Metadata == nil {
		return
	}
	name := strings.TrimSpace(req.name.Peek())
	a.tableRename.Set(nil)
	if name == "" || name == req.table || req.table == "" {
		return
	}
	meta := a.deps.Metadata
	go func() {
		_, err := meta.RenameTable(context.Background(), req.connID, req.db, req.schema, req.table, name)
		a.post(func() {
			if err != nil {
				a.toastError(tr("table.renameFailed", "error", err.Error()))
				return
			}
			if req.tab != nil {
				a.closeTabNow(req.tab)
			}
			a.reloadTableScope(req.db, req.schema)
			a.reloadTableTabs(req.connID, req.db, req.schema)
			if req.open {
				a.openTableTabAt(req.connID, req.db, req.schema, name, false)
			}
			a.toast(tr("table.renamed", "name", name))
		})
	}()
}

// tableDropRequest names the table to drop and its tab, when open.
type tableDropRequest struct {
	connID, db, schema, table string
	tab                       *workspaceTab
}

// askDropTable asks for confirmation before dropping a table.
func (a *App) askDropTable(t *tableState) {
	if t == nil || t.isView || t.creating {
		return
	}
	a.tableDrop.Set(&tableDropRequest{
		connID: t.connID, db: t.db, schema: t.schema, table: t.table, tab: t.tab,
	})
}

// askDropTableAt asks for confirmation for a table without a live tab.
func (a *App) askDropTableAt(connID, db, schema, table string) {
	if table == "" {
		return
	}
	a.tableDrop.Set(&tableDropRequest{connID: connID, db: db, schema: schema, table: table})
}

// dropTable drops the table and closes its tab.
func (a *App) dropTable(req *tableDropRequest) {
	if req == nil || a.deps.Metadata == nil {
		return
	}
	a.tableDrop.Set(nil)
	meta := a.deps.Metadata
	go func() {
		_, err := meta.DropTable(context.Background(), req.connID, req.db, req.schema, req.table)
		a.post(func() {
			if err != nil {
				a.toastError(tr("table.dropFailed", "error", err.Error()))
				return
			}
			if req.tab != nil {
				a.closeTabNow(req.tab)
			}
			a.reloadTableScope(req.db, req.schema)
			a.reloadTableTabs(req.connID, req.db, req.schema)
			a.toast(tr("table.dropped", "name", req.table))
		})
	}()
}

// tableTruncateRequest names the table to clear and its tab, when open.
type tableTruncateRequest struct {
	connID, db, schema, table string
	tab                       *workspaceTab
}

// askTruncateTable asks for confirmation before clearing a table.
func (a *App) askTruncateTable(t *tableState) {
	if t == nil || t.isView || t.creating {
		return
	}
	a.tableTrunc.Set(&tableTruncateRequest{
		connID: t.connID, db: t.db, schema: t.schema, table: t.table, tab: t.tab,
	})
}

// askTruncateTableAt asks for confirmation for a table without a live tab.
func (a *App) askTruncateTableAt(connID, db, schema, table string) {
	if table == "" {
		return
	}
	a.tableTrunc.Set(&tableTruncateRequest{connID: connID, db: db, schema: schema, table: table})
}

// truncateTable clears every row and reloads the open tab (which also drops
// any pending edits, since the rows they addressed no longer exist).
func (a *App) truncateTable(req *tableTruncateRequest) {
	if req == nil || a.deps.Metadata == nil {
		return
	}
	a.tableTrunc.Set(nil)
	meta := a.deps.Metadata
	go func() {
		_, err := meta.TruncateTable(context.Background(), req.connID, req.db, req.schema, req.table)
		a.post(func() {
			if err != nil {
				a.toastError(tr("table.truncateFailed", "error", err.Error()))
				return
			}
			if t := a.tableTabState(req.connID, req.db, req.schema, req.table); t != nil {
				a.reloadTableData(t)
			}
			a.toast(tr("table.truncated", "name", req.table))
		})
	}()
}

// reloadTableScope refreshes the tree node the created table belongs to.
func (a *App) reloadTableScope(db, schema string) {
	key := "db:" + db
	if schema != "" {
		key = "sc:" + db + "/" + schema
	}
	if n := a.tree.find(key); n != nil {
		a.reloadNode(n)
		return
	}
	a.refreshTree()
}

// --- data browsing -----------------------------------------------------------

func (a *App) loadTableData(t *tableState) {
	a.loadTable(t, nil)
}

// loadTable reads a page. When onDone is set, the rows shown stay on failure
// and the error goes to it, as the filter bar does, so a bad WHERE does not
// replace the table; otherwise the grid shows the error itself.
func (a *App) loadTable(t *tableState, onDone func(error)) {
	if t == nil || a.deps.Metadata == nil || t.loading.Peek() {
		return
	}
	t.loading.Set(true)
	t.err.Set("")
	page, size := t.page.Peek(), t.pageSize.Peek()
	limit, offset := size, (page-1)*size
	if size == tableAllRows {
		limit, offset = tableAllRows, 0
	}
	where := t.where.Peek()
	opts := services.BrowseOptions{
		Limit:   limit,
		Offset:  offset,
		Where:   where,
		OrderBy: t.orderBy.Peek(),
		Sorts:   t.sortColumns(t.appliedSort),
	}
	connID, db, schema, table := t.connID, t.db, t.schema, t.table
	meta := a.deps.Metadata
	go func() {
		res, err := meta.BrowseTable(context.Background(), connID, db, schema, table, opts)
		a.post(func() {
			t.loading.Set(false)
			if err != nil {
				if onDone != nil {
					onDone(err)
					return
				}
				t.err.Set(err.Error())
				return
			}
			t.filterErr.Set("")
			t.appliedWhere = where
			t.browse.Set(&res)
			if len(res.PrimaryKey) == 0 && !t.rowKeysAsked {
				t.rowKeysAsked = true
				a.loadTableRowKeys(t)
			}
			t.cells = map[string]*tableCell{}
			t.picked.Clear()
			t.block.Set(ui.ColumnRange{})
			t.colPick.Set("")
			t.cellsRev.Update(func(v int) int { return v + 1 })
			t.pendingRev.Update(func(v int) int { return v + 1 })
			t.gridRev.Update(func(v int) int { return v + 1 })
			t.editKey.Set("")
			t.dml.Set("")
			t.deleted = map[int]bool{}
			if t.selected.Peek() >= len(res.Rows) {
				t.selected.Set(-1)
			}
			t.picked.Clear()
			if onDone != nil {
				onDone(nil)
			}
		})
	}()
}

func (a *App) tablePrevPage(t *tableState) {
	if t == nil || t.pendingCount() > 0 || t.page.Peek() <= 1 {
		return
	}
	t.page.Set(t.page.Peek() - 1)
	a.loadTableData(t)
}

func (a *App) tableNextPage(t *tableState) {
	if t == nil || t.pendingCount() > 0 {
		return
	}
	t.page.Set(t.page.Peek() + 1)
	a.loadTableData(t)
}

// tableApplyFilter runs the WHERE / ORDER BY typed. A failed apply keeps the
// rows shown, puts the error under the bar and restores the page and sort, so
// the query can be corrected in place.
func (a *App) tableApplyFilter(t *tableState) {
	if t == nil || t.pendingCount() > 0 || t.loading.Peek() {
		return
	}
	where, order := cleanSQLFragment(t.where.Peek()), cleanSQLFragment(t.orderBy.Peek())
	t.where.Set(where)
	t.orderBy.Set(order)
	prevPage := t.page.Peek()
	prevSort := slices.Clone(t.sort.Peek())
	prevApplied := slices.Clone(t.appliedSort)
	// The ORDER BY typed orders the query now; the headers' sort gives way.
	if order != "" {
		t.setTableSorts(nil)
	}
	t.filterErr.Set("")
	t.page.Set(1)
	a.loadTable(t, func(err error) {
		if err != nil {
			t.filterErr.Set(err.Error())
			t.page.Set(prevPage)
			t.sort.Set(prevSort)
			t.appliedSort = prevApplied
			return
		}
		t.total.Set(-1)
		a.rememberTableFilter(t, where, order)
	})
}

// tableClearFilter drops the WHERE / ORDER BY typed and the headers' sort.
func (a *App) tableClearFilter(t *tableState) {
	if t == nil || t.pendingCount() > 0 || t.loading.Peek() {
		return
	}
	t.where.Set("")
	t.orderBy.Set("")
	t.filterErr.Set("")
	t.setTableSorts(nil)
	t.page.Set(1)
	t.total.Set(-1)
	a.loadTableData(t)
}

// cleanSQLFragment trims a WHERE / ORDER BY snippet and the semicolon a
// statement habit leaves at its end.
func cleanSQLFragment(s string) string {
	s = strings.TrimSpace(s)
	for strings.HasSuffix(s, ";") {
		s = strings.TrimSpace(strings.TrimSuffix(s, ";"))
	}
	return s
}

// tableSizeChanged applies the page-size select.
func (a *App) tableSizeChanged(t *tableState) {
	if t == nil || t.pendingCount() > 0 {
		return
	}
	size := 200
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
	a.loadTableData(t)
}

func (a *App) countTableRows(t *tableState) {
	if t == nil || a.deps.Metadata == nil || t.counting.Peek() {
		return
	}
	t.counting.Set(true)
	where := t.appliedWhere
	connID, db, schema, table := t.connID, t.db, t.schema, t.table
	meta := a.deps.Metadata
	go func() {
		n, err := meta.CountTableRows(context.Background(), connID, db, schema, table, where)
		a.post(func() {
			t.counting.Set(false)
			if err != nil {
				a.toastError(tr("resultFooter.countFailed", "error", err.Error()))
				return
			}
			t.total.Set(n)
		})
	}()
}

func (a *App) reloadTableData(t *tableState) {
	t.total.Set(-1)
	a.loadTableData(t)
}

// hasNextPage guesses whether another page exists: from the total once
// counted, else from a full page of rows.
func (t *tableState) hasNextPage() bool {
	if t.pageSize.Peek() == tableAllRows {
		return false
	}
	if total := t.total.Peek(); total >= 0 {
		return int64(t.page.Peek()*t.pageSize.Peek()) < total
	}
	br := t.browse.Peek()
	return br != nil && len(br.Rows) >= t.pageSize.Peek()
}

// --- inline editing ----------------------------------------------------------

func (t *tableState) cellFor(row, col int, v any, meta dbdriver.ColumnMeta) *tableCell {
	key := strconv.Itoa(row) + ":" + strconv.Itoa(col)
	if c, ok := t.cells[key]; ok {
		return c
	}
	br := t.browse.Peek()
	editable := br != nil && br.HasUniqueKey && len(br.PrimaryKey) > 0 && meta.LogicalType != dbdriver.TypeBytes
	c := &tableCell{
		row: row, col: col,
		text:     ui.NewSignal(displayCell(v)),
		orig:     v,
		origText: displayCell(v),
		editable: editable,
		null:     ui.NewSignal(false),
	}
	t.cells[key] = c
	return c
}

// dirty reads the cell's signal, so a binding showing it follows edits.
func (c *tableCell) dirty() bool {
	return c.null.Get() && c.orig != nil || !c.null.Get() && c.text.Get() != c.origText
}

// pendingChanges reads every editable cell and keeps those that differ from
// the loaded row. It reads signals, so bindings that count it follow edits.
func (t *tableState) pendingChanges() []cellChange {
	t.cellsRev.Get()
	t.pendingRev.Get()
	br := t.browse.Peek()
	if br == nil || !br.HasUniqueKey || len(br.PrimaryKey) == 0 {
		return nil
	}
	var out []cellChange
	for _, c := range t.cells {
		if !c.editable || c.col-1 >= len(br.Columns) || t.deleted[c.row] {
			continue
		}
		if c.null.Peek() {
			if c.orig != nil {
				out = append(out, cellChange{row: c.row, col: c.col, column: br.Columns[c.col-1].Name, value: nil})
			}
			continue
		}
		text := c.text.Get()
		if text == c.origText {
			continue
		}
		meta := br.Columns[c.col-1]
		out = append(out, cellChange{row: c.row, col: c.col, column: meta.Name, value: coerceEditValue(text, meta)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].row != out[j].row {
			return out[i].row < out[j].row
		}
		return out[i].col < out[j].col
	})
	return out
}

func (t *tableState) pendingCount() int { return len(t.pendingChanges()) + len(t.deleted) }

// rowDirty reports whether a row has a pending edit or delete, for the
// accent dot beside its number.
func (t *tableState) rowDirty(row int) bool {
	if t.deleted[row] {
		return true
	}
	for _, c := range t.cells {
		if c.row == row && c.dirty() {
			return true
		}
	}
	return false
}

// canEdit reports whether the loaded table has a usable unique key. It reads
// the browse signal so buttons follow the load.
// isDeleted reads pendingRev so bindings follow the delete marks.
func (t *tableState) isDeleted(row int) bool {
	t.pendingRev.Get()
	return t.deleted[row]
}

func (t *tableState) canEdit() bool {
	br := t.browse.Get()
	return br != nil && br.HasUniqueKey && len(br.PrimaryKey) > 0
}

// coerceEditValue converts the inline editor's text to the column's Go type,
// keeping the raw string when it does not parse (the driver reports the error).
func coerceEditValue(raw string, meta dbdriver.ColumnMeta) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" && !textualType(meta.LogicalType) {
		return nil
	}
	switch meta.LogicalType {
	case dbdriver.TypeInt, dbdriver.TypeBigInt:
		if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return n
		}
	case dbdriver.TypeFloat, dbdriver.TypeDecimal:
		if f, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return f
		}
	case dbdriver.TypeBool:
		switch strings.ToLower(trimmed) {
		case "true", "1":
			return true
		case "false", "0":
			return false
		}
	}
	return raw
}

// saveTableChanges writes every pending cell edit as one UPDATE per row,
// keyed by the row's original primary key.
func (a *App) saveTableChanges(t *tableState) {
	if t == nil || a.deps.Edit == nil || t.applying.Peek() {
		return
	}
	br := t.browse.Peek()
	changes := t.pendingChanges()
	if br == nil || (len(changes) == 0 && len(t.deleted) == 0) {
		return
	}

	// The row's primary-key values, from the data as loaded (a PK column the
	// user edited must still locate the original row).
	pkOf := func(row int) map[string]any {
		pk := map[string]any{}
		if row < 0 || row >= len(br.Rows) {
			return pk
		}
		for _, k := range br.PrimaryKey {
			for i, c := range br.Columns {
				if c.Name == k && i < len(br.Rows[row]) {
					pk[k] = br.Rows[row][i]
					break
				}
			}
		}
		return pk
	}

	type rowUpdate struct {
		row    int
		pk     map[string]any
		values map[string]any
	}
	byRow := map[int]*rowUpdate{}
	for _, ch := range changes {
		u, ok := byRow[ch.row]
		if !ok {
			u = &rowUpdate{row: ch.row, pk: pkOf(ch.row), values: map[string]any{}}
			byRow[ch.row] = u
		}
		u.values[ch.column] = ch.value
	}
	updates := make([]*rowUpdate, 0, len(byRow))
	for _, u := range byRow {
		updates = append(updates, u)
	}
	sort.Slice(updates, func(i, j int) bool { return updates[i].row < updates[j].row })

	deletes := make([]int, 0, len(t.deleted))
	for row := range t.deleted {
		deletes = append(deletes, row)
	}
	sort.Ints(deletes)

	t.applying.Set(true)
	connID, db, schema, tableName := t.connID, t.db, t.schema, t.table
	edit := a.deps.Edit
	go func() {
		saved := 0
		lastSQL := ""
		var firstErr error
		for _, u := range updates {
			res, err := edit.ApplyChange(context.Background(), connID, services.RowChange{
				Op: "update", DB: db, Schema: schema, Table: tableName,
				PK: u.pk, Values: u.values,
			})
			if err != nil {
				firstErr = err
				break
			}
			saved += len(u.values)
			lastSQL = res.SQL
		}
		if firstErr == nil {
			for _, row := range deletes {
				res, err := edit.ApplyChange(context.Background(), connID, services.RowChange{
					Op: "delete", DB: db, Schema: schema, Table: tableName,
					PK: pkOf(row),
				})
				if err != nil {
					firstErr = err
					break
				}
				saved++
				lastSQL = res.SQL
			}
		}
		a.post(func() {
			t.applying.Set(false)
			if firstErr != nil {
				a.toastError(tr("common.saveFailed", "error", firstErr.Error()))
				a.loadTableData(t)
				return
			}
			t.dml.Set(lastSQL)
			a.toast(tr("table.savedChanges", "n", strconv.Itoa(saved)))
			t.total.Set(-1)
			a.loadTableData(t)
		})
	}()
}

// --- structure ---------------------------------------------------------------

func (a *App) ensureStructure(t *tableState) {
	if t == nil || a.deps.Metadata == nil || t.structLoading.Peek() || t.structLoaded.Peek() {
		return
	}
	t.structLoading.Set(true)
	t.structErr.Set("")
	connID, db, schema, table := t.connID, t.db, t.schema, t.table
	meta := a.deps.Metadata
	go func() {
		summary, err := meta.GetTableSummary(context.Background(), connID, db, schema, table)
		var ddl string
		var ddlErr error
		if err == nil {
			ddl, ddlErr = meta.GetCreateTable(context.Background(), connID, db, schema, table)
		}
		a.post(func() {
			t.structLoading.Set(false)
			if err != nil {
				t.structErr.Set(err.Error())
				return
			}
			t.structure.Set(&summary)
			t.ddl.Set(ddl)
			if ddlErr != nil {
				t.ddlErr.Set(ddlErr.Error())
			} else {
				t.ddlErr.Set("")
			}
			t.structLoaded.Set(true)
			if resume := t.resumeDraft; resume != nil {
				t.resumeDraft = nil
				t.editingCols.Set(false)
				a.startStructureEdit(t)
				a.restoreStructureResume(t, resume)
			}
		})
	}()
}

func (a *App) reloadStructure(t *tableState) {
	t.structLoaded.Set(false)
	t.structure.Set(nil)
	t.ddl.Set("")
	a.ensureStructure(t)
}

// openTableTab opens (or focuses) the data tab of a table.
func (a *App) openTableTab(n *treeNode) {
	if n == nil || a.tree == nil {
		return
	}
	a.openTableTabAt(a.tree.connID, n.db, n.schema, n.table, n.kind == treeView)
}

// openTableTabAt opens (or focuses) a table's data tab.
func (a *App) openTableTabAt(connID, db, schema, table string, isView bool) {
	for _, tab := range a.tabsForConn(connID) {
		if tab.kind != tabTable || tab.table == nil {
			continue
		}
		if tab.table.db == db && tab.table.schema == schema && tab.table.table == table {
			a.activateTab(tab.id)
			return
		}
	}
	a.newTableTab(connID, db, schema, table, isView)
}

// tableTitle is the tab title of a table, used by tests.
func tableTitle(db, schema, table string) string {
	switch {
	case db != "":
		return db + "." + table
	case schema != "":
		return schema + "." + table
	}
	return table
}

// cellKey is the inline editor's identity for a cell.
func cellKey(row, col int) string {
	return strconv.Itoa(row) + ":" + strconv.Itoa(col)
}

// beginCellEdit puts an input over the cell, seeded with what it shows. A
// NULL cell starts empty, so typing replaces it instead of editing the word
// "NULL".
func (a *App) beginCellEdit(t *tableState, cell *tableCell) {
	if t == nil || cell == nil || !cell.editable {
		return
	}
	text := cell.text.Peek()
	if cell.orig == nil || cell.null.Peek() {
		text = ""
	}
	t.editDraft.Set(text)
	t.editKey.Set(cellKey(cell.row, cell.col))
}

// commitTableCell keeps the typed text as a pending change (saved later in a
// batch) and closes the inline editor. Empty input on a NULL cell keeps it
// NULL; on a number, boolean or date it means NULL, as the old grid did.
func (a *App) commitTableCell(t *tableState, cell *tableCell) {
	if t == nil || cell == nil {
		return
	}
	raw := t.editDraft.Peek()
	var meta dbdriver.ColumnMeta
	if br := t.browse.Peek(); br != nil && cell.col-1 < len(br.Columns) {
		meta = br.Columns[cell.col-1]
	}
	switch {
	case cell.null.Peek() && raw == "":
		// An explicit NULL stays one.
	case raw == "" && cell.orig == nil:
		cell.null.Set(false)
		cell.text.Set(displayCell(cell.orig))
	case raw == "" && !textualType(meta.LogicalType):
		cell.null.Set(true)
		cell.text.Set("NULL")
	default:
		cell.null.Set(false)
		if raw != cell.text.Peek() {
			cell.text.Set(raw)
		}
	}
	t.editKey.Set("")
	t.pendingRev.Update(func(v int) int { return v + 1 })
}

// textualType reports whether an empty string is a real value of the type,
// rather than a request for NULL.
func textualType(t dbdriver.LogicalType) bool {
	switch t {
	case dbdriver.TypeString, dbdriver.TypeText, dbdriver.TypeJSON, dbdriver.TypeUUID,
		dbdriver.TypeEnum, dbdriver.TypeUnknown:
		return true
	}
	return false
}

// cancelTableCell discards the inline editor.
func (a *App) cancelTableCell(t *tableState) {
	if t != nil {
		t.editKey.Set("")
	}
}

// revertTableCell puts a cell back to the value it was loaded with.
func (a *App) revertTableCell(t *tableState, cell *tableCell) {
	if t == nil || cell == nil {
		return
	}
	cell.null.Set(false)
	cell.text.Set(cell.origText)
	t.pendingRev.Update(func(v int) int { return v + 1 })
}

// longTextType reports a type that needs the multi-line editor: its values
// hold newlines the grid's one-line editor cannot type.
func longTextType(t dbdriver.LogicalType) bool {
	return t == dbdriver.TypeText || t == dbdriver.TypeJSON
}

// pasteTableCells fills the grid from tab-separated clipboard text, starting
// at the chosen cell. Rows and columns stop at the loaded data and read-only
// cells are left alone.
func (a *App) pasteTableCells(t *tableState) {
	a.pasteTableText(t, bridge.ClipboardText())
}

// pasteTableText is pasteTableCells with the text at hand, for tests.
func (a *App) pasteTableText(t *tableState, text string) {
	if t == nil || text == "" {
		return
	}
	br := t.browse.Peek()
	if br == nil {
		return
	}
	startRow, startCol := -1, -1
	if rows := t.pickedRows(); len(rows) > 0 {
		startRow = rows[0]
	} else if t.selected.Peek() >= 0 {
		startRow = t.selected.Peek()
	}
	startCol = gridColumnIndex(t.block.Peek().Cursor)
	if startCol < 0 {
		startCol = gridColumnIndex(t.colPick.Peek())
	}
	if startRow < 0 || startCol < 0 {
		a.toast(bridge.Tr("table.pasteNoCell"))
		return
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	pasted := 0
	for i, line := range lines {
		row := startRow + i
		if row >= len(br.Rows) {
			break
		}
		if t.deleted[row] {
			continue
		}
		for j, value := range strings.Split(line, "\t") {
			ci := startCol + j
			if ci >= len(br.Columns) {
				break
			}
			meta := br.Columns[ci]
			var v any
			if ci < len(br.Rows[row]) {
				v = br.Rows[row][ci]
			}
			c := t.cellFor(row, ci+1, v, meta)
			if !c.editable {
				continue
			}
			c.null.Set(false)
			c.text.Set(value)
			pasted++
		}
	}
	if pasted == 0 {
		return
	}
	t.editKey.Set("")
	t.pendingRev.Update(func(v int) int { return v + 1 })
	a.toast(tr("table.pasted", "n", strconv.Itoa(pasted)))
}

// setCellNull queues an explicit NULL for the chosen cells: the cell the
// menu opened on, or the block it belongs to. Primary-key cells are skipped,
// as the database would reject them.
func (a *App) setCellNull(t *tableState, cell *tableCell) {
	if t == nil || cell == nil {
		return
	}
	br := t.browse.Peek()
	if br == nil {
		return
	}
	rows, cols := []int{cell.row}, []int{cell.col - 1}
	if t.tableEl != nil && t.tableEl.CellSelected(cell.row, cell.col) {
		if picked := t.pickedRows(); len(picked) > 0 {
			rows = picked
		}
		if selected := t.selectedColumns(); len(selected) > 0 {
			cols = selected
		}
	}
	skipped := false
	changed := false
	for _, row := range rows {
		if t.deleted[row] || row < 0 || row >= len(br.Rows) {
			continue
		}
		for _, ci := range cols {
			if ci < 0 || ci >= len(br.Columns) {
				continue
			}
			meta := br.Columns[ci]
			var v any
			if ci < len(br.Rows[row]) {
				v = br.Rows[row][ci]
			}
			c := t.cellFor(row, ci+1, v, meta)
			if !c.editable || c.orig == nil || c.null.Peek() {
				continue
			}
			if slices.Contains(br.PrimaryKey, meta.Name) {
				skipped = true
				continue
			}
			c.null.Set(true)
			c.text.Set("NULL")
			changed = true
		}
	}
	t.editKey.Set("")
	if changed {
		t.pendingRev.Update(func(v int) int { return v + 1 })
	}
	if skipped {
		a.toast(bridge.Tr("table.pkCannotBeNull"))
	}
}

// beginAddRow opens the insert dialog for a table.
func (a *App) beginAddRow(tab *workspaceTab) {
	if tab == nil || tab.table == nil || a.deps.Edit == nil {
		return
	}
	br := tab.table.browse.Peek()
	if br == nil || !br.HasUniqueKey || len(br.PrimaryKey) == 0 || tab.table.pendingCount() > 0 {
		return
	}
	a.addRow.Set(tab)
}

// insertTableRow sends the dialog's non-empty fields as one INSERT.
func (a *App) insertTableRow(tab *workspaceTab, drafts []*ui.Signal[string]) {
	if tab == nil || tab.table == nil || a.deps.Edit == nil || tab.table.inserting.Peek() {
		return
	}
	t := tab.table
	br := t.browse.Peek()
	if br == nil || len(drafts) != len(br.Columns) {
		return
	}
	values := map[string]any{}
	for i, c := range br.Columns {
		if raw := drafts[i].Peek(); raw != "" {
			values[c.Name] = coerceEditValue(raw, c)
		}
	}
	t.inserting.Set(true)
	connID, db, schema, tableName := t.connID, t.db, t.schema, t.table
	edit := a.deps.Edit
	go func() {
		_, err := edit.ApplyChange(context.Background(), connID, services.RowChange{
			Op: "insert", DB: db, Schema: schema, Table: tableName, Values: values,
		})
		a.post(func() {
			t.inserting.Set(false)
			if err != nil {
				a.toastError(tr("table.insertFailed", "error", err.Error()))
				return
			}
			a.addRow.Set(nil)
			a.toast(bridge.Tr("table.rowInserted"))
			t.total.Set(-1)
			a.loadTableData(t)
		})
	}()
}

// tableDeleteSelectedRow marks every chosen row for deletion, or undoes them
// when all of them are already marked.
func (a *App) tableDeleteSelectedRow(t *tableState) {
	if t == nil || t.applying.Peek() {
		return
	}
	rows := t.pickedRows()
	if len(rows) == 0 {
		a.toggleTableRowDelete(t, t.selected.Peek())
		return
	}
	allDeleted := true
	for _, row := range rows {
		if !t.deleted[row] {
			allDeleted = false
			break
		}
	}
	for _, row := range rows {
		if allDeleted {
			delete(t.deleted, row)
			continue
		}
		if t.deleted[row] {
			continue
		}
		t.deleted[row] = true
		for _, c := range t.cells {
			if c.row != row {
				continue
			}
			c.null.Set(false)
			if c.text.Peek() != c.origText {
				c.text.Set(c.origText)
			}
		}
	}
	t.pendingRev.Update(func(v int) int { return v + 1 })
}

// pickedRows returns the chosen rows in display order.
func (t *tableState) pickedRows() []int {
	rows := t.picked.Keys()
	sort.Ints(rows)
	return rows
}

// visibleColumns returns the data indexes of the columns shown, in the order
// the grid shows them, and their names.
func (t *tableState) visibleColumns() ([]int, []string) {
	br := t.browse.Peek()
	if br == nil {
		return nil, nil
	}
	hidden := t.hidden.Peek()
	seen := make(map[int]bool, len(br.Columns))
	cols := make([]int, 0, len(br.Columns))
	add := func(ci int) {
		if ci < 0 || ci >= len(br.Columns) || seen[ci] || slices.Contains(hidden, "c"+strconv.Itoa(ci)) {
			return
		}
		seen[ci] = true
		cols = append(cols, ci)
	}
	for _, id := range t.layout.Peek().Order {
		add(gridColumnIndex(id))
	}
	for ci := range br.Columns {
		add(ci)
	}
	names := make([]string, len(cols))
	for i, ci := range cols {
		names[i] = br.Columns[ci].Name
	}
	return cols, names
}

// selectedColumns returns the data indexes of the columns the grid has
// chosen, in the order shown: the column a header click picked, or the
// block's columns.
func (t *tableState) selectedColumns() []int {
	br := t.browse.Peek()
	if br == nil {
		return nil
	}
	if id := t.colPick.Peek(); id != "" {
		if ci := gridColumnIndex(id); ci >= 0 && ci < len(br.Columns) {
			return []int{ci}
		}
		return nil
	}
	if t.tableEl == nil {
		return nil
	}
	ids := t.tableEl.SelectedColumns()
	cols := make([]int, 0, len(ids))
	for _, id := range ids {
		if ci := gridColumnIndex(id); ci >= 0 && ci < len(br.Columns) {
			cols = append(cols, ci)
		}
	}
	return cols
}

// cellValue reads a cell's value for the clipboard, with what the user typed
// into it when it was edited, without making a cell state for one never
// shown.
func (t *tableState) cellValue(row, col int, v any) any {
	if c, ok := t.cells[strconv.Itoa(row)+":"+strconv.Itoa(col)]; ok {
		return cellValueOf(c, v)
	}
	return v
}

// tableColumnCells returns the names of cols and the values of rows under
// them, reading what the user typed into cells not saved yet.
func (t *tableState) tableColumnCells(rows, cols []int) ([]string, [][]any) {
	br := t.browse.Peek()
	if br == nil || len(cols) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(cols))
	for _, ci := range cols {
		if ci < 0 || ci >= len(br.Columns) {
			return nil, nil
		}
		names = append(names, br.Columns[ci].Name)
	}
	out := make([][]any, 0, len(rows))
	for _, r := range rows {
		if r < 0 || r >= len(br.Rows) {
			continue
		}
		cells := make([]any, len(cols))
		for i, ci := range cols {
			var v any
			if ci < len(br.Rows[r]) {
				v = br.Rows[r][ci]
			}
			cells[i] = t.cellValue(r, ci+1, v)
		}
		out = append(out, cells)
	}
	return names, out
}

// rowSelectionRows returns the rows a row copy takes: the row given, or the
// rows chosen, or the one last opened.
func (t *tableState) rowSelectionRows(row int) []int {
	switch {
	case row >= 0:
		return []int{row}
	case t.picked.Len() > 0:
		return t.pickedRows()
	case t.selected.Peek() >= 0:
		return []int{t.selected.Peek()}
	}
	return nil
}

// rowSelectionText renders the rows a row copy takes, every column shown.
func (t *tableState) rowSelectionText(row int, header bool) string {
	cols, _ := t.visibleColumns()
	names, cells := t.tableColumnCells(t.rowSelectionRows(row), cols)
	return gridCopyText(names, cells, header)
}

// columnText renders every row of one column, reading what the user typed
// into cells not saved yet.
func (t *tableState) columnText(di int, header bool) string {
	br := t.browse.Peek()
	if br == nil || di < 0 || di >= len(br.Columns) {
		return ""
	}
	rows := make([]int, len(br.Rows))
	for i := range rows {
		rows[i] = i
	}
	names, cells := t.tableColumnCells(rows, []int{di})
	return gridCopyText(names, cells, header)
}

// selectionText is what Copy puts on the clipboard for the data grid: the
// chosen cells, a column picked by its header, or one cell whole.
func (t *tableState) selectionText() string { return t.selectionTextWithHeader(false) }

// selectionTextWithHeader is selectionText with the columns' names first.
func (t *tableState) selectionTextWithHeader(header bool) string {
	br := t.browse.Peek()
	cols := t.selectedColumns()
	if br == nil || len(cols) == 0 {
		return ""
	}
	rows := t.pickedRows()
	if t.colPick.Peek() != "" {
		rows = make([]int, len(br.Rows))
		for i := range rows {
			rows[i] = i
		}
	}
	names, cells := t.tableColumnCells(rows, cols)
	return gridCopyText(names, cells, header)
}

// tsvCell quotes values that would break a TSV grid; a string that reads
// "NULL" is quoted so it stays distinct from an actual NULL.
func tsvCell(v any) string {
	s := copyCell(v)
	if strings.ContainsAny(s, "\t\n\r\"") {
		s = `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	} else if v != nil && s == "NULL" {
		s = `"NULL"`
	}
	return s
}

// copyCell renders a value for the clipboard without the grid's first-line
// truncation, so multi-line strings stay whole.
func copyCell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return x
	case []byte:
		return fmt.Sprintf("bytes(%d)", len(x))
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	default:
		return fmt.Sprint(x)
	}
}

// copyTableRows puts the chosen rows (or row) on the clipboard as TSV, every
// column shown.
func (a *App) copyTableRows(t *tableState, row int, withHeader bool) {
	if t == nil {
		return
	}
	text := t.rowSelectionText(row, withHeader)
	if text == "" {
		return
	}
	bridge.SetClipboardText(text)
	a.toast(tr("table.copiedRows", "n", strconv.Itoa(len(t.rowSelectionRows(row)))))
}

// toggleTableRowDelete marks a row for deletion, or undoes the mark.
func (a *App) toggleTableRowDelete(t *tableState, row int) {
	if t == nil || t.applying.Peek() || row < 0 {
		return
	}
	if t.deleted[row] {
		delete(t.deleted, row)
		t.pendingRev.Update(func(v int) int { return v + 1 })
		return
	}
	t.deleted[row] = true
	for _, c := range t.cells {
		if c.row != row {
			continue
		}
		c.null.Set(false)
		if c.text.Peek() != c.origText {
			c.text.Set(c.origText)
		}
	}
	t.pendingRev.Update(func(v int) int { return v + 1 })
}

// deleteRowsLabel says what the delete button does for the current selection.
func (a *App) deleteRowsLabel(t *tableState) string {
	t.pendingRev.Get()
	rows := t.pickedRows()
	if len(rows) == 0 {
		return bridge.Tr("table.deleteRow")
	}
	allDeleted := true
	for _, row := range rows {
		if !t.deleted[row] {
			allDeleted = false
			break
		}
	}
	if len(rows) == 1 {
		if allDeleted {
			return bridge.Tr("table.undoDelete")
		}
		return bridge.Tr("table.deleteRow")
	}
	if allDeleted {
		return tr("table.undoDeleteN", "n", strconv.Itoa(len(rows)))
	}
	return tr("table.deleteRowsN", "n", strconv.Itoa(len(rows)))
}

// sortColumns maps the headers' sorts to the columns of the table, in
// priority order.
func (t *tableState) sortColumns(sorts []ui.SortOrder) []services.BrowseSort {
	br := t.browse.Peek()
	out := make([]services.BrowseSort, 0, len(sorts))
	for _, so := range sorts {
		ci := gridColumnIndex(so.Column)
		if br == nil || ci < 0 || ci >= len(br.Columns) {
			continue
		}
		out = append(out, services.BrowseSort{Column: br.Columns[ci].Name, Desc: so.Descending})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// setTableSorts replaces the headers' sort without loading, for the callers
// that load next.
func (t *tableState) setTableSorts(sorts []ui.SortOrder) {
	t.appliedSort = slices.Clone(sorts)
	t.sort.Set(slices.Clone(sorts))
}

// tableChooseSort orders the rows by a column, as a click on one of its
// header's arrows does: a plain click orders by it alone, Shift-click adds
// it to the sort, and a click on the arrow of the order the rows already
// have clears the sort.
func (a *App) tableChooseSort(t *tableState, id string, desc, add bool) {
	if t == nil {
		return
	}
	sorts := t.sort.Peek()
	idx := slices.IndexFunc(sorts, func(so ui.SortOrder) bool { return so.Column == id })
	if add {
		switch {
		case idx < 0:
			a.tableSetAndLoad(t, sorts, append(slices.Clone(sorts), ui.SortOrder{Column: id, Descending: desc}))
		case sorts[idx].Descending == desc:
			a.tableSetAndLoad(t, sorts, slices.Delete(slices.Clone(sorts), idx, idx+1))
		default:
			next := slices.Clone(sorts)
			next[idx].Descending = desc
			a.tableSetAndLoad(t, sorts, next)
		}
		return
	}
	if idx >= 0 && sorts[idx].Descending == desc {
		a.tableSetAndLoad(t, sorts, nil)
		return
	}
	a.tableSetAndLoad(t, sorts, []ui.SortOrder{{Column: id, Descending: desc}})
}

// tableSetAndLoad stores the sort and loads the rows it orders, unless the
// query already has it.
func (a *App) tableSetAndLoad(t *tableState, prev, next []ui.SortOrder) {
	if slices.Equal(prev, next) {
		return
	}
	if t.pendingCount() > 0 {
		a.toast(bridge.Tr("table.sortPending"))
		return
	}
	t.setTableSorts(next)
	t.orderBy.Set("")
	t.page.Set(1)
	a.loadTableData(t)
}

// toggleTableSortDirection flips the direction of one chip of the sort.
func (a *App) toggleTableSortDirection(t *tableState, id string) {
	sorts := t.sort.Peek()
	i := slices.IndexFunc(sorts, func(so ui.SortOrder) bool { return so.Column == id })
	if i < 0 {
		return
	}
	next := slices.Clone(sorts)
	next[i].Descending = !next[i].Descending
	a.tableSetAndLoad(t, sorts, next)
}

// removeTableSort drops one chip of the sort.
func (a *App) removeTableSort(t *tableState, id string) {
	sorts := t.sort.Peek()
	i := slices.IndexFunc(sorts, func(so ui.SortOrder) bool { return so.Column == id })
	if i < 0 {
		return
	}
	a.tableSetAndLoad(t, sorts, slices.Delete(slices.Clone(sorts), i, i+1))
}

// clearTableSort drops the whole sort.
func (a *App) clearTableSort(t *tableState) {
	a.tableSetAndLoad(t, t.sort.Peek(), nil)
}

// tableColumnName names a column of the loaded table by its grid ID.
func (t *tableState) tableColumnName(id string) string {
	br := t.browse.Peek()
	ci := gridColumnIndex(id)
	if br == nil || ci < 0 || ci >= len(br.Columns) {
		return id
	}
	return br.Columns[ci].Name
}

func equalSortOrders(a, b []ui.SortOrder) bool { return slices.Equal(a, b) }

// --- filter history ---------------------------------------------------------

// tableFilterEntry is one WHERE / ORDER BY pair the table ran, as the
// history keeps it.
type tableFilterEntry struct {
	Where string `json:"where,omitempty"`
	Order string `json:"order,omitempty"`
}

func equalFilterHistory(a, b []tableFilterEntry) bool { return slices.Equal(a, b) }

// loadTableHistory reads the WHERE / ORDER BY pairs the table ran before.
func (a *App) loadTableHistory(t *tableState) {
	if t == nil || t.layoutKey == "" || a.deps.Settings == nil {
		return
	}
	key := t.layoutKey
	go func() {
		raw, err := a.deps.Settings.FilterHistory(context.Background(), key)
		if err != nil || raw == "" {
			return
		}
		var entries []tableFilterEntry
		if json.Unmarshal([]byte(raw), &entries) != nil {
			return
		}
		a.post(func() {
			// An apply may have run while the history came back: keep it
			// at the head.
			next := append([]tableFilterEntry(nil), t.history.Peek()...)
			for _, e := range entries {
				if len(next) >= 20 {
					break
				}
				if !slices.Contains(next, e) {
					next = append(next, e)
				}
			}
			t.history.Set(next)
		})
	}()
}

// rememberTableFilter puts a filter that ran at the head of the history,
// dropping an older copy of it and keeping twenty.
func (a *App) rememberTableFilter(t *tableState, where, order string) {
	if t == nil || where == "" && order == "" {
		return
	}
	entry := tableFilterEntry{Where: where, Order: order}
	next := make([]tableFilterEntry, 0, len(t.history.Peek())+1)
	next = append(next, entry)
	for _, e := range t.history.Peek() {
		if e == entry || len(next) >= 20 {
			continue
		}
		next = append(next, e)
	}
	if equalFilterHistory(next, t.history.Peek()) {
		return
	}
	t.history.Set(next)
	raw, err := json.Marshal(next)
	if err != nil {
		return
	}
	key, value := t.layoutKey, string(raw)
	go func() { _ = a.deps.Settings.SetFilterHistory(context.Background(), key, value) }()
}

// clearTableFilterHistory forgets the filters the table ran.
func (a *App) clearTableFilterHistory(t *tableState) {
	if t == nil || len(t.history.Peek()) == 0 {
		return
	}
	t.history.Set(nil)
	key := t.layoutKey
	go func() { _ = a.deps.Settings.SetFilterHistory(context.Background(), key, "") }()
}

// applyTableFilterEntry puts a history entry in the inputs and runs it.
func (a *App) applyTableFilterEntry(t *tableState, e tableFilterEntry) {
	if t == nil {
		return
	}
	t.where.Set(e.Where)
	t.orderBy.Set(e.Order)
	a.tableApplyFilter(t)
}

// filterEntryLabel names a history entry in its menu.
func filterEntryLabel(e tableFilterEntry) string {
	parts := make([]string, 0, 2)
	if e.Where != "" {
		parts = append(parts, bridge.Tr("table.filterWhereKeyword")+" "+e.Where)
	}
	if e.Order != "" {
		parts = append(parts, bridge.Tr("table.filterOrderKeyword")+" "+e.Order)
	}
	label := strings.Join(parts, "  ")
	if rs := []rune(label); len(rs) > 72 {
		label = string(rs[:71]) + "…"
	}
	return label
}

// gridLayout is the arrangement the settings keep for a table's data grid:
// the columns' order and widths, the columns the user hid, and the columns
// they aligned themselves.
type gridLayout struct {
	Order  []string           `json:"order,omitempty"`
	Widths map[string]float32 `json:"widths,omitempty"`
	Hidden []string           `json:"hidden,omitempty"`
	Align  map[string]string  `json:"align,omitempty"`
}

// loadTableLayout reads the arrangement saved for the table, which the grid
// applies once it arrives.
func (a *App) loadTableLayout(t *tableState) {
	if t == nil || t.layoutKey == "" || a.deps.Settings == nil {
		return
	}
	key := t.layoutKey
	go func() {
		raw, err := a.deps.Settings.ColumnLayout(context.Background(), key)
		if err != nil || raw == "" {
			return
		}
		var g gridLayout
		if err := json.Unmarshal([]byte(raw), &g); err != nil {
			return
		}
		a.post(func() {
			t.savedLayout = g
			t.layout.Set(ui.TableLayout{Order: g.Order, Widths: g.Widths})
			t.hidden.Set(g.Hidden)
			t.aligns.Set(gridAlignments(g.Align))
			t.gridRev.Update(func(v int) int { return v + 1 })
		})
	}()
}

// saveTableLayout saves the columns as the user arranged them, the columns
// they hid or aligned too.
func (a *App) saveTableLayout(t *tableState, l ui.TableLayout) {
	if t == nil || t.layoutKey == "" || a.deps.Settings == nil {
		return
	}
	g := gridLayout{
		Order:  l.Order,
		Widths: l.Widths,
		Hidden: t.hidden.Peek(),
		Align:  gridAlignNames(t.aligns.Peek()),
	}
	if reflect.DeepEqual(g, t.savedLayout) {
		return
	}
	t.savedLayout = g
	raw, err := json.Marshal(g)
	if err != nil {
		return
	}
	key, value := t.layoutKey, string(raw)
	go func() { _ = a.deps.Settings.SetColumnLayout(context.Background(), key, value) }()
}

// alignTableColumn places a column's header and values: left, centered or
// right, or by its type again for an empty name.
func (a *App) alignTableColumn(t *tableState, id, name string) {
	if t == nil {
		return
	}
	aligns := maps.Clone(t.aligns.Peek())
	if aligns == nil {
		aligns = map[string]s.Alignment{}
	}
	if name == "" {
		delete(aligns, id)
	} else {
		aligns[id] = gridAlignValue(name)
	}
	t.aligns.Set(aligns)
	t.gridRev.Update(func(v int) int { return v + 1 })
	a.saveTableLayout(t, t.layout.Peek())
}

// resetTableLayout puts the table's columns back as they start: every column
// shown, in its place and width, aligned by its type.
func (a *App) resetTableLayout(t *tableState) {
	if t == nil {
		return
	}
	t.aligns.Set(nil)
	t.hidden.Set(nil)
	t.layout.Set(ui.TableLayout{})
	t.gridRev.Update(func(v int) int { return v + 1 })
	a.saveTableLayout(t, ui.TableLayout{})
}

// toggleTableColumn hides the column, or shows it again.
func (a *App) toggleTableColumn(t *tableState, id string) {
	if t == nil {
		return
	}
	hidden := append([]string(nil), t.hidden.Peek()...)
	if slices.Contains(hidden, id) {
		hidden = slices.DeleteFunc(hidden, func(s string) bool { return s == id })
	} else {
		hidden = append(hidden, id)
		if t.colPick.Peek() == id {
			t.colPick.Set("")
		}
	}
	t.hidden.Set(hidden)
	t.gridRev.Update(func(v int) int { return v + 1 })
	a.saveTableLayout(t, t.layout.Peek())
}

// showAllTableColumns shows every column the user hid.
func (a *App) showAllTableColumns(t *tableState) {
	if t == nil || len(t.hidden.Peek()) == 0 {
		return
	}
	t.hidden.Set(nil)
	t.gridRev.Update(func(v int) int { return v + 1 })
	a.saveTableLayout(t, t.layout.Peek())
}

// moveTableCell starts editing the next (or previous with back) editable cell
// in display order, after Tab committed the current one.
func (a *App) moveTableCell(t *tableState, cell *tableCell, back bool) {
	if t == nil || cell == nil {
		return
	}
	br := t.browse.Peek()
	cols, _ := t.visibleColumns()
	pos := slices.Index(cols, cell.col-1)
	if br == nil || pos < 0 || len(cols) == 0 {
		return
	}
	row, col := cell.row, pos
	for steps := 0; steps < len(cols)*len(br.Rows); steps++ {
		if back {
			col--
			if col < 0 {
				col = len(cols) - 1
				row--
			}
		} else {
			col++
			if col >= len(cols) {
				col = 0
				row++
			}
		}
		if row < 0 || row >= len(br.Rows) {
			return
		}
		if t.deleted[row] {
			continue
		}
		di := cols[col]
		if di < 0 || di >= len(br.Columns) || di >= len(br.Rows[row]) {
			continue
		}
		next := t.cellFor(row, di+1, br.Rows[row][di], br.Columns[di])
		if !next.editable {
			continue
		}
		t.picked.Clear()
		t.picked.Add(row)
		id := "c" + strconv.Itoa(di)
		t.block.Set(ui.ColumnRange{Cursor: id, Anchor: id})
		a.beginCellEdit(t, next)
		return
	}
}
