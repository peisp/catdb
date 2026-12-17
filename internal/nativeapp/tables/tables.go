package tables

import (
	"context"
	"fmt"
	"reflect"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/nativeapp/tableview"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// tablesScope is the database / schema name leading the overview's toolbar.
// It keeps to one line and gives way when the name is long.
var tablesScope = s.Of(widgets.Fs(12), s.FontWeight(s.Semibold),
	s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true), s.MaxLines(1),
	s.SingleLine(true), s.MaxWidth(240))

func NewTablesTab(a *core.App, connID, db, schema string) *wtab.WorkspaceTab {
	return OpenTablesAt(a, connID, db, schema)
}

// EnsureOverviewTab returns the connection's pinned table overview, creating
// it first in that connection's tabs when it is absent. It leaves the active
// tab alone unless the connection has none.
func EnsureOverviewTab(a *core.App, connID string) *wtab.WorkspaceTab {
	if a == nil || connID == "" {
		return nil
	}
	for _, tab := range core.TabsForConn(a, connID) {
		if tab.Kind == wtab.TabTables && tab.Tables != nil && tab.Pinned {
			return tab
		}
	}
	a.TabSeq++
	ts := newTablesState(connID, "", "")
	tab := &wtab.WorkspaceTab{
		Kind:   wtab.TabTables,
		Id:     "tab-" + strconv.Itoa(a.TabSeq),
		ConnID: connID,
		Pinned: true,
		Title:  ui.NewSignal(tablesTabTitle("", "")),
		Tables: ts,
	}
	tabs := a.Tabs.Peek()
	at := len(tabs)
	for i, t := range tabs {
		if t.ConnID == connID {
			at = i
			break
		}
	}
	out := make([]*wtab.WorkspaceTab, 0, len(tabs)+1)
	out = append(out, tabs[:at]...)
	out = append(out, tab)
	out = append(out, tabs[at:]...)
	a.Tabs.Set(out)
	if active := core.TabByID(a, a.ActiveTabID.Peek()); active == nil || active.ConnID != connID {
		a.ActiveTabID.Set(tab.Id)
		a.LastTab[connID] = tab.Id
	}
	return tab
}

func newTablesState(connID, db, schema string) *wtab.TablesState {
	ts := &wtab.TablesState{
		ConnID: connID,
		Db:     db,
		Schema: schema,
		Rows: ui.NewSignalFunc[[]dbdriver.TableInfo](nil, func(a, b []dbdriver.TableInfo) bool {
			return reflect.DeepEqual(a, b)
		}),
		Loading:    ui.NewSignal(false),
		Err:        ui.NewSignal(""),
		Filter:     ui.NewSignal(""),
		Chosen:     ui.NewSignal(""),
		Scope:      ui.NewSignal(scopeTitle(db, schema)),
		Picked:     ui.NewSet[string](),
		Cells:      ui.NewSignal(ui.ColumnRange{}),
		Sort:       ui.NewSignal(ui.SortOrder{}),
		DDLOpen:    ui.NewSignal(false),
		Ddl:        ui.NewSignal(""),
		DDLLoading: ui.NewSignal(false),
		DDLErr:     ui.NewSignal(""),
	}
	return ts
}

func tablesTabTitle(db, schema string) string {
	name := db
	if name == "" {
		name = schema
	}
	if name == "" {
		name = locales.TablesTitle()
	}
	return name
}

// scopeTitle names the overview's scope: the database, the schema, or
// "db/schema" when the driver nests one in the other.
func scopeTitle(db, schema string) string {
	if db != "" && schema != "" {
		return db + "/" + schema
	}
	if db != "" {
		return db
	}
	if schema != "" {
		return schema
	}
	return locales.TablesTitle()
}

func loadTables(a *core.App, t *wtab.TablesState) {
	loadTablesScope(a, t, false)
}

