package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/services"
)

func createTableApp(t *testing.T) (*App, *fakeMetadata, *fakeQuery, *ui.Tester) {
	t.Helper()
	a, meta, _ := tableApp(t, services.BrowseResult{})
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	return a, meta, a.deps.Query.(*fakeQuery), tt
}

func TestCreateTableUI(t *testing.T) {
	a, _, _, tt := createTableApp(t)
	tab := a.newCreateTableTab("1", "db", "")
	tt.Frame()
	for _, want := range []string{bridge.Tr("structure.newTable"), bridge.Tr("structure.tableName"),
		bridge.Tr("structure.createTable"), bridge.Tr("structure.addColumn"), bridge.Tr("structure.options")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in create table tab: %q", want, tt.Texts())
		}
	}
	if tab.title.Peek() != "db · New table" {
		t.Fatalf("title = %q", tab.title.Peek())
	}
}

func TestCreateTablePreviewAndApply(t *testing.T) {
	a, meta, query, tt := createTableApp(t)
	meta.createSQL = "CREATE TABLE `db`.`new_t` (`id` int NOT NULL);"
	tab := a.newCreateTableTab("1", "db", "")
	a.saveDraftColumn(&columnEditRequest{tab: tab, id: 0}, "id", "int", "", "", false, true, true, false)
	tab.table.optEngine.Set("InnoDB")
	tab.table.optCharset.Set("utf8mb4")
	tab.table.optComment.Set("demo")
	tab.table.name.Set("new_t")

	a.previewCreateTable(tab.table)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if a.alterPreview.Peek() != nil {
			break
		}
	}
	preview := a.alterPreview.Peek()
	if preview == nil || !preview.create || len(preview.statements) != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	if meta.createReq == nil || meta.createReq.Table != "new_t" || meta.createReq.DB != "db" {
		t.Fatalf("create request = %+v", meta.createReq)
	}
	draft := meta.createReq.Draft
	if draft.Options["engine"] != "InnoDB" || draft.Options["charset"] != "utf8mb4" || draft.Comment != "demo" {
		t.Fatalf("draft = %+v", draft)
	}
	if len(draft.Columns) != 1 || draft.Columns[0].Name != "id" || !draft.Columns[0].IsPrimaryKey {
		t.Fatalf("columns = %+v", draft.Columns)
	}

	a.applyAlterPreview(preview, "all")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(query.ranSQL) > 0 && len(a.tabs.Peek()) == 1 && a.tabs.Peek()[0].title.Peek() == "db.new_t" {
			break
		}
	}
	if len(query.ranSQL) != 1 || query.ranSQL[0] != "CREATE TABLE `db`.`new_t` (`id` int NOT NULL)" {
		t.Fatalf("ran = %+v", query.ranSQL)
	}
	tabs := a.tabs.Peek()
	if len(tabs) != 1 || tabs[0].kind != tabTable || tabs[0].table.creating {
		t.Fatalf("tabs = %+v", tabs)
	}
	if tabs[0].title.Peek() != "db.new_t" {
		t.Fatalf("title = %q", tabs[0].title.Peek())
	}
}
