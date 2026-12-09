package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/services"
)

func manageTableApp(t *testing.T) (*App, *fakeMetadata, *ui.Tester, *workspaceTab) {
	t.Helper()
	a, meta, _ := tableApp(t, services.BrowseResult{})
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)
	return a, meta, tt, tab
}

func waitManage(t *testing.T, tt *ui.Tester, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if done() {
			return
		}
	}
	t.Fatal("table action did not finish")
}

func TestRenameTableDialogAndApply(t *testing.T) {
	a, meta, tt, tab := manageTableApp(t)
	a.askRenameTable(tab.table)
	tt.Frame()
	req := a.tableRename.Peek()
	if req == nil {
		t.Fatal("rename dialog did not open")
	}
	for _, want := range []string{bridge.Tr("table.renameTitle"), bridge.Tr("table.newName"), bridge.Tr("table.rename")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in rename dialog: %q", want, tt.Texts())
		}
	}

	req.name.Set("t2")
	a.renameTable(req)
	waitManage(t, tt, func() bool {
		tabs := a.tabs.Peek()
		return meta.renamedTo == "t2" && len(tabs) == 1 && tabs[0].table.table == "t2"
	})
	if meta.renamedTable != "t" {
		t.Fatalf("renamed table = %q", meta.renamedTable)
	}
	if a.tableRename.Peek() != nil {
		t.Fatal("rename dialog stayed open")
	}
	if len(a.tabs.Peek()) != 1 || a.tabs.Peek()[0].table.table != "t2" {
		t.Fatalf("tabs after rename = %+v", a.tabs.Peek())
	}
}

func TestRenameTableIgnoresUnchangedName(t *testing.T) {
	a, meta, tt, tab := manageTableApp(t)
	a.askRenameTable(tab.table)
	req := a.tableRename.Peek()
	req.name.Set("t")
	a.renameTable(req)
	if meta.renamedTo != "" {
		t.Fatalf("renamed to itself: %q", meta.renamedTo)
	}
	tt.Frame()
	if a.tableRename.Peek() != nil {
		t.Fatal("dialog stayed open")
	}
}

func TestDropTableDialogAndApply(t *testing.T) {
	a, meta, tt, tab := manageTableApp(t)
	a.askDropTable(tab.table)
	tt.Frame()
	if a.tableDrop.Peek() == nil {
		t.Fatal("drop dialog did not open")
	}
	for _, want := range []string{bridge.Tr("table.dropTitle"), bridge.Tr("table.drop")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in drop dialog: %q", want, tt.Texts())
		}
	}

	req := a.tableDrop.Peek()
	if req == nil {
		t.Fatal("drop request missing")
	}
	a.dropTable(req)
	waitManage(t, tt, func() bool {
		return meta.droppedTable == "t" && len(a.tabs.Peek()) == 0
	})
	if a.tableDrop.Peek() != nil {
		t.Fatal("drop dialog stayed open")
	}
	if len(a.tabs.Peek()) != 0 {
		t.Fatalf("tab stayed open after drop: %+v", a.tabs.Peek())
	}
}

func TestViewsAreNotRenamable(t *testing.T) {
	a, _, _, _ := manageTableApp(t)
	view := newTableState("1", "db", "", "v", true)
	a.askRenameTable(view)
	a.askDropTable(view)
	if a.tableRename.Peek() != nil || a.tableDrop.Peek() != nil {
		t.Fatal("view opened a table-management dialog")
	}
}

func TestRenameTableFromOverviewStaysPut(t *testing.T) {
	a, meta, _ := tableApp(t, services.BrowseResult{})
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTablesTab("1", "db", "")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.tables.loading.Peek() {
			break
		}
	}
	tab.tables.chosen.Set("t")
	a.askRenameTableAt("1", "db", "", "t")
	req := a.tableRename.Peek()
	if req == nil || req.open {
		t.Fatalf("overview rename request = %+v", req)
	}
	req.name.Set("t2")
	a.renameTable(req)
	waitManage(t, tt, func() bool { return meta.renamedTo == "t2" })
	if tabs := a.tabs.Peek(); len(tabs) != 1 || tabs[0].kind != tabTables {
		t.Fatalf("overview rename changed tabs: %+v", tabs)
	}
}