func loadTablesScope(a *core.App, t *wtab.TablesState, force bool) {
	if t == nil || a.Deps.Metadata == nil || (!force && t.Loading.Peek()) {
		return
	}
	t.LoadSeq++
	seq := t.LoadSeq
	if t.Db == "" && t.Schema == "" {
		t.Loading.Set(false)
		t.Err.Set("")
		t.Rows.Set(nil)
		t.ClearHiddenChoice()
		return
	}
	t.Loading.Set(true)
	t.Err.Set("")
	connID, db, schema := t.ConnID, t.Db, t.Schema
	meta := a.Deps.Metadata
	go func() {
		rows, err := meta.ListTables(context.Background(), connID, db, schema)
		core.Post(a, func() {
			if t.LoadSeq != seq {
				return
			}
			t.Loading.Set(false)
			if err != nil {
				t.Err.Set(err.Error())
				return
			}
			t.Rows.Set(rows)
			t.ClearHiddenChoice()
		})
	}()
}

// OpenTablesAt opens or focuses the connection's pinned overview on one
// database / schema, loading that scope when it changed.
func OpenTablesAt(a *core.App, connID, db, schema string) *wtab.WorkspaceTab {
	tab := EnsureOverviewTab(a, connID)
	if tab == nil {
		return nil
	}
	ts := tab.Tables
	if ts.Db != db || ts.Schema != schema {
		ts.Db, ts.Schema = db, schema
		tab.Title.Set(tablesTabTitle(db, schema))
		ts.Scope.Set(scopeTitle(db, schema))
		ts.Rows.Set(nil)
		ts.Chosen.Set("")
		ts.Picked.Clear()
		ts.Cells.Set(ui.ColumnRange{})
		ts.DDLOpen.Set(false)
		ts.Ddl.Set("")
		ts.DDLErr.Set("")
		loadTablesScope(a, ts, true)
	}
	core.ActivateTab(a, tab.Id)
	return tab
}

// ReloadTableTabs refreshes every open overview of the same namespace, so a
// rename or drop shows up without reopening the tab.
func ReloadTableTabs(a *core.App, connID, db, schema string) {
	for _, tab := range core.TabsForConn(a, connID) {
		if tab.Kind == wtab.TabTables && tab.Tables != nil && tab.Tables.Db == db && tab.Tables.Schema == schema {
			loadTables(a, tab.Tables)
		}
	}
}

// OpenTablesTab opens (or focuses) the overview of a database / schema.
func OpenTablesTab(a *core.App, n *core.TreeNode) *wtab.WorkspaceTab {
	if n == nil || a.Tree == nil {
		return nil
	}
	return OpenTablesAt(a, a.Tree.ConnID, n.Db, n.Schema)
}

