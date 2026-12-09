package nativeapp

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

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

	mode *ui.Signal[int] // 0 data, 1 structure

	page     *ui.Signal[int]
	pageSize *ui.Signal[int]
	sizeName *ui.Signal[string]
	where    *ui.Signal[string]
	orderBy  *ui.Signal[string]

	browse   *ui.Signal[*services.BrowseResult]
	loading  *ui.Signal[bool]
	err      *ui.Signal[string]
	total    *ui.Signal[int64] // -1 until counted
	counting *ui.Signal[bool]
	selected *ui.Signal[int]
	picked   *ui.Set[int]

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
	ddlErr        *ui.Signal[string]
	structLoading *ui.Signal[bool]
	structErr     *ui.Signal[string]
	structLoaded  *ui.Signal[bool]

	// Structure editing: the column draft, its dialog, the generated ALTER
	// statements and the applying state.
	editingCols *ui.Signal[bool]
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
		pageSize:      ui.NewSignal(200),
		sizeName:      ui.NewSignal("200"),
		where:         ui.NewSignal(""),
		orderBy:       ui.NewSignal(""),
		browse:        ui.NewSignal[*services.BrowseResult](nil),
		loading:       ui.NewSignal(false),
		err:           ui.NewSignal(""),
		total:         ui.NewSignal(int64(-1)),
		counting:      ui.NewSignal(false),
		selected:      ui.NewSignal(-1),
		picked:        ui.NewSet[int](),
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
	a.tabs.Set(append(append([]*workspaceTab(nil), a.tabs.Peek()...), tab))
	a.activateTab(tab.id)
	a.loadTableData(ts)
	return tab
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
				a.toast(tr("table.renameFailed", "error", err.Error()))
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
				a.toast(tr("table.dropFailed", "error", err.Error()))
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
				a.toast(tr("table.truncateFailed", "error", err.Error()))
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
	where, order := t.where.Peek(), t.orderBy.Peek()
	connID, db, schema, table := t.connID, t.db, t.schema, t.table
	meta := a.deps.Metadata
	go func() {
		res, err := meta.BrowseTable(context.Background(), connID, db, schema, table, "", "", limit, offset, where, order)
		a.post(func() {
			t.loading.Set(false)
			if err != nil {
				t.err.Set(err.Error())
				return
			}
			t.browse.Set(&res)
			t.cells = map[string]*tableCell{}
			t.picked.Clear()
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

func (a *App) tableApplyFilter(t *tableState) {
	if t == nil || t.pendingCount() > 0 {
		return
	}
	t.page.Set(1)
	a.loadTableData(t)
}

func (a *App) tableClearFilter(t *tableState) {
	if t == nil || t.pendingCount() > 0 {
		return
	}
	t.where.Set("")
	t.orderBy.Set("")
	t.page.Set(1)
	a.loadTableData(t)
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
	where := t.where.Peek()
	connID, db, schema, table := t.connID, t.db, t.schema, t.table
	meta := a.deps.Metadata
	go func() {
		n, err := meta.CountTableRows(context.Background(), connID, db, schema, table, where)
		a.post(func() {
			t.counting.Set(false)
			if err != nil {
				a.toast(tr("resultFooter.countFailed", "error", err.Error()))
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
				a.toast(tr("common.saveFailed", "error", firstErr.Error()))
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

// beginCellEdit puts an input over the cell, seeded with what it shows.
func (a *App) beginCellEdit(t *tableState, cell *tableCell) {
	if t == nil || cell == nil || !cell.editable {
		return
	}
	t.editDraft.Set(cell.text.Peek())
	t.editKey.Set(cellKey(cell.row, cell.col))
}

// commitTableCell keeps the typed text as a pending change (saved later in a
// batch) and closes the inline editor.
func (a *App) commitTableCell(t *tableState, cell *tableCell) {
	if t == nil || cell == nil {
		return
	}
	raw := t.editDraft.Peek()
	cell.null.Set(false)
	if raw != cell.text.Peek() {
		cell.text.Set(raw)
	}
	t.editKey.Set("")
	t.pendingRev.Update(func(v int) int { return v + 1 })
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

// setCellNull queues an explicit NULL for a cell.
func (a *App) setCellNull(t *tableState, cell *tableCell) {
	if t == nil || cell == nil || !cell.editable || (cell.null.Peek() || cell.orig == nil) && cell.text.Peek() == "NULL" {
		return
	}
	cell.null.Set(true)
	cell.text.Set("NULL")
	t.editKey.Set("")
	t.pendingRev.Update(func(v int) int { return v + 1 })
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
				a.toast(tr("table.insertFailed", "error", err.Error()))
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
	rows := t.picked.PeekKeys()
	sort.Ints(rows)
	return rows
}

// tableRowsTSV renders rows as spreadsheet-friendly TSV: NULL stays a bare
// NULL, and cells with tabs/newlines/quotes are quoted the CSV way.
func tableRowsTSV(br *services.BrowseResult, rows []int, header bool) string {
	if br == nil || len(rows) == 0 {
		return ""
	}
	var lines []string
	if header {
		names := make([]string, len(br.Columns))
		for i, c := range br.Columns {
			names[i] = tsvCell(c.Name)
		}
		lines = append(lines, strings.Join(names, "\t"))
	}
	for _, row := range rows {
		if row < 0 || row >= len(br.Rows) {
			continue
		}
		cells := make([]string, len(br.Rows[row]))
		for i, v := range br.Rows[row] {
			cells[i] = tsvCell(v)
		}
		lines = append(lines, strings.Join(cells, "\t"))
	}
	return strings.Join(lines, "\n")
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

// copyTableRows puts the chosen rows (or row) on the clipboard as TSV.
func (a *App) copyTableRows(t *tableState, row int, withHeader bool) {
	if t == nil {
		return
	}
	br := t.browse.Peek()
	if br == nil {
		return
	}
	rows := t.pickedRows()
	if row >= 0 {
		rows = []int{row}
	} else if len(rows) == 0 && t.selected.Peek() >= 0 {
		rows = []int{t.selected.Peek()}
	}
	text := tableRowsTSV(br, rows, withHeader)
	if text == "" {
		return
	}
	bridge.SetClipboardText(text)
	a.toast(tr("table.copiedRows", "n", strconv.Itoa(len(rows))))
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
