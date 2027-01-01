package nativeapp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	objtree "catdb/internal/nativeapp/tree"
	wspace "catdb/internal/nativeapp/workspace"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func liveApp(t *testing.T) *core.App {
	t.Helper()
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	})
	selectConn(a, "1")
	return a
}

func TestQueryTabLifecycle(t *testing.T) {
	a := liveApp(t)
	overview := pinnedOverview(a, "1")
	if overview == nil {
		t.Fatal("the connection should have its pinned overview")
	}
	if core.ActiveTab(a) != overview {
		t.Fatal("the overview should be the default tab")
	}
	tab := query.NewQueryTab(a, "1", "", "", "", "", "", "")
	if core.ActiveTab(a) != tab {
		t.Fatal("a new tab should become active")
	}
	if got := query.VisibleTabs(a); len(got) != 2 || got[0] != overview || got[1] != tab {
		t.Fatalf("visible tabs = %v", got)
	}

	query.RequestCloseTab(a, tab)
	if a.CloseTab.Peek() != nil {
		t.Fatal("a clean tab closes without asking")
	}
	if got := query.VisibleTabs(a); len(got) != 1 || got[0] != overview {
		t.Fatalf("tabs = %v after close", a.Tabs.Peek())
	}

	tab = query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	tab.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- edited\n"})
	if !tab.Dirty() {
		t.Fatal("editing should mark the tab dirty")
	}
	query.RequestCloseTab(a, tab)
	if a.CloseTab.Peek() != tab {
		t.Fatal("a dirty tab should ask before closing")
	}
	query.CloseTabNow(a, tab)
	if got := query.VisibleTabs(a); len(got) != 1 || got[0] != overview {
		t.Fatalf("tabs = %v after discarding", a.Tabs.Peek())
	}
}

// A short SQL statement must not scroll (and so must not show a scrollbar):
// the query editor only scrolls when its text is taller than the pane, not
// past its last line.
func TestShortSQLDoesNotScroll(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id\nFROM t\nWHERE id = 1", "Query 1", "", "", "", "")
	tt := tester(a)
	tt.Frame()
	tt.Frame()
	if tab.State.ViewportHeight() <= 0 {
		t.Fatal("query editor has no viewport")
	}
	tab.State.SetScrollY(1000)
	if got := tab.State.ScrollY(); got != 0 {
		t.Fatalf("three-line SQL scrolled to %v, so the editor shows a scrollbar", got)
	}
}

func TestTabTooltipNamesTheUserAndHost(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "Query 1", "", "", "", "")
	tt := ui.NewTester(func() { view(a) }, 800, 600)
	tt.Frame()
	desc := ""
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleTab && info.Name == tab.Title.Peek() {
			desc = info.Description
			break
		}
	}
	if desc == "" {
		t.Fatalf("the tab has no tooltip: %q", tt.Texts())
	}
	for _, want := range []string{"Query 1", "Local MySQL", "root@127.0.0.1"} {
		if !strings.Contains(desc, want) {
			t.Fatalf("tab tooltip %q lacks %q", desc, want)
		}
	}
}

func TestNewTabScrollsIntoView(t *testing.T) {
	a := liveApp(t)
	overview := pinnedOverview(a, "1")
	// Narrow, but not below the main pane's minimum width (the toolbar's
	// content), so the tab strip still has to scroll.
	tt := ui.NewTester(func() { view(a) }, 900, 760)
	pinned, ok := tt.Find(overview.Title.Peek())
	if !ok {
		t.Fatal("pinned overview tab is missing")
	}
	var last *wtab.WorkspaceTab
	for range 20 {
		last = query.NewQueryTab(a, "1", "", "", "", "", "", "")
		tt.Frame()
	}
	rect, ok := tt.Find(last.Title.Peek())
	if !ok {
		t.Fatalf("tab %q not found: %q", last.Title.Peek(), tt.Texts())
	}
	if rect.X < pinned.X+pinned.W || rect.X+rect.W > 900 {
		t.Fatalf("the new tab should scroll into view: %v in a 900 wide window", rect)
	}
	tt.SendScroll(rect.Center(), ui.ScrollEvent{DY: -160})
	scrolled, _ := tt.Find(last.Title.Peek())
	if scrolled.X <= rect.X {
		t.Fatalf("the vertical wheel should scroll the tabs horizontally: before=%v after=%v", rect, scrolled)
	}
	if current, _ := tt.Find(overview.Title.Peek()); current != pinned {
		t.Fatalf("the overview tab should stay fixed: before=%v after=%v", pinned, current)
	}
	tt.Scroll(pinned.Center(), 160, 0)
	if restored, _ := tt.Find(last.Title.Peek()); restored.X != rect.X {
		t.Fatalf("a horizontal gesture over the pinned tab should scroll the strip: before=%v after=%v", rect, restored)
	}
}

func TestQueryTabDirtyDotAndDialog(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	tab.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- edited\n"})
	query.RequestCloseTab(a, tab)

	tt := tester(a)
	if !tt.HasText(locales.WorkspaceCloseTitle()) {
		t.Fatalf("missing close dialog: %q", tt.Texts())
	}
	if err := tt.Click(locales.WorkspaceDiscard()); err != nil {
		t.Fatal(err)
	}
	if got := query.VisibleTabs(a); len(got) != 1 || !got[0].Pinned {
		t.Fatalf("tabs = %v after discard", a.Tabs.Peek())
	}
}

