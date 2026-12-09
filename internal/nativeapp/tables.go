package nativeapp

import (
	"context"
	"fmt"
	"reflect"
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
		loading: ui.NewSignal(false),
		err:     ui.NewSignal(""),
		filter:  ui.NewSignal(""),
		chosen:  ui.NewSignal(""),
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
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(queryBar).Children(func() {
			ui.TextInput(t.filter).Placeholder(bridge.Tr("tables.filter")).
				Style(s.Width(260), s.Height(24), s.FontSize(12))
			ui.Show(func() bool { return t.chosen.Get() != "" }, func() {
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
	})
}

func (a *App) tablesGrid(t *tablesState) {
	cols := []ui.TableColumn{
		{Title: bridge.Tr("tables.name"), ID: "name", Width: 220, MinWidth: 100},
		{Title: bridge.Tr("tables.engine"), ID: "engine", Width: 100},
		{Title: bridge.Tr("tables.rows"), ID: "rows", Width: 90, Align: s.End},
		{Title: bridge.Tr("tables.size"), ID: "size", Width: 110, Align: s.End},
		{Title: bridge.Tr("tables.comment"), ID: "comment", Width: 240, MinWidth: 80},
		{Title: bridge.Tr("tables.created"), ID: "created", Width: 160, MinWidth: 80},
		{Title: bridge.Tr("tables.updated"), ID: "updated", Width: 160, MinWidth: 80},
	}
	ui.Table(t.filteredTables, func(r dbdriver.TableInfo) string { return r.Name }, cols, func(r dbdriver.TableInfo, col int) {
		switch col {
		case 0:
			ui.Text(r.Name).Style(gridCell)
		case 1:
			ui.Text(r.Options["engine"]).Style(gridCell)
		case 2:
			ui.Text(strconv.FormatInt(r.Rows, 10)).Style(gridCell)
		case 3:
			ui.Text(formatBytes(r.DataLength)).Style(gridCell)
		case 4:
			ui.Text(r.Comment).Style(gridCell)
		case 5:
			ui.Text(r.CreateTime).Style(gridCell)
		case 6:
			ui.Text(r.UpdateTime).Style(gridCell)
		}
	}).RowHeight(24).
		Select(t.chosen).
		OnActivate(func(r dbdriver.TableInfo) {
			a.openTableTabAt(t.connID, t.db, t.schema, r.Name, false)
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
