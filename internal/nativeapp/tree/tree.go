package tree

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/conneditor"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	tbl "catdb/internal/nativeapp/table"
	dbtables "catdb/internal/nativeapp/tables"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/storage"
	"catdb/locales"
)

func NewTreeState() *core.TreeState {
	return &core.TreeState{
		Open:         ui.NewSet[string](),
		Sel:          ui.NewSignal(""),
		Roots:        ui.NewSignalFunc[[]*core.TreeNode](nil, core.EqualSlices[*core.TreeNode]),
		Version:      ui.NewSignal(0),
		Loading:      ui.NewSignal(false),
		LoadedRoots:  ui.NewSignal(false),
		Err:          ui.NewSignal(""),
		Filter:       ui.NewSignal(""),
		FilterOpen:   ui.NewSignal(false),
		OnlyDBs:      ui.NewSignalFunc[[]string](nil, core.EqualSlices[string]),
		DBFilterOpen: ui.NewSignal(false),
		LoadingKeys:  map[string]bool{},
	}
}

// --- loading -----------------------------------------------------------------

// EnsureTree prepares the tree for connID when it becomes the live selection.
func EnsureTree(a *core.App, connID string) {
	conn, ok := a.M.Lookup(connID)
	if !ok || a.Deps.Metadata == nil {
		return
	}
	if a.Tree.ConnID == connID {
		return
	}
	a.Tree.Reset(connID, conn.Driver)
	LoadTreeDatabases(a, connID)
	LoadTreeRoots(a)
}

// ClearTree empties the tree when no live connection is selected.
func ClearTree(a *core.App) {
	if a.Tree.ConnID != "" {
		a.Tree.Reset("", "")
	}
}

// RefreshTree reloads the roots, keeping the connection.
func RefreshTree(a *core.App) {
	if a.Tree.ConnID == "" {
		return
	}
	connID, driver := a.Tree.ConnID, a.Tree.Driver
	only := slices.Clone(a.Tree.OnlyDBs.Peek())
	a.Tree.Reset(connID, driver)
	a.Tree.OnlyDBs.Set(only)
	LoadTreeRoots(a)
}

// LoadTreeRoots fetches the databases of the connection.
func LoadTreeRoots(a *core.App) {
	t := a.Tree
	if t.ConnID == "" || t.Loading.Peek() {
		return
	}
	t.Loading.Set(true)
	t.LoadedRoots.Set(false)
	t.Err.Set("")
	id, generation := t.ConnID, t.Generation
	meta := a.Deps.Metadata
	go func() {
		dbs, err := meta.ListDatabases(context.Background(), id)
		core.Post(a, func() {
			if a.Tree != t || t.ConnID != id || t.Generation != generation {
				return
			}
			t.Loading.Set(false)
			t.LoadedRoots.Set(true)
			if err != nil {
				t.Err.Set(err.Error())
				return
			}
			t.Roots.Set(BuildRoots(a, dbs))
			t.Version.Update(func(v int) int { return v + 1 })
		})
	}()
}

