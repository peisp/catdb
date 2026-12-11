package nativeapp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/storage"
)

type treeKind uint8

const (
	treeDatabase treeKind = iota
	treeSchema
	treeTables
	treeViews
	treeQueries
	treeTable
	treeView
	treeQuery
	treeColumn
	treeEmpty
)

// treeNode is one row of the object tree. Children are filled lazily as the
// user expands the node.
type treeNode struct {
	key     string
	kind    treeKind
	label   string
	db      string
	schema  string
	table   string
	queryID string
	sql     string
	column  dbdriver.ColumnMeta
	count   *ui.Signal[int] // category rows show the loaded child count
	kids    []*treeNode
	loaded  bool
}

// treeState is the object tree under the connection list for the selected
// live connection.
type treeState struct {
	connID string
	driver string

	open         *ui.Set[string]
	sel          *ui.Signal[string]
	roots        *ui.Signal[[]*treeNode]
	version      *ui.Signal[int]
	loading      *ui.Signal[bool]
	loadedRoots  *ui.Signal[bool]
	err          *ui.Signal[string]
	filter       *ui.Signal[string]
	filterOpen   *ui.Signal[bool]
	onlyDBs      *ui.Signal[[]string]
	dbFilterOpen *ui.Signal[bool]

	loadingKeys map[string]bool
}

// emptyKids is a non-nil empty slice: the tree shows a disclosure arrow for a
// node whose children are not loaded yet, and calls the loader when it opens.
var emptyKids = []*treeNode{}

func newTreeState() *treeState {
	return &treeState{
		open:         ui.NewSet[string](),
		sel:          ui.NewSignal(""),
		roots:        ui.NewSignalFunc[[]*treeNode](nil, equalSlices[*treeNode]),
		version:      ui.NewSignal(0),
		loading:      ui.NewSignal(false),
		loadedRoots:  ui.NewSignal(false),
		err:          ui.NewSignal(""),
		filter:       ui.NewSignal(""),
		filterOpen:   ui.NewSignal(false),
		onlyDBs:      ui.NewSignalFunc[[]string](nil, equalSlices[string]),
		dbFilterOpen: ui.NewSignal(false),
		loadingKeys:  map[string]bool{},
	}
}

func (t *treeState) reset(connID, driver string) {
	t.connID = connID
	t.driver = driver
	t.open.Clear()
	t.sel.Set("")
	t.roots.Set(nil)
	t.version.Update(func(v int) int { return v + 1 })
	t.loading.Set(false)
	t.loadedRoots.Set(false)
	t.err.Set("")
	t.filter.Set("")
	t.filterOpen.Set(false)
	t.onlyDBs.Set(nil)
	t.dbFilterOpen.Set(false)
	t.loadingKeys = map[string]bool{}
}

// visibleRoots filters the loaded tree by label, keeping ancestors of a match
// (and the children of a matched row). Unloaded branches stay hidden until
// they are expanded once.
func (t *treeState) visibleRoots() []*treeNode {
	q := strings.ToLower(strings.TrimSpace(t.filter.Get()))
	roots := t.roots.Get()
	if only := t.onlyDBs.Get(); len(only) > 0 {
		kept := make([]*treeNode, 0, len(roots))
		for _, n := range roots {
			if n.kind != treeDatabase || slices.Contains(only, n.db) {
				kept = append(kept, n)
			}
		}
		roots = kept
	}
	if q == "" {
		return roots
	}
	return filterTreeNodes(roots, q, t)
}

func filterTreeNodes(nodes []*treeNode, q string, t *treeState) []*treeNode {
	out := make([]*treeNode, 0, len(nodes))
	for _, n := range nodes {
		if n.kind == treeEmpty {
			continue
		}
		kids := t.children(n)
		kept := filterTreeNodes(kids, q, t)
		match := strings.Contains(strings.ToLower(n.label), q)
		if !match && len(kept) == 0 {
			continue
		}
		cp := *n
		if match {
			cp.kids = kids
			cp.loaded = n.loaded
		} else {
			cp.kids = kept
			cp.loaded = true
		}
		out = append(out, &cp)
	}
	return out
}

