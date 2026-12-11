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

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
	"catdb/internal/storage"
)

func liveApp(t *testing.T) *App {
	t.Helper()
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	})
	a.selectConn("1")
	return a
}

func TestQueryTabLifecycle(t *testing.T) {
	a := liveApp(t)
	if a.activeTab() != nil {
		t.Fatal("no tab should be active yet")
	}
	tab := a.newQueryTab("1", "", "", "", "", "", "")
	if a.activeTab() != tab {
		t.Fatal("a new tab should become active")
	}
	if got := a.visibleTabs(); len(got) != 1 || got[0] != tab {
		t.Fatalf("visible tabs = %v", got)
	}

	a.requestCloseTab(tab)
	if a.closeTab.Peek() != nil {
		t.Fatal("a clean tab closes without asking")
	}
	if len(a.tabs.Peek()) != 0 {
		t.Fatalf("tabs = %v after close", a.tabs.Peek())
	}

	tab = a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	tab.buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- edited\n"})
	if !tab.dirty() {
		t.Fatal("editing should mark the tab dirty")
	}
	a.requestCloseTab(tab)
	if a.closeTab.Peek() != tab {
		t.Fatal("a dirty tab should ask before closing")
	}
	a.closeTabNow(tab)
	if len(a.tabs.Peek()) != 0 {
		t.Fatalf("tabs = %v after discarding", a.tabs.Peek())
	}
}

