package nativeapp

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
)

// tablesState is a database's table overview tab.
type tablesState struct {
	connID  string
	db      string
	schema  string
	rows    *ui.Signal[[]dbdriver.TableInfo]
	loading *ui.Signal[bool]
	err     *ui.Signal[string]
	filter  *ui.Signal[string]
	chosen  *ui.Signal[string]
	sort    *ui.Signal[ui.SortOrder]

	ddlOpen    *ui.Signal[bool]
	ddl        *ui.Signal[string]
	ddlLoading *ui.Signal[bool]
	ddlErr     *ui.Signal[string]
}

func (a *App) newTablesTab(connID, db, schema string) *workspaceTab {
	a.tabSeq++
	ts := &tablesState{
		connID: connID,
		db:     db,
		schema: schema,
		rows: ui.NewSignalFunc[[]dbdriver.TableInfo](nil, func(a, b []dbdriver.TableInfo) bool {
			return reflect.DeepEqual(a, b)
		}),
		loading:    ui.NewSignal(false),
		err:        ui.NewSignal(""),
		filter:     ui.NewSignal(""),
		chosen:     ui.NewSignal(""),
		sort:       ui.NewSignal(ui.SortOrder{}),
		ddlOpen:    ui.NewSignal(false),
		ddl:        ui.NewSignal(""),
		ddlLoading: ui.NewSignal(false),
		ddlErr:     ui.NewSignal(""),
	}
	name := db
	if name == "" {
		name = schema
	}
	tab := &workspaceTab{
		kind:   tabTables,
		id:     "tab-" + strconv.Itoa(a.tabSeq),
		connID: connID,
		title:  ui.NewSignal(name + " · " + bridge.Tr("tables.title")),
		tables: ts,
	}
	a.tabs.Set(append(append([]*workspaceTab(nil), a.tabs.Peek()...), tab))
	a.activateTab(tab.id)
	a.loadTables(ts)
	return tab
}

func (a *App) loadTables(t *tablesState) {
	if t == nil || a.deps.Metadata == nil || t.loading.Peek() {
		return
	}
	t.loading.Set(true)
	t.err.Set("")
	connID, db, schema := t.connID, t.db, t.schema
	meta := a.deps.Metadata
	go func() {
		rows, err := meta.ListTables(context.Background(), connID, db, schema)
		a.post(func() {
			t.loading.Set(false)
			if err != nil {
				t.err.Set(err.Error())
				return
			}
			t.rows.Set(rows)
			t.clearHiddenChoice()
		})
	}()
}

// reloadTableTabs refreshes every open overview of the same namespace, so a
// rename or drop shows up without reopening the tab.
func (a *App) reloadTableTabs(connID, db, schema string) {
	for _, tab := range a.tabsForConn(connID) {
		if tab.kind == tabTables && tab.tables != nil && tab.tables.db == db && tab.tables.schema == schema {
			a.loadTables(tab.tables)
		}
	}
}

// filteredTables is the client-side name filter.
func (t *tablesState) filteredTables() []dbdriver.TableInfo {
	rows := t.rows.Get()
	q := strings.ToLower(strings.TrimSpace(t.filter.Get()))
	if q == "" {
		return rows
	}
	out := make([]dbdriver.TableInfo, 0, len(rows))
	for _, r := range rows {
		if strings.Contains(strings.ToLower(r.Name), q) {
			out = append(out, r)
		}
	}
	return out
}