func TestNewQueryAppendsAfterThePinnedOverview(t *testing.T) {
	a := liveApp(t)
	overview := pinnedOverview(a, "1")
	tt := tester(a)
	if !tt.HasText(locales.TablesTitle()) {
		t.Fatalf("missing overview tab: %q", tt.Texts())
	}
	if err := tt.Click("New Query"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tabs := query.VisibleTabs(a)
	if len(tabs) != 2 || tabs[0] != overview || tabs[1].Kind != wtab.TabQuery {
		t.Fatalf("tabs = %v", tabs)
	}
	if !tt.HasText("Query 1") {
		t.Fatalf("missing tab title: %q", tt.Texts())
	}
}

func TestResultGridRenders(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	columns := []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT"}, {Name: "name", NativeType: "VARCHAR"}}
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     columns,
		Rows:        [][]any{{int64(1), "Ada"}, {int64(2), nil}},
		RowsTotal:   2,
		Done:        true,
		ElapsedMs:   3,
		IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))

	tt := tester(a)
	for _, want := range []string{"Query 1", "id", "name", "Ada", "NULL", "2 rows · 3 ms"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in results: %q", want, tt.Texts())
		}
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("signals read once, outside any binding: %v", got)
	}
}

func TestSaveQueryPersistsSQL(t *testing.T) {
	a := liveApp(t)
	saved := &fakeSavedQueries{}
	a.Deps.SavedQueries = saved
	tab := query.NewQueryTab(a, "1", "SELECT 1", "Query 1", "", "", "", "")
	tab.Buffer.Edit(editor.Edit{Start: 0, End: 8, Text: "SELECT 2"})
	query.SaveQueryAs(a, tab, "My Query")

	if len(saved.saved) != 1 {
		t.Fatalf("saved = %+v", saved.saved)
	}
	got := saved.saved[0]
	if got.Name != "My Query" || got.SQLText != "SELECT 2" || got.ConnID != "1" {
		t.Fatalf("saved query = %+v", got)
	}
	if tab.SavedID == "" || tab.Title.Peek() != "My Query" {
		t.Fatalf("tab not updated: id=%q title=%q", tab.SavedID, tab.Title.Peek())
	}
	if tab.Buffer.Modified() {
		t.Fatal("saving should mark the buffer saved")
	}
}

func TestSaveBeforeCloseClosesTab(t *testing.T) {
	a := liveApp(t)
	saved := &fakeSavedQueries{}
	a.Deps.SavedQueries = saved
	tab := query.NewQueryTab(a, "1", "SELECT 1", "Query 1", "", "", "", "")
	tab.Buffer.Edit(editor.Edit{Start: 0, End: 8, Text: "SELECT 2"})
	a.SaveThenClose = tab
	if !query.SaveQueryAs(a, tab, "Closing Query") {
		t.Fatal("save failed")
	}
	if got := query.VisibleTabs(a); len(got) != 1 || !got[0].Pinned {
		t.Fatalf("tab not closed after saving: %d tabs", len(a.Tabs.Peek()))
	}
	if len(saved.saved) != 1 || saved.saved[0].Name != "Closing Query" {
		t.Fatalf("saved = %+v", saved.saved)
	}
}

func TestDisplayCell(t *testing.T) {
	cases := []struct {
		v    any
		want string
	}{
		{nil, "NULL"},
		{"plain", "plain"},
		{"two\nlines", "two…"},
		{[]byte{1, 2, 3}, "bytes(3)"},
		{int64(42), "42"},
		{3.5, "3.5"},
		{true, "true"},
		{time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "2026-01-02 03:04:05"},
	}
	for _, c := range cases {
		if got := wtab.DisplayCell(c.v); got != c.want {
			t.Errorf("displayCell(%v) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestGridText(t *testing.T) {
	cases := []struct {
		v    any
		want string
	}{
		{nil, "NULL"},
		{"plain", "plain"},
		{"two\nlines", "two↵lines"},
		{"\r\nlead", "↵lead"},
		{"a\tb", "a b"},
		{"a\n", "a↵"},
		{strings.Repeat("x", wtab.GridPreviewMax+10), strings.Repeat("x", wtab.GridPreviewMax) + "…"},
	}
	for _, c := range cases {
		if got := wtab.GridText(c.v); got != c.want {
			t.Errorf("gridText(%v) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestApplyExecResult(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "UPDATE t SET x = 1", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		IsResultSet:    false,
		ExecResult:     &dbdriver.ExecResult{RowsAffected: 3, LastInsertID: 42},
		ElapsedMs:      5,
		StatementCount: 2,
	})
	if tab.IsResult.Get() {
		t.Fatal("an exec result is not a result set")
	}
	tab.Status.Set(int(query.QueryDone))
	if tab.Affected.Get() != 3 || tab.Elapsed.Get() != 5 {
		t.Fatalf("affected=%d elapsed=%d", tab.Affected.Get(), tab.Elapsed.Get())
	}
	if tab.InsertID.Get() != 42 || tab.StmtCount.Get() != 2 {
		t.Fatalf("insertID=%d statements=%d", tab.InsertID.Get(), tab.StmtCount.Get())
	}
	if got := query.QueryStatusText(tab); got != "3 affected · 5 ms" {
		t.Fatalf("status = %q", got)
	}
}

func TestCmdEnterRunsQuery(t *testing.T) {
	a := liveApp(t)
	fake := &fakeQuery{result: services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        [][]any{{int64(1)}},
		RowsTotal:   1,
		Done:        true,
		ElapsedMs:   1,
		IsResultSet: true,
	}}
	a.Deps.Query = fake
	tab := query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	tt := tester(a)
	tt.Key(ui.Cmd, ui.KeyEnter)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.Rows.Peek()) > 0 && tab.Status.Peek() == int(query.QueryDone) {
			break
		}
	}
	if len(fake.ranSQL) != 1 || fake.ranSQL[0] != "SELECT 1" {
		t.Fatalf("ran %v", fake.ranSQL)
	}
	if got := tab.Buffer.String(); got != "SELECT 1" {
		t.Fatalf("Cmd+Enter edited the buffer: %q", got)
	}
	if tab.Status.Peek() != int(query.QueryDone) || tab.Total.Peek() != 1 {
		t.Fatalf("status=%d total=%d", tab.Status.Peek(), tab.Total.Peek())
	}
}

func TestCloseOtherTabs(t *testing.T) {
	a := liveApp(t)
	overview := pinnedOverview(a, "1")
	query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	mid := query.NewQueryTab(a, "1", "SELECT 2", "", "", "", "", "")
	query.NewQueryTab(a, "1", "SELECT 3", "", "", "", "", "")

	query.CloseOtherTabs(a, mid)
	tabs := query.VisibleTabs(a)
	if len(tabs) != 2 || tabs[0] != overview || tabs[1] != mid {
		t.Fatalf("tabs after close others = %+v", tabs)
	}
}

func TestCloseTabsRefusesWhenAnotherIsDirty(t *testing.T) {
	a := liveApp(t)
	first := query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	first.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- edited\n"})
	last := query.NewQueryTab(a, "1", "SELECT 2", "", "", "", "", "")
	query.CloseTabsLeft(a, last)
	if got := len(a.Tabs.Peek()); got != 3 {
		t.Fatalf("tabs = %d, a dirty neighbour must block closing", got)
	}
}

func TestExplainShowsPlan(t *testing.T) {
	a := liveApp(t)
	q := a.Deps.Query.(*fakeQuery)
	q.explainRes = services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "plan"}},
		Rows:        [][]any{{"idx_scan"}},
		Done:        true,
		IsResultSet: true,
	}
	tt := tester(a)
	tab := query.NewQueryTab(a, "1", "SELECT * FROM t", "", "db", "", "", "")
	query.ExplainQuery(a, tab)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(q.explained) > 0 && tab.Status.Peek() == int(query.QueryDone) {
			break
		}
	}
	if len(q.explained) != 1 || q.explained[0] != "SELECT * FROM t" {
		t.Fatalf("explained = %+v", q.explained)
	}
	rows := tab.Rows.Peek()
	if len(rows) != 1 || wtab.DisplayCell(rows[0].Cells[0]) != "idx_scan" {
		t.Fatalf("plan rows = %+v", rows)
	}
}