// BuildRoots makes the database nodes. Drivers without a schema level get
// their category groups up front; schema-level drivers load them on expand.
func BuildRoots(a *core.App, dbs []string) []*core.TreeNode {
	t := a.Tree
	caps := a.Drivers[t.Driver].Capabilities
	nodes := make([]*core.TreeNode, 0, len(dbs))
	for _, db := range dbs {
		n := &core.TreeNode{Key: "db:" + db, Kind: core.TreeDatabase, Label: db, Db: db}
		if !caps.Schemas {
			n.Kids = groupNodes(db, "", caps.Views)
			n.Loaded = true
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// groupNodes makes the Tables/Views/Queries category rows of a scope.
func groupNodes(db, schema string, views bool) []*core.TreeNode {
	scope := db
	if schema != "" {
		scope = db + "/" + schema
	}
	newGroup := func(key string, kind core.TreeKind, label string) *core.TreeNode {
		return &core.TreeNode{Key: key, Kind: kind, Label: label, Db: db, Schema: schema, Count: ui.NewSignal(0)}
	}
	out := []*core.TreeNode{
		newGroup("grp:tb:"+scope, core.TreeTables, locales.ObjectTreeTables()),
	}
	if views {
		out = append(out, newGroup("grp:vw:"+scope, core.TreeViews, locales.ObjectTreeViews()))
	}
	out = append(out, newGroup("grp:q:"+scope, core.TreeQueries, locales.ObjectTreeQueries()))
	return out
}

// loadExpanded starts the loads that the currently open nodes need. It runs
// from a view Effect, so it only reads.
func loadExpanded(a *core.App) {
	t := a.Tree
	if t == nil || t.ConnID == "" {
		return
	}
	for _, key := range t.Open.PeekKeys() {
		if t.LoadingKeys[key] {
			continue
		}
		n := t.Find(key)
		if n == nil || n.Loaded || !n.Loadable() {
			continue
		}
		LoadNode(a, n)
	}
}

// LoadNode fetches one node's children off the main thread.
func LoadNode(a *core.App, n *core.TreeNode) {
	t := a.Tree
	t.LoadingKeys[n.Key] = true
	id, driver, generation := t.ConnID, t.Driver, t.Generation
	// Draw the branch's loading row before the read, which may be slow.
	core.Post(a, func() {
		if a.Tree == t && t.ConnID == id && t.Generation == generation {
			t.Version.Update(func(v int) int { return v + 1 })
		}
	})
	db, schema := n.Db, n.Schema
	kind := n.Kind
	meta, saved := a.Deps.Metadata, a.Deps.SavedQueries
	views := a.Drivers[driver].Capabilities.Views

	go func() {
		var kids []*core.TreeNode
		var err error
		switch kind {
		case core.TreeDatabase:
			var schemas []string
			schemas, err = meta.ListSchemas(context.Background(), id, db)
			if err == nil {
				for _, sc := range schemas {
					kids = append(kids, &core.TreeNode{
						Key: "sc:" + db + "/" + sc, Kind: core.TreeSchema, Label: sc, Db: db, Schema: sc,
						Kids: groupNodes(db, sc, views), Loaded: true,
					})
				}
			}
		case core.TreeTables:
			var tables []dbdriver.TableInfo
			tables, err = meta.ListTables(context.Background(), id, db, schema)
			if err == nil {
				for _, tb := range tables {
					kids = append(kids, &core.TreeNode{
						Key: "tb:" + core.NodeScope(db, schema) + "/" + tb.Name, Kind: core.TreeTable,
						Label: tb.Name, Db: db, Schema: schema, Table: tb.Name,
					})
				}
			}
		case core.TreeViews:
			var viewsList []dbdriver.ViewInfo
			viewsList, err = meta.ListViews(context.Background(), id, db, schema)
			if err == nil {
				for _, v := range viewsList {
					kids = append(kids, &core.TreeNode{
						Key: "vw:" + core.NodeScope(db, schema) + "/" + v.Name, Kind: core.TreeView,
						Label: v.Name, Db: db, Schema: schema, Table: v.Name,
					})
				}
			}
		case core.TreeTable, core.TreeView:
			var columns []dbdriver.ColumnMeta
			columns, err = meta.ListColumns(context.Background(), id, db, schema, n.Table)
			if err == nil {
				for _, c := range columns {
					kids = append(kids, &core.TreeNode{
						Key:  "col:" + core.NodeScope(db, schema) + "/" + n.Table + "." + c.Name,
						Kind: core.TreeColumn, Label: c.Name, Db: db, Schema: schema, Table: n.Table,
						Column: c,
					})
				}
			}
		case core.TreeQueries:
			if saved == nil {
				break
			}
			var queries []storage.SavedQuery
			queries, err = saved.List(context.Background(), id, db, schema)
			if err == nil {
				for _, q := range queries {
					kids = append(kids, &core.TreeNode{
						Key: "q:" + q.ID, Kind: core.TreeQuery, Label: q.Name, Db: db, Schema: schema,
						Table: q.ID, QueryID: q.ID, Sql: q.SQLText,
					})
				}
			}
		}
		core.Post(a, func() {
			if a.Tree != t || t.ConnID != id || t.Generation != generation {
				return
			}
			delete(t.LoadingKeys, n.Key)
			if err != nil {
				// A failed branch must not blank the whole tree.
				core.ToastError(a, locales.ObjectTreeLoadFailed(err.Error()))
				return
			}
			if n.Count != nil {
				n.Count.Set(len(kids))
			}
			if len(kids) == 0 {
				kids = []*core.TreeNode{{Key: "empty:" + n.Key, Kind: core.TreeEmpty, Label: locales.ObjectTreeEmpty()}}
			}
			n.Kids = kids
			n.Loaded = true
			t.Version.Update(func(v int) int { return v + 1 })
		})
	}()
}

// ReloadNode drops a node's children so the open Effect loads them again.
func ReloadNode(a *core.App, n *core.TreeNode) {
	delete(a.Tree.LoadingKeys, n.Key)
	n.Loaded = false
	n.Kids = nil
	if n.Count != nil {
		n.Count.Set(0)
	}
	a.Tree.Version.Update(func(v int) int { return v + 1 })
	loadExpanded(a)
}

// activateTree opens categories and databases, and leaves objects selected.
func activateTree(a *core.App, n *core.TreeNode) {
	switch n.Kind {
	case core.TreeDatabase, core.TreeSchema, core.TreeTables, core.TreeViews, core.TreeQueries:
		a.Tree.Open.Toggle(n.Key)
	case core.TreeTable, core.TreeView:
		tbl.OpenTableTab(a, n)
	case core.TreeQuery:
		query.OpenSavedQuery(a, n)
	}
}

// treeMenu is a tree row's context menu.
func treeMenu(a *core.App, n *core.TreeNode) func(*ui.Menu) {
	return func(m *ui.Menu) {
		// The filter renders shallow copies; actions must address the real
		// node so refresh/load state changes stick.
		if orig := a.Tree.Find(n.Key); orig != nil {
			n = orig
		}
		switch n.Kind {
		case core.TreeTable:
			m.Item(locales.CtxTreeOpenData()).OnClick(func() { tbl.OpenTableTab(a, n) })
			m.Item(locales.CtxTreePreviewQuery()).OnClick(func() { query.OpenPreviewQuery(a, n) })
			m.Item(locales.StructureEdit()).OnClick(func() {
				dbtables.OpenTableStructure(a, a.Tree.ConnID, n.Db, n.Schema, n.Table)
			})
			m.Item(locales.CtxTreeRefreshCols()).OnClick(func() { RefreshTreeColumns(a, n) })
			m.Separator()
			m.Item(locales.CtxTreeRenameTable()).OnClick(func() {
				if t := tbl.TableTabState(a, a.Tree.ConnID, n.Db, n.Schema, n.Table); t != nil {
					tbl.AskRenameTable(a, t)
				}
			})
			m.Item(locales.CtxTreeTruncateTable()).OnClick(func() {
				tbl.AskTruncateTableAt(a, a.Tree.ConnID, n.Db, n.Schema, n.Table)
			})
			m.Item(locales.CtxTreeDropTable()).Danger().OnClick(func() {
				if t := tbl.TableTabState(a, a.Tree.ConnID, n.Db, n.Schema, n.Table); t != nil {
					tbl.AskDropTable(a, t)
				}
			})
			m.Separator()
			m.Item(locales.CtxTreeCopyName()).OnClick(func() {
				ui.Current().Clipboard().SetText(n.Label)
			})
		case core.TreeView:
			m.Item(locales.CtxTreeOpenData()).OnClick(func() { tbl.OpenTableTab(a, n) })
			m.Item(locales.CtxTreePreviewQuery()).OnClick(func() { query.OpenPreviewQuery(a, n) })
			m.Item(locales.CtxTreeRefreshCols()).OnClick(func() { RefreshTreeColumns(a, n) })
			m.Separator()
			m.Item(locales.CtxTreeCopyName()).OnClick(func() {
				ui.Current().Clipboard().SetText(n.Label)
			})
		case core.TreeColumn:
			m.Item(locales.CtxTreeCopyName()).OnClick(func() { ui.Current().Clipboard().SetText(n.Label) })
			m.Item(locales.StructureType()).Disabled(true).Subtitle(n.Column.NativeType)
		case core.TreeQuery:
			m.Item(locales.CtxOpen()).OnClick(func() { query.OpenSavedQuery(a, n) })
			m.Separator()
			m.Item(locales.CtxRename()).OnClick(func() { a.SavedRename.Set(n) })
			m.Item(locales.CtxDelete()).Danger().OnClick(func() { a.SavedDelete.Set(n) })
			m.Separator()
			m.Item(locales.CtxTreeCopyName()).OnClick(func() {
				ui.Current().Clipboard().SetText(n.Label)
			})
		case core.TreeEmpty, core.TreeLoading:
			return
		default:
			if n.Kind == core.TreeDatabase && a.Drivers[a.Tree.Driver].Capabilities.DatabaseEditor && a.Tree.ConnID != "" {
				m.Item(locales.CtxTreeNewDatabase()).OnClick(func() { conneditor.AskNewDatabase(a, a.Tree.ConnID) })
				m.Item(locales.CtxTreeEditDatabase()).OnClick(func() { conneditor.AskEditDatabase(a, a.Tree.ConnID, n.Db) })
				m.Separator()
			}
			if n.Kind == core.TreeDatabase || n.Kind == core.TreeSchema {
				m.Item(locales.CtxTreeNewTable()).OnClick(func() { tbl.OpenCreateTableTab(a, n) })
				m.Item(locales.CtxTreeNewQuery()).OnClick(func() { query.NewQueryAt(a, a.Tree.ConnID, n.Db, n.Schema) })
				m.Item(locales.CtxTreeTablesOverview()).OnClick(func() { dbtables.OpenTablesTab(a, n) })
				m.Separator()
			}
			if n.Kind == core.TreeTables {
				m.Item(locales.CtxTreeNewTable()).OnClick(func() {
					tbl.NewCreateTableTab(a, a.Tree.ConnID, n.Db, n.Schema)
				})
				m.Separator()
			}
			if n.Kind == core.TreeQueries {
				m.Item(locales.CtxTreeNewQuery()).OnClick(func() {
					query.NewQueryAt(a, a.Tree.ConnID, n.Db, n.Schema)
				})
				m.Separator()
			}
			m.Item(locales.CtxTreeRefresh()).OnClick(func() { ReloadNode(a, n) })
			if n.Kind == core.TreeTables || n.Kind == core.TreeViews || n.Kind == core.TreeQueries {
				m.Separator()
				m.Item(locales.CtxTreeRefreshTree()).OnClick(func() { RefreshTree(a) })
			}
		}
	}
}

// --- view --------------------------------------------------------------------

var (
	treeHeaderStyle = s.Of(s.Height(28), s.NoShrink(true), widgets.Pad(0, 8, 0, 10), widgets.Gap(2), s.Align(s.Center))
	treeRowStyle    = s.Of(s.Height(24), widgets.Pad(0, 6), widgets.Gap(6), s.Align(s.Center))
	treeName        = s.Of(widgets.Fs(13), s.SingleLine(true), s.MinWidth(0), s.Grow(1))
	treeCount       = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
	treeColumnType  = s.Of(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.SingleLine(true), s.MinWidth(0), s.MaxWidth(s.Percent(40)))
)

func treeIcon(kind core.TreeKind) *ui.SVG {
	switch kind {
	case core.TreeDatabase:
		return widgets.Icons.Database
	case core.TreeSchema:
		return widgets.Icons.Schema
	case core.TreeTables:
		return widgets.Icons.StructureSync
	case core.TreeViews:
		return widgets.Icons.ScanEye
	case core.TreeQueries:
		return widgets.Icons.NewQuery
	case core.TreeTable:
		return widgets.Icons.StructureSync
	case core.TreeView:
		return widgets.Icons.ScanEye
	case core.TreeQuery:
		return widgets.Icons.NewQuery
	case core.TreeColumn:
		return nil
	}
	return nil
}

// ObjectTree shows the tree of the selected live connection.
func ObjectTree(a *core.App) {
	t := a.Tree
	var filterButton ui.Element
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical)).Children(func() {
		ui.Row().Style(treeHeaderStyle).Children(func() {
			ui.Text(locales.ObjectTreeTitle()).Style(widgets.SidebarTitle, s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			ui.Box().Style(s.Grow(1))
			ui.Show(func() bool { return len(t.Roots.Get()) > 0 }, func() {
				databaseFilter(a)
			}, func() {})
			ui.Show(func() bool {
				return t.ConnID != "" && a.Drivers[t.Driver].Capabilities.DatabaseEditor
			}, func() {
				ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
					Label(locales.ObjectTreeNewDatabase()).Tooltip(locales.ObjectTreeNewDatabase()).
					OnClick(func() { conneditor.AskNewDatabase(a, t.ConnID) }).Children(func() {
					ui.Icon(widgets.Icons.Plus).Style(s.Width(13), s.Height(13))
				})
			}, func() {})
			filterButton = widgets.PanelToggle(widgets.Icons.Search, locales.ObjectTreeFilter(), t.FilterOpen, func() {
				if t.FilterOpen.Peek() {
					t.Filter.Set("")
				}
				t.FilterOpen.Set(!t.FilterOpen.Peek())
			})
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.ObjectTreeRefreshTree()).Tooltip(locales.ObjectTreeRefreshTree()).
				Disabled(func() bool { return t.Loading.Get() }).
				OnClick(func() { RefreshTree(a) }).Children(func() {
				ui.Icon(widgets.Icons.Refresh).Style(s.Width(14), s.Height(14))
			})
		})

		ui.Show(func() bool { return t.FilterOpen.Get() }, func() {
			ui.Row().Style(widgets.Pad(0, 10, 6, 10)).Children(func() {
				search := widgets.SearchField(t.Filter, locales.ObjectTreeFilterPlaceholder(), locales.ObjectTreeFilterPlaceholder(), s.Grow(1), s.MinWidth(0))
				search.Focus()
				search.OnKey(func(k ui.KeyEvent) bool {
					if k.Key == ui.KeyEscape && k.Mods == 0 && t.Filter.Peek() == "" && !search.Composing() {
						t.FilterOpen.Set(false)
						filterButton.Focus()
						return true
					}
					return false
				})
			})
		}, func() {})

		ui.Show(func() bool { return t.Loading.Get() }, func() {
			ui.Row().Style(widgets.Pad(8, 10), widgets.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
				ui.Text(locales.ObjectTreeLoading()).Style(widgets.ViewStatus)
			})
		}, func() {
			ui.Show(func() bool { return t.Err.Get() != "" }, func() {
				widgets.SidebarError(func() string { return locales.ObjectTreeLoadFailed(t.Err.Get()) }, func() {
					ui.Button(locales.SidebarRetry()).Style(s.Height(24), widgets.Fs(11)).OnClick(func() { RefreshTree(a) })
				})
			}, func() {
				ui.Show(func() bool {
					return t.LoadedRoots.Get() && len(t.Roots.Get()) == 0
				}, func() {
					ui.Text(locales.ObjectTreeEmpty()).Style(widgets.Pad(8, 10), widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary))
				}, func() {
					// A single click on a database (schema-less drivers) or a
					// schema opens its tables overview, as the old tree did;
					// double-click still expands the node.
					ui.Watch(t.Sel.Get, func(key, _ string) {
						if key == "" {
							return
						}
						n := t.Find(key)
						if n == nil {
							return
						}
						switch n.Kind {
						case core.TreeDatabase:
							if !a.Drivers[t.Driver].Capabilities.Schemas {
								dbtables.OpenTablesTab(a, n)
							}
						case core.TreeSchema:
							dbtables.OpenTablesTab(a, n)
						}
					})
					ui.Effect(func() {
						t.Open.Keys()
						t.Version.Get()
						loadExpanded(a)
					})
					ui.Show(func() bool {
						return (t.Filter.Get() != "" || t.OnlyDBs.Get() != nil) && len(t.VisibleRoots()) == 0
					}, func() {
						ui.Text(locales.ObjectTreeNoMatches()).Style(widgets.Pad(8, 10), widgets.Fs(11),
							s.TextColor(widgets.ColorTextTertiary))
					}, func() {})
					ui.Tree(func() []*core.TreeNode { return t.VisibleRoots() },
						func(n *core.TreeNode) string { return n.Key },
						func(n *core.TreeNode) []*core.TreeNode { return t.Children(n) },
						func(n *core.TreeNode, r ui.TreeRow) { treeNodeRow(a, n, r) },
					).Select(t.Sel).Expanded(t.Open).RowHeight(24).
						OnActivate(func(n *core.TreeNode) { activateTree(a, n) }).
						RowLabel(func(n *core.TreeNode) string { return n.Label }).
						Label(locales.ObjectTreeTitle()).
						Style(s.Grow(1))
				})
			})
		})
	})
}