func TestQueryTabDirtyDotAndDialog(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	tab.buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- edited\n"})
	a.requestCloseTab(tab)

	tt := ui.NewTester(a.view, 1200, 760)
	if !tt.HasText(bridge.Tr("workspace.closeTitle")) {
		t.Fatalf("missing close dialog: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("workspace.discard")); err != nil {
		t.Fatal(err)
	}
	if len(a.tabs.Peek()) != 0 {
		t.Fatalf("tabs = %v after discard", a.tabs.Peek())
	}
}

func TestEmptyWorkspaceOpensQuery(t *testing.T) {
	a := liveApp(t)
	tt := ui.NewTester(a.view, 1200, 760)
	if !tt.HasText("Run a query to see its results.") {
		t.Fatalf("missing empty state: %q", tt.Texts())
	}
	if err := tt.Click("New Query"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.tabs.Peek()) != 1 {
		t.Fatalf("tabs = %v", a.tabs.Peek())
	}
	if !tt.HasText("Query 1") {
		t.Fatalf("missing tab title: %q", tt.Texts())
	}
}

func TestResultGridRenders(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	columns := []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT"}, {Name: "name", NativeType: "VARCHAR"}}
	a.applyRunResult(tab, services.QueryRunResult{
		Columns:     columns,
		Rows:        [][]any{{int64(1), "Ada"}, {int64(2), nil}},
		RowsTotal:   2,
		Done:        true,
		ElapsedMs:   3,
		IsResultSet: true,
	})
	tab.status.Set(int(queryDone))

	tt := ui.NewTester(a.view, 1200, 760)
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
	a.deps.SavedQueries = saved
	tab := a.newQueryTab("1", "SELECT 1", "Query 1", "", "", "", "")
	tab.buffer.Edit(editor.Edit{Start: 0, End: 8, Text: "SELECT 2"})
	a.saveQueryAs(tab, "My Query")

	if len(saved.saved) != 1 {
		t.Fatalf("saved = %+v", saved.saved)
	}
	got := saved.saved[0]
	if got.Name != "My Query" || got.SQLText != "SELECT 2" || got.ConnID != "1" {
		t.Fatalf("saved query = %+v", got)
	}
	if tab.savedID == "" || tab.title.Peek() != "My Query" {
		t.Fatalf("tab not updated: id=%q title=%q", tab.savedID, tab.title.Peek())
	}
	if tab.buffer.Modified() {
		t.Fatal("saving should mark the buffer saved")
	}
}

func TestSaveBeforeCloseClosesTab(t *testing.T) {
	a := liveApp(t)
	saved := &fakeSavedQueries{}
	a.deps.SavedQueries = saved
	tab := a.newQueryTab("1", "SELECT 1", "Query 1", "", "", "", "")
	tab.buffer.Edit(editor.Edit{Start: 0, End: 8, Text: "SELECT 2"})
	a.saveThenClose = tab
	if !a.saveQueryAs(tab, "Closing Query") {
		t.Fatal("save failed")
	}
	if len(a.tabs.Peek()) != 0 {
		t.Fatalf("tab not closed after saving: %d tabs", len(a.tabs.Peek()))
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
		if got := displayCell(c.v); got != c.want {
			t.Errorf("displayCell(%v) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestApplyExecResult(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "UPDATE t SET x = 1", "Query 1", "", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		IsResultSet:    false,
		ExecResult:     &dbdriver.ExecResult{RowsAffected: 3, LastInsertID: 42},
		ElapsedMs:      5,
		StatementCount: 2,
	})
	if tab.isResult.Get() {
		t.Fatal("an exec result is not a result set")
	}
	tab.status.Set(int(queryDone))
	if tab.affected.Get() != 3 || tab.elapsed.Get() != 5 {
		t.Fatalf("affected=%d elapsed=%d", tab.affected.Get(), tab.elapsed.Get())
	}
	if tab.insertID.Get() != 42 || tab.stmtCount.Get() != 2 {
		t.Fatalf("insertID=%d statements=%d", tab.insertID.Get(), tab.stmtCount.Get())
	}
	if got := queryStatusText(tab); got != "3 affected · 5 ms" {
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
	a.deps.Query = fake
	tab := a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	tt := ui.NewTester(a.view, 1200, 760)
	tt.Key(ui.Cmd, ui.KeyEnter)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.rows.Peek()) > 0 && tab.status.Peek() == int(queryDone) {
			break
		}
	}
	if len(fake.ranSQL) != 1 || fake.ranSQL[0] != "SELECT 1" {
		t.Fatalf("ran %v", fake.ranSQL)
	}
	if got := tab.buffer.String(); got != "SELECT 1" {
		t.Fatalf("Cmd+Enter edited the buffer: %q", got)
	}
	if tab.status.Peek() != int(queryDone) || tab.total.Peek() != 1 {
		t.Fatalf("status=%d total=%d", tab.status.Peek(), tab.total.Peek())
	}
}

func TestCloseOtherTabs(t *testing.T) {
	a := liveApp(t)
	a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	mid := a.newQueryTab("1", "SELECT 2", "", "", "", "", "")
	a.newQueryTab("1", "SELECT 3", "", "", "", "", "")

	a.closeOtherTabs(mid)
	tabs := a.tabs.Peek()
	if len(tabs) != 1 || tabs[0] != mid {
		t.Fatalf("tabs after close others = %+v", tabs)
	}
}

func TestCloseTabsRefusesWhenAnotherIsDirty(t *testing.T) {
	a := liveApp(t)
	first := a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	first.buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- edited\n"})
	last := a.newQueryTab("1", "SELECT 2", "", "", "", "", "")
	a.closeTabsLeft(last)
	if got := len(a.tabs.Peek()); got != 2 {
		t.Fatalf("tabs = %d, a dirty neighbour must block closing", got)
	}
}

func TestExplainShowsPlan(t *testing.T) {
	a := liveApp(t)
	q := a.deps.Query.(*fakeQuery)
	q.explainRes = services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "plan"}},
		Rows:        [][]any{{"idx_scan"}},
		Done:        true,
		IsResultSet: true,
	}
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newQueryTab("1", "SELECT * FROM t", "", "db", "", "", "")
	a.explainQuery(tab)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(q.explained) > 0 && tab.status.Peek() == int(queryDone) {
			break
		}
	}
	if len(q.explained) != 1 || q.explained[0] != "SELECT * FROM t" {
		t.Fatalf("explained = %+v", q.explained)
	}
	rows := tab.rows.Peek()
	if len(rows) != 1 || displayCell(rows[0].cells[0]) != "idx_scan" {
		t.Fatalf("plan rows = %+v", rows)
	}
}