func TestQueryManualTransaction(t *testing.T) {
	a := liveApp(t)
	q := a.Deps.Query.(*fakeQuery)
	tt := tester(a)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "", "db", "", "", "")

	query.BeginTransaction(a, tab)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.TxnID != "" {
			break
		}
	}
	if tab.TxnID == "" || !tab.TxOn.Peek() {
		t.Fatalf("transaction did not start: %+v", tab.TxnID)
	}

	query.RunQuery(a, tab, false)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.Status.Peek() == int(query.QueryDone) && len(q.ranSQL) == 1 {
			break
		}
	}
	if len(q.ranOpts) != 1 || q.ranOpts[0].TxnID != tab.TxnID {
		t.Fatalf("query opts = %+v", q.ranOpts)
	}

	query.CommitTransaction(a, tab)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.TxnID == "" && len(q.committed) == 1 {
			break
		}
	}
	if len(q.committed) != 1 || q.committed[0] != "tx-1" {
		t.Fatalf("committed = %+v", q.committed)
	}
	if tab.TxnID != "" || tab.TxOn.Peek() {
		t.Fatal("transaction state was not cleared")
	}
}

func TestClosingTabRollsBackTransaction(t *testing.T) {
	a := liveApp(t)
	q := a.Deps.Query.(*fakeQuery)
	tt := tester(a)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	query.BeginTransaction(a, tab)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.TxnID != "" {
			break
		}
	}
	query.CloseTabNow(a, tab)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(q.rolledBack) == 1 {
			break
		}
	}
	if len(q.rolledBack) != 1 {
		t.Fatalf("rolled back = %+v", q.rolledBack)
	}
}

func TestQueryNamespacePicker(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "", "db", "", "", "")
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"db", "other"}))
	if opts := query.NamespaceOptions(a, tab); len(opts) != 2 || slices.Contains(opts, locales.WorkspaceDefaultDb()) {
		t.Fatalf("namespace options = %+v", opts)
	}
	tab.NsPick.Set("other")
	query.PickNamespace(a, tab)
	if tab.Db != "other" || tab.Schema != "" {
		t.Fatalf("namespace = %q/%q", tab.Db, tab.Schema)
	}
}

func TestQueryNamespaceUsesConnectionDatabase(t *testing.T) {
	conn := testConn("1", "Local MySQL", "")
	conn.Database = "sales"
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{conn}, live: []string{"1"}})
	a.Deps.Metadata.(*fakeMetadata).dbs = []string{"accounting", "sales"}
	selectConn(a, "1")
	tt := tester(a)
	tab := query.NewQueryTab(a, "1", "", "", "", "", "", "")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.NsOptions.Peek()) == 2 {
			break
		}
	}
	if tab.Db != "sales" || tab.NsPick.Peek() != "sales" {
		t.Fatalf("the tab should open the connection's database: %q/%q", tab.Db, tab.NsPick.Peek())
	}
	if opts := query.NamespaceOptions(a, tab); slices.Contains(opts, locales.WorkspaceDefaultDb()) {
		t.Fatalf("namespace options = %+v", opts)
	}
}

func TestFormatQuery(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "select id,name from users where id=1 order by id desc", "", "db", "", "", "")
	query.FormatQuery(a, tab)
	want := "SELECT id, name\nFROM users\nWHERE id = 1\nORDER BY id DESC"
	if got := tab.Buffer.String(); got != want {
		t.Fatalf("formatted = %q, want %q", got, want)
	}
	if !tab.Dirty() {
		t.Fatal("formatting should mark the tab dirty")
	}

	blank := query.NewQueryTab(a, "1", "   ", "", "db", "", "", "")
	query.FormatQuery(a, blank)
	if got := blank.Buffer.String(); got != "   " {
		t.Fatalf("blank buffer changed: %q", got)
	}
}