// children is the tree's child function. A node not loaded yet reports an
// empty non-nil slice so the row keeps its arrow and can trigger the load.
func (t *treeState) children(n *treeNode) []*treeNode {
	t.version.Get()
	if !n.loaded && n.loadable() {
		return emptyKids
	}
	return n.kids
}

func (n *treeNode) loadable() bool {
	switch n.kind {
	case treeDatabase, treeTables, treeViews, treeQueries, treeTable, treeView:
		return true
	}
	return false
}

// groupNodeKind says whether a node is a category header.
func (n *treeNode) groupKind() bool {
	switch n.kind {
	case treeTables, treeViews, treeQueries:
		return true
	}
	return false
}

// find returns the node with key, walking the loaded roots.
func (t *treeState) find(key string) *treeNode {
	var walk func(nodes []*treeNode) *treeNode
	walk = func(nodes []*treeNode) *treeNode {
		for _, n := range nodes {
			if n.key == key {
				return n
			}
			if found := walk(n.kids); found != nil {
				return found
			}
		}
		return nil
	}
	return walk(t.roots.Peek())
}

// --- loading -----------------------------------------------------------------

// ensureTree prepares the tree for connID when it becomes the live selection.
func (a *App) ensureTree(connID string) {
	conn, ok := a.m.lookup(connID)
	if !ok || a.deps.Metadata == nil {
		return
	}
	if a.tree.connID == connID {
		return
	}
	a.tree.reset(connID, conn.Driver)
	a.loadTreeDatabases(connID)
	a.loadTreeRoots()
}

// clearTree empties the tree when no live connection is selected.
func (a *App) clearTree() {
	if a.tree.connID != "" {
		a.tree.reset("", "")
	}
}

// refreshTree reloads the roots, keeping the connection.
func (a *App) refreshTree() {
	if a.tree.connID == "" {
		return
	}
	connID, driver := a.tree.connID, a.tree.driver
	only := append([]string(nil), a.tree.onlyDBs.Peek()...)
	a.tree.reset(connID, driver)
	a.tree.onlyDBs.Set(only)
	a.loadTreeRoots()
}

// loadTreeRoots fetches the databases of the connection.
func (a *App) loadTreeRoots() {
	t := a.tree
	if t.connID == "" || t.loading.Peek() {
		return
	}
	t.loading.Set(true)
	t.loadedRoots.Set(false)
	t.err.Set("")
	id := t.connID
	meta := a.deps.Metadata
	go func() {
		dbs, err := meta.ListDatabases(context.Background(), id)
		a.post(func() {
			if a.tree != t || t.connID != id {
				return
			}
			t.loading.Set(false)
			t.loadedRoots.Set(true)
			if err != nil {
				t.err.Set(err.Error())
				return
			}
			t.roots.Set(a.buildRoots(dbs))
			t.version.Update(func(v int) int { return v + 1 })
		})
	}()
}

// buildRoots makes the database nodes. Drivers without a schema level get
// their category groups up front; schema-level drivers load them on expand.
func (a *App) buildRoots(dbs []string) []*treeNode {
	t := a.tree
	caps := a.drivers[t.driver].Capabilities
	nodes := make([]*treeNode, 0, len(dbs))
	for _, db := range dbs {
		n := &treeNode{key: "db:" + db, kind: treeDatabase, label: db, db: db}
		if !caps.Schemas {
			n.kids = groupNodes(db, "", caps.Views)
			n.loaded = true
		}
		nodes = append(nodes, n)
	}
	return nodes
}

// groupNodes makes the Tables/Views/Queries category rows of a scope.
func groupNodes(db, schema string, views bool) []*treeNode {
	scope := db
	if schema != "" {
		scope = db + "/" + schema
	}
	newGroup := func(key string, kind treeKind, label string) *treeNode {
		return &treeNode{key: key, kind: kind, label: label, db: db, schema: schema, count: ui.NewSignal(0)}
	}
	out := []*treeNode{
		newGroup("grp:tb:"+scope, treeTables, bridge.Tr("objectTree.tables")),
	}
	if views {
		out = append(out, newGroup("grp:vw:"+scope, treeViews, bridge.Tr("objectTree.views")))
	}
	out = append(out, newGroup("grp:q:"+scope, treeQueries, bridge.Tr("objectTree.queries")))
	return out
}

