package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	objtree "catdb/internal/nativeapp/tree"
	"catdb/internal/storage"
	"catdb/locales"
)

func TestBuildRootsGroupsByCapability(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	a.Tree.Reset("1", "mysql")
	// The fake driver has views and no schema level.
	roots := objtree.BuildRoots(a, []string{"app"})
	if len(roots) != 1 {
		t.Fatalf("roots = %+v", roots)
	}
	root := roots[0]
	if root.Kind != core.TreeDatabase || root.Label != "app" {
		t.Fatalf("root = %+v", root)
	}
	if !root.Loaded || len(root.Kids) != 3 {
		t.Fatalf("root kids = %+v", root.Kids)
	}
	wantKinds := []core.TreeKind{core.TreeTables, core.TreeViews, core.TreeQueries}
	for i, k := range wantKinds {
		if root.Kids[i].Kind != k {
			t.Fatalf("kid %d = %+v, want kind %d", i, root.Kids[i], k)
		}
		if root.Kids[i].Loaded {
			t.Fatalf("category %d should load lazily", i)
		}
	}
}

func TestTreeChildrenShowArrowUntilLoaded(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	a.Tree.Reset("1", "mysql")
	roots := objtree.BuildRoots(a, []string{"app"})
	group := roots[0].Kids[0]

	if kids := a.Tree.Children(group); kids == nil || len(kids) != 0 {
		t.Fatalf("unloaded category children = %v, want non-nil empty", kids)
	}
	group.Kids = []*core.TreeNode{{Key: "tb:app/x", Kind: core.TreeTable, Label: "x"}}
	group.Loaded = true
	if kids := a.Tree.Children(group); len(kids) != 1 {
		t.Fatalf("loaded category children = %v", kids)
	}
}

func TestTreeRendersExpandedDatabases(t *testing.T) {
	fake := &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	}
	a := newTestApp(t, fake)
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"app"}))
	a.Tree.LoadedRoots.Set(true)
	a.Tree.Open.Add("db:app")
	a.M.Sel.Set("1")

	tt := tester(a)
	for _, want := range []string{"Local MySQL", "Objects", "app", "Tables", "Views", "Queries"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in tree: %q", want, tt.Texts())
		}
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("signals read once, outside any binding: %v", got)
	}
}

// A slow branch shows a loading row while its children are read, rather
// than opening onto nothing.
func TestTreeShowsLoadingWhileChildrenLoad(t *testing.T) {
	release := make(chan struct{})
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	})
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.tables = map[string][]dbdriver.TableInfo{
		scopeKey("app", ""): {{Name: "users"}},
	}
	meta.tablesWait = release
	a.M.Sel.Set("1")
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"app"}))
	a.Tree.LoadedRoots.Set(true)
	a.Tree.Open.Add("db:app")
	a.Tree.Open.Add("grp:tb:app")

	tt := tester(a)
	tt.Advance(10 * time.Millisecond)
	tt.Frame()
	if !tt.HasText(locales.ObjectTreeLoading()) {
		t.Fatalf("no loading row: %q", tt.Texts())
	}
	// The row itself carries the loading text; its spinner paints beside it
	// without an accessible node of its own.
	busy := false
	for _, n := range tt.AccessAll() {
		if n.Name == locales.ObjectTreeLoading() {
			busy = true
		}
	}
	if !busy {
		t.Fatal("the loading row is not reachable")
	}

	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tt.HasText("users") {
			break
		}
	}
	if !tt.HasText("users") {
		t.Fatalf("the branch did not load: %q", tt.Texts())
	}
}

func TestTreeFilterKeepsAncestors(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	a.Tree.Reset("1", "mysql")
	roots := objtree.BuildRoots(a, []string{"app", "zoo"})
	tables := roots[0].Kids[0]
	tables.Kids = []*core.TreeNode{{Key: "tb:app/users", Kind: core.TreeTable, Label: "users", Db: "app"}}
	tables.Loaded = true
	a.Tree.Roots.Set(roots)
	a.Tree.Filter.Set("user")

	got := a.Tree.VisibleRoots()
	if len(got) != 1 || got[0].Label != "app" {
		t.Fatalf("filtered roots = %+v", got)
	}
	if len(got[0].Kids) != 1 || len(got[0].Kids[0].Kids) != 1 {
		t.Fatalf("filtered children = %+v", got[0].Kids)
	}
	if got[0].Kids[0].Kids[0].Label != "users" {
		t.Fatalf("table = %q", got[0].Kids[0].Kids[0].Label)
	}

	a.Tree.Filter.Set("nothing")
	if got := a.Tree.VisibleRoots(); len(got) != 0 {
		t.Fatalf("no-match roots = %+v", got)
	}
}