func TestWorkspaceSaveAndRestore(t *testing.T) {
	settings := &fakeSettings{}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", ""), testConn("2", "Two", "")},
		live:  []string{"1", "2"},
	})
	a.Deps.Settings = settings
	a.WorkspaceRestored = true
	selectConn(a, "1")
	first := query.NewQueryTab(a, "1", "SELECT 1", "One", "db", "", "", "")
	second := query.NewQueryTab(a, "2", "SELECT 2", "Two", "db2", "", "saved-1", "Saved")
	if first == second {
		t.Fatal("tabs should differ")
	}
	core.ActivateTab(a, first.Id)
	saveWorkspace(a)

	var snap workspaceSnapshot
	if err := json.Unmarshal([]byte(settings.workspace), &snap); err != nil {
		t.Fatalf("snapshot: %v %q", err, settings.workspace)
	}
	if len(snap.Tabs) != 2 || snap.Active != 0 || snap.SelConn != "1" {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Tabs[0].SQL != "SELECT 1" || snap.Tabs[1].SavedID != "saved-1" ||
		snap.Tabs[1].Title != "Two" {
		t.Fatalf("tabs = %+v", snap.Tabs)
	}

	b := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", ""), testConn("2", "Two", "")},
		live:  []string{"1", "2"},
	})
	b.Deps.Settings = settings
	tt := ui.NewTester(func() { view(b) }, 1200, 760)
	restoreWorkspaceOnce(b)
	tt.Frame()
	tabs := b.Tabs.Peek()
	if len(tabs) != 4 {
		t.Fatalf("restored tabs = %d", len(tabs))
	}
	var queries []*wtab.WorkspaceTab
	for _, tab := range tabs {
		if tab.Kind == wtab.TabQuery {
			queries = append(queries, tab)
		}
	}
	if len(queries) != 2 || queries[0].Buffer.String() != "SELECT 1" || queries[0].Title.Peek() != "One" ||
		queries[1].Buffer.String() != "SELECT 2" || queries[1].SavedID != "saved-1" {
		t.Fatalf("restored = %+v", queries)
	}
	if pinnedOverview(b, "1") == nil || pinnedOverview(b, "2") == nil {
		t.Fatalf("restored connections lack their pinned overviews: %+v", tabs)
	}
	if core.ActiveTab(b) != queries[0] {
		t.Fatal("active tab was not restored")
	}
	if b.M.Sel.Peek() != "1" {
		t.Fatalf("selected connection = %q", b.M.Sel.Peek())
	}
}

// A restored query tab can run against a connection the sidebar did not
// open itself: when the session manager opens it lazily, the sidebar and
// tree follow the real live state, and close again with it.
func TestLazyConnectionSyncsSidebarAndTree(t *testing.T) {
	settings := &fakeSettings{workspace: `{"conn":"1","tabs":[{"connId":"1","db":"db","sql":"SELECT 1"}],"active":0}`}
	conns := &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
	}
	a := newTestApp(t, conns)
	a.Deps.Metadata = &fakeMetadata{
		dbs:    []string{"db"},
		tables: map[string][]dbdriver.TableInfo{"db": {{Name: "users"}}},
	}
	a.Deps.Settings = settings
	tt := tester(a)
	restoreWorkspaceOnce(a)
	tt.Frame()
	tt.Frame()
	if a.M.Sel.Peek() != "1" {
		t.Fatalf("selected = %q", a.M.Sel.Peek())
	}
	if a.M.Live.PeekHas("1") || a.Tree.ConnID != "" {
		t.Fatal("a restored tab should not connect its connection by itself")
	}
	var restored *wtab.WorkspaceTab
	for _, tab := range a.Tabs.Peek() {
		if tab.Kind == wtab.TabQuery {
			restored = tab
		}
	}
	if restored == nil {
		t.Fatal("no restored query tab")
	}
	if restored.NsOptions.Peek() != nil || restored.Completion.LookupScope("db", "") != nil {
		t.Fatal("a restored tab loaded metadata, which would open its connection")
	}

	// The query service opens the connection lazily.
	conns.live = []string{"1"}
	syncLiveConnections(a)
	tt.Frame()
	if !a.M.Live.PeekHas("1") {
		t.Fatal("lazy open did not make the connection live in the sidebar")
	}
	if a.Tree.ConnID != "1" {
		t.Fatalf("tree connection = %q, want the lazily opened one", a.Tree.ConnID)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		scope := restored.Completion.LookupScope("db", "")
		if restored.NsOptions.Peek() != nil && scope != nil && scope.TablesLoaded {
			break
		}
	}
	if restored.NsOptions.Peek() == nil || restored.Completion.LookupScope("db", "") == nil {
		t.Fatal("metadata did not load after the connection became live")
	}

	conns.live = nil
	syncLiveConnections(a)
	tt.Frame()
	if a.M.Live.PeekHas("1") || a.Tree.ConnID != "" {
		t.Fatalf("close left live=%v tree=%q", a.M.Live.PeekHas("1"), a.Tree.ConnID)
	}
}