// loadExpanded starts the loads that the currently open nodes need. It runs
// from a view Effect, so it only reads.
func (a *App) loadExpanded() {
	t := a.tree
	if t == nil || t.connID == "" {
		return
	}
	for _, key := range t.open.PeekKeys() {
		if t.loadingKeys[key] {
			continue
		}
		n := t.find(key)
		if n == nil || n.loaded || !n.loadable() {
			continue
		}
		a.loadNode(n)
	}
}

// loadNode fetches one node's children off the main thread.
func (a *App) loadNode(n *treeNode) {
	t := a.tree
	t.loadingKeys[n.key] = true
	id, driver := t.connID, t.driver
	db, schema := n.db, n.schema
	kind := n.kind
	meta, saved := a.deps.Metadata, a.deps.SavedQueries
	views := a.drivers[driver].Capabilities.Views

	go func() {
		var kids []*treeNode
		var err error
		switch kind {
		case treeDatabase:
			var schemas []string
			schemas, err = meta.ListSchemas(context.Background(), id, db)
			if err == nil {
				for _, sc := range schemas {
					kids = append(kids, &treeNode{
						key: "sc:" + db + "/" + sc, kind: treeSchema, label: sc, db: db, schema: sc,
						kids: groupNodes(db, sc, views), loaded: true,
					})
				}
			}
		case treeTables:
			var tables []dbdriver.TableInfo
			tables, err = meta.ListTables(context.Background(), id, db, schema)
			if err == nil {
				for _, tb := range tables {
					kids = append(kids, &treeNode{
						key: "tb:" + nodeScope(db, schema) + "/" + tb.Name, kind: treeTable,
						label: tb.Name, db: db, schema: schema, table: tb.Name,
					})
				}
			}
		case treeViews:
			var viewsList []dbdriver.ViewInfo
			viewsList, err = meta.ListViews(context.Background(), id, db, schema)
			if err == nil {
				for _, v := range viewsList {
					kids = append(kids, &treeNode{
						key: "vw:" + nodeScope(db, schema) + "/" + v.Name, kind: treeView,
						label: v.Name, db: db, schema: schema, table: v.Name,
					})
				}
			}
		case treeTable, treeView:
			var columns []dbdriver.ColumnMeta
			columns, err = meta.ListColumns(context.Background(), id, db, schema, n.table)
			if err == nil {
				for _, c := range columns {
					kids = append(kids, &treeNode{
						key:  "col:" + nodeScope(db, schema) + "/" + n.table + "." + c.Name,
						kind: treeColumn, label: c.Name, db: db, schema: schema, table: n.table,
						column: c,
					})
				}
			}
		case treeQueries:
			if saved == nil {
				break
			}
			var queries []storage.SavedQuery
			queries, err = saved.List(context.Background(), id, db, schema)
			if err == nil {
				for _, q := range queries {
					kids = append(kids, &treeNode{
						key: "q:" + q.ID, kind: treeQuery, label: q.Name, db: db, schema: schema,
						table: q.ID, queryID: q.ID, sql: q.SQLText,
					})
				}
			}
		}
		a.post(func() {
			if a.tree != t || t.connID != id {
				return
			}
			delete(t.loadingKeys, n.key)
			if err != nil {
				// A failed branch must not blank the whole tree.
				a.toastError(tr("objectTree.loadFailed", "error", err.Error()))
				return
			}
			if n.count != nil {
				n.count.Set(len(kids))
			}
			if len(kids) == 0 {
				kids = []*treeNode{{key: "empty:" + n.key, kind: treeEmpty, label: bridge.Tr("objectTree.empty")}}
			}
			n.kids = kids
			n.loaded = true
			t.version.Update(func(v int) int { return v + 1 })
		})
	}()
}

func nodeScope(db, schema string) string {
	if schema == "" {
		return db
	}
	return db + "/" + schema
}

// reloadNode drops a node's children so the open Effect loads them again.
func (a *App) reloadNode(n *treeNode) {
	delete(a.tree.loadingKeys, n.key)
	n.loaded = false
	n.kids = nil
	if n.count != nil {
		n.count.Set(0)
	}
	a.tree.version.Update(func(v int) int { return v + 1 })
	a.loadExpanded()
}