// sortedTables is filteredTables ordered by the header clicked; numbers sort
// as numbers, everything else as text.
func (t *tablesState) sortedTables() []dbdriver.TableInfo {
	rows := append([]dbdriver.TableInfo(nil), t.filteredTables()...)
	order := t.sort.Get()
	if order.Column == "" {
		return rows
	}
	key := func(r dbdriver.TableInfo) string {
		switch order.Column {
		case "name":
			return r.Name
		case "engine":
			return r.Options["engine"]
		case "collation":
			return r.Options["collation"]
		case "comment":
			return r.Comment
		case "created":
			return r.CreateTime
		case "updated":
			return r.UpdateTime
		}
		return ""
	}
	compare := func(a, b dbdriver.TableInfo) int {
		switch order.Column {
		case "rows":
			return cmp.Compare(a.Rows, b.Rows)
		case "size":
			return cmp.Compare(a.DataLength, b.DataLength)
		default:
			return strings.Compare(strings.ToLower(key(a)), strings.ToLower(key(b)))
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if order.Descending {
			return compare(rows[i], rows[j]) > 0
		}
		return compare(rows[i], rows[j]) < 0
	})
	return rows
}

// clearHiddenChoice drops the selection when the filter hides it, so the
// toolbar never acts on a table the user cannot see.
func (t *tablesState) clearHiddenChoice() {
	name := t.chosen.Get()
	if name == "" {
		return
	}
	for _, r := range t.filteredTables() {
		if r.Name == name {
			return
		}
	}
	t.chosen.Set("")
}

// openTablesTab opens (or focuses) the overview of a database / schema.
func (a *App) openTablesTab(n *treeNode) *workspaceTab {
	if n == nil || a.tree == nil {
		return nil
	}
	connID := a.tree.connID
	for _, tab := range a.tabsForConn(connID) {
		if tab.kind != tabTables || tab.tables == nil {
			continue
		}
		if tab.tables.db == n.db && tab.tables.schema == n.schema {
			a.activateTab(tab.id)
			return tab
		}
	}
	return a.newTablesTab(connID, n.db, n.schema)
}