func TestQueryManualTransaction(t *testing.T) {
	a := liveApp(t)
	q := a.deps.Query.(*fakeQuery)
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newQueryTab("1", "SELECT 1", "", "db", "", "", "")

	a.beginTransaction(tab)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.txnID != "" {
			break
		}
	}
	if tab.txnID == "" || !tab.txOn.Peek() {
		t.Fatalf("transaction did not start: %+v", tab.txnID)
	}

	a.runQuery(tab, false)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(q.ranSQL) == 1 && tab.status.Peek() == int(queryDone) {
			break
		}
	}
	if len(q.ranOpts) != 1 || q.ranOpts[0].TxnID != tab.txnID {
		t.Fatalf("query opts = %+v", q.ranOpts)
	}

	a.commitTransaction(tab)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(q.committed) == 1 && tab.txnID == "" {
			break
		}
	}
	if len(q.committed) != 1 || q.committed[0] != "tx-1" {
		t.Fatalf("committed = %+v", q.committed)
	}
	if tab.txnID != "" || tab.txOn.Peek() {
		t.Fatal("transaction state was not cleared")
	}
}

func TestClosingTabRollsBackTransaction(t *testing.T) {
	a := liveApp(t)
	q := a.deps.Query.(*fakeQuery)
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	a.beginTransaction(tab)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.txnID != "" {
			break
		}
	}
	a.closeTabNow(tab)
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
	tab := a.newQueryTab("1", "SELECT 1", "", "db", "", "", "")
	a.tree.reset("1", "mysql")
	a.tree.roots.Set(a.buildRoots([]string{"db", "other"}))
	if opts := a.namespaceOptions(tab); len(opts) != 3 {
		t.Fatalf("namespace options = %+v", opts)
	}
	tab.nsPick.Set("other")
	a.pickNamespace(tab)
	if tab.db != "other" || tab.schema != "" {
		t.Fatalf("namespace = %q/%q", tab.db, tab.schema)
	}
	tab.nsPick.Set(bridge.Tr("workspace.defaultDb"))
	a.pickNamespace(tab)
	if tab.db != "" || tab.schema != "" {
		t.Fatalf("default namespace = %q/%q", tab.db, tab.schema)
	}
}

func TestFormatQuery(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "select id,name from users where id=1 order by id desc", "", "db", "", "", "")
	a.formatQuery(tab)
	want := "SELECT id, name\nFROM users\nWHERE id = 1\nORDER BY id DESC"
	if got := tab.buffer.String(); got != want {
		t.Fatalf("formatted = %q, want %q", got, want)
	}
	if !tab.dirty() {
		t.Fatal("formatting should mark the tab dirty")
	}

	blank := a.newQueryTab("1", "   ", "", "db", "", "", "")
	a.formatQuery(blank)
	if got := blank.buffer.String(); got != "   " {
		t.Fatalf("blank buffer changed: %q", got)
	}
}

func TestWorkspaceSaveAndRestore(t *testing.T) {
	settings := &fakeSettings{}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", ""), testConn("2", "Two", "")},
		live:  []string{"1", "2"},
	})
	a.deps.Settings = settings
	a.workspaceRestored = true
	a.selectConn("1")
	first := a.newQueryTab("1", "SELECT 1", "One", "db", "", "", "")
	second := a.newQueryTab("2", "SELECT 2", "Two", "db2", "", "saved-1", "Saved")
	if first == second {
		t.Fatal("tabs should differ")
	}
	a.activateTab(first.id)
	a.saveWorkspace()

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
	b.deps.Settings = settings
	tt := ui.NewTester(b.view, 1200, 760)
	b.restoreWorkspaceOnce()
	tt.Frame()
	tabs := b.tabs.Peek()
	if len(tabs) != 2 {
		t.Fatalf("restored tabs = %d", len(tabs))
	}
	if tabs[0].buffer.String() != "SELECT 1" || tabs[0].title.Peek() != "One" ||
		tabs[1].buffer.String() != "SELECT 2" || tabs[1].savedID != "saved-1" {
		t.Fatalf("restored = %+v %+v", tabs[0], tabs[1])
	}
	if b.activeTab() != tabs[0] {
		t.Fatal("active tab was not restored")
	}
	if b.m.sel.Peek() != "1" {
		t.Fatalf("selected connection = %q", b.m.sel.Peek())
	}
}