func treeNodeRow(a *core.App, n *core.TreeNode, r ui.TreeRow) {
	// The name inherits MyGo's selection foreground. Muted metadata
	// needs the same contrast when the tree has keyboard focus.
	selected := s.When(r.Focused, s.TextColor(widgets.ColorTextOnAccentMuted))
	row := ui.Row().Style(treeRowStyle).ContextMenu(treeMenu(a, n))
	if n.Kind == core.TreeLoading {
		row.Children(func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
			ui.Text(locales.ObjectTreeLoading()).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
		})
		return
	}
	if n.Kind == core.TreeEmpty {
		row.Children(func() {
			ui.Text(n.Label).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
		})
		return
	}
	row.Children(func() {
		if icon := treeIcon(n.Kind); icon != nil {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(widgets.ColorTextSecondary), selected)
		}
		ui.Text(n.Label).Style(treeName).TooltipTruncated()
		if n.Kind == core.TreeColumn {
			if n.Column.IsPrimaryKey {
				ui.Text("PK").Style(widgets.TreeBadge, selected)
			}
			typ := ui.Text(n.Column.NativeType).Style(treeColumnType, selected)
			if n.Column.Comment != "" {
				typ.Tooltip(n.Column.NativeType + " · " + n.Column.Comment)
			} else {
				typ.TooltipTruncated()
			}
			return
		}
		if n.GroupKind() && n.Count != nil {
			ui.Show(func() bool { return n.Count.Get() > 0 }, func() {
				ui.Text(func() string { return fmt.Sprint(n.Count.Get()) }).Style(treeCount, selected)
			}, func() {})
		}
	})
}