// Unsaved SQL is kept in the workspace snapshot: a restored tab comes back
// dirty, with its saved baseline, so closing it still asks and saving clears
// the dirty mark. The window close guard no longer counts it, because the
// workspace restores it.
func TestWorkspaceRestoresDirtyQueryTab(t *testing.T) {
	settings := &fakeSettings{}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
		live:  []string{"1"},
	})
	a.Deps.Settings = settings
	a.WorkspaceRestored = true
	selectConn(a, "1")
	tab := query.NewQueryTab(a, "1", "SELECT 1", "Query 1", "db", "", "", "")
	tab.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- draft\n"})
	draft := query.NewQueryTab(a, "1", "", "New", "db", "", "", "")
	draft.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "SELECT 2"})
	saveWorkspace(a)

	var snap workspaceSnapshot
	if err := json.Unmarshal([]byte(settings.workspace), &snap); err != nil {
		t.Fatalf("snapshot: %v %q", err, settings.workspace)
	}
	if len(snap.Tabs) != 2 || !snap.Tabs[0].Dirty || snap.Tabs[0].SavedSQL != "SELECT 1" ||
		snap.Tabs[0].SQL != "-- draft\nSELECT 1" || !snap.Tabs[1].Dirty ||
		snap.Tabs[1].SavedSQL != "" || snap.Tabs[1].SQL != "SELECT 2" {
		t.Fatalf("snapshot tabs = %+v", snap.Tabs)
	}

	b := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
		live:  []string{"1"},
	})
	b.Deps.Settings = settings
	tt := ui.NewTester(func() { view(b) }, 1200, 760)
	restoreWorkspaceOnce(b)
	tt.Frame()
	var restored, restoredDraft *wtab.WorkspaceTab
	for _, tab := range b.Tabs.Peek() {
		if tab.Kind != wtab.TabQuery {
			continue
		}
		if tab.SavedSQL == "SELECT 1" {
			restored = tab
		} else {
			restoredDraft = tab
		}
	}
	if restored == nil || !restored.Dirty() {
		t.Fatalf("restored tab = %+v", restored)
	}
	if restored.Buffer.String() != "-- draft\nSELECT 1" || restored.SavedSQL != "SELECT 1" {
		t.Fatalf("restored text = %q saved = %q", restored.Buffer.String(), restored.SavedSQL)
	}
	if restoredDraft == nil || !restoredDraft.Dirty() || restoredDraft.SavedSQL != "" ||
		restoredDraft.Buffer.String() != "SELECT 2" {
		t.Fatalf("restored new draft = %+v", restoredDraft)
	}
	query.RequestCloseTab(b, restored)
	if b.CloseTab.Peek() != restored {
		t.Fatal("closing a restored dirty tab should ask")
	}
	if got := query.UnsavedTabCount(b); got != 0 {
		t.Fatalf("query tabs in the close guard = %d, want 0", got)
	}
	b.CloseTab.Set(nil)
	b.Deps.SavedQueries = &fakeSavedQueries{}
	if !query.SaveQueryAs(b, restored, "Draft") {
		t.Fatal("save failed")
	}
	if restored.Dirty() || restored.SavedSQL != restored.Buffer.String() {
		t.Fatalf("after save dirty=%v saved=%q", restored.Dirty(), restored.SavedSQL)
	}
}

func TestRunQueryAsksToConnectWhenDisconnected(t *testing.T) {
	conns := &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
	}
	a := newTestApp(t, conns)
	a.Deps.Metadata = nil
	selectConn(a, "1")
	q := a.Deps.Query.(*fakeQuery)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "Query 1", "db", "", "", "")
	tt := tester(a)
	tt.Frame()
	query.RunQuery(a, tab, false)
	tt.Frame()
	if a.ConnectRun.Peek() == nil {
		t.Fatal("running on a disconnected connection should ask to connect")
	}
	if len(q.ranSQL) != 0 {
		t.Fatalf("query ran before connecting: %+v", q.ranSQL)
	}
	if !tt.HasText(locales.WorkspaceConnectRunTitle()) {
		t.Fatalf("no connect prompt: %q", tt.Texts())
	}
	if err := tt.Click(locales.WorkspaceConnectAndRun()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.Status.Peek() == int(query.QueryDone) && len(q.ranSQL) == 1 {
			break
		}
	}
	if len(q.ranSQL) != 1 || q.ranSQL[0] != "SELECT 1" {
		t.Fatalf("ran after connect = %+v", q.ranSQL)
	}
	if !a.M.Live.PeekHas("1") {
		t.Fatal("the connection is not live after Connect & Run")
	}
	if a.ConnectRun.Peek() != nil {
		t.Fatal("the Connect & Run prompt did not close")
	}
}

func TestWorkspaceRestoreSkipsMissingConnection(t *testing.T) {
	settings := &fakeSettings{workspace: `{"tabs":[{"connId":"gone","sql":"SELECT 1"}],"active":0}`}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
		live:  []string{"1"},
	})
	a.Deps.Settings = settings
	tt := tester(a)
	restoreWorkspaceOnce(a)
	tt.Frame()
	if got := len(a.Tabs.Peek()); got != 0 {
		t.Fatalf("restored %d tabs for a missing connection", got)
	}
}

func TestResultGridSelectionCopy(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "name", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(1), "Ada"}, {int64(2), nil}},
		RowsTotal: 2, Done: true, IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	tt := tester(a)
	tt.Frame()

	// A click chooses its row and its column, and Copy takes the cell.
	r, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no Ada cell")
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if got := tab.Picked.PeekKeys(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("picked = %v", got)
	}
	if got := tab.ResultSelectionText(); got != "Ada" {
		t.Fatalf("cell copy = %q", got)
	}

	// A block of cells copies as TSV, every row it spans.
	tab.ResultTable.SelectColumns("c0", "c1")
	tt.Frame()
	if got := tab.ResultSelectionText(); got != "1\tAda\n2\tNULL" {
		t.Fatalf("block copy = %q", got)
	}
}

func TestResultGridHeaderSelectsTheColumn(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "name", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(3), "Zoe"}, {int64(1), "Ada"}, {int64(2), "Bob"}},
		RowsTotal: 3, Done: true, IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	tt := tester(a)
	tt.Frame()

	if err := tt.Click("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tab.ColPick.Peek(); got != "c1" {
		t.Fatalf("chosen column = %q, want c1", got)
	}
	if got := tab.Picked.Len(); got != 0 {
		t.Fatalf("the click chose %d rows, want none", got)
	}
	if got, want := tab.ResultSelectionText(), "Zoe\nAda\nBob"; got != want {
		t.Fatalf("column copy = %q, want %q", got, want)
	}
}

