package table

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/locales"
)

func NewTableState(connID, db, schema, table string, isView bool) *wtab.TableState {
	return &wtab.TableState{
		ConnID:            connID,
		Db:                db,
		Schema:            schema,
		Table:             table,
		IsView:            isView,
		Mode:              ui.NewSignal(0),
		Page:              ui.NewSignal(1),
		PageText:          ui.NewSignal("1"),
		PageSize:          ui.NewSignal(200),
		SizeName:          ui.NewSignal("200"),
		Where:             ui.NewSignal(""),
		OrderBy:           ui.NewSignal(""),
		FilterSplit:       ui.NewSignal[float32](50),
		FilterErr:         ui.NewSignal(""),
		History:           ui.NewSignalFunc[[]wtab.TableFilterEntry](nil, equalFilterHistory),
		WhereSuggest:      query.NewSQLSuggestState(),
		OrderSuggest:      query.NewSQLSuggestState(),
		Browse:            ui.NewSignal[*services.BrowseResult](nil),
		Loading:           ui.NewSignal(false),
		Err:               ui.NewSignal(""),
		Total:             ui.NewSignal(int64(-1)),
		Counting:          ui.NewSignal(false),
		Selected:          ui.NewSignal(-1),
		Picked:            ui.NewSet[int](),
		Block:             ui.NewSignal(ui.ColumnRange{}),
		ColumnCells:       map[int][]wtab.GridCellRef{},
		Sort:              ui.NewSignalFunc[[]ui.SortOrder](nil, equalSortOrders),
		Layout:            ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal),
		Hidden:            ui.NewSignalFunc[[]string](nil, core.EqualSlices[string]),
		Aligns:            ui.NewSignalFunc[map[string]s.Alignment](nil, widgets.EqualAligns),
		ColPick:           ui.NewSignal(""),
		ColumnsOpen:       ui.NewSignal(false),
		ColSearch:         ui.NewSignal(""),
		GridRev:           ui.NewSignal(0),
		PendingRev:        ui.NewSignal(0),
		EditKey:           ui.NewSignal(""),
		EditDraft:         ui.NewSignal(""),
		Cells:             map[string]*wtab.TableCell{},
		CellsRev:          ui.NewSignal(0),
		Applying:          ui.NewSignal(false),
		NewRow:            ui.NewSignal(false),
		Dml:               ui.NewSignal(""),
		Deleted:           map[int]bool{},
		Structure:         ui.NewSignal[*services.TableSummary](nil),
		Ddl:               ui.NewSignal(""),
		DDLOpen:           ui.NewSignal(false),
		DDLErr:            ui.NewSignal(""),
		StructLoading:     ui.NewSignal(false),
		StructErr:         ui.NewSignal(""),
		StructLoaded:      ui.NewSignal(false),
		EditingCols:       ui.NewSignal(false),
		EditTab:           ui.NewSignal(0),
		DraftCols:         ui.NewSignalFunc[[]wtab.DraftColumn](nil, equalDraftColumns),
		DraftIdx:          ui.NewSignalFunc[[]wtab.DraftIndex](nil, equalDraftIndexes),
		DraftFKs:          ui.NewSignalFunc[[]wtab.DraftFK](nil, equalDraftFKs),
		ColsLayout:        ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal),
		FKsLayout:         ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal),
		OptEngine:         ui.NewSignal(""),
		OptCharset:        ui.NewSignal(""),
		OptCollate:        ui.NewSignal(""),
		OptComment:        ui.NewSignal(""),
		Name:              ui.NewSignal(""),
		Planning:          ui.NewSignal(false),
		Altering:          ui.NewSignal(false),
		StructurePlan:     ui.NewSignal[*services.AlterPlanResult](nil),
		CreateSQL:         ui.NewSignal(""),
		PlanErr:           ui.NewSignal(""),
		StructureSQLSplit: ui.NewSignal[float32](76),
		IndexSel:          ui.NewSignal(0),
		IndexSplit:        ui.NewSignal[float32](26),
	}
}

func NewTableTab(a *core.App, connID, db, schema, table string, isView bool) *wtab.WorkspaceTab {
	a.TabSeq++
	ts := NewTableState(connID, db, schema, table, isView)
	title := core.TableTitle(db, schema, table)
	tab := &wtab.WorkspaceTab{
		Kind:   wtab.TabTable,
		Id:     "tab-" + strconv.Itoa(a.TabSeq),
		ConnID: connID,
		Title:  ui.NewSignal(title),
		Table:  ts,
	}
	tab.Table = ts
	ts.Tab = tab
	ts.LayoutKey = strings.Join([]string{connID, db, schema, table}, "\x1f")
	a.Tabs.Set(append(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...), tab))
	core.ActivateTab(a, tab.Id)
	loadTableLayout(a, ts)
	loadTableHistory(a, ts)
	loadTableDialect(a, ts)
	LoadTableData(a, ts)
	return tab
}

// NewStructureTab opens a separate tab for a table's structure, leaving its
// data preview tab alone.
func NewStructureTab(a *core.App, connID, db, schema, table string, isView bool) *wtab.WorkspaceTab {
	a.TabSeq++
	ts := NewTableState(connID, db, schema, table, isView)
	ts.Mode.Set(1)
	tab := &wtab.WorkspaceTab{
		Kind:   wtab.TabStructure,
		Id:     "tab-" + strconv.Itoa(a.TabSeq),
		ConnID: connID,
		Title:  ui.NewSignal(core.TableTitle(db, schema, table)),
		Table:  ts,
	}
	ts.Tab = tab
	a.Tabs.Set(append(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...), tab))
	core.ActivateTab(a, tab.Id)
	EnsureStructure(a, ts)
	return tab
}

// OpenStructureTabAt focuses (or opens) the structure tab of a table.
func OpenStructureTabAt(a *core.App, connID, db, schema, table string, isView bool) *wtab.WorkspaceTab {
	for _, tab := range core.TabsForConn(a, connID) {
		if tab.Kind != wtab.TabStructure || tab.Table == nil || tab.Table.Creating {
			continue
		}
		if tab.Table.Db == db && tab.Table.Schema == schema && tab.Table.Table == table {
			core.ActivateTab(a, tab.Id)
			EnsureStructure(a, tab.Table)
			return tab
		}
	}
	return NewStructureTab(a, connID, db, schema, table, isView)
}

// loadTableDialect reads the connection's dialect once, for the statements
// the grid copies; until it arrives those menu items stay out of the menus.
func loadTableDialect(a *core.App, t *wtab.TableState) {
	if t == nil || a.Deps.Metadata == nil {
		return
	}
	meta, connID := a.Deps.Metadata, t.ConnID
	go func() {
		dia, err := meta.Dialect(context.Background(), connID)
		if err != nil || dia == nil {
			return
		}
		core.Post(a, func() { t.Dialect = dia })
	}()
}