func TestWorkspaceRestoreSkipsMissingConnection(t *testing.T) {
	settings := &fakeSettings{workspace: `{"tabs":[{"connId":"gone","sql":"SELECT 1"}],"active":0}`}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
		live:  []string{"1"},
	})
	a.deps.Settings = settings
	tt := ui.NewTester(a.view, 1200, 760)
	a.restoreWorkspaceOnce()
	tt.Frame()
	if got := len(a.tabs.Peek()); got != 0 {
		t.Fatalf("restored %d tabs for a missing connection", got)
	}
}

func TestResultGridSelectionCopy(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "name", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(1), "Ada"}, {int64(2), nil}},
		RowsTotal: 2, Done: true, IsResultSet: true,
	})
	tab.status.Set(int(queryDone))
	tt := ui.NewTester(a.view, 1200, 760)
	tt.Frame()

	// A click chooses its row and its column, and Copy takes the cell.
	r, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no Ada cell")
	}
	tt.ClickAt(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
	tt.Frame()
	if got := tab.picked.PeekKeys(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("picked = %v", got)
	}
	if got := tab.resultSelectionText(); got != "Ada" {
		t.Fatalf("cell copy = %q", got)
	}

	// A block of cells copies as TSV, every row it spans.
	tab.resultTable.SelectColumns("c0", "c1")
	tt.Frame()
	if got := tab.resultSelectionText(); got != "1\tAda\n2\tNULL" {
		t.Fatalf("block copy = %q", got)
	}
}

func TestResultGridHeaderSelectsTheColumn(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "name", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(3), "Zoe"}, {int64(1), "Ada"}, {int64(2), "Bob"}},
		RowsTotal: 3, Done: true, IsResultSet: true,
	})
	tab.status.Set(int(queryDone))
	tt := ui.NewTester(a.view, 1200, 760)
	tt.Frame()

	if err := tt.Click("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tab.colPick.Peek(); got != "c1" {
		t.Fatalf("chosen column = %q, want c1", got)
	}
	if got := tab.picked.Len(); got != 0 {
		t.Fatalf("the click chose %d rows, want none", got)
	}
	if so := tab.sort.Peek(); so.Column != "" {
		t.Fatalf("the header sorted: %+v", so)
	}
	if got, want := tab.resultSelectionText(), "Zoe\nAda\nBob"; got != want {
		t.Fatalf("column copy = %q, want %q", got, want)
	}
}

func TestResultGridSortArrows(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "BIGINT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR(80)", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(3), "Zoe"}, {int64(1), "Ada"}, {int64(2), "Bob"}},
		RowsTotal: 3, Done: true, IsResultSet: true,
	})
	tab.status.Set(int(queryDone))
	tt := ui.NewTester(a.view, 1200, 760)
	tt.Frame()
	if !tt.HasText("VARCHAR(80)") {
		t.Fatalf("the header shows no type: %q", tt.Texts())
	}

	if err := tt.Click(tr("table.sortAscBy", "column", "name")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if so := tab.sort.Peek(); so.Column != "c1" || so.Descending {
		t.Fatalf("ascending sort = %+v", so)
	}
	ada, _ := tt.Find("Ada")
	bob, _ := tt.Find("Bob")
	if !(ada.Y < bob.Y) {
		t.Fatalf("not ascending: Ada %v, Bob %v", ada.Y, bob.Y)
	}

	if err := tt.Click(tr("table.sortDescBy", "column", "name")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if so := tab.sort.Peek(); so.Column != "c1" || !so.Descending {
		t.Fatalf("descending sort = %+v", so)
	}
	ada, _ = tt.Find("Ada")
	bob, _ = tt.Find("Bob")
	if !(bob.Y < ada.Y) {
		t.Fatalf("not descending: Bob %v, Ada %v", bob.Y, ada.Y)
	}
	if !tt.HasText(bridge.Tr("workspace.sortedLocally")) {
		t.Fatalf("no local-sort note: %q", tt.Texts())
	}

	// The arrow of the order chosen again clears the sort.
	if err := tt.Click(bridge.Tr("table.clearSort")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if so := tab.sort.Peek(); so.Column != "" {
		t.Fatalf("the sort did not clear: %+v", so)
	}
}

func TestResultGridColumnAlignment(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "name", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(1), "Ada"}},
		RowsTotal: 1, Done: true, IsResultSet: true,
	})
	tab.status.Set(int(queryDone))
	tt := ui.NewTester(a.view, 1200, 760)
	tt.Frame()

	if err := tt.RightClick("name"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(bridge.Tr("table.align"), bridge.Tr("table.alignEnd")); err != nil {
		t.Fatal(err)
	}
	if got := tab.aligns.Peek()["c1"]; got != s.End {
		t.Fatalf("alignment = %v, want end", got)
	}
	tt.Frame()
	if !tt.HasText("Ada") {
		t.Fatalf("the grid went away: %q", tt.Texts())
	}
}

