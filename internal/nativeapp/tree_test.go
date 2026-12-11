package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/storage"
)

func TestBuildRootsGroupsByCapability(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	a.tree.reset("1", "mysql")
	// The fake driver has views and no schema level.
	roots := a.buildRoots([]string{"app"})
	if len(roots) != 1 {
		t.Fatalf("roots = %+v", roots)
	}
	root := roots[0]
	if root.kind != treeDatabase || root.label != "app" {
		t.Fatalf("root = %+v", root)
	}
	if !root.loaded || len(root.kids) != 3 {
		t.Fatalf("root kids = %+v", root.kids)
	}
	wantKinds := []treeKind{treeTables, treeViews, treeQueries}
	for i, k := range wantKinds {
		if root.kids[i].kind != k {
			t.Fatalf("kid %d = %+v, want kind %d", i, root.kids[i], k)
		}
		if root.kids[i].loaded {
			t.Fatalf("category %d should load lazily", i)
		}
	}
}

func TestTreeChildrenShowArrowUntilLoaded(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	a.tree.reset("1", "mysql")
	roots := a.buildRoots([]string{"app"})
	group := roots[0].kids[0]

	if kids := a.tree.children(group); kids == nil || len(kids) != 0 {
		t.Fatalf("unloaded category children = %v, want non-nil empty", kids)
	}
	group.kids = []*treeNode{{key: "tb:app/x", kind: treeTable, label: "x"}}
	group.loaded = true
	if kids := a.tree.children(group); len(kids) != 1 {
		t.Fatalf("loaded category children = %v", kids)
	}
}

func TestTreeRendersExpandedDatabases(t *testing.T) {
	fake := &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	}
	a := newTestApp(t, fake)
	a.tree.reset("1", "mysql")
	a.tree.roots.Set(a.buildRoots([]string{"app"}))
	a.tree.loadedRoots.Set(true)
	a.tree.open.Add("db:app")
	a.m.sel.Set("1")

	tt := ui.NewTester(a.view, 1200, 760)
	for _, want := range []string{"Local MySQL", "Objects", "app", "Tables", "Views", "Queries"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in tree: %q", want, tt.Texts())
		}
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("signals read once, outside any binding: %v", got)
	}
}

func TestTreeFilterKeepsAncestors(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	a.tree.reset("1", "mysql")
	roots := a.buildRoots([]string{"app", "zoo"})
	tables := roots[0].kids[0]
	tables.kids = []*treeNode{{key: "tb:app/users", kind: treeTable, label: "users", db: "app"}}
	tables.loaded = true
	a.tree.roots.Set(roots)
	a.tree.filter.Set("user")

	got := a.tree.visibleRoots()
	if len(got) != 1 || got[0].label != "app" {
		t.Fatalf("filtered roots = %+v", got)
	}
	if len(got[0].kids) != 1 || len(got[0].kids[0].kids) != 1 {
		t.Fatalf("filtered children = %+v", got[0].kids)
	}
	if got[0].kids[0].kids[0].label != "users" {
		t.Fatalf("table = %q", got[0].kids[0].kids[0].label)
	}

	a.tree.filter.Set("nothing")
	if got := a.tree.visibleRoots(); len(got) != 0 {
		t.Fatalf("no-match roots = %+v", got)
	}
}

func TestTreeFilterShowsNoMatches(t *testing.T) {
	fake := &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	}
	a := newTestApp(t, fake)
	a.tree.reset("1", "mysql")
	a.tree.roots.Set(a.buildRoots([]string{"app"}))
	a.tree.loadedRoots.Set(true)
	a.m.sel.Set("1")

	tt := ui.NewTester(a.view, 1200, 760)
	a.tree.filterOpen.Set(true)
	a.tree.filter.Set("zzz")
	tt.Frame()
	if !tt.HasText(bridge.Tr("objectTree.noMatches")) {
		t.Fatalf("missing no-matches hint: %q", tt.Texts())
	}
}