// activateTree opens categories and databases, and leaves objects selected.
func (a *App) activateTree(n *treeNode) {
	switch n.kind {
	case treeDatabase, treeSchema, treeTables, treeViews, treeQueries:
		a.tree.open.Toggle(n.key)
	case treeTable, treeView:
		a.openTableTab(n)
	case treeQuery:
		a.openSavedQuery(n)
	}
}

// treeMenu is a tree row's context menu.
func (a *App) treeMenu(n *treeNode) func(*ui.Menu) {
	return func(m *ui.Menu) {
		// The filter renders shallow copies; actions must address the real
		// node so refresh/load state changes stick.
		if orig := a.tree.find(n.key); orig != nil {
			n = orig
		}
		switch n.kind {
		case treeTable:
			m.Item(bridge.Tr("ctx.tree.openData")).OnClick(func() { a.openTableTab(n) })
			m.Item(bridge.Tr("ctx.tree.previewQuery")).OnClick(func() { a.openPreviewQuery(n) })
			m.Item(bridge.Tr("structure.edit")).OnClick(func() {
				a.openTableStructure(a.tree.connID, n.db, n.schema, n.table)
			})
			m.Item(bridge.Tr("ctx.tree.refreshCols")).OnClick(func() { a.refreshTreeColumns(n) })
			m.Separator()
			m.Item(bridge.Tr("ctx.tree.renameTable")).OnClick(func() {
				if t := a.tableTabState(a.tree.connID, n.db, n.schema, n.table); t != nil {
					a.askRenameTable(t)
				}
			})
			m.Item(bridge.Tr("ctx.tree.truncateTable")).OnClick(func() {
				a.askTruncateTableAt(a.tree.connID, n.db, n.schema, n.table)
			})
			m.Item(bridge.Tr("ctx.tree.dropTable")).Danger().OnClick(func() {
				if t := a.tableTabState(a.tree.connID, n.db, n.schema, n.table); t != nil {
					a.askDropTable(t)
				}
			})
			m.Separator()
			m.Item(bridge.Tr("ctx.tree.copyName")).OnClick(func() {
				bridge.SetClipboardText(n.label)
			})
		case treeView:
			m.Item(bridge.Tr("ctx.tree.openData")).OnClick(func() { a.openTableTab(n) })
			m.Item(bridge.Tr("ctx.tree.previewQuery")).OnClick(func() { a.openPreviewQuery(n) })
			m.Item(bridge.Tr("ctx.tree.refreshCols")).OnClick(func() { a.refreshTreeColumns(n) })
			m.Separator()
			m.Item(bridge.Tr("ctx.tree.copyName")).OnClick(func() {
				bridge.SetClipboardText(n.label)
			})
		case treeColumn:
			m.Item(bridge.Tr("ctx.tree.copyName")).OnClick(func() { bridge.SetClipboardText(n.label) })
			m.Item(bridge.Tr("structure.type")).Disabled(true).Subtitle(n.column.NativeType)
		case treeQuery:
			m.Item(bridge.Tr("ctx.open")).OnClick(func() { a.openSavedQuery(n) })
			m.Separator()
			m.Item(bridge.Tr("ctx.rename")).OnClick(func() { a.savedRename.Set(n) })
			m.Item(bridge.Tr("ctx.delete")).Danger().OnClick(func() { a.savedDelete.Set(n) })
			m.Separator()
			m.Item(bridge.Tr("ctx.tree.copyName")).OnClick(func() {
				bridge.SetClipboardText(n.label)
			})
		case treeEmpty:
			return
		default:
			if n.kind == treeDatabase && a.drivers[a.tree.driver].Capabilities.DatabaseEditor && a.tree.connID != "" {
				m.Item(bridge.Tr("ctx.tree.newDatabase")).OnClick(func() { a.askNewDatabase(a.tree.connID) })
				m.Item(bridge.Tr("ctx.tree.editDatabase")).OnClick(func() { a.askEditDatabase(a.tree.connID, n.db) })
				m.Separator()
			}
			if n.kind == treeDatabase || n.kind == treeSchema {
				m.Item(bridge.Tr("ctx.tree.newTable")).OnClick(func() { a.openCreateTableTab(n) })
				m.Item(bridge.Tr("ctx.tree.newQuery")).OnClick(func() { a.newQueryAt(a.tree.connID, n.db, n.schema) })
				m.Item(bridge.Tr("ctx.tree.tablesOverview")).OnClick(func() { a.openTablesTab(n) })
				m.Separator()
			}
			if n.kind == treeTables {
				m.Item(bridge.Tr("ctx.tree.newTable")).OnClick(func() {
					a.newCreateTableTab(a.tree.connID, n.db, n.schema)
				})
				m.Separator()
			}
			if n.kind == treeQueries {
				m.Item(bridge.Tr("ctx.tree.newQuery")).OnClick(func() {
					a.newQueryAt(a.tree.connID, n.db, n.schema)
				})
				m.Separator()
			}
			m.Item(bridge.Tr("ctx.tree.refresh")).OnClick(func() { a.reloadNode(n) })
			if n.kind == treeTables || n.kind == treeViews || n.kind == treeQueries {
				m.Separator()
				m.Item(bridge.Tr("ctx.tree.refreshTree")).OnClick(a.refreshTree)
			}
		}
	}
}