func TestTreeFilterShowsNoMatches(t *testing.T) {
	fake := &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	}
	a := newTestApp(t, fake)
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"app"}))
	a.Tree.LoadedRoots.Set(true)
	a.M.Sel.Set("1")

	tt := tester(a)
	a.Tree.FilterOpen.Set(true)
	a.Tree.Filter.Set("zzz")
	tt.Frame()
	if !tt.HasText(locales.ObjectTreeNoMatches()) {
		t.Fatalf("missing no-matches hint: %q", tt.Texts())
	}
}

func TestTreeTableColumnsLoad(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	a.Tree.Reset("1", "mysql")
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.columns = func(table string) []dbdriver.ColumnMeta {
		return []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", IsPrimaryKey: true},
			{Name: "name", NativeType: "VARCHAR(64)", Comment: "display name"},
		}
	}
	roots := objtree.BuildRoots(a, []string{"app"})
	a.Tree.Roots.Set(roots)
	group := roots[0].Kids[0]
	node := &core.TreeNode{Key: "tb:app/users", Kind: core.TreeTable, Label: "users", Db: "app", Table: "users"}
	group.Kids = []*core.TreeNode{node}
	group.Loaded = true
	tt := tester(a)
	objtree.LoadNode(a, node)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if node.Loaded {
			break
		}
	}
	if !node.Loaded || len(node.Kids) != 2 {
		t.Fatalf("columns = %+v", node.Kids)
	}
	if node.Kids[0].Kind != core.TreeColumn || node.Kids[0].Label != "id" || !node.Kids[0].Column.IsPrimaryKey {
		t.Fatalf("first column = %+v", node.Kids[0])
	}
	if node.Kids[1].Column.Comment != "display name" {
		t.Fatalf("column meta = %+v", node.Kids[1].Column)
	}
	objtree.RefreshTreeColumns(a, node)
	if node.Loaded || node.Kids != nil {
		t.Fatal("refresh did not drop the cached columns")
	}
}

func TestTreeDatabaseFilter(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"app", "zoo"}))
	if got := len(a.Tree.VisibleRoots()); got != 2 {
		t.Fatalf("roots = %d", got)
	}
	a.Tree.OnlyDBs.Set([]string{"zoo"})
	got := a.Tree.VisibleRoots()
	if len(got) != 1 || got[0].Label != "zoo" {
		t.Fatalf("filtered roots = %+v", got)
	}
	a.Tree.OnlyDBs.Set(nil)
	if got := len(a.Tree.VisibleRoots()); got != 2 {
		t.Fatalf("cleared filter kept %d roots", got)
	}
}

func TestTreeDatabaseFilterLoads(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	selectConn(a, "1")
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"app", "zoo"}))
	settings := a.Deps.Settings.(*fakeSettings)
	settings.treeDBs = `["zoo"]`
	tt := tester(a)
	objtree.LoadTreeDatabases(a, "1")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(a.Tree.OnlyDBs.Peek()) == 1 {
			break
		}
	}
	if got := a.Tree.OnlyDBs.Peek(); len(got) != 1 || got[0] != "zoo" {
		t.Fatalf("saved filter = %+v", got)
	}
}