func TestResultGridOpensTheFullValue(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT id, note FROM t", "Query 1", "", "", "", "")
	long := "first line\nsecond line with much more text than the column shows"
	a.applyRunResult(tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "note", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(1), long}},
		RowsTotal: 1, Done: true, IsResultSet: true,
	})
	tab.status.Set(int(queryDone))
	tt := ui.NewTester(a.view, 1200, 760)
	tt.Frame()

	rect, ok := tt.Find("first line…")
	if !ok {
		t.Fatalf("no clipped cell text: %q", tt.Texts())
	}
	// A real double click: a click chooses the cell, the second one opens it.
	tt.ClickCount(rect.Center(), 1)
	tt.ClickCount(rect.Center(), 2)
	tt.Frame()

	req := a.cellView.Peek()
	if req == nil {
		t.Fatal("no value viewer opened")
	}
	if req.Column != "note" || req.Row != 1 || req.Value != long {
		t.Fatalf("viewer = %+v", req)
	}
}

func TestResultGridKeepsColumnsWithoutRows(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT id FROM t WHERE 1=0", "Query 1", "", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT"}},
		Done:        true,
		ElapsedMs:   2,
		IsResultSet: true,
	})
	tab.status.Set(int(queryDone))

	tt := ui.NewTester(a.view, 1200, 760)
	if !tt.HasText("id") {
		t.Fatalf("column header missing on an empty result: %q", tt.Texts())
	}
	if !tt.HasText("0 rows · 2 ms") {
		t.Fatalf("row count missing: %q", tt.Texts())
	}
}

func TestQueryNamespaceSchemas(t *testing.T) {
	a := liveApp(t)
	meta := a.deps.Metadata.(*fakeMetadata)
	meta.dbs = []string{"db1", "db2"}
	meta.schemas = map[string][]string{"db1": {"public", "sales"}}
	driver := a.drivers["mysql"]
	driver.Capabilities.Schemas = true
	a.drivers["mysql"] = driver

	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.nsOptions.Peek()) == 2 {
			break
		}
	}
	if got := a.namespaceOptions(tab); len(got) != 3 || got[1] != "db1" {
		t.Fatalf("database options = %+v", got)
	}

	tab.nsPick.Set("db1")
	a.pickNamespace(tab)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.nsSchemas.Peek()) == 2 {
			break
		}
	}
	if got := a.schemaOptions(tab); len(got) != 3 || got[2] != "sales" {
		t.Fatalf("schema options = %+v", got)
	}
	tab.nsSchemaPick.Set("sales")
	a.pickNamespaceSchema(tab)
	if tab.schema != "sales" || tab.db != "db1" {
		t.Fatalf("namespace = %q/%q", tab.db, tab.schema)
	}
	tab.nsSchemaPick.Set(bridge.Tr("workspace.defaultSchema"))
	a.pickNamespaceSchema(tab)
	if tab.schema != "" {
		t.Fatalf("default schema = %q", tab.schema)
	}
}

func TestResultPaging(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT n FROM t", "Query 1", "", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        [][]any{{int64(1)}, {int64(2)}, {int64(3)}},
		RowsTotal:   3,
		Done:        true,
		IsResultSet: true,
	})
	tab.status.Set(int(queryDone))
	tab.pageSize.Set(2)
	tab.page.Set(1)
	if got := tab.pageRows(); len(got) != 2 || got[0].index != 0 || got[1].index != 1 {
		t.Fatalf("page 1 = %+v", got)
	}
	tab.page.Set(2)
	if got := tab.pageRows(); len(got) != 1 || got[0].index != 2 {
		t.Fatalf("page 2 = %+v", got)
	}
	tab.pageSize.Set(tableAllRows)
	if got := tab.pageRows(); len(got) != 3 {
		t.Fatalf("all rows = %+v", got)
	}
}