// --- view --------------------------------------------------------------------

var (
	treeHeaderStyle = s.Of(s.Height(28), s.NoShrink(true), pad(0, 8, 0, 10), gap(2), s.Align(s.Center),
		s.BorderWidth(1, 1, 0, 0), s.BorderColor(colorSeparator))
	treeRowStyle   = s.Of(s.Height(24), pad(0, 6), gap(6), s.Align(s.Center))
	treeName       = s.Of(fs(13), s.TextColor(colorTextPrimary), s.NoWrap(true), s.Grow(1))
	treeCount      = s.Of(fs(11), s.TextColor(colorTextTertiary), s.NoWrap(true))
	treeBadge      = s.Of(fs(9), s.TextColor(colorTextTertiary), s.NoWrap(true))
	treeColumnType = s.Of(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true), s.MaxWidth(96))
)

func treeIcon(kind treeKind) *ui.SVG {
	switch kind {
	case treeDatabase:
		return icons.database
	case treeSchema:
		return icons.schema
	case treeTables:
		return icons.structureSync
	case treeViews:
		return icons.scanEye
	case treeQueries:
		return icons.newQuery
	case treeTable:
		return icons.structureSync
	case treeView:
		return icons.scanEye
	case treeQuery:
		return icons.newQuery
	case treeColumn:
		return nil
	}
	return nil
}