func TablesPane(a *core.App, tab *wtab.WorkspaceTab) {
	t := tab.Tables
	if t == nil {
		return
	}
	ui.Watch(t.Filter.Get, func(_, _ string) { t.ClearHiddenChoice() })
	// The rows chosen are the grid's single choice: the one the toolbar
	// and the DDL panel act on.
	ui.WatchFunc(t.Picked.Keys, func(keys, _ []string) {
		if len(keys) == 0 {
			t.Chosen.Set("")
			return
		}
		t.Chosen.Set(keys[len(keys)-1])
	}, nil)
	ui.Watch(t.Chosen.Get, func(name, _ string) {
		if name == "" {
			t.DDLOpen.Set(false)
			t.Ddl.Set("")
			t.DDLErr.Set("")
			return
		}
		if t.DDLOpen.Peek() {
			loadTablesDDL(a, t)
		}
	})
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(widgets.QueryBar).Children(func() {
			// Scope and table count lead the bar, then the actions on the
			// chosen table. Open, truncate and drop live in the grid's
			// context menu, where a row is already the target.
			ui.Text(func() string { return t.Scope.Get() }).Style(tablesScope).
				Tooltip(func() string { return t.Scope.Get() })
			ui.Text("·").Style(widgets.ViewStatus)
			ui.Text(func() string {
				n := len(t.FilteredTables())
				if n == 1 {
					return locales.TablesCountOne()
				}
				return locales.TablesCount(strconv.Itoa(n))
			}).Style(widgets.ViewStatus)
			ui.Box().Style(s.Width(4))
			ui.Box().Style(widgets.StatusSep)
			ui.Box().Style(s.Width(4))
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.TablesNewTable()).Tooltip(locales.TablesNewTable()).
				Disabled(func() bool { return t.Db == "" && t.Schema == "" }).
				OnClick(func() {
					tbl.NewCreateTableTab(a, t.ConnID, t.Db, t.Schema)
				}).Children(func() {
				ui.Icon(widgets.Icons.Plus).Style(s.Width(14), s.Height(14),
					s.TextColor(widgets.ColorTextPrimary))
			})
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.StructureEdit()).Tooltip(locales.StructureEdit()).
				Disabled(func() bool { return t.Chosen.Get() == "" }).
				OnClick(func() {
					OpenTableStructure(a, t.ConnID, t.Db, t.Schema, t.Chosen.Peek())
				}).Children(func() {
				ui.Icon(widgets.Icons.TableProperties).Style(s.Width(14), s.Height(14),
					s.TextColor(widgets.ColorTextPrimary))
			})
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.TableRename()).Tooltip(locales.TableRename()).
				Disabled(func() bool { return t.Chosen.Get() == "" }).
				OnClick(func() {
					tbl.AskRenameTableAt(a, t.ConnID, t.Db, t.Schema, t.Chosen.Peek())
				}).Children(func() {
				ui.Icon(widgets.Icons.PencilLine).Style(s.Width(14), s.Height(14),
					s.TextColor(widgets.ColorTextPrimary))
			})
			ui.Box().Style(widgets.IconButton, s.Background(func() s.Color {
				if t.DDLOpen.Get() {
					return widgets.ColorAccentSoft
				}
				return s.Transparent
			})).Role(ui.RoleButton).Focusable().
				Label(locales.StructureDdl()).Tooltip(locales.StructureDdl()).
				Disabled(func() bool { return t.Chosen.Get() == "" }).
				OnClick(func() { toggleTablesDDL(a, t) }).Children(func() {
				ui.Icon(widgets.Icons.Code).Style(s.Width(14), s.Height(14),
					s.TextColor(func() s.Color {
						if t.DDLOpen.Get() {
							return widgets.ColorAccent
						}
						return widgets.ColorTextPrimary
					}))
			})
			ui.Box().Style(s.Grow(1))
			search := widgets.SearchField(t.Filter, locales.TablesFilter(), locales.TablesFilter(), s.Width(180))
			search.Style(widgets.Fs(12))
			search.OnKey(func(e ui.KeyEvent) bool {
				if e.Key == ui.KeyEscape && t.Filter.Peek() != "" {
					t.Filter.Set("")
					return true
				}
				return false
			})
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.ObjectTreeRefreshTree()).Tooltip(locales.ObjectTreeRefreshTree()).
				Disabled(func() bool { return t.Loading.Get() }).
				OnClick(func() { loadTables(a, t) }).Children(func() {
				ui.Icon(widgets.Icons.Refresh).Style(s.Width(14), s.Height(14))
			})
		})
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Show(func() bool { return t.Loading.Get() }, func() {
					ui.Column().Style(widgets.ResultHintBox).Children(func() {
						ui.Spinner().Style(s.Width(16), s.Height(16))
						ui.Text(locales.ObjectTreeLoading()).Style(widgets.ResultHint)
					})
				}, func() {})
				ui.Show(func() bool { return !t.Loading.Get() && t.Err.Get() != "" }, func() {
					ui.Column().Style(widgets.ResultHintBox).Children(func() {
						ui.Text(func() string { return locales.TablesFailed(t.Err.Get()) }).Style(widgets.ResultError).Selectable()
						ui.Button(locales.SidebarRetry()).OnClick(func() { loadTables(a, t) })
					})
				}, func() {})
				ui.Show(func() bool {
					return !t.Loading.Get() && t.Err.Get() == "" && len(t.FilteredTables()) == 0
				}, func() {
					ui.Column().Style(widgets.ResultHintBox).Children(func() {
						ui.Text(locales.TablesEmpty()).Style(widgets.ResultHint)
					})
				}, func() {})
				ui.Show(func() bool {
					return !t.Loading.Get() && t.Err.Get() == "" && len(t.FilteredTables()) > 0
				}, func() {
					tablesGrid(a, t)
				}, func() {})
			})
			ui.Show(func() bool { return t.DDLOpen.Get() && t.Chosen.Get() != "" }, func() {
				tableview.DDLSidePanel(a, t.Ddl, t.DDLLoading, t.DDLErr, func() { loadTablesDDL(a, t) },
					func() { t.DDLOpen.Set(false) })
			}, func() {})
		})
	})
}