func TestResultCountRows(t *testing.T) {
	a := liveApp(t)
	q := a.deps.Query.(*fakeQuery)
	q.countRes = 10
	tab := a.newQueryTab("1", "SELECT n FROM t", "Query 1", "", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        [][]any{{int64(1)}},
		RowsTotal:   1,
		Done:        false,
		Handle:      "h",
		IsResultSet: true,
	})
	tab.lastSQL.Set("SELECT n FROM t")
	tab.status.Set(int(queryDone))
	tt := ui.NewTester(a.view, 1200, 760)
	a.countResultRows(tab)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.exactTotal.Peek() == 10 {
			break
		}
	}
	if tab.exactTotal.Peek() != 10 {
		t.Fatalf("exact total = %d", tab.exactTotal.Peek())
	}
	if got := queryStatusText(tab); got != "1 / 10 rows · 0 ms" {
		t.Fatalf("status = %q", got)
	}
}

func TestResultPageFetchesMissingRows(t *testing.T) {
	a := liveApp(t)
	q := a.deps.Query.(*fakeQuery)
	rows := make([][]any, 500)
	for i := range rows {
		rows[i] = []any{int64(i)}
	}
	q.batch = services.QueryBatchResult{Rows: rows, RowsTotal: 1000, Done: true}
	tab := a.newQueryTab("1", "SELECT n FROM t", "Query 1", "", "", "", "")
	first := make([][]any, 500)
	for i := range first {
		first[i] = []any{int64(i)}
	}
	a.applyRunResult(tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        first,
		RowsTotal:   500,
		Done:        false,
		Handle:      "h",
		IsResultSet: true,
	})
	tab.status.Set(int(queryDone))
	tab.pageSize.Set(1000)
	tt := ui.NewTester(a.view, 1200, 760)
	a.goResultPage(tab, 1)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.rows.Peek()) == 1000 {
			break
		}
	}
	if got := len(tab.rows.Peek()); got != 1000 {
		t.Fatalf("rows = %d", got)
	}
	if tab.handle != "" {
		t.Fatal("finished cursor should close")
	}
}

func TestMoveTabs(t *testing.T) {
	a := liveApp(t)
	first := a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	second := a.newQueryTab("1", "SELECT 2", "", "", "", "", "")
	third := a.newQueryTab("1", "SELECT 3", "", "", "", "", "")
	if a.canMoveTab(first, -1) {
		t.Fatal("the first tab cannot move left")
	}
	a.moveTab(third, -1)
	tabs := a.visibleTabs()
	if len(tabs) != 3 || tabs[0] != first || tabs[1] != third || tabs[2] != second {
		t.Fatalf("order = %v %v %v", tabs[0].id, tabs[1].id, tabs[2].id)
	}
	if !a.canMoveTab(third, -1) || a.canMoveTab(third, 1) == false {
		t.Fatal("neighbour checks are off")
	}
}

func TestTabStripScrollsWithManyTabs(t *testing.T) {
	a := liveApp(t)
	for i := 0; i < 20; i++ {
		a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	}
	tt := ui.NewTester(a.view, 900, 600)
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
	meta := a.deps.Metadata.(*fakeMetadata)
	meta.summary = services.TableSummary{Columns: []dbdriver.ColumnMeta{
		{Name: "id", IsPrimaryKey: true},
		{Name: "name"},
	}}
	edit := a.deps.Edit.(*fakeEdit)
	tab := a.newQueryTab("1", "SELECT id, name FROM t", "Query 1", "db", "", "", "")
	tt := ui.NewTester(a.view, 1200, 760)
	a.applyRunResult(tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT"}, {Name: "name", NativeType: "VARCHAR"}},
		Rows:        [][]any{{int64(1), "Ada"}},
		RowsTotal:   1,
		Done:        true,
		IsResultSet: true,
		EditTable:   &services.TableRef{DB: "db", Table: "t"},
	})
	tab.status.Set(int(queryDone))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.editPK) == 1 {
			break
		}
	}
	if !tab.canEditResult() {
		t.Fatalf("editing not enabled: pk=%+v", tab.editPK)
	}
	cell := tab.resultCellFor(0, 1, "Ada", tab.columns.Peek()[1])
	a.beginResultEdit(tab, cell)
	tab.editDraft.Set("Ada Lovelace")
	a.commitResultEdit(tab, cell)
	if got := tab.pendingResultCount(); got != 1 {
		t.Fatalf("pending = %d", got)
	}
	a.saveResultChanges(tab)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes) > 0 && !tab.resultApplying.Peek() {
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
	if got := tab.rows.Peek()[0].cells[1]; got != "Ada Lovelace" {
		t.Fatalf("row not updated: %v", got)
	}
}