// objectTree shows the tree of the selected live connection.
func (a *App) objectTree() {
	t := a.tree
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical)).Children(func() {
		ui.Row().Style(treeHeaderStyle).Children(func() {
			ui.Text(bridge.Tr("objectTree.title")).Style(sidebarTitle)
			ui.Box().Style(s.Grow(1))
			ui.Show(func() bool { return len(t.roots.Get()) > 0 }, func() {
				ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
					Label(bridge.Tr("objectTree.filterDatabases")).
					Tooltip(bridge.Tr("objectTree.filterDatabases")).
					OnClick(func() { t.dbFilterOpen.Set(true) }).Children(func() {
					ui.Icon(icons.database).Style(s.Width(13), s.Height(13))
				})
			}, func() {})
			ui.Show(func() bool {
				return t.connID != "" && a.drivers[t.driver].Capabilities.DatabaseEditor
			}, func() {
				ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
					Label(bridge.Tr("objectTree.newDatabase")).Tooltip(bridge.Tr("objectTree.newDatabase")).
					OnClick(func() { a.askNewDatabase(t.connID) }).Children(func() {
					ui.Icon(icons.plus).Style(s.Width(13), s.Height(13))
				})
			}, func() {})
			ui.Box().Style(iconButton, s.When(func() bool { return t.filterOpen.Get() },
				s.Background(colorHoverFill), s.TextColor(colorTextPrimary))).
				Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("objectTree.filter")).Tooltip(bridge.Tr("objectTree.filter")).
				OnClick(func() {
					open := t.filterOpen.Peek()
					if open {
						t.filter.Set("")
					}
					t.filterOpen.Set(!open)
				}).Children(func() {
				ui.Icon(icons.search).Style(s.Width(13), s.Height(13))
			})
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("objectTree.refreshTree")).Tooltip(bridge.Tr("objectTree.refreshTree")).
				Disabled(func() bool { return t.loading.Get() }).
				OnClick(a.refreshTree).Children(func() {
				ui.Icon(icons.refresh).Style(s.Width(14), s.Height(14))
			})
		})

		ui.Show(func() bool { return t.filterOpen.Get() }, func() {
			ui.Row().Style(pad(0, 10, 6, 10)).Children(func() {
				ui.TextInput(t.filter).
					Placeholder(bridge.Tr("objectTree.filterPlaceholder")).
					Label(bridge.Tr("objectTree.filterPlaceholder")).
					Style(s.Grow(1), s.Height(22), fs(11))
			})
		}, func() {})

		ui.Show(func() bool { return t.loading.Get() }, func() {
			ui.Row().Style(pad(8, 10), gap(6), s.Align(s.Center)).Children(func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
				ui.Text(bridge.Tr("objectTree.loading")).Style(groupEmpty)
			})
		}, func() {
			ui.Show(func() bool { return t.err.Get() != "" }, func() {
				ui.Column().Style(pad(8, 10), gap(6)).Children(func() {
					ui.Text(func() string {
						return tr("objectTree.loadFailed", "error", t.err.Get())
					}).Style(fs(11), s.TextColor(colorDanger), s.LineHeight(1.35))
					ui.Button(bridge.Tr("sidebar.retry")).Style(s.Height(22), fs(11)).OnClick(a.refreshTree)
				})
			}, func() {
				ui.Show(func() bool {
					return t.loadedRoots.Get() && len(t.roots.Get()) == 0
				}, func() {
					ui.Text(bridge.Tr("objectTree.empty")).Style(pad(8, 10), fs(11), s.TextColor(colorTextTertiary))
				}, func() {
					// A single click on a database (schema-less drivers) or a
					// schema opens its tables overview, as the old tree did;
					// double-click still expands the node.
					ui.Watch(t.sel.Get, func(key, _ string) {
						if key == "" {
							return
						}
						n := t.find(key)
						if n == nil {
							return
						}
						switch n.kind {
						case treeDatabase:
							if !a.drivers[t.driver].Capabilities.Schemas {
								a.openTablesTab(n)
							}
						case treeSchema:
							a.openTablesTab(n)
						}
					})
					ui.Effect(func() {
						t.open.Keys()
						t.version.Get()
						a.loadExpanded()
					})
					ui.Show(func() bool {
						return t.filter.Get() != "" && len(t.visibleRoots()) == 0
					}, func() {
						ui.Text(bridge.Tr("objectTree.noMatches")).Style(pad(8, 10), fs(11),
							s.TextColor(colorTextTertiary))
					}, func() {})
					ui.Tree(func() []*treeNode { return t.visibleRoots() },
						func(n *treeNode) string { return n.key },
						func(n *treeNode) []*treeNode { return t.children(n) },
						func(n *treeNode, _ ui.TreeRow) { a.treeNodeRow(n) },
					).Select(t.sel).Expanded(t.open).RowHeight(24).
						OnActivate(a.activateTree).
						RowLabel(func(n *treeNode) string { return n.label }).
						Label(bridge.Tr("objectTree.title")).
						Style(s.Grow(1))
				})
			})
		})
	})
}

func (a *App) treeNodeRow(n *treeNode) {
	row := ui.Row().Style(treeRowStyle).ContextMenu(a.treeMenu(n))
	if n.kind == treeEmpty {
		row.Children(func() {
			ui.Text(n.label).Style(fs(11), s.TextColor(colorTextTertiary), s.NoWrap(true))
		})
		return
	}
	row.Children(func() {
		if icon := treeIcon(n.kind); icon != nil {
			ui.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(colorTextSecondary))
		}
		ui.Text(n.label).Style(treeName)
		if n.kind == treeColumn {
			if n.column.IsPrimaryKey {
				ui.Text("PK").Style(treeBadge)
			}
			ui.Box().Style(s.Grow(1))
			ui.Text(n.column.NativeType).Style(treeColumnType).Tooltip(n.column.Comment)
			return
		}
		if n.groupKind() && n.count != nil {
			ui.Show(func() bool { return n.count.Get() > 0 }, func() {
				ui.Text(func() string { return fmt.Sprint(n.count.Get()) }).Style(treeCount)
			}, func() {})
		}
	})
}