// toggleTablesDDL opens or closes the DDL panel for the chosen table.
func toggleTablesDDL(a *core.App, t *wtab.TablesState) {
	if t == nil || t.Chosen.Peek() == "" {
		return
	}
	if t.DDLOpen.Peek() {
		t.DDLOpen.Set(false)
		return
	}
	t.DDLOpen.Set(true)
	loadTablesDDL(a, t)
}

// loadTablesDDL reads the chosen table's CREATE statement.
func loadTablesDDL(a *core.App, t *wtab.TablesState) {
	if t == nil || a.Deps.Metadata == nil || t.Chosen.Peek() == "" {
		return
	}
	name := t.Chosen.Peek()
	meta, connID, db, schema := a.Deps.Metadata, t.ConnID, t.Db, t.Schema
	t.DDLLoading.Set(true)
	t.DDLErr.Set("")
	go func() {
		ddl, err := meta.GetCreateTable(context.Background(), connID, db, schema, name)
		core.Post(a, func() {
			if t.Chosen.Peek() != name {
				return
			}
			t.DDLLoading.Set(false)
			if err != nil {
				t.DDLErr.Set(err.Error())
				t.Ddl.Set("")
				return
			}
			t.Ddl.Set(ddl)
		})
	}()
}

// overviewRow is one table of the overview, with the row number the grid
// shows.
type overviewRow struct {
	index int
	info  dbdriver.TableInfo
}