// A query's rows are the server's: its grid shows no sort arrows, and a
// click on a header chooses the column without reordering anything.
func TestResultGridHasNoSortArrows(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "BIGINT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR(80)", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(3), "Zoe"}, {int64(1), "Ada"}, {int64(2), "Bob"}},
		RowsTotal: 3, Done: true, IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	tt := tester(a)
	tt.Frame()
	if !tt.HasText("VARCHAR(80)") {
		t.Fatalf("the header shows no type: %q", tt.Texts())
	}
	for _, column := range []string{"id", "name"} {
		if _, ok := tt.Find(locales.TableSortAscBy(column)); ok {
			t.Fatalf("%s has a sort arrow", column)
		}
	}
	zoe, _ := tt.Find("Zoe")
	ada, _ := tt.Find("Ada")
	bob, _ := tt.Find("Bob")
	if !(zoe.Y < ada.Y && ada.Y < bob.Y) {
		t.Fatalf("the rows reordered: Zoe %v, Ada %v, Bob %v", zoe.Y, ada.Y, bob.Y)
	}
}

func TestResultGridColumnAlignment(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "name", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(1), "Ada"}},
		RowsTotal: 1, Done: true, IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	tt := tester(a)
	tt.Frame()

	if err := tt.RightClick("name"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.TableAlign(), locales.TableAlignEnd()); err != nil {
		t.Fatal(err)
	}
	if got := tab.Aligns.Peek()["c1"]; got != s.End {
		t.Fatalf("alignment = %v, want end", got)
	}
	tt.Frame()
	if !tt.HasText("Ada") {
		t.Fatalf("the grid went away: %q", tt.Texts())
	}
}

func TestResultGridOpensTheFullValue(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, note FROM t", "Query 1", "", "", "", "")
	long := "first line\nsecond line with much more text than the column shows"
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "note", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(1), long}},
		RowsTotal: 1, Done: true, IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	tt := tester(a)
	tt.Frame()

	rect, ok := tt.Find(wtab.GridText(long))
	if !ok {
		t.Fatalf("no one-line cell preview: %q", tt.Texts())
	}
	// A real double click: a click chooses the cell, the second one opens it.
	tt.ClickCount(rect.Center(), 1)
	tt.ClickCount(rect.Center(), 2)
	tt.Frame()

	req := a.CellView.Peek()
	if req == nil {
		t.Fatal("no value viewer opened")
	}
	if req.Column != "note" || req.Row != 1 || req.Value != long {
		t.Fatalf("viewer = %+v", req)
	}
}

func TestResultGridKeepsColumnsWithoutRows(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id FROM t WHERE 1=0", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT"}},
		Done:        true,
		ElapsedMs:   2,
		IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))

	tt := tester(a)
	if !tt.HasText("id") {
		t.Fatalf("column header missing on an empty result: %q", tt.Texts())
	}
	if !tt.HasText("0 rows · 2 ms") {
		t.Fatalf("row count missing: %q", tt.Texts())
	}
}

func TestQueryNamespaceSchemas(t *testing.T) {
	a := liveApp(t)
	meta := &fakeMetadata{dbs: []string{"db1", "db2"}}
	a.Deps.Metadata = meta
	meta.schemas = map[string][]string{"db1": {"public", "sales"}}
	driver := a.Drivers["mysql"]
	driver.Capabilities.Schemas = true
	a.Drivers["mysql"] = driver

	tt := tester(a)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.NsOptions.Peek()) == 2 {
			break
		}
	}
	if got := query.NamespaceOptions(a, tab); len(got) != 2 || got[0] != "db1" || slices.Contains(got, locales.WorkspaceDefaultDb()) {
		t.Fatalf("database options = %+v", got)
	}
	if tab.Db != "db1" || tab.NsPick.Peek() != "db1" {
		t.Fatalf("a tab without a database should pick the first offered one: %q/%q", tab.Db, tab.NsPick.Peek())
	}

	tab.NsPick.Set("db1")
	query.PickNamespace(a, tab)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.NsSchemas.Peek()) == 2 {
			break
		}
	}
	if got := query.SchemaOptions(a, tab); len(got) != 3 || got[2] != "sales" {
		t.Fatalf("schema options = %+v", got)
	}
	tab.NsSchemaPick.Set("sales")
	query.PickNamespaceSchema(a, tab)
	if tab.Schema != "sales" || tab.Db != "db1" {
		t.Fatalf("namespace = %q/%q", tab.Db, tab.Schema)
	}
	tab.NsSchemaPick.Set(locales.WorkspaceDefaultSchema())
	query.PickNamespaceSchema(a, tab)
	if tab.Schema != "" {
		t.Fatalf("default schema = %q", tab.Schema)
	}
}

func TestResultPaging(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT n FROM t", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        [][]any{{int64(1)}, {int64(2)}, {int64(3)}},
		RowsTotal:   3,
		Done:        true,
		IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	tab.PageSize.Set(2)
	tab.Page.Set(1)
	if got := tab.PageRows(); len(got) != 2 || got[0].Index != 0 || got[1].Index != 1 {
		t.Fatalf("page 1 = %+v", got)
	}
	tab.Page.Set(2)
	if got := tab.PageRows(); len(got) != 1 || got[0].Index != 2 {
		t.Fatalf("page 2 = %+v", got)
	}
	tab.PageSize.Set(wtab.TableAllRows)
	if got := tab.PageRows(); len(got) != 3 {
		t.Fatalf("all rows = %+v", got)
	}
}