// refreshTreeColumns drops a table's loaded columns so the next expansion
// reads them again.
func (a *App) refreshTreeColumns(n *treeNode) {
	if n == nil || a.tree == nil {
		return
	}
	n.loaded = false
	n.kids = nil
	a.tree.version.Update(func(v int) int { return v + 1 })
	if a.tree.open.PeekHas(n.key) {
		a.loadNode(n)
	}
}

// loadTreeDatabases reads the saved database filter of the connection.
func (a *App) loadTreeDatabases(connID string) {
	if a.deps.Settings == nil || connID == "" {
		return
	}
	settings := a.deps.Settings
	go func() {
		raw, err := settings.TreeDatabases(context.Background(), connID)
		if err != nil || raw == "" {
			return
		}
		var dbs []string
		if json.Unmarshal([]byte(raw), &dbs) != nil {
			return
		}
		a.post(func() {
			if a.tree.connID == connID {
				a.tree.onlyDBs.Set(dbs)
			}
		})
	}()
}

// saveTreeDatabases stores which databases the tree shows; empty means all.
func (a *App) saveTreeDatabases(connID string, dbs []string) {
	if a.deps.Settings == nil || connID == "" {
		return
	}
	raw := ""
	if len(dbs) > 0 {
		encoded, err := json.Marshal(dbs)
		if err != nil {
			return
		}
		raw = string(encoded)
	}
	settings := a.deps.Settings
	go func() { _ = settings.SetTreeDatabases(context.Background(), connID, raw) }()
}

// treeDBFilterDialogs picks the databases the tree shows.
func (a *App) treeDBFilterDialogs() {
	ui.DialogFor(a.tree.dbFilterOpen, func(_ bool, panel ui.Element) {
		t := a.tree
		connID := t.connID
		panel.Style(s.Width(420))
		var dbs []string
		for _, n := range t.roots.Peek() {
			if n.kind == treeDatabase {
				dbs = append(dbs, n.db)
			}
		}
		only := t.onlyDBs.Peek()
		all := len(only) == 0
		selected := make(map[string]*ui.Signal[bool], len(dbs))
		for _, db := range dbs {
			selected[db] = ui.NewSignal(all || slices.Contains(only, db))
		}
		search := ui.NewSignal("")
		close := func() { t.dbFilterOpen.Set(false) }
		apply := func() {
			chosen := make([]string, 0, len(dbs))
			for _, db := range dbs {
				if selected[db].Peek() {
					chosen = append(chosen, db)
				}
			}
			if len(chosen) == len(dbs) {
				chosen = nil
			}
			t.onlyDBs.Set(chosen)
			a.saveTreeDatabases(connID, chosen)
			close()
		}
		visible := func() []string {
			q := strings.ToLower(strings.TrimSpace(search.Get()))
			if q == "" {
				return dbs
			}
			out := make([]string, 0, len(dbs))
			for _, db := range dbs {
				if strings.Contains(strings.ToLower(db), q) {
					out = append(out, db)
				}
			}
			return out
		}
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(bridge.Tr("objectTree.filterDatabases")).Style(fs(15), s.FontWeight(s.Semibold),
				s.TextColor(colorTextPrimary))
			ui.TextInput(search).Placeholder(bridge.Tr("objectTree.filterPlaceholder")).
				Label(bridge.Tr("objectTree.filterDatabases")).Style(s.Width(s.Fill))
			ui.ScrollView().Style(s.MaxHeight(280)).Children(func() {
				ui.Column().Style(gap(2)).Children(func() {
					ui.For(visible, func(db string) string { return db }, func(db string) {
						ui.Row().Style(pad(2, 4), gap(6), s.Align(s.Center)).Children(func() {
							ui.Checkbox(selected[db], db)
						})
					})
				})
			})
			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Button(bridge.Tr("objectTree.selectAll")).Style(s.Height(22), fs(11)).OnClick(func() {
					for _, sig := range selected {
						sig.Set(true)
					}
				})
				ui.Button(bridge.Tr("objectTree.selectNone")).Style(s.Height(22), fs(11)).OnClick(func() {
					for _, sig := range selected {
						sig.Set(false)
					}
				})
				ui.Box().Style(s.Grow(1))
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("common.apply")).OnClick(apply)
			})
		})
	})
}