func tablesGrid(a *core.App, t *wtab.TablesState) {
	cols := []widgets.GridColumn{
		{Table: ui.TableColumn{ID: "name", Width: 220, MinWidth: 100, Align: s.Start},
			Meta: dbdriver.ColumnMeta{Name: locales.TablesName(), NativeType: "varchar", LogicalType: dbdriver.TypeString}},
		{Table: ui.TableColumn{ID: "engine", Width: 100, Align: s.Start},
			Meta: dbdriver.ColumnMeta{Name: locales.TablesEngine(), NativeType: "varchar", LogicalType: dbdriver.TypeString}},
		{Table: ui.TableColumn{ID: "collation", Width: 150, MinWidth: 80, Align: s.Start},
			Meta: dbdriver.ColumnMeta{Name: locales.StructureCollation(), NativeType: "varchar", LogicalType: dbdriver.TypeString}},
		{Table: ui.TableColumn{ID: "rows", Width: 90, Align: s.End},
			Meta: dbdriver.ColumnMeta{Name: locales.TablesRows(), NativeType: "bigint", LogicalType: dbdriver.TypeBigInt}},
		{Table: ui.TableColumn{ID: "size", Width: 110, Align: s.End},
			Meta: dbdriver.ColumnMeta{Name: locales.TablesSize(), NativeType: "bigint", LogicalType: dbdriver.TypeBigInt}},
		{Table: ui.TableColumn{ID: "comment", Width: 240, MinWidth: 80, Align: s.Start},
			Meta: dbdriver.ColumnMeta{Name: locales.TablesComment(), NativeType: "text", LogicalType: dbdriver.TypeText}},
		{Table: ui.TableColumn{ID: "created", Width: 160, MinWidth: 80, Align: s.Start},
			Meta: dbdriver.ColumnMeta{Name: locales.TablesCreated(), NativeType: "datetime", LogicalType: dbdriver.TypeDateTime}},
		{Table: ui.TableColumn{ID: "updated", Width: 160, MinWidth: 80, Align: s.Start},
			Meta: dbdriver.ColumnMeta{Name: locales.TablesUpdated(), NativeType: "datetime", LogicalType: dbdriver.TypeDateTime}},
	}
	sortState := widgets.GridSort{
		Order: func(id string) (int, bool) {
			o := t.Sort.Peek()
			if o.Column == id {
				return 1, o.Descending
			}
			return 0, false
		},
		Total: func() int {
			if t.Sort.Peek().Column == "" {
				return 0
			}
			return 1
		},
		Choose: func(id string, desc, _ bool) {
			t.Sort.Set(ui.SortOrder{Column: id, Descending: desc})
		},
		Clear: func() { t.Sort.Set(ui.SortOrder{}) },
	}
	rows := ui.NewMemoFunc(func() []overviewRow {
		tables := t.SortedTables()
		out := make([]overviewRow, len(tables))
		for i, info := range tables {
			out[i] = overviewRow{index: i, info: info}
		}
		return out
	}, nil)
	widgets.GridView(rows, widgets.GridSpec[overviewRow, string]{
		Key:     func(r overviewRow) string { return r.info.Name },
		Columns: cols,
		Cell: func(r overviewRow, col int, _ ui.Element) {
			if col == 0 {
				ui.Text(strconv.Itoa(r.index + 1)).Style(widgets.GridRowNum)
				return
			}
			info := r.info
			switch col - 1 {
			case 0:
				ui.Text(info.Name).Style(widgets.GridCell)
			case 1:
				ui.Text(info.Options["engine"]).Style(widgets.GridCell)
			case 2:
				ui.Text(info.Options["collation"]).Style(widgets.GridCell)
			case 3:
				ui.Text(strconv.FormatInt(info.Rows, 10)).Style(widgets.GridCell)
			case 4:
				ui.Text(formatBytes(info.DataLength)).Style(widgets.GridCell)
			case 5:
				ui.Text(info.Comment).Style(widgets.GridCell)
			case 6:
				ui.Text(info.CreateTime).Style(widgets.GridCell)
			case 7:
				ui.Text(info.UpdateTime).Style(widgets.GridCell)
			}
		},
		Picked: t.Picked,
		Cells:  t.Cells,
		Sort:   &sortState,
	}).Sort(t.Sort).
		MenuKeepsSelection().
		OnActivate(func(r overviewRow) {
			tbl.OpenTableTabAt(a, t.ConnID, t.Db, t.Schema, r.info.Name, false)
		}).
		CellMenu(func(m *ui.Menu, r overviewRow, col int) {
			m.Item(locales.CtxOpen()).OnClick(func() {
				tbl.OpenTableTabAt(a, t.ConnID, t.Db, t.Schema, r.info.Name, false)
			})
			m.Item(locales.StructureEdit()).OnClick(func() {
				OpenTableStructure(a, t.ConnID, t.Db, t.Schema, r.info.Name)
			})
			m.Separator()
			m.Item(locales.TableRename()).OnClick(func() {
				tbl.AskRenameTableAt(a, t.ConnID, t.Db, t.Schema, r.info.Name)
			})
			m.Item(locales.TableTruncate()).OnClick(func() {
				tbl.AskTruncateTableAt(a, t.ConnID, t.Db, t.Schema, r.info.Name)
			})
			m.Item(locales.TableDrop()).Danger().OnClick(func() {
				tbl.AskDropTableAt(a, t.ConnID, t.Db, t.Schema, r.info.Name)
			})
			m.Separator()
			m.Item(locales.CtxTreeCopyName()).OnClick(func() { ui.Current().Clipboard().SetText(r.info.Name) })
		}).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
}

func formatBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(units)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	if f < 10 {
		return fmt.Sprintf("%.1f %s", f, units[i])
	}
	return fmt.Sprintf("%.0f %s", f, units[i])
}

// OpenTableStructure opens (or focuses) a table's structure tab.
func OpenTableStructure(a *core.App, connID, db, schema, table string) {
	tbl.OpenStructureTabAt(a, connID, db, schema, table, false)
}