func TestResultCountRows(t *testing.T) {
	a := liveApp(t)
	q := a.Deps.Query.(*fakeQuery)
	q.countRes = 10
	tab := query.NewQueryTab(a, "1", "SELECT n FROM t", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        [][]any{{int64(1)}},
		RowsTotal:   1,
		Done:        false,
		Handle:      "h",
		IsResultSet: true,
	})
	tab.LastSQL.Set("SELECT n FROM t")
	tab.Status.Set(int(query.QueryDone))
	tt := tester(a)
	query.CountResultRows(a, tab)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.ExactTotal.Peek() == 10 {
			break
		}
	}
	if tab.ExactTotal.Peek() != 10 {
		t.Fatalf("exact total = %d", tab.ExactTotal.Peek())
	}
	if got := query.QueryStatusText(tab); got != "1 / 10 rows · 0 ms" {
		t.Fatalf("status = %q", got)
	}
}

// The legacy query editor loaded the whole result up front and paged it in
// the footer; the native editor drains the rest of the result in the
// background and keeps the chosen page size between runs.
func TestQueryLoadsTheWholeResult(t *testing.T) {
	a := liveApp(t)
	q := a.Deps.Query.(*fakeQuery)
	q.result = services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        [][]any{{int64(1)}, {int64(2)}},
		RowsTotal:   2,
		Done:        false,
		Handle:      "h",
		IsResultSet: true,
	}
	q.batches = []services.QueryBatchResult{
		{Rows: [][]any{{int64(3)}, {int64(4)}}, RowsTotal: 4, Done: false},
		{Rows: [][]any{{int64(5)}, {int64(6)}}, RowsTotal: 6, Done: true},
	}
	tab := query.NewQueryTab(a, "1", "SELECT n FROM t", "Query 1", "", "", "", "")
	tab.PageSize.Set(2)
	tab.SizeName.Set("2")
	tt := tester(a)
	query.RunQuery(a, tab, false)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.Rows.Peek()) == 6 && !tab.Fetching.Peek() && tab.Handle == "" {
			break
		}
	}
	if got := len(tab.Rows.Peek()); got != 6 {
		t.Fatalf("rows = %d", got)
	}
	if tab.Total.Peek() != 6 || tab.More.Peek() || tab.Fetching.Peek() || tab.Handle != "" {
		t.Fatalf("drained state: total=%d more=%v fetching=%v handle=%q",
			tab.Total.Peek(), tab.More.Peek(), tab.Fetching.Peek(), tab.Handle)
	}
	if tab.PageSize.Peek() != 2 || tab.SizeName.Peek() != "2" {
		t.Fatalf("page size = %d/%q, want the chosen 2", tab.PageSize.Peek(), tab.SizeName.Peek())
	}
	if tab.Page.Peek() != 1 {
		t.Fatalf("page = %d, want 1 for a new result", tab.Page.Peek())
	}
	if got := query.QueryStatusText(tab); got != "6 rows · 0 ms" {
		t.Fatalf("status = %q", got)
	}
}

func TestMoveTabs(t *testing.T) {
	a := liveApp(t)
	overview := pinnedOverview(a, "1")
	first := query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	second := query.NewQueryTab(a, "1", "SELECT 2", "", "", "", "", "")
	third := query.NewQueryTab(a, "1", "SELECT 3", "", "", "", "", "")
	if wspace.CanMoveTab(a, first, -1) {
		t.Fatal("the first tab cannot move left")
	}
	wspace.MoveTab(a, third, -1)
	tabs := query.VisibleTabs(a)
	if len(tabs) != 4 || tabs[0] != overview || tabs[1] != first || tabs[2] != third || tabs[3] != second {
		t.Fatalf("order = %v %v %v %v", tabs[0].Id, tabs[1].Id, tabs[2].Id, tabs[3].Id)
	}
	if !wspace.CanMoveTab(a, third, -1) || wspace.CanMoveTab(a, third, 1) == false {
		t.Fatal("neighbour checks are off")
	}
}

func TestTabStripScrollsWithManyTabs(t *testing.T) {
	a := liveApp(t)
	for i := 0; i < 20; i++ {
		query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	}
	tt := ui.NewTester(func() { view(a) }, 900, 600)
	tt.Frame()
	if !tt.HasText("Query 20") {
		t.Fatalf("later tabs missing: %q", tt.Texts())
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("signals read once: %v", got)
	}
}

func TestResultInlineEditSavesByPrimaryKey(t *testing.T) {
	a := liveApp(t)
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.summary = services.TableSummary{Columns: []dbdriver.ColumnMeta{
		{Name: "id", IsPrimaryKey: true},
		{Name: "name"},
	}}
	edit := a.Deps.Edit.(*fakeEdit)
	tab := query.NewQueryTab(a, "1", "SELECT id, name FROM t", "Query 1", "db", "", "", "")
	tt := tester(a)
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT"}, {Name: "name", NativeType: "VARCHAR"}},
		Rows:        [][]any{{int64(1), "Ada"}},
		RowsTotal:   1,
		Done:        true,
		IsResultSet: true,
		EditTable:   &services.TableRef{DB: "db", Table: "t"},
	})
	tab.Status.Set(int(query.QueryDone))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.EditPK) == 1 {
			break
		}
	}
	if !tab.CanEditResult() {
		t.Fatalf("editing not enabled: pk=%+v", tab.EditPK)
	}
	cell := tab.ResultCellFor(0, 1, "Ada", tab.Columns.Peek()[1])
	query.BeginResultEdit(a, tab, cell)
	tab.EditDraft.Set("Ada Lovelace")
	query.CommitResultEdit(a, tab, cell)
	if got := tab.PendingResultCount(); got != 1 {
		t.Fatalf("pending = %d", got)
	}
	query.SaveResultChanges(a, tab)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes) > 0 && !tab.ResultApplying.Peek() {
			break
		}
	}
	if len(edit.changes) != 1 {
		t.Fatalf("changes = %+v", edit.changes)
	}
	ch := edit.changes[0]
	if ch.Op != "update" || ch.Table != "t" || ch.PK["id"] != int64(1) || ch.Values["name"] != "Ada Lovelace" {
		t.Fatalf("change = %+v", ch)
	}
	if got := tab.Rows.Peek()[0].Cells[1]; got != "Ada Lovelace" {
		t.Fatalf("row not updated: %v", got)
	}
}

