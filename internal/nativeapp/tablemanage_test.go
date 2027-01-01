package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	dbtables "catdb/internal/nativeapp/tables"
	"catdb/internal/services"
	"catdb/locales"
)

func manageTableApp(t *testing.T) (*core.App, *fakeMetadata, *ui.Tester, *wtab.WorkspaceTab) {
	t.Helper()
	a, meta, _ := tableApp(t, services.BrowseResult{})
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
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
	tbl.AskRenameTable(a, tab.Table)
	tt.Frame()
	req := a.TableRename.Peek()
	if req == nil {
		t.Fatal("rename dialog did not open")
	}
	for _, want := range []string{locales.TableRenameTitle(), locales.TableNewName(), locales.TableRename()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in rename dialog: %q", want, tt.Texts())
		}
	}

	req.Name.Set("t2")
	tbl.RenameTable(a, req)
	waitManage(t, tt, func() bool {
		tabs := a.Tabs.Peek()
		return tt.HasText(locales.TableRenamed("t2")) && meta.renamedTo == "t2" && len(tabs) == 2 && tabs[1].Table.Table == "t2"
	})
	if meta.renamedTable != "t" {
		t.Fatalf("renamed table = %q", meta.renamedTable)
	}
	if a.TableRename.Peek() != nil {
		t.Fatal("rename dialog stayed open")
	}
	if len(a.Tabs.Peek()) != 2 || a.Tabs.Peek()[1].Table.Table != "t2" {
		t.Fatalf("tabs after rename = %+v", a.Tabs.Peek())
	}
}

func TestRenameTableIgnoresUnchangedName(t *testing.T) {
	a, meta, tt, tab := manageTableApp(t)
	tbl.AskRenameTable(a, tab.Table)
	req := a.TableRename.Peek()
	req.Name.Set("t")
	tbl.RenameTable(a, req)
	if meta.renamedTo != "" {
		t.Fatalf("renamed to itself: %q", meta.renamedTo)
	}
	tt.Frame()
	if a.TableRename.Peek() != nil {
		t.Fatal("dialog stayed open")
	}
}

func TestDropTableDialogAndApply(t *testing.T) {
	a, meta, tt, tab := manageTableApp(t)
	tbl.AskDropTable(a, tab.Table)
	tt.Frame()
	if a.TableDrop.Peek() == nil {
		t.Fatal("drop dialog did not open")
	}
	for _, want := range []string{locales.TableDropTitle(), locales.TableDrop()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in drop dialog: %q", want, tt.Texts())
		}
	}

	req := a.TableDrop.Peek()
	if req == nil {
		t.Fatal("drop request missing")
	}
	tbl.DropTable(a, req)
	waitManage(t, tt, func() bool {
		tabs := a.Tabs.Peek()
		return len(tabs) == 1 && tabs[0].Pinned && meta.droppedTable == "t"
	})
	if a.TableDrop.Peek() != nil {
		t.Fatal("drop dialog stayed open")
	}
	if tabs := a.Tabs.Peek(); len(tabs) != 1 || !tabs[0].Pinned {
		t.Fatalf("tab stayed open after drop: %+v", a.Tabs.Peek())
	}
}

func TestViewsAreNotRenamable(t *testing.T) {
	a, _, _, _ := manageTableApp(t)
	view := tbl.NewTableState("1", "db", "", "v", true)
	tbl.AskRenameTable(a, view)
	tbl.AskDropTable(a, view)
	if a.TableRename.Peek() != nil || a.TableDrop.Peek() != nil {
		t.Fatal("view opened a table-management dialog")
	}
}

func TestRenameTableFromOverviewStaysPut(t *testing.T) {
	a, meta, _ := tableApp(t, services.BrowseResult{})
	selectConn(a, "1")
	tt := tester(a)
	tab := dbtables.NewTablesTab(a, "1", "db", "")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.Tables.Loading.Peek() {
			break
		}
	}
	tab.Tables.Chosen.Set("t")
	tbl.AskRenameTableAt(a, "1", "db", "", "t")
	req := a.TableRename.Peek()
	if req == nil || req.Open {
		t.Fatalf("overview rename request = %+v", req)
	}
	req.Name.Set("t2")
	tbl.RenameTable(a, req)
	waitManage(t, tt, func() bool { return tt.HasText(locales.TableRenamed("t2")) && meta.renamedTo == "t2" })
	if tabs := a.Tabs.Peek(); len(tabs) != 1 || tabs[0].Kind != wtab.TabTables {
		t.Fatalf("overview rename changed tabs: %+v", tabs)
	}
}