func (a *App) tablesPane(tab *workspaceTab) {
	t := tab.tables
	if t == nil {
		return
	}
	ui.Watch(t.filter.Get, func(_, _ string) { t.clearHiddenChoice() })
	ui.Watch(t.chosen.Get, func(name, _ string) {
		if name == "" {
			t.ddlOpen.Set(false)
			t.ddl.Set("")
			t.ddlErr.Set("")
			return
		}
		if t.ddlOpen.Peek() {
			a.loadTablesDDL(t)
		}
	})
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(queryBar).Children(func() {
			a.viewButton(bridge.Tr("tables.newTable"), func() {
				a.newCreateTableTab(t.connID, t.db, t.schema)
			})
			ui.Show(func() bool { return t.chosen.Get() != "" }, func() {
				a.viewButton(bridge.Tr("ctx.open"), func() {
					a.openTableTabAt(t.connID, t.db, t.schema, t.chosen.Peek(), false)
				})
				a.viewButton(bridge.Tr("structure.edit"), func() {
					a.openTableStructure(t.connID, t.db, t.schema, t.chosen.Peek())
				})
				a.viewButton(bridge.Tr("table.rename"), func() {
					a.askRenameTableAt(t.connID, t.db, t.schema, t.chosen.Peek())
				})
				a.viewButton(bridge.Tr("table.truncate"), func() {
					a.askTruncateTableAt(t.connID, t.db, t.schema, t.chosen.Peek())
				})
				a.viewButton(bridge.Tr("table.drop"), func() {
					a.askDropTableAt(t.connID, t.db, t.schema, t.chosen.Peek())
				})
			}, func() {})
			ui.Box().Style(viewBtn).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("structure.ddl")).Tooltip(bridge.Tr("structure.ddl")).
				Disabled(func() bool { return t.chosen.Get() == "" }).
				Style(s.Background(func() s.Color {
					if t.ddlOpen.Get() {
						return colorAccentSoft
					}
					return s.Transparent
				})).
				OnClick(func() { a.toggleTablesDDL(t) }).Children(func() {
				ui.Text("DDL").Style(s.NoWrap(true))
			})
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("objectTree.refreshTree")).Tooltip(bridge.Tr("objectTree.refreshTree")).
				Disabled(func() bool { return t.loading.Get() }).
				OnClick(func() { a.loadTables(t) }).Children(func() {
				ui.Icon(icons.refresh).Style(s.Width(14), s.Height(14))
			})
			ui.Box().Style(s.Grow(1))
			ui.Text(func() string {
				n := len(t.filteredTables())
				if n == 1 {
					return bridge.Tr("tables.countOne")
				}
				return tr("tables.count", "n", strconv.Itoa(n))
			}).Style(viewStatus)
		})
		ui.Row().Style(filterBar).Children(func() {
			ui.Text(bridge.Tr("tables.filterLabel")).Style(filterLabel)
			ui.TextInput(t.filter).Placeholder(bridge.Tr("tables.filter")).
				Label(bridge.Tr("tables.filter")).Style(s.Grow(1), s.Height(24), fs(12))
			ui.Box().Style(iconButton, s.Width(18), s.Height(18), s.Radius(3)).
				Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("tables.clearFilter")).Tooltip(bridge.Tr("tables.clearFilter")).
				Disabled(func() bool { return t.filter.Get() == "" }).
				OnClick(func() { t.filter.Set("") }).Children(func() {
				ui.Icon(icons.close).Style(s.Width(9), s.Height(9))
			})
		})
		ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
			ui.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
				ui.Show(func() bool { return t.loading.Get() }, func() {
					ui.Column().Style(resultHintBox).Children(func() {
						ui.Spinner().Style(s.Width(16), s.Height(16))
						ui.Text(bridge.Tr("objectTree.loading")).Style(resultHint)
					})
				}, func() {})
				ui.Show(func() bool { return !t.loading.Get() && t.err.Get() != "" }, func() {
					ui.Column().Style(resultHintBox).Children(func() {
						ui.Text(func() string { return tr("tables.failed", "error", t.err.Get()) }).Style(resultError).Selectable()
						ui.Button(bridge.Tr("sidebar.retry")).OnClick(func() { a.loadTables(t) })
					})
				}, func() {})
				ui.Show(func() bool {
					return !t.loading.Get() && t.err.Get() == "" && len(t.filteredTables()) == 0
				}, func() {
					ui.Column().Style(resultHintBox).Children(func() {
						ui.Text(bridge.Tr("tables.empty")).Style(resultHint)
					})
				}, func() {})
				ui.Show(func() bool {
					return !t.loading.Get() && t.err.Get() == "" && len(t.filteredTables()) > 0
				}, func() {
					a.tablesGrid(t)
				}, func() {})
			})
			ui.Show(func() bool { return t.ddlOpen.Get() && t.chosen.Get() != "" }, func() {
				a.ddlSidePanel(t.ddl, t.ddlLoading, t.ddlErr, func() { a.loadTablesDDL(t) },
					func() { t.ddlOpen.Set(false) })
			}, func() {})
		})
	})
}

// toggleTablesDDL opens or closes the DDL panel for the chosen table.
func (a *App) toggleTablesDDL(t *tablesState) {
	if t == nil || t.chosen.Peek() == "" {
		return
	}
	if t.ddlOpen.Peek() {
		t.ddlOpen.Set(false)
		return
	}
	t.ddlOpen.Set(true)
	a.loadTablesDDL(t)
}

// loadTablesDDL reads the chosen table's CREATE statement.
func (a *App) loadTablesDDL(t *tablesState) {
	if t == nil || a.deps.Metadata == nil || t.chosen.Peek() == "" {
		return
	}
	name := t.chosen.Peek()
	meta, connID, db, schema := a.deps.Metadata, t.connID, t.db, t.schema
	t.ddlLoading.Set(true)
	t.ddlErr.Set("")
	go func() {
		ddl, err := meta.GetCreateTable(context.Background(), connID, db, schema, name)
		a.post(func() {
			if t.chosen.Peek() != name {
				return
			}
			t.ddlLoading.Set(false)
			if err != nil {
				t.ddlErr.Set(err.Error())
				t.ddl.Set("")
				return
			}
			t.ddl.Set(ddl)
		})
	}()
}