func TestResultCopyAsSQL(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, name FROM t", "Query 1", "db", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT"}, {Name: "name", NativeType: "VARCHAR"}},
		Rows:        [][]any{{int64(1), "Ada"}},
		RowsTotal:   1,
		Done:        true,
		IsResultSet: true,
		EditTable:   &services.TableRef{DB: "db", Table: "t"},
	})
	tab.EditPK = []string{"id"}
	tab.EditDialect = fakeDialect{}
	insert := tab.ResultInsertSQL(0)
	if !strings.Contains(insert, "INSERT INTO `db`.`t` (`id`, `name`) VALUES") || !strings.Contains(insert, "(1, 'Ada')") {
		t.Fatalf("insert = %q", insert)
	}
	update := tab.ResultUpdateSQL(0)
	if !strings.Contains(update, "UPDATE `db`.`t` SET `name` = 'Ada' WHERE `id` = 1;") {
		t.Fatalf("update = %q", update)
	}
	cell := tab.ResultCellFor(0, 1, "Ada", tab.Columns.Peek()[1])
	cell.Text.Set("Ada Lovelace")
	if got := tab.ResultInsertSQL(0); !strings.Contains(got, "'Ada Lovelace'") {
		t.Fatalf("pending edit not copied: %q", got)
	}
}

func TestBulkCloseAsksOnceForDirtyTabs(t *testing.T) {
	a := liveApp(t)
	overview := pinnedOverview(a, "1")
	first := query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	second := query.NewQueryTab(a, "1", "SELECT 2", "", "", "", "", "")
	query.NewQueryTab(a, "1", "SELECT 3", "", "", "", "", "")
	second.Buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- edited\n"})
	query.CloseOtherTabs(a, first)
	if a.BulkClose.Peek() == nil {
		t.Fatal("dirty tabs closed without asking")
	}
	if len(a.Tabs.Peek()) != 4 {
		t.Fatalf("tabs closed before the answer: %d", len(a.Tabs.Peek()))
	}
	query.ConfirmBulkClose(a, a.BulkClose.Peek())
	if tabs := query.VisibleTabs(a); len(tabs) != 2 || tabs[0] != overview || tabs[1] != first {
		t.Fatalf("tabs after close = %+v", tabs)
	}
}

func TestBulkCloseCleanTabsImmediately(t *testing.T) {
	a := liveApp(t)
	query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	query.NewQueryTab(a, "1", "SELECT 2", "", "", "", "", "")
	query.CloseAllTabs(a)
	if got := len(a.Tabs.Peek()); got != 1 || !a.Tabs.Peek()[0].Pinned {
		t.Fatalf("tabs = %d", len(a.Tabs.Peek()))
	}
}

func TestQueryNamespaceFollowsTreeDatabaseFilter(t *testing.T) {
	a := liveApp(t)
	a.Tree.Reset("1", "mysql")
	a.Tree.Roots.Set(objtree.BuildRoots(a, []string{"db", "other", "third"}))
	a.Tree.OnlyDBs.Set([]string{"other"})

	plain := query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	opts := query.NamespaceOptions(a, plain)
	if !slices.Contains(opts, "other") || slices.Contains(opts, "db") || slices.Contains(opts, "third") {
		t.Fatalf("filtered namespace options = %+v", opts)
	}

	current := query.NewQueryTab(a, "1", "SELECT 1", "", "db", "", "", "")
	opts = query.NamespaceOptions(a, current)
	if !slices.Contains(opts, "other") || !slices.Contains(opts, "db") || slices.Contains(opts, "third") {
		t.Fatalf("current database should stay selectable: %+v", opts)
	}
}

// The query toolbar's actions are icon buttons; their labels stay the
// accessible names and tooltips, so the actions remain discoverable.
func TestQueryToolbarIconsKeepNames(t *testing.T) {
	a := liveApp(t)
	query.NewQueryTab(a, "1", "SELECT 1", "Query 1", "", "", "", "")
	tt := tester(a)
	tt.Frame()
	for _, name := range []string{
		locales.WorkspaceRun(), locales.WorkspaceRunSelection(),
		locales.WorkspaceFormat(), locales.WorkspaceSaveSql(),
	} {
		if !hasAccessName(tt, name) {
			t.Fatalf("query toolbar action %q missing: %+v", name, tt.AccessAll())
		}
	}
}

func TestQueryNamespaceSearchAndKeyboard(t *testing.T) {
	a := liveApp(t)
	a.Deps.Metadata = &fakeMetadata{dbs: []string{"analytics", "demo", "warehouse", "sales"}}
	tt := tester(a)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "", "demo", "", "", "")
	deadline := time.Now().Add(2 * time.Second)
	for len(tab.NsOptions.Peek()) < 4 && time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
	}
	open := func() {
		t.Helper()
		if err := tt.Click(locales.WorkspaceNamespace()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.Focused(locales.AgentSearchDB()) {
			t.Fatal("database filter not focused")
		}
	}
	open()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tab.Db != "demo" {
		t.Fatalf("Enter changed current database to %q", tab.Db)
	}
	open()
	tt.Type("Ware")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.Db != "demo" || tt.Focused(locales.AgentSearchDB()) {
		t.Fatal("Escape did not dismiss picker")
	}
	open()
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tab.Db != "warehouse" {
		t.Fatalf("down from selected database: %q", tab.Db)
	}
	open()
	tt.Type("ANALY")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tab.Db != "analytics" || tab.NsPick.Peek() != "analytics" {
		t.Fatalf("filtered selection: %q", tab.Db)
	}
}