func TestTreeDatabaseFilterDropdown(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	selectConn(a, "1")
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"app", "zoo"}))
	tt := tester(a)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%s: %v, %q", label, err, tt.Texts())
		}
		tt.Frame()
	}
	saved := func() string {
		t.Helper()
		select {
		case <-a.Tree.DBFilterSaved:
			return a.Deps.Settings.(*fakeSettings).treeDBs
		case <-time.After(2 * time.Second):
			t.Fatal("filter save timed out")
			return ""
		}
	}
	click("2/2")
	if tt.HasText(locales.CommonApply()) || !tt.HasText(locales.ObjectTreeSelectNone()) {
		t.Fatalf("expected immediate selection menu: %q", tt.Texts())
	}
	tt.Type("ZOO")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if roots := a.Tree.VisibleRoots(); len(roots) != 1 || roots[0].Db != "app" || !tt.HasText("1/2") {
		t.Fatalf("filtered roots = %v, %q", roots, tt.Texts())
	}
	click(locales.ObjectTreeSelectMatches())
	if !tt.HasText("2/2") {
		t.Fatalf("select matches: %q", tt.Texts())
	}
	click(locales.ObjectTreeClearMatches())
	if raw := saved(); raw != `["app"]` {
		t.Fatalf("clearing matches changed hidden choices: %q", raw)
	}
	click("zoo")
	if !tt.HasText("2/2") {
		t.Fatalf("clicking a database row did not toggle it: %q", tt.Texts())
	}
	click(locales.TableFilterClear())
	click(locales.ObjectTreeSelectNone())
	if len(a.Tree.VisibleRoots()) != 0 || !tt.HasText("0/2") {
		t.Fatalf("select none: %q", tt.Texts())
	}
	if raw := saved(); raw != "[]" {
		t.Fatalf("saved empty selection = %q", raw)
	}
	click(locales.ObjectTreeSelectAll())
	if a.Tree.OnlyDBs.Peek() != nil || !tt.HasText("2/2") {
		t.Fatalf("select all: %q", tt.Texts())
	}
	click(locales.AgentDone())
	if a.Tree.DBFilterOpen.Peek() {
		t.Fatal("done did not dismiss the dropdown")
	}
	click("2/2")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.Tree.DBFilterOpen.Peek() {
		t.Fatal("escape did not dismiss the dropdown")
	}
	if raw := saved(); raw != "" {
		t.Fatalf("saved filter = %q", raw)
	}
}

func TestTreeDatabaseFilterGlass(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	selectConn(a, "1")
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"app", "zoo"}))
	tt := tester(a)
	for _, tc := range []struct{ native, reduce bool }{{false, false}, {true, false}, {true, true}} {
		tt.SetNativeGlass(tc.native)
		tt.SetPreferences(ui.Preferences{ReduceTransparency: tc.reduce})
		a.Tree.DBFilterOpen.Set(true)
		tt.Frame()
		tt.Frame()
		r, ok := tt.Find(locales.ToolsDatabase())
		if !ok {
			t.Fatal("missing header")
		}
		img := tt.Image()
		// The test surface leaves a transparent cutout for the system glass.
		transparent := false
		for y := int(r.Y); y < int(r.Y+r.H); y++ {
			for x := int(r.X); x < int(r.X+r.W); x++ {
				if img.RGBAAt(x, y).A == 0 {
					transparent = true
				}
			}
		}
		if transparent != (tc.native && !tc.reduce) {
			t.Errorf("%+v header %v transparent=%v", tc, r, transparent)
		}
		a.Tree.DBFilterOpen.Set(false)
		tt.Frame()
	}
}

func TestTreeDatabaseFilterHighlightFollowsMenu(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	selectConn(a, "1")
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"app", "zoo"}))
	tt := tester(a)
	t.Cleanup(tt.Close)
	tt.Frame()

	button, ok := tt.AccessNamed(locales.ObjectTreeFilterDatabases())
	if !ok {
		t.Fatal("missing database filter")
	}
	r := button.UnclippedBounds
	// Sample the fill inside the border and before the label.
	x, y := int(r.X)+3, int(r.Center().Y)
	idle := tt.Image().RGBAAt(x, y)
	a.Tree.OnlyDBs.Set([]string{"app"})
	tt.Frame()
	if !tt.HasText("1/2") || tt.Image().RGBAAt(x, y) != idle {
		t.Fatal("filtered count should use the idle button style while the menu is closed")
	}
	a.Tree.DBFilterOpen.Set(true)
	tt.Frame()
	if tt.Image().RGBAAt(x, y) == idle {
		t.Fatal("open menu should highlight the database filter")
	}
}

func TestClickingDatabaseOpensTablesOverview(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}, live: []string{"1"}})
	a.Deps.Metadata.(*fakeMetadata).dbs = []string{"app", "zoo"}
	selectConn(a, "1")
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"app", "zoo"}))
	tt := tester(a)
	tt.Frame()
	if err := tt.Click("app"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tabs := core.TabsForConn(a, "1")
	if len(tabs) != 1 || tabs[0].Kind != wtab.TabTables || tabs[0].Tables == nil || tabs[0].Tables.Db != "app" {
		t.Fatalf("click did not open the tables overview: %+v", tabs)
	}
}