func (a *App) tablesGrid(t *tablesState) {
	cols := []ui.TableColumn{
		{Title: bridge.Tr("tables.name"), ID: "name", Width: 220, MinWidth: 100, Sortable: true},
		{Title: bridge.Tr("tables.engine"), ID: "engine", Width: 100, Sortable: true},
		{Title: bridge.Tr("structure.collation"), ID: "collation", Width: 150, MinWidth: 80, Sortable: true},
		{Title: bridge.Tr("tables.rows"), ID: "rows", Width: 90, Align: s.End, Sortable: true},
		{Title: bridge.Tr("tables.size"), ID: "size", Width: 110, Align: s.End, Sortable: true},
		{Title: bridge.Tr("tables.comment"), ID: "comment", Width: 240, MinWidth: 80, Sortable: true},
		{Title: bridge.Tr("tables.created"), ID: "created", Width: 160, MinWidth: 80, Sortable: true},
		{Title: bridge.Tr("tables.updated"), ID: "updated", Width: 160, MinWidth: 80, Sortable: true},
	}
	ui.Table(func() []dbdriver.TableInfo { return t.sortedTables() },
		func(r dbdriver.TableInfo) string { return r.Name }, cols, func(r dbdriver.TableInfo, col int) {
			align := s.Start
			if col == 3 || col == 4 {
				align = s.End
			}
			frame := ui.Box().Style(gridCellFrame(align))
			frame.Children(func() {
				switch col {
				case 0:
					ui.Text(r.Name).Style(gridCell)
				case 1:
					ui.Text(r.Options["engine"]).Style(gridCell)
				case 2:
					ui.Text(r.Options["collation"]).Style(gridCell)
				case 3:
					ui.Text(strconv.FormatInt(r.Rows, 10)).Style(gridCell)
				case 4:
					ui.Text(formatBytes(r.DataLength)).Style(gridCell)
				case 5:
					ui.Text(r.Comment).Style(gridCell)
				case 6:
					ui.Text(r.CreateTime).Style(gridCell)
				case 7:
					ui.Text(r.UpdateTime).Style(gridCell)
				}
			})
		}).RowHeight(24).
		Sort(t.sort).
		Select(t.chosen).
		CellsStyle(ui.CellsStyle{
			Row:    colorSelectionRow,
			Stripe: gridStripe,
		}).
		OnActivate(func(r dbdriver.TableInfo) {
			a.openTableTabAt(t.connID, t.db, t.schema, r.Name, false)
		}).
		CellMenu(func(m *ui.Menu, r dbdriver.TableInfo, col int) {
			t.chosen.Set(r.Name)
			m.Item(bridge.Tr("ctx.open")).OnClick(func() {
				a.openTableTabAt(t.connID, t.db, t.schema, r.Name, false)
			})
			m.Item(bridge.Tr("structure.edit")).OnClick(func() {
				a.openTableStructure(t.connID, t.db, t.schema, r.Name)
			})
			m.Separator()
			m.Item(bridge.Tr("table.rename")).OnClick(func() {
				a.askRenameTableAt(t.connID, t.db, t.schema, r.Name)
			})
			m.Item(bridge.Tr("table.truncate")).OnClick(func() {
				a.askTruncateTableAt(t.connID, t.db, t.schema, r.Name)
			})
			m.Item(bridge.Tr("table.drop")).Danger().OnClick(func() {
				a.askDropTableAt(t.connID, t.db, t.schema, r.Name)
			})
			m.Separator()
			m.Item(bridge.Tr("ctx.tree.copyName")).OnClick(func() { bridge.SetClipboardText(r.Name) })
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

// openTableStructure opens a table's tab in structure mode.
func (a *App) openTableStructure(connID, db, schema, table string) {
	t := a.tableTabState(connID, db, schema, table)
	if t == nil {
		return
	}
	t.mode.Set(1)
	a.ensureStructure(t)
}