// loadTableRowKeys reads the key Copy as UPDATE matches rows by when the
// table has no primary key: the driver's unique key, NULL columns included.
func loadTableRowKeys(a *core.App, t *wtab.TableState) {
	if t == nil || a.Deps.Metadata == nil || t.Table == "" {
		return
	}
	meta, connID := a.Deps.Metadata, t.ConnID
	db, schema, table := t.Db, t.Schema, t.Table
	go func() {
		keys, err := meta.RowKeys(context.Background(), connID, db, schema, table)
		if err != nil || len(keys) == 0 {
			return
		}
		core.Post(a, func() { t.RowKeys = keys })
	}()
}

// NewCreateTableTab opens a tab that holds only a structure draft for a new
// table; nothing is loaded or written until the CREATE preview is applied.
func NewCreateTableTab(a *core.App, connID, db, schema string) *wtab.WorkspaceTab {
	a.TabSeq++
	ts := NewTableState(connID, db, schema, "", false)
	ts.Creating = true
	ts.Mode.Set(1)
	ts.EditingCols.Set(true)
	ts.StructLoaded.Set(true)
	ts.Structure.Set(&services.TableSummary{})
	AddDraftColumn(a, ts)
	title := locales.StructureNewTable()
	scope := db
	if scope == "" {
		scope = schema
	}
	if scope != "" {
		title = scope + " · " + title
	}
	tab := &wtab.WorkspaceTab{
		Kind:   wtab.TabStructure,
		Id:     "tab-" + strconv.Itoa(a.TabSeq),
		ConnID: connID,
		Title:  ui.NewSignal(title),
		Table:  ts,
	}
	tab.Table = ts
	ts.Tab = tab
	a.Tabs.Set(append(append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...), tab))
	core.ActivateTab(a, tab.Id)
	return tab
}

// OpenCreateTableTab opens a new-table draft for a database / schema node.
func OpenCreateTableTab(a *core.App, n *core.TreeNode) {
	if n == nil || a.Tree == nil {
		return
	}
	NewCreateTableTab(a, a.Tree.ConnID, n.Db, n.Schema)
}

// TableTabState focuses (or opens) a table's tab and returns its state.
func TableTabState(a *core.App, connID, db, schema, table string) *wtab.TableState {
	OpenTableTabAt(a, connID, db, schema, table, false)
	for _, tab := range core.TabsForConn(a, connID) {
		if tab.Kind != wtab.TabTable || tab.Table == nil {
			continue
		}
		if tab.Table.Db == db && tab.Table.Schema == schema && tab.Table.Table == table {
			return tab.Table
		}
	}
	return nil
}

// reloadOpenDataTabs refreshes the data preview tabs of a table after its
// structure changed, without opening one when none is shown.
func reloadOpenDataTabs(a *core.App, connID, db, schema, table string) {
	for _, tab := range core.TabsForConn(a, connID) {
		if tab.Kind != wtab.TabTable || tab.Table == nil || tab.Table.Creating {
			continue
		}
		if tab.Table.Db == db && tab.Table.Schema == schema && tab.Table.Table == table {
			ReloadTableData(a, tab.Table)
		}
	}
}

// AskRenameTable opens the rename dialog seeded with the current name.
func AskRenameTable(a *core.App, t *wtab.TableState) {
	if t == nil || t.IsView || t.Creating {
		return
	}
	a.TableRename.Set(&core.TableRenameRequest{
		ConnID: t.ConnID, Db: t.Db, Schema: t.Schema, Table: t.Table,
		Tab: t.Tab, Open: true, Name: ui.NewSignal(t.Table),
	})
}

// AskRenameTableAt opens the rename dialog for a table that has no live tab
// of its own (the database overview).
func AskRenameTableAt(a *core.App, connID, db, schema, table string) {
	if table == "" {
		return
	}
	a.TableRename.Set(&core.TableRenameRequest{
		ConnID: connID, Db: db, Schema: schema, Table: table,
		Name: ui.NewSignal(table),
	})
}

// RenameTable runs the rename and reopens the tab under the new name.
func RenameTable(a *core.App, req *core.TableRenameRequest) {
	if req == nil || a.Deps.Metadata == nil {
		return
	}
	name := strings.TrimSpace(req.Name.Peek())
	a.TableRename.Set(nil)
	if name == "" || name == req.Table || req.Table == "" {
		return
	}
	meta := a.Deps.Metadata
	go func() {
		_, err := meta.RenameTable(context.Background(), req.ConnID, req.Db, req.Schema, req.Table, name)
		core.Post(a, func() {
			if err != nil {
				core.ToastError(a, locales.TableRenameFailed(err.Error()))
				return
			}
			if req.Tab != nil {
				query.CloseTabNow(a, req.Tab)
			}
			reloadTableScope(a, req.Db, req.Schema)
			a.Actions.ReloadTableTabs(req.ConnID, req.Db, req.Schema)
			if req.Open {
				OpenTableTabAt(a, req.ConnID, req.Db, req.Schema, name, false)
			}
			core.Toast(a, locales.TableRenamed(name))
		})
	}()
}

// AskDropTable asks for confirmation before dropping a table.
func AskDropTable(a *core.App, t *wtab.TableState) {
	if t == nil || t.IsView || t.Creating {
		return
	}
	a.TableDrop.Set(&core.TableDropRequest{
		ConnID: t.ConnID, Db: t.Db, Schema: t.Schema, Table: t.Table, Tab: t.Tab,
	})
}

// AskDropTableAt asks for confirmation for a table without a live tab.
func AskDropTableAt(a *core.App, connID, db, schema, table string) {
	if table == "" {
		return
	}
	a.TableDrop.Set(&core.TableDropRequest{ConnID: connID, Db: db, Schema: schema, Table: table})
}

// DropTable drops the table and closes its tab.
func DropTable(a *core.App, req *core.TableDropRequest) {
	if req == nil || a.Deps.Metadata == nil {
		return
	}
	a.TableDrop.Set(nil)
	meta := a.Deps.Metadata
	go func() {
		_, err := meta.DropTable(context.Background(), req.ConnID, req.Db, req.Schema, req.Table)
		core.Post(a, func() {
			if err != nil {
				core.ToastError(a, locales.TableDropFailed(err.Error()))
				return
			}
			if req.Tab != nil {
				query.CloseTabNow(a, req.Tab)
			}
			reloadTableScope(a, req.Db, req.Schema)
			a.Actions.ReloadTableTabs(req.ConnID, req.Db, req.Schema)
			core.Toast(a, locales.TableDropped(req.Table))
		})
	}()
}

// AskTruncateTable asks for confirmation before clearing a table.
func AskTruncateTable(a *core.App, t *wtab.TableState) {
	if t == nil || t.IsView || t.Creating {
		return
	}
	a.TableTrunc.Set(&core.TableTruncateRequest{
		ConnID: t.ConnID, Db: t.Db, Schema: t.Schema, Table: t.Table, Tab: t.Tab,
	})
}

// AskTruncateTableAt asks for confirmation for a table without a live tab.
func AskTruncateTableAt(a *core.App, connID, db, schema, table string) {
	if table == "" {
		return
	}
	a.TableTrunc.Set(&core.TableTruncateRequest{ConnID: connID, Db: db, Schema: schema, Table: table})
}

