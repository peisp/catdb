package nativeapp

import (
	"testing"
	"time"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	dbtables "catdb/internal/nativeapp/tables"
	wspace "catdb/internal/nativeapp/workspace"
	"catdb/internal/storage"
	"catdb/locales"
)

func pinnedOverview(a *core.App, connID string) *wtab.WorkspaceTab {
	for _, tab := range core.TabsForConn(a, connID) {
		if tab.Pinned && tab.Kind == wtab.TabTables {
			return tab
		}
	}
	return nil
}

func queryTabsOf(a *core.App, connID string) []*wtab.WorkspaceTab {
	var out []*wtab.WorkspaceTab
	for _, tab := range core.TabsForConn(a, connID) {
		if tab.Kind == wtab.TabQuery {
			out = append(out, tab)
		}
	}
	return out
}

func TestPinnedOverviewIsFirstAndDefault(t *testing.T) {
	a := liveApp(t)
	overview := pinnedOverview(a, "1")
	if overview == nil || overview.Tables == nil {
		t.Fatal("the connection has no pinned table overview")
	}
	if tabs := query.VisibleTabs(a); len(tabs) != 1 || tabs[0] != overview {
		t.Fatalf("tabs = %v", tabs)
	}
	if core.ActiveTab(a) != overview {
		t.Fatal("the overview should be the default tab")
	}

	tab := query.NewQueryTab(a, "1", "", "", "", "", "", "")
	tabs := query.VisibleTabs(a)
	if len(tabs) != 2 || tabs[0] != overview || tabs[1] != tab {
		t.Fatalf("tabs = %v", tabs)
	}
	if got := tab.Title.Peek(); got != locales.WorkspaceQueryN("1") {
		t.Fatalf("query title = %q", got)
	}
}

func TestEveryConnectionKeepsItsOverviewFirst(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", ""), testConn("2", "Two", "")},
		live:  []string{"1", "2"},
	})
	selectConn(a, "1")
	selectConn(a, "2")
	one, two := pinnedOverview(a, "1"), pinnedOverview(a, "2")
	if one == nil || two == nil || one == two {
		t.Fatalf("overviews = %v %v", one, two)
	}
	if core.ActiveTab(a) != two {
		t.Fatal("the new connection should show its overview")
	}

	tab := query.NewQueryTab(a, "1", "SELECT 1", "Query", "", "", "", "")
	if core.ActiveTab(a) != tab {
		t.Fatal("the new query should be active")
	}
	selectConn(a, "2")
	if core.ActiveTab(a) != two {
		t.Fatal("the second connection should restore its overview")
	}
	selectConn(a, "1")
	if core.ActiveTab(a) != tab {
		t.Fatal("the first connection should restore its query")
	}
	if tabs := query.VisibleTabs(a); len(tabs) != 2 || tabs[0] != one || tabs[1] != tab {
		t.Fatalf("tabs = %v", tabs)
	}
}

func TestSelectingDatabaseRetargetsThePinnedOverview(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local", "")},
		live:  []string{"1"},
	})
	a.Deps.Metadata = &fakeMetadata{
		dbs: []string{"app", "zoo"},
		tables: map[string][]dbdriver.TableInfo{
			"app": {{Name: "users"}},
			"zoo": {{Name: "animals"}},
		},
	}
	selectConn(a, "1")
	overview := pinnedOverview(a, "1")
	if overview == nil {
		t.Fatal("the connection has no pinned overview")
	}
	tt := tester(a)
	tt.Frame()

	wait := func(name string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Advance(2 * time.Millisecond)
			rows := overview.Tables.Rows.Peek()
			if !overview.Tables.Loading.Peek() && len(rows) == 1 && rows[0].Name == name {
				return
			}
		}
		t.Fatalf("overview did not load %q: %+v", name, overview.Tables.Rows.Peek())
	}

	dbtables.OpenTablesTab(a, &core.TreeNode{Kind: core.TreeDatabase, Db: "app"})
	wait("users")
	if overview.Tables.Db != "app" || overview.Title.Peek() != "app" {
		t.Fatalf("scope = %q title = %q", overview.Tables.Db, overview.Title.Peek())
	}
	tt.Frame()
	if tt.HasText(locales.TablesTitle()) {
		t.Fatalf("the tab label kept the empty overview title: %q", tt.Texts())
	}
	if tabs := query.VisibleTabs(a); len(tabs) != 1 || tabs[0] != overview {
		t.Fatalf("tabs = %v", tabs)
	}

	dbtables.OpenTablesTab(a, &core.TreeNode{Kind: core.TreeDatabase, Db: "zoo"})
	wait("animals")
	if overview.Tables.Db != "zoo" || overview.Title.Peek() != "zoo" {
		t.Fatalf("scope = %q title = %q", overview.Tables.Db, overview.Title.Peek())
	}
	if pinnedOverview(a, "1") != overview {
		t.Fatal("selecting a database opened another overview")
	}
	if core.ActiveTab(a) != overview {
		t.Fatal("selecting a database should focus the overview")
	}
}

func TestPinnedOverviewCannotBeClosedOrMoved(t *testing.T) {
	a := liveApp(t)
	overview := pinnedOverview(a, "1")
	first := query.NewQueryTab(a, "1", "SELECT 1", "", "", "", "", "")
	query.NewQueryTab(a, "1", "SELECT 2", "", "", "", "", "")

	query.RequestCloseTab(a, overview)
	if a.CloseTab.Peek() != nil {
		t.Fatal("the overview asked to close")
	}
	query.CloseTabNow(a, overview)
	if pinnedOverview(a, "1") != overview {
		t.Fatal("the overview was closed")
	}
	if wspace.CanMoveTab(a, overview, -1) || wspace.CanMoveTab(a, overview, 1) {
		t.Fatal("the overview reports a move")
	}
	wspace.MoveTab(a, overview, 1)
	if tabs := query.VisibleTabs(a); len(tabs) == 0 || tabs[0] != overview {
		t.Fatalf("overview moved: %v", tabs)
	}

	query.CloseOtherTabs(a, first)
	tabs := query.VisibleTabs(a)
	if len(tabs) != 2 || tabs[0] != overview || tabs[1] != first {
		t.Fatalf("tabs after close others = %v", tabs)
	}
	query.CloseAllTabs(a)
	tabs = query.VisibleTabs(a)
	if len(tabs) != 1 || tabs[0] != overview {
		t.Fatalf("tabs after close all = %v", tabs)
	}
	if core.ActiveTab(a) != overview {
		t.Fatal("closing every other tab should leave the overview active")
	}
}

func TestPinnedOverviewHasNoCloseButton(t *testing.T) {
	a := liveApp(t)
	query.NewQueryTab(a, "1", "", "", "", "", "", "")
	tt := tester(a)
	tt.Frame()

	title, ok := tt.Find(locales.WorkspaceQueryN("1"))
	if !ok {
		t.Fatalf("query tab title missing: %q", tt.Texts())
	}
	close, ok := tt.Find(locales.CommonClose())
	if !ok {
		t.Fatal("the query tab has no close button")
	}
	if close.X <= title.X {
		t.Fatalf("the first close button belongs to the pinned overview: close=%v title=%v", close, title)
	}
}