// RefreshTreeColumns drops a table's loaded columns so the next expansion
// reads them again.
func RefreshTreeColumns(a *core.App, n *core.TreeNode) {
	if n == nil || a.Tree == nil {
		return
	}
	n.Loaded = false
	n.Kids = nil
	a.Tree.Version.Update(func(v int) int { return v + 1 })
	if a.Tree.Open.PeekHas(n.Key) {
		LoadNode(a, n)
	}
}

// LoadTreeDatabases reads the saved database filter of the connection.
func LoadTreeDatabases(a *core.App, connID string) {
	if a.Deps.Settings == nil || connID == "" {
		return
	}
	settings := a.Deps.Settings
	pending := a.Tree.DBFilterSaved
	go func() {
		if pending != nil {
			<-pending
		}
		raw, err := settings.TreeDatabases(context.Background(), connID)
		if err != nil || raw == "" {
			return
		}
		var dbs []string
		if json.Unmarshal([]byte(raw), &dbs) != nil {
			return
		}
		core.Post(a, func() {
			if a.Tree.ConnID == connID && a.Tree.DBFilterSaved == pending {
				a.Tree.OnlyDBs.Set(dbs)
			}
		})
	}()
}

// saveTreeDatabases stores which databases the tree shows; nil means all.
func saveTreeDatabases(a *core.App, connID string, dbs []string) {
	if a.Deps.Settings == nil || connID == "" {
		return
	}
	raw := ""
	if dbs != nil {
		encoded, err := json.Marshal(dbs)
		if err != nil {
			return
		}
		raw = string(encoded)
	}
	settings := a.Deps.Settings
	// Rapid toggles must persist in click order without blocking the UI.
	previous := a.Tree.DBFilterSaved
	done := make(chan struct{})
	a.Tree.DBFilterSaved = done
	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		_ = settings.SetTreeDatabases(context.Background(), connID, raw)
	}()
}