// TruncateTable clears every row and reloads the open tab (which also drops
// any pending edits, since the rows they addressed no longer exist).
func TruncateTable(a *core.App, req *core.TableTruncateRequest) {
	if req == nil || a.Deps.Metadata == nil {
		return
	}
	a.TableTrunc.Set(nil)
	meta := a.Deps.Metadata
	go func() {
		_, err := meta.TruncateTable(context.Background(), req.ConnID, req.Db, req.Schema, req.Table)
		core.Post(a, func() {
			if err != nil {
				core.ToastError(a, locales.TableTruncateFailed(err.Error()))
				return
			}
			if t := TableTabState(a, req.ConnID, req.Db, req.Schema, req.Table); t != nil {
				ReloadTableData(a, t)
			}
			core.Toast(a, locales.TableTruncated(req.Table))
		})
	}()
}

// reloadTableScope refreshes the tree node the created table belongs to.
func reloadTableScope(a *core.App, db, schema string) {
	key := "db:" + db
	if schema != "" {
		key = "sc:" + db + "/" + schema
	}
	if n := a.Tree.Find(key); n != nil {
		a.Actions.ReloadNode(n)
		return
	}
	a.Actions.RefreshTree()
}

// --- data browsing -----------------------------------------------------------

func LoadTableData(a *core.App, t *wtab.TableState) {
	loadTable(a, t, func(err error) {
		if err == nil {
			scrollTableTop(t)
		}
	}, true)
}

// scrollTableTop puts the rows back at the first row after a load that shows
// a new page or a new filter. A sort keeps the place: the rows reorder under
// the view the user is in.
func scrollTableTop(t *wtab.TableState) {
	if t != nil && t.TableEl != nil {
		t.TableEl.ScrollTo(0, 0)
	}
}

// sameBrowseColumns reports whether two loads show the same columns: only a
// change of them (a structure edit) must make the grid again, since the grid
// holds the columns it was built with.
func sameBrowseColumns(a, b *services.BrowseResult) bool {
	if a == nil || b == nil {
		return a == b
	}
	return reflect.DeepEqual(a.Columns, b.Columns)
}

// loadTable reads a page. When onDone is set, the rows shown stay on failure
// and the error goes to it, as the filter bar does, so a bad WHERE does not
// replace the table; otherwise the grid shows the error itself.
func loadTable(a *core.App, t *wtab.TableState, onDone func(error), clearDML bool) {
	if t == nil || a.Deps.Metadata == nil || t.Loading.Peek() {
		return
	}
	t.Loading.Set(true)
	t.Err.Set("")
	page, size := t.Page.Peek(), t.PageSize.Peek()
	limit, offset := size, (page-1)*size
	if size == wtab.TableAllRows {
		limit, offset = wtab.TableAllRows, 0
	}
	where := t.Where.Peek()
	opts := services.BrowseOptions{
		Limit:   limit,
		Offset:  offset,
		Where:   where,
		OrderBy: t.OrderBy.Peek(),
		Sorts:   t.SortColumns(t.AppliedSort),
	}
	connID, db, schema, table := t.ConnID, t.Db, t.Schema, t.Table
	meta := a.Deps.Metadata
	go func() {
		res, err := meta.BrowseTable(context.Background(), connID, db, schema, table, opts)
		core.Post(a, func() {
			t.Loading.Set(false)
			if err != nil {
				if onDone != nil {
					onDone(err)
					return
				}
				t.Err.Set(err.Error())
				return
			}
			t.FilterErr.Set("")
			t.AppliedWhere = where
			prev := t.Browse.Peek()
			t.DropNewRow()
			t.Browse.Set(&res)
			if len(res.PrimaryKey) == 0 && !t.RowKeysAsked {
				t.RowKeysAsked = true
				loadTableRowKeys(a, t)
			}
			// The grid keeps the cells it built, so a reload resets them in
			// place: dropping the map would leave the old text on screen.
			t.ResetCells()
			t.Picked.Clear()
			t.Block.Set(ui.ColumnRange{})
			t.ColPick.Set("")
			t.CellsRev.Update(func(v int) int { return v + 1 })
			t.PendingRev.Update(func(v int) int { return v + 1 })
			if !sameBrowseColumns(prev, &res) {
				// The columns themselves changed (a structure edit): the grid
				// was made for the old ones, so it is made again.
				t.GridRev.Update(func(v int) int { return v + 1 })
			}
			t.EditKey.Set("")
			if clearDML {
				t.Dml.Set("")
			}
			t.Deleted = map[int]bool{}
			if t.Selected.Peek() >= len(res.Rows) {
				t.Selected.Set(-1)
			}
			t.Picked.Clear()
			if onDone != nil {
				onDone(nil)
			}
		})
	}()
}

func TablePrevPage(a *core.App, t *wtab.TableState) {
	if t == nil || t.PendingCount() > 0 || t.Page.Peek() <= 1 {
		return
	}
	t.Page.Set(t.Page.Peek() - 1)
	LoadTableData(a, t)
}

func TableNextPage(a *core.App, t *wtab.TableState) {
	if t == nil || t.PendingCount() > 0 {
		return
	}
	t.Page.Set(t.Page.Peek() + 1)
	LoadTableData(a, t)
}

// TableApplyFilter runs the WHERE / ORDER BY typed. A failed apply keeps the
// rows shown, puts the error under the bar and restores the page and sort, so
// the query can be corrected in place.
func TableApplyFilter(a *core.App, t *wtab.TableState) {
	if t == nil || t.PendingCount() > 0 || t.Loading.Peek() {
		return
	}
	where, order := cleanSQLFragment(t.Where.Peek()), cleanSQLFragment(t.OrderBy.Peek())
	t.Where.Set(where)
	t.OrderBy.Set(order)
	prevPage := t.Page.Peek()
	prevSort := slices.Clone(t.Sort.Peek())
	prevApplied := slices.Clone(t.AppliedSort)
	// The ORDER BY typed orders the query now; the headers' sort gives way.
	if order != "" {
		t.SetTableSorts(nil)
	}
	t.FilterErr.Set("")
	t.Page.Set(1)
	loadTable(a, t, func(err error) {
		if err != nil {
			t.FilterErr.Set(err.Error())
			t.Page.Set(prevPage)
			t.Sort.Set(prevSort)
			t.AppliedSort = prevApplied
			return
		}
		t.Total.Set(-1)
		scrollTableTop(t)
		rememberTableFilter(a, t, where, order)
	}, true)
}