func TestResultCopyAsSQL(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT id, name FROM t", "Query 1", "db", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT"}, {Name: "name", NativeType: "VARCHAR"}},
		Rows:        [][]any{{int64(1), "Ada"}},
		RowsTotal:   1,
		Done:        true,
		IsResultSet: true,
		EditTable:   &services.TableRef{DB: "db", Table: "t"},
	})
	tab.editPK = []string{"id"}
	tab.editDialect = fakeDialect{}
	insert := tab.resultInsertSQL(0)
	if !strings.Contains(insert, "INSERT INTO `db`.`t` (`id`, `name`) VALUES") || !strings.Contains(insert, "(1, 'Ada')") {
		t.Fatalf("insert = %q", insert)
	}
	update := tab.resultUpdateSQL(0)
	if !strings.Contains(update, "UPDATE `db`.`t` SET `name` = 'Ada' WHERE `id` = 1;") {
		t.Fatalf("update = %q", update)
	}
	cell := tab.resultCellFor(0, 1, "Ada", tab.columns.Peek()[1])
	cell.text.Set("Ada Lovelace")
	if got := tab.resultInsertSQL(0); !strings.Contains(got, "'Ada Lovelace'") {
		t.Fatalf("pending edit not copied: %q", got)
	}
}

func TestBulkCloseAsksOnceForDirtyTabs(t *testing.T) {
	a := liveApp(t)
	first := a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	second := a.newQueryTab("1", "SELECT 2", "", "", "", "", "")
	a.newQueryTab("1", "SELECT 3", "", "", "", "", "")
	second.buffer.Edit(editor.Edit{Start: 0, End: 0, Text: "-- edited\n"})
	a.closeOtherTabs(first)
	if a.bulkClose.Peek() == nil {
		t.Fatal("dirty tabs closed without asking")
	}
	if len(a.tabs.Peek()) != 3 {
		t.Fatalf("tabs closed before the answer: %d", len(a.tabs.Peek()))
	}
	a.confirmBulkClose(a.bulkClose.Peek())
	if len(a.tabs.Peek()) != 1 || a.tabs.Peek()[0] != first {
		t.Fatalf("tabs after close = %+v", a.tabs.Peek())
	}
}

func TestBulkCloseCleanTabsImmediately(t *testing.T) {
	a := liveApp(t)
	a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	a.newQueryTab("1", "SELECT 2", "", "", "", "", "")
	a.closeAllTabs()
	if len(a.tabs.Peek()) != 0 {
		t.Fatalf("tabs = %d", len(a.tabs.Peek()))
	}
}

func TestQueryNamespaceFollowsTreeDatabaseFilter(t *testing.T) {
	a := liveApp(t)
	a.tree.reset("1", "mysql")
	a.tree.roots.Set(a.buildRoots([]string{"db", "other", "third"}))
	a.tree.onlyDBs.Set([]string{"other"})

	plain := a.newQueryTab("1", "SELECT 1", "", "", "", "", "")
	opts := a.namespaceOptions(plain)
	if !slices.Contains(opts, "other") || slices.Contains(opts, "db") || slices.Contains(opts, "third") {
		t.Fatalf("filtered namespace options = %+v", opts)
	}

	current := a.newQueryTab("1", "SELECT 1", "", "db", "", "", "")
	opts = a.namespaceOptions(current)
	if !slices.Contains(opts, "other") || !slices.Contains(opts, "db") || slices.Contains(opts, "third") {
		t.Fatalf("current database should stay selectable: %+v", opts)
	}
}