func databaseFilter(a *core.App) {
	t := a.Tree
	open := t.DBFilterOpen
	checked := ui.NewMemoFunc(func() map[string]bool {
		selected := make(map[string]bool, len(t.Roots.Get()))
		for _, n := range t.DatabaseRoots() {
			selected[n.Db] = true
		}
		return selected
	}, maps.Equal[map[string]bool, map[string]bool])
	count := func() int { return len(checked.Get()) }
	compact := func(n int) string {
		if n > 99 {
			return "99+"
		}
		return fmt.Sprint(n)
	}
	anchor := ui.Row().Style(widgets.DropdownStyle, widgets.Pad(0, 5), widgets.Gap(3), s.Height(21),
		s.TextColor(widgets.ColorTextSecondary),
		s.When(open.Get, s.BorderColor(widgets.ColorAccent), s.Background(widgets.ColorAccentSoft), s.TextColor(widgets.ColorAccent))).
		Role(ui.RoleButton).Focusable().Label(locales.ObjectTreeFilterDatabases()).Tooltip(locales.ObjectTreeFilterDatabases()).
		OnClick(func() { open.Set(!open.Peek()) }).OnKey(func(e ui.KeyEvent) bool {
		if e.Key == ui.KeyDown && e.Mods == 0 {
			open.Set(true)
			return true
		}
		return false
	}).Children(func() {
		ui.Text(func() string { return compact(count()) + "/" + compact(len(t.Roots.Get())) }).Style(widgets.Fs(11), s.NoWrap(true))
		ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(11), s.Height(11), s.When(open.Get, s.Rotate(180)))
	})
	ui.Popover(anchor, open, func(panel ui.Element) {
		// NativeGlass leaves the themed popover intact on unsupported surfaces.
		if !ui.Untrack(ui.Current().Preferences).ReduceTransparency {
			panel.NativeGlass(ui.NativeGlassSpec{})
		}
		dbs := make([]string, 0, len(t.Roots.Peek()))
		for _, n := range t.Roots.Peek() {
			dbs = append(dbs, n.Db)
		}
		setChecked := func(names []string, on bool) {
			next := maps.Clone(checked.Get())
			for _, name := range names {
				next[name] = on
			}
			chosen := make([]string, 0, len(dbs))
			for _, name := range dbs {
				if next[name] {
					chosen = append(chosen, name)
				}
			}
			if len(chosen) == len(dbs) {
				chosen = nil
			}
			if !core.EqualSlices(t.OnlyDBs.Peek(), chosen) {
				t.OnlyDBs.Set(chosen)
				saveTreeDatabases(a, t.ConnID, chosen)
			}
		}
		ui.Row().Style(s.Align(s.Center), widgets.Gap(6), widgets.Pad(0, 3)).Children(func() {
			ui.Icon(widgets.Icons.Database).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(widgets.ColorTextSecondary))
			ui.Text(locales.ToolsDatabase()).Style(widgets.SectionTitle, s.Grow(1))
			ui.Text(func() string { return fmt.Sprintf("%d / %d", count(), len(dbs)) }).Style(
				widgets.Fs(11), s.TextColor(widgets.ColorAccent), s.Background(widgets.ColorAccentSoft), widgets.Pad(2, 7), s.Radius(9))
		})
		widgets.SearchChoices(panel, widgets.ChoiceList{
			Search: locales.AgentSearchDB(), Empty: locales.ObjectTreeEmpty(),
			Names:   func() []string { return dbs },
			Checked: func(db string) bool { return checked.Get()[db] },
			Choose:  func(db string) { setChecked([]string{db}, !checked.Get()[db]) },
			ChecklistFooter: func(matches func() []string, focus func()) {
				ui.Row().Style(s.Align(s.Center), widgets.Gap(2), widgets.Pad(8, 0, 0, 0),
					s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
					action := func(label string, on bool) {
						widgets.ButtonWhen(label, func() bool {
							current := checked.Get()
							for _, db := range matches() {
								if current[db] != on {
									return false
								}
							}
							return true
						}, func() { setChecked(matches(), on); focus() })
					}
					ui.Show(func() bool { return len(matches()) < len(dbs) }, func() {
						action(locales.ObjectTreeSelectMatches(), true)
						action(locales.ObjectTreeClearMatches(), false)
					}, func() {
						action(locales.ObjectTreeSelectAll(), true)
						action(locales.ObjectTreeSelectNone(), false)
					})
					ui.Box().Style(s.Grow(1))
					ui.Button(locales.AgentDone()).Style(widgets.Fs(12), s.Height(24)).OnClick(func() {
						open.Set(false)
						anchor.Focus()
					})
				})
			},
		})
	}, ui.Placement{Side: ui.SideBottom, Align: s.Start, Offset: 4})
}