func TestTreeTableColumnsLoad(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	a.tree.reset("1", "mysql")
	meta := a.deps.Metadata.(*fakeMetadata)
	meta.columns = func(table string) []dbdriver.ColumnMeta {
		return []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", IsPrimaryKey: true},
			{Name: "name", NativeType: "VARCHAR(64)", Comment: "display name"},
		}
	}
	roots := a.buildRoots([]string{"app"})
	a.tree.roots.Set(roots)
	group := roots[0].kids[0]
	node := &treeNode{key: "tb:app/users", kind: treeTable, label: "users", db: "app", table: "users"}
	group.kids = []*treeNode{node}
	group.loaded = true
	tt := ui.NewTester(a.view, 1200, 760)
	a.loadNode(node)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if node.loaded {
			break
		}
	}
	if !node.loaded || len(node.kids) != 2 {
		t.Fatalf("columns = %+v", node.kids)
	}
	if node.kids[0].kind != treeColumn || node.kids[0].label != "id" || !node.kids[0].column.IsPrimaryKey {
		t.Fatalf("first column = %+v", node.kids[0])
	}
	if node.kids[1].column.Comment != "display name" {
		t.Fatalf("column meta = %+v", node.kids[1].column)
	}
	a.refreshTreeColumns(node)
	if node.loaded || node.kids != nil {
		t.Fatal("refresh did not drop the cached columns")
	}
}

func TestTreeDatabaseFilter(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	a.tree.reset("1", "mysql")
	a.tree.roots.Set(a.buildRoots([]string{"app", "zoo"}))
	if got := len(a.tree.visibleRoots()); got != 2 {
		t.Fatalf("roots = %d", got)
	}
	a.tree.onlyDBs.Set([]string{"zoo"})
	got := a.tree.visibleRoots()
	if len(got) != 1 || got[0].label != "zoo" {
		t.Fatalf("filtered roots = %+v", got)
	}
	a.tree.onlyDBs.Set(nil)
	if got := len(a.tree.visibleRoots()); got != 2 {
		t.Fatalf("cleared filter kept %d roots", got)
	}
}

func TestTreeDatabaseFilterLoads(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	a.selectConn("1")
	a.tree.reset("1", "mysql")
	a.tree.roots.Set(a.buildRoots([]string{"app", "zoo"}))
	settings := a.deps.Settings.(*fakeSettings)
	settings.treeDBs = `["zoo"]`
	tt := ui.NewTester(a.view, 1200, 760)
	a.loadTreeDatabases("1")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(a.tree.onlyDBs.Peek()) == 1 {
			break
		}
	}
	if got := a.tree.onlyDBs.Peek(); len(got) != 1 || got[0] != "zoo" {
		t.Fatalf("saved filter = %+v", got)
	}
}

func TestTreeDatabaseFilterDialogApplyLabel(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	a.selectConn("1")
	a.tree.reset("1", "mysql")
	a.tree.roots.Set(a.buildRoots([]string{"app", "zoo"}))
	tt := ui.NewTester(a.view, 1200, 760)
	a.tree.dbFilterOpen.Set(true)
	tt.Frame()
	if !tt.HasText(bridge.Tr("common.apply")) || tt.HasText("common.apply") {
		t.Fatalf("apply label missing: %q", tt.Texts())
	}
	if tt.HasText(bridge.Tr("objectTree.filterDatabasesHint")) {
		t.Fatalf("filter hint should be gone: %q", tt.Texts())
	}
}

func TestClickingDatabaseOpensTablesOverview(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	a.selectConn("1")
	a.tree.reset("1", "mysql")
	a.tree.roots.Set(a.buildRoots([]string{"app", "zoo"}))
	tt := ui.NewTester(a.view, 1200, 760)
	tt.Frame()
	if err := tt.Click("app"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tabs := a.tabsForConn("1")
	if len(tabs) != 1 || tabs[0].kind != tabTables || tabs[0].tables == nil || tabs[0].tables.db != "app" {
		t.Fatalf("click did not open the tables overview: %+v", tabs)
	}
}