// TableClearFilter drops the WHERE / ORDER BY typed and the headers' sort.
func TableClearFilter(a *core.App, t *wtab.TableState) {
	if t == nil || t.PendingCount() > 0 || t.Loading.Peek() {
		return
	}
	t.Where.Set("")
	t.OrderBy.Set("")
	t.FilterErr.Set("")
	t.SetTableSorts(nil)
	t.Page.Set(1)
	t.Total.Set(-1)
	LoadTableData(a, t)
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

// TableSizeChanged applies the page-size select.
func TableSizeChanged(a *core.App, t *wtab.TableState) {
	if t == nil || t.PendingCount() > 0 {
		return
	}
	size := 200
	if label := t.SizeName.Peek(); label == locales.ResultFooterAllRows() {
		size = wtab.TableAllRows
	} else if n, err := strconv.Atoi(label); err == nil && n > 0 {
		size = n
	}
	if size == t.PageSize.Peek() {
		return
	}
	t.PageSize.Set(size)
	t.Page.Set(1)
	LoadTableData(a, t)
}

func CountTableRows(a *core.App, t *wtab.TableState) {
	if t == nil || a.Deps.Metadata == nil || t.Counting.Peek() {
		return
	}
	t.Counting.Set(true)
	where := t.AppliedWhere
	connID, db, schema, table := t.ConnID, t.Db, t.Schema, t.Table
	meta := a.Deps.Metadata
	go func() {
		n, err := meta.CountTableRows(context.Background(), connID, db, schema, table, where)
		core.Post(a, func() {
			t.Counting.Set(false)
			if err != nil {
				core.ToastError(a, locales.ResultFooterCountFailed(err.Error()))
				return
			}
			t.Total.Set(n)
		})
	}()
}

func ReloadTableData(a *core.App, t *wtab.TableState) {
	t.Total.Set(-1)
	LoadTableData(a, t)
}

// --- inline editing ----------------------------------------------------------

// SaveTableChanges writes every pending cell edit as one UPDATE per row,
// keyed by the row's original primary key, and the drafted new row as one
// INSERT.
func SaveTableChanges(a *core.App, t *wtab.TableState) {
	if t == nil || a.Deps.Edit == nil || t.Applying.Peek() {
		return
	}
	// A click on Save can land before the open editor's blur commits its
	// text; commit the drafted row's editor first.
	if newRow := t.NewRowIndex(); newRow >= 0 {
		if key := t.EditKey.Peek(); strings.HasPrefix(key, strconv.Itoa(newRow)+":") {
			if cell := t.Cells[key]; cell != nil {
				CommitTableCell(a, t, cell)
			}
		}
	}
	br := t.Browse.Peek()
	changes := t.PendingChanges()
	newRow := t.NewRowIndex()
	insertValues := map[string]any{}
	for _, ch := range changes {
		if newRow >= 0 && ch.Row == newRow {
			insertValues[ch.Column] = ch.Value
		}
	}
	insert := newRow >= 0 && len(insertValues) > 0
	if br == nil || (len(changes) == 0 && len(t.Deleted) == 0) {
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
		if newRow >= 0 && ch.Row == newRow {
			continue
		}
		u, ok := byRow[ch.Row]
		if !ok {
			u = &rowUpdate{row: ch.Row, pk: pkOf(ch.Row), values: map[string]any{}}
			byRow[ch.Row] = u
		}
		u.values[ch.Column] = ch.Value
	}
	updates := make([]*rowUpdate, 0, len(byRow))
	for _, u := range byRow {
		updates = append(updates, u)
	}
	sort.Slice(updates, func(i, j int) bool { return updates[i].row < updates[j].row })

	deletes := make([]int, 0, len(t.Deleted))
	for row := range t.Deleted {
		deletes = append(deletes, row)
	}
	sort.Ints(deletes)

	if !insert && len(updates) == 0 && len(deletes) == 0 {
		return
	}

	t.Applying.Set(true)
	connID, db, schema, tableName := t.ConnID, t.Db, t.Schema, t.Table
	edit := a.Deps.Edit
	go func() {
		saved := 0
		lastSQL := ""
		var firstErr error
		inserted := false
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
		if firstErr == nil && insert {
			res, err := edit.ApplyChange(context.Background(), connID, services.RowChange{
				Op: "insert", DB: db, Schema: schema, Table: tableName, Values: insertValues,
			})
			if err != nil {
				firstErr = err
			} else {
				inserted = true
				saved++
				lastSQL = res.SQL
			}
		}
		insertOnly := insert && len(updates) == 0 && len(deletes) == 0
		core.Post(a, func() {
			t.Applying.Set(false)
			if firstErr != nil {
				if insertOnly {
					// Nothing reached the database, so keep the drafted row
					// for the user to correct instead of reloading it away.
					core.ToastError(a, locales.TableInsertFailed(firstErr.Error()))
					return
				}
				core.ToastError(a, locales.CommonSaveFailed(firstErr.Error()))
				LoadTableData(a, t)
				return
			}
			t.Dml.Set(lastSQL)
			// The row is written: drop it before reloading so a failed reload
			// cannot leave it looking unsaved and send a second INSERT.
			if t.NewRow.Peek() {
				t.DropNewRow()
			}
			if insertOnly && inserted {
				core.Toast(a, locales.TableRowInserted())
			} else {
				core.Toast(a, locales.TableSavedChanges(strconv.Itoa(saved)))
			}
			t.Total.Set(-1)
			loadTable(a, t, func(err error) {
				if err == nil {
					scrollTableTop(t)
				}
			}, false)
		})
	}()
}

// --- structure ---------------------------------------------------------------

func EnsureStructure(a *core.App, t *wtab.TableState) {
	if t == nil || a.Deps.Metadata == nil || t.StructLoading.Peek() || t.StructLoaded.Peek() {
		return
	}
	t.StructLoading.Set(true)
	t.StructErr.Set("")
	connID, db, schema, table := t.ConnID, t.Db, t.Schema, t.Table
	meta := a.Deps.Metadata
	go func() {
		summary, err := meta.GetTableSummary(context.Background(), connID, db, schema, table)
		var ddl string
		var ddlErr error
		if err == nil {
			ddl, ddlErr = meta.GetCreateTable(context.Background(), connID, db, schema, table)
		}
		core.Post(a, func() {
			t.StructLoading.Set(false)
			if err != nil {
				t.StructErr.Set(err.Error())
				return
			}
			t.Structure.Set(&summary)
			t.Ddl.Set(ddl)
			if ddlErr != nil {
				t.DDLErr.Set(ddlErr.Error())
			} else {
				t.DDLErr.Set("")
			}
			t.StructLoaded.Set(true)
			StopStructurePlan(t)
			t.EditingCols.Set(false)
			StartStructureEdit(a, t)
			if resume := t.ResumeDraft; resume != nil {
				t.ResumeDraft = nil
				restoreStructureResume(a, t, resume)
			}
		})
	}()
}

func ReloadStructure(a *core.App, t *wtab.TableState) {
	t.StructLoaded.Set(false)
	t.Structure.Set(nil)
	t.Ddl.Set("")
	EnsureStructure(a, t)
}

// OpenTableTab opens (or focuses) the data tab of a table.
func OpenTableTab(a *core.App, n *core.TreeNode) {
	if n == nil || a.Tree == nil {
		return
	}
	OpenTableTabAt(a, a.Tree.ConnID, n.Db, n.Schema, n.Table, n.Kind == core.TreeView)
}

// OpenTableTabAt opens (or focuses) a table's data tab.
func OpenTableTabAt(a *core.App, connID, db, schema, table string, isView bool) {
	for _, tab := range core.TabsForConn(a, connID) {
		if tab.Kind != wtab.TabTable || tab.Table == nil {
			continue
		}
		if tab.Table.Db == db && tab.Table.Schema == schema && tab.Table.Table == table {
			core.ActivateTab(a, tab.Id)
			return
		}
	}
	NewTableTab(a, connID, db, schema, table, isView)
}

// CellKey is the inline editor's identity for a cell.
func CellKey(row, col int) string {
	return strconv.Itoa(row) + ":" + strconv.Itoa(col)
}

// BeginCellEdit puts an input over the cell, seeded with what it shows. A
// NULL cell starts empty, so typing replaces it instead of editing the word
// "NULL"; a long or multi-line value opens the value dialog instead, which
// can show its text whole.
func BeginCellEdit(a *core.App, t *wtab.TableState, cell *wtab.TableCell) {
	if t == nil || cell == nil || !cell.Editable {
		return
	}
	// A new row's fields are all typed inline, as the old insert form did;
	// only loaded values open the multi-line editor.
	if br := t.Browse.Peek(); !t.IsNewRow(cell.Row) && br != nil && cell.Col > 0 && cell.Col-1 < len(br.Columns) {
		if NeedsValueEditor(wtab.CellValueOf(cell, cell.Orig), br.Columns[cell.Col-1]) {
			core.OpenCellEdit(a, t, cell)
			return
		}
	}
	text := cell.Text.Peek()
	if cell.Orig == nil || cell.Null.Peek() {
		text = ""
	}
	t.EditDraft.Set(text)
	t.EditKey.Set(CellKey(cell.Row, cell.Col))
}

// CommitTableCell keeps the typed text as a pending change (saved later in a
// batch) and closes the inline editor. Empty input on a NULL cell keeps it
// NULL; on a number, boolean or date it means NULL, as the old grid did.
func CommitTableCell(a *core.App, t *wtab.TableState, cell *wtab.TableCell) {
	if t == nil || cell == nil {
		return
	}
	raw := t.EditDraft.Peek()
	var meta dbdriver.ColumnMeta
	if br := t.Browse.Peek(); br != nil && cell.Col-1 < len(br.Columns) {
		meta = br.Columns[cell.Col-1]
	}
	switch {
	case cell.Null.Peek() && raw == "":
		// An explicit NULL stays one.
		cell.EmptyString.Set(false)
	case raw == "" && cell.Orig == nil:
		cell.Null.Set(false)
		cell.Text.Set(cell.OrigText)
	case raw == "" && !wtab.TextualType(meta.LogicalType):
		cell.Null.Set(true)
		cell.EmptyString.Set(false)
		cell.Text.Set("NULL")
	default:
		cell.Null.Set(false)
		cell.EmptyString.Set(false)
		if raw != cell.Text.Peek() {
			cell.Text.Set(raw)
		}
	}
	t.EditKey.Set("")
	t.PendingRev.Update(func(v int) int { return v + 1 })
}

// CancelTableCell discards the inline editor.
func CancelTableCell(a *core.App, t *wtab.TableState) {
	if t != nil {
		t.EditKey.Set("")
	}
}

// RevertTableCell puts a cell back to the value it was loaded with.
func RevertTableCell(a *core.App, t *wtab.TableState, cell *wtab.TableCell) {
	if t == nil || cell == nil {
		return
	}
	cell.Null.Set(false)
	cell.EmptyString.Set(false)
	cell.Text.Set(cell.OrigText)
	t.PendingRev.Update(func(v int) int { return v + 1 })
}

// LongTextType reports a type that needs the multi-line editor: its values
// hold newlines the grid's one-line editor cannot type.
func LongTextType(t dbdriver.LogicalType) bool {
	return t == dbdriver.TypeText || t == dbdriver.TypeJSON
}

// NeedsValueEditor reports whether v must be edited in the value dialog
// rather than in the one-line cell editor: a long text type, or any value
// already holding a line break, which a one-line field cannot show.
func NeedsValueEditor(v any, meta dbdriver.ColumnMeta) bool {
	if LongTextType(meta.LogicalType) {
		return true
	}
	text, ok := v.(string)
	return ok && strings.ContainsAny(text, "\r\n")
}

// PasteTableCells fills the chosen cells from tab-separated clipboard text.
// A single cell takes the clipboard block as a starting point; any larger
// selection, including a whole row or column, repeats the block across it.
func PasteTableCells(a *core.App, t *wtab.TableState) {
	PasteTableText(a, t, ui.Current().Clipboard().Text())
}

// PasteTableText is pasteTableCells with the text at hand, for tests.
func PasteTableText(a *core.App, t *wtab.TableState, text string) {
	if t == nil || text == "" {
		return
	}
	br := t.Browse.Peek()
	if br == nil {
		return
	}
	rows := t.PickedRows()
	if t.ColPick.Peek() != "" {
		rows = make([]int, len(br.Rows))
		for i := range rows {
			rows[i] = i
		}
	} else if len(rows) == 0 && t.Selected.Peek() >= 0 && t.Selected.Peek() < len(br.Rows) {
		rows = []int{t.Selected.Peek()}
	}
	cols := t.SelectedColumns()
	if len(rows) == 0 || len(cols) == 0 {
		core.Toast(a, locales.TablePasteNoCell())
		return
	}
	grid := wtab.ParseTSV(text)
	width := 0
	for _, line := range grid {
		width = max(width, len(line))
	}
	if len(grid) == 0 || width == 0 {
		return
	}
	pasted := 0
	write := func(row, ci int, value wtab.PasteCell) {
		if row < 0 || row >= len(br.Rows) || t.Deleted[row] || ci < 0 || ci >= len(br.Columns) {
			return
		}
		meta := br.Columns[ci]
		var orig any
		if ci < len(br.Rows[row]) {
			orig = br.Rows[row][ci]
		}
		c := t.CellFor(row, ci+1, orig, meta)
		if !c.Editable {
			return
		}
		if setPastedCell(c, value, meta) {
			pasted++
		}
	}
	if len(rows) == 1 && len(cols) == 1 {
		visible, _ := t.VisibleColumns()
		targetCols := []int{cols[0]}
		if start := slices.Index(visible, cols[0]); start >= 0 {
			targetCols = visible[start:]
		}
		for i, line := range grid {
			row := rows[0] + i
			if row >= len(br.Rows) {
				break
			}
			for j := 0; j < len(line) && j < len(targetCols); j++ {
				write(row, targetCols[j], line[j])
			}
		}
	} else {
		for ri, row := range rows {
			line := grid[ri%len(grid)]
			for ci, col := range cols {
				value := wtab.PasteCell{Text: ""}
				if k := ci % width; k < len(line) {
					value = line[k]
				}
				write(row, col, value)
			}
		}
	}
	if pasted == 0 {
		return
	}
	t.EditKey.Set("")
	t.PendingRev.Update(func(v int) int { return v + 1 })
	core.Toast(a, locales.TablePasted(strconv.Itoa(pasted)))
}

// setPastedCell gives c a clipboard value and reports whether the cell
// changed. A bare NULL pasted onto a loaded NULL drops any pending edit; an
// empty field in a text column is an empty string, even over NULL; in any
// other column an empty field means NULL.
func setPastedCell(c *wtab.TableCell, value wtab.PasteCell, meta dbdriver.ColumnMeta) bool {
	nullBefore, emptyBefore, textBefore := c.Null.Peek(), c.EmptyString.Peek(), c.Text.Peek()
	switch {
	case value.Null || value.Text == "" && !wtab.TextualType(meta.LogicalType):
		if c.Orig == nil {
			c.Null.Set(false)
			c.EmptyString.Set(false)
			if c.Text.Peek() != c.OrigText {
				c.Text.Set(c.OrigText)
			}
		} else {
			c.Null.Set(true)
			c.EmptyString.Set(false)
			if c.Text.Peek() != "NULL" {
				c.Text.Set("NULL")
			}
		}
	case c.Orig == nil && value.Text == "":
		c.Null.Set(false)
		c.EmptyString.Set(true)
		if c.Text.Peek() != c.OrigText {
			c.Text.Set(c.OrigText)
		}
	default:
		c.Null.Set(false)
		c.EmptyString.Set(false)
		if c.Text.Peek() != value.Text {
			c.Text.Set(value.Text)
		}
	}
	return c.Null.Peek() != nullBefore || c.EmptyString.Peek() != emptyBefore || c.Text.Peek() != textBefore
}

// cellActionRange returns the rows and data columns a cell action covers:
// the chosen block when the cell belongs to it, or the cell alone.
func cellActionRange(t *wtab.TableState, cell *wtab.TableCell) (rows, cols []int) {
	rows, cols = []int{cell.Row}, []int{cell.Col - 1}
	if t.TableEl != nil && t.TableEl.CellSelected(cell.Row, cell.Col) {
		if picked := t.PickedRows(); len(picked) > 0 {
			rows = picked
		}
		if selected := t.SelectedColumns(); len(selected) > 0 {
			cols = selected
		}
	}
	return rows, cols
}

// SetCellNull queues an explicit NULL for the chosen cells: the cell the
// menu opened on, or the block it belongs to. Primary-key cells are skipped,
// as the database would reject them.
func SetCellNull(a *core.App, t *wtab.TableState, cell *wtab.TableCell) {
	if t == nil || cell == nil {
		return
	}
	br := t.Browse.Peek()
	if br == nil {
		return
	}
	rows, cols := cellActionRange(t, cell)
	skipped := false
	changed := false
	for _, row := range rows {
		if t.Deleted[row] || row < 0 || row >= len(br.Rows) {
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
			c := t.CellFor(row, ci+1, v, meta)
			if !c.Editable {
				continue
			}
			if c.Orig == nil {
				// The loaded value is NULL already: setting NULL drops a
				// pending edit and puts the cell back as it was.
				if c.Null.Peek() || c.EmptyString.Peek() || c.Text.Peek() != c.OrigText {
					c.Null.Set(false)
					c.EmptyString.Set(false)
					if c.Text.Peek() != c.OrigText {
						c.Text.Set(c.OrigText)
					}
					changed = true
				}
				continue
			}
			if c.Null.Peek() {
				continue
			}
			if slices.Contains(br.PrimaryKey, meta.Name) {
				skipped = true
				continue
			}
			c.Null.Set(true)
			c.EmptyString.Set(false)
			c.Text.Set("NULL")
			changed = true
		}
	}
	t.EditKey.Set("")
	if changed {
		t.PendingRev.Update(func(v int) int { return v + 1 })
	}
	if skipped {
		core.Toast(a, locales.TablePkCannotBeNull())
	}
}

// SetCellEmptyString queues an empty string for the chosen textual cells,
// even over a loaded NULL where the target text is also empty.
func SetCellEmptyString(a *core.App, t *wtab.TableState, cell *wtab.TableCell) {
	if t == nil || cell == nil {
		return
	}
	br := t.Browse.Peek()
	if br == nil {
		return
	}
	rows, cols := cellActionRange(t, cell)
	changed := false
	for _, row := range rows {
		if t.Deleted[row] || row < 0 || row >= len(br.Rows) {
			continue
		}
		for _, ci := range cols {
			if ci < 0 || ci >= len(br.Columns) {
				continue
			}
			meta := br.Columns[ci]
			if !wtab.TextualType(meta.LogicalType) {
				continue
			}
			var v any
			if ci < len(br.Rows[row]) {
				v = br.Rows[row][ci]
			}
			c := t.CellFor(row, ci+1, v, meta)
			if !c.Editable {
				continue
			}
			if setPastedCell(c, wtab.PasteCell{Text: ""}, meta) {
				changed = true
			}
		}
	}
	t.EditKey.Set("")
	if changed {
		t.PendingRev.Update(func(v int) int { return v + 1 })
	}
}

// BeginAddRow appends an empty row below the loaded rows and starts editing
// its first visible field, so a new row is entered inline instead of in a
// dialog.
func BeginAddRow(a *core.App, tab *wtab.WorkspaceTab) {
	if tab == nil || tab.Table == nil || a.Deps.Edit == nil {
		return
	}
	t := tab.Table
	br := t.Browse.Peek()
	if br == nil || !br.HasUniqueKey || len(br.PrimaryKey) == 0 ||
		t.PendingCount() > 0 || t.NewRow.Peek() || t.Applying.Peek() {
		return
	}
	t.NewRow.Set(true)
	t.Picked.Clear()
	t.Block.Set(ui.ColumnRange{})
	t.ColPick.Set("")
	row := len(br.Rows)
	if t.TableEl != nil {
		t.TableEl.Rows.ScrollTo(row, s.End)
	}
	cols, _ := t.VisibleColumns()
	for _, di := range cols {
		if di < 0 || di >= len(br.Columns) {
			continue
		}
		cell := t.CellFor(row, di+1, nil, br.Columns[di])
		if !cell.Editable {
			continue
		}
		t.Selected.Set(row)
		t.Picked.Add(row)
		id := "c" + strconv.Itoa(di)
		t.Block.Set(ui.ColumnRange{Cursor: id, Anchor: id})
		BeginCellEdit(a, t, cell)
		return
	}
}

// CancelNewRow drops the inline insert row and its typed fields.
func CancelNewRow(a *core.App, t *wtab.TableState) {
	if t == nil {
		return
	}
	t.DropNewRow()
	t.Picked.Clear()
	t.Block.Set(ui.ColumnRange{})
	t.Selected.Set(-1)
}

// TableDeleteSelectedRow marks every chosen row for deletion, or undoes them
// when all of them are already marked.
func TableDeleteSelectedRow(a *core.App, t *wtab.TableState) {
	if t == nil || t.Applying.Peek() {
		return
	}
	rows := t.PickedRows()
	if len(rows) == 0 {
		toggleTableRowDelete(a, t, t.Selected.Peek())
		return
	}
	if newRow := t.NewRowIndex(); newRow >= 0 && slices.Contains(rows, newRow) {
		CancelNewRow(a, t)
		rows = slices.DeleteFunc(rows, func(row int) bool { return row == newRow })
		if len(rows) == 0 {
			return
		}
	}
	allDeleted := true
	for _, row := range rows {
		if !t.Deleted[row] {
			allDeleted = false
			break
		}
	}
	for _, row := range rows {
		if allDeleted {
			delete(t.Deleted, row)
			continue
		}
		if t.Deleted[row] {
			continue
		}
		t.Deleted[row] = true
		for _, c := range t.Cells {
			if c.Row != row {
				continue
			}
			c.Null.Set(false)
			c.EmptyString.Set(false)
			if c.Text.Peek() != c.OrigText {
				c.Text.Set(c.OrigText)
			}
		}
	}
	t.PendingRev.Update(func(v int) int { return v + 1 })
}

// CopyTableRows puts the chosen rows (or row) on the clipboard as TSV, every
// column shown.
func CopyTableRows(a *core.App, t *wtab.TableState, row int, withHeader bool) {
	if t == nil {
		return
	}
	text := t.RowSelectionText(row, withHeader)
	if text == "" {
		return
	}
	ui.Current().Clipboard().SetText(text)
	core.Toast(a, locales.TableCopiedRows(strconv.Itoa(len(t.RowSelectionRows(row)))))
}

// toggleTableRowDelete marks a row for deletion, or undoes the mark.
func toggleTableRowDelete(a *core.App, t *wtab.TableState, row int) {
	if t == nil || t.Applying.Peek() || row < 0 {
		return
	}
	if t.IsNewRow(row) {
		CancelNewRow(a, t)
		return
	}
	if t.Deleted[row] {
		delete(t.Deleted, row)
		t.PendingRev.Update(func(v int) int { return v + 1 })
		return
	}
	t.Deleted[row] = true
	for _, c := range t.Cells {
		if c.Row != row {
			continue
		}
		c.Null.Set(false)
		c.EmptyString.Set(false)
		if c.Text.Peek() != c.OrigText {
			c.Text.Set(c.OrigText)
		}
	}
	t.PendingRev.Update(func(v int) int { return v + 1 })
}

// DeleteRowsLabel says what the delete button does for the current selection.
func DeleteRowsLabel(a *core.App, t *wtab.TableState) string {
	t.PendingRev.Get()
	rows := t.PickedRows()
	if len(rows) == 0 {
		return locales.TableDeleteRow()
	}
	allDeleted := true
	for _, row := range rows {
		if !t.Deleted[row] {
			allDeleted = false
			break
		}
	}
	if len(rows) == 1 {
		if allDeleted {
			return locales.TableUndoDelete()
		}
		return locales.TableDeleteRow()
	}
	if allDeleted {
		return locales.TableUndoDeleteN(strconv.Itoa(len(rows)))
	}
	return locales.TableDeleteRowsN(strconv.Itoa(len(rows)))
}

// TableChooseSort orders the rows by a column, as a click on one of its
// header's arrows does: a plain click orders by it alone, Shift-click adds
// it to the sort, and a click on the arrow of the order the rows already
// have clears the sort.
func TableChooseSort(a *core.App, t *wtab.TableState, id string, desc, add bool) {
	if t == nil {
		return
	}
	sorts := t.Sort.Peek()
	idx := slices.IndexFunc(sorts, func(so ui.SortOrder) bool { return so.Column == id })
	if add {
		switch {
		case idx < 0:
			tableSetAndLoad(a, t, sorts, append(slices.Clone(sorts), ui.SortOrder{Column: id, Descending: desc}))
		case sorts[idx].Descending == desc:
			tableSetAndLoad(a, t, sorts, slices.Delete(slices.Clone(sorts), idx, idx+1))
		default:
			next := slices.Clone(sorts)
			next[idx].Descending = desc
			tableSetAndLoad(a, t, sorts, next)
		}
		return
	}
	if idx >= 0 && sorts[idx].Descending == desc {
		tableSetAndLoad(a, t, sorts, nil)
		return
	}
	tableSetAndLoad(a, t, sorts, []ui.SortOrder{{Column: id, Descending: desc}})
}

// tableSetAndLoad stores the sort and loads the rows it orders, unless the
// query already has it.
func tableSetAndLoad(a *core.App, t *wtab.TableState, prev, next []ui.SortOrder) {
	if slices.Equal(prev, next) {
		return
	}
	if t.PendingCount() > 0 {
		core.Toast(a, locales.TableSortPending())
		return
	}
	t.SetTableSorts(next)
	t.OrderBy.Set("")
	page := t.Page.Peek()
	t.Page.Set(1)
	if page != 1 {
		// Sorting starts again at the first page, so the view starts there too.
		LoadTableData(a, t)
		return
	}
	// On the first page a sort keeps the view where it is: the rows reorder
	// under it instead of the grid starting again at its first column.
	loadTable(a, t, nil, true)
}

// ClearTableSort drops the whole sort.
func ClearTableSort(a *core.App, t *wtab.TableState) {
	tableSetAndLoad(a, t, t.Sort.Peek(), nil)
}

func equalSortOrders(a, b []ui.SortOrder) bool { return slices.Equal(a, b) }

// --- filter history ---------------------------------------------------------

func equalFilterHistory(a, b []wtab.TableFilterEntry) bool { return slices.Equal(a, b) }

// loadTableHistory reads the WHERE / ORDER BY pairs the table ran before.
func loadTableHistory(a *core.App, t *wtab.TableState) {
	if t == nil || t.LayoutKey == "" || a.Deps.Settings == nil {
		return
	}
	key := t.LayoutKey
	go func() {
		raw, err := a.Deps.Settings.FilterHistory(context.Background(), key)
		if err != nil || raw == "" {
			return
		}
		var entries []wtab.TableFilterEntry
		if json.Unmarshal([]byte(raw), &entries) != nil {
			return
		}
		core.Post(a, func() {
			// An apply may have run while the history came back: keep it
			// at the head.
			next := append([]wtab.TableFilterEntry(nil), t.History.Peek()...)
			for _, e := range entries {
				if len(next) >= 20 {
					break
				}
				if !slices.Contains(next, e) {
					next = append(next, e)
				}
			}
			t.History.Set(next)
		})
	}()
}

// rememberTableFilter puts a filter that ran at the head of the history,
// dropping an older copy of it and keeping twenty.
func rememberTableFilter(a *core.App, t *wtab.TableState, where, order string) {
	if t == nil || where == "" && order == "" {
		return
	}
	entry := wtab.TableFilterEntry{Where: where, Order: order}
	next := make([]wtab.TableFilterEntry, 0, len(t.History.Peek())+1)
	next = append(next, entry)
	for _, e := range t.History.Peek() {
		if e == entry || len(next) >= 20 {
			continue
		}
		next = append(next, e)
	}
	if equalFilterHistory(next, t.History.Peek()) {
		return
	}
	t.History.Set(next)
	raw, err := json.Marshal(next)
	if err != nil {
		return
	}
	key, value := t.LayoutKey, string(raw)
	go func() { _ = a.Deps.Settings.SetFilterHistory(context.Background(), key, value) }()
}

// ClearTableFilterHistory forgets the filters the table ran.
func ClearTableFilterHistory(a *core.App, t *wtab.TableState) {
	if t == nil || len(t.History.Peek()) == 0 {
		return
	}
	t.History.Set(nil)
	key := t.LayoutKey
	go func() { _ = a.Deps.Settings.SetFilterHistory(context.Background(), key, "") }()
}

// ApplyTableFilterEntry puts a history entry in the inputs and runs it.
func ApplyTableFilterEntry(a *core.App, t *wtab.TableState, e wtab.TableFilterEntry) {
	if t == nil {
		return
	}
	t.Where.Set(e.Where)
	t.OrderBy.Set(e.Order)
	TableApplyFilter(a, t)
}

// FilterEntryLabel names a history entry in its menu.
func FilterEntryLabel(e wtab.TableFilterEntry) string {
	parts := make([]string, 0, 2)
	if e.Where != "" {
		parts = append(parts, locales.TableFilterWhereKeyword()+" "+e.Where)
	}
	if e.Order != "" {
		parts = append(parts, locales.TableFilterOrderKeyword()+" "+e.Order)
	}
	label := strings.Join(parts, "  ")
	if rs := []rune(label); len(rs) > 72 {
		label = string(rs[:71]) + "…"
	}
	return label
}

// loadTableLayout reads the arrangement saved for the table, which the grid
// applies once it arrives.
func loadTableLayout(a *core.App, t *wtab.TableState) {
	if t == nil || t.LayoutKey == "" || a.Deps.Settings == nil {
		return
	}
	key := t.LayoutKey
	go func() {
		raw, err := a.Deps.Settings.ColumnLayout(context.Background(), key)
		if err != nil || raw == "" {
			return
		}
		var g wtab.GridLayout
		if err := json.Unmarshal([]byte(raw), &g); err != nil {
			return
		}
		core.Post(a, func() {
			t.SavedLayout = g
			t.Layout.Set(ui.TableLayout{Order: g.Order, Widths: g.Widths})
			t.Hidden.Set(g.Hidden)
			t.Aligns.Set(widgets.GridAlignments(g.Align))
			t.GridRev.Update(func(v int) int { return v + 1 })
		})
	}()
}

// SaveTableLayout saves the columns as the user arranged them, the columns
// they hid or aligned too.
func SaveTableLayout(a *core.App, t *wtab.TableState, l ui.TableLayout) {
	if t == nil || t.LayoutKey == "" || a.Deps.Settings == nil {
		return
	}
	g := wtab.GridLayout{
		Order:  l.Order,
		Widths: l.Widths,
		Hidden: t.Hidden.Peek(),
		Align:  widgets.GridAlignNames(t.Aligns.Peek()),
	}
	if reflect.DeepEqual(g, t.SavedLayout) {
		return
	}
	t.SavedLayout = g
	raw, err := json.Marshal(g)
	if err != nil {
		return
	}
	key, value := t.LayoutKey, string(raw)
	go func() { _ = a.Deps.Settings.SetColumnLayout(context.Background(), key, value) }()
}

// AlignTableColumn places a column's header and values: left, centered or
// right, or by its type again for an empty name.
func AlignTableColumn(a *core.App, t *wtab.TableState, id, name string) {
	if t == nil {
		return
	}
	aligns := maps.Clone(t.Aligns.Peek())
	if aligns == nil {
		aligns = map[string]s.Alignment{}
	}
	if name == "" {
		delete(aligns, id)
	} else {
		aligns[id] = widgets.GridAlignValue(name)
	}
	t.Aligns.Set(aligns)
	t.GridRev.Update(func(v int) int { return v + 1 })
	SaveTableLayout(a, t, t.Layout.Peek())
}

// ResetTableLayout puts the table's columns back as they start: every column
// shown, in its place and width, aligned by its type.
func ResetTableLayout(a *core.App, t *wtab.TableState) {
	if t == nil {
		return
	}
	t.Aligns.Set(nil)
	t.Hidden.Set(nil)
	t.Layout.Set(ui.TableLayout{})
	t.GridRev.Update(func(v int) int { return v + 1 })
	SaveTableLayout(a, t, ui.TableLayout{})
}

// ToggleTableColumn hides the column, or shows it again.
func ToggleTableColumn(a *core.App, t *wtab.TableState, id string) {
	if t == nil {
		return
	}
	hidden := append([]string(nil), t.Hidden.Peek()...)
	if slices.Contains(hidden, id) {
		hidden = slices.DeleteFunc(hidden, func(s string) bool { return s == id })
	} else {
		hidden = append(hidden, id)
		if t.ColPick.Peek() == id {
			t.ColPick.Set("")
		}
	}
	t.Hidden.Set(hidden)
	t.GridRev.Update(func(v int) int { return v + 1 })
	SaveTableLayout(a, t, t.Layout.Peek())
}

// ShowAllTableColumns shows every column the user hid.
func ShowAllTableColumns(a *core.App, t *wtab.TableState) {
	if t == nil || len(t.Hidden.Peek()) == 0 {
		return
	}
	t.Hidden.Set(nil)
	t.GridRev.Update(func(v int) int { return v + 1 })
	SaveTableLayout(a, t, t.Layout.Peek())
}

// LocateTableColumn chooses a column and scrolls the grid sideways to show
// it, the way the drawer's rows locate their fields. Only a cell the grid
// built can be revealed, so the cell of a row in view is preferred; the ring
// of cells kept per column outlives the rows that scrolled away.
func LocateTableColumn(a *core.App, t *wtab.TableState, id string) {
	if t == nil || id == "" {
		return
	}
	t.Picked.Clear()
	t.Block.Set(ui.ColumnRange{})
	t.ColPick.Set(id)
	di := wtab.GridColumnIndex(id)
	if di < 0 {
		return
	}
	refs := t.ColumnCells[di]
	first, last := -1, -1
	if t.TableEl != nil {
		first, last = t.TableEl.Rows.Visible()
	}
	var fallback ui.Element
	for i := len(refs) - 1; i >= 0; i-- {
		ref := refs[i]
		if !ref.El.Valid() {
			continue
		}
		if first < 0 || (ref.Row >= first && ref.Row < last) {
			ref.El.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
			return
		}
		if !fallback.Valid() {
			fallback = ref.El
		}
	}
	if fallback.Valid() {
		fallback.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
	}
}

// MoveTableCell starts editing the next (or previous with back) editable cell
// in display order, after Tab committed the current one.
func MoveTableCell(a *core.App, t *wtab.TableState, cell *wtab.TableCell, back bool) {
	if t == nil || cell == nil {
		return
	}
	br := t.Browse.Peek()
	cols, _ := t.VisibleColumns()
	pos := slices.Index(cols, cell.Col-1)
	if br == nil || pos < 0 || len(cols) == 0 {
		return
	}
	rows := len(br.Rows)
	if t.NewRowIndex() >= 0 {
		rows++
	}
	row, col := cell.Row, pos
	for steps := 0; steps < len(cols)*rows; steps++ {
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
		if row < 0 || row >= rows {
			return
		}
		if row < len(br.Rows) && t.Deleted[row] {
			continue
		}
		di := cols[col]
		if di < 0 || di >= len(br.Columns) {
			continue
		}
		var v any
		if row < len(br.Rows) {
			if di >= len(br.Rows[row]) {
				continue
			}
			v = br.Rows[row][di]
		}
		next := t.CellFor(row, di+1, v, br.Columns[di])
		if !next.Editable {
			continue
		}
		t.Picked.Clear()
		t.Picked.Add(row)
		id := "c" + strconv.Itoa(di)
		t.Block.Set(ui.ColumnRange{Cursor: id, Anchor: id})
		BeginCellEdit(a, t, next)
		return
	}
}
