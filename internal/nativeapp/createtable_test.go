package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/services"
	"catdb/locales"
)

func createTableApp(t *testing.T) (*core.App, *fakeMetadata, *fakeQuery, *ui.Tester) {
	t.Helper()
	a, meta, _ := tableApp(t, services.BrowseResult{})
	selectConn(a, "1")
	tt := tester(a)
	return a, meta, a.Deps.Query.(*fakeQuery), tt
}

func TestCreateTableUI(t *testing.T) {
	a, _, _, tt := createTableApp(t)
	tab := tbl.NewCreateTableTab(a, "1", "db", "")
	tt.Frame()
	for _, want := range []string{locales.StructureNewTable(), locales.StructureTableName(),
		locales.StructureCreateTable(), locales.StructureAddColumn(), locales.StructureOptions()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in create table tab: %q", want, tt.Texts())
		}
	}
	if tab.Title.Peek() != "db · New table" {
		t.Fatalf("title = %q", tab.Title.Peek())
	}
	if tab.Kind != wtab.TabStructure {
		t.Fatalf("new table kind = %v", tab.Kind)
	}
}

func TestCreateTablePreviewAndApply(t *testing.T) {
	a, meta, query, tt := createTableApp(t)
	meta.createSQL = "CREATE TABLE `db`.`new_t` (`id` int NOT NULL);"
	tab := tbl.NewCreateTableTab(a, "1", "db", "")
	tbl.SaveDraftColumn(a, &core.ColumnEditRequest{Tab: tab, Id: 0}, "id", "int", "", "", false, true, true, false)
	tab.Table.OptEngine.Set("InnoDB")
	tab.Table.OptCharset.Set("utf8mb4")
	tab.Table.OptComment.Set("demo")
	tab.Table.Name.Set("new_t")

	tbl.PreviewCreateTable(a, tab.Table)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if a.AlterPreview.Peek() != nil {
			break
		}
	}
	preview := a.AlterPreview.Peek()
	if preview == nil || !preview.Create || len(preview.Statements) != 1 {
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

	tbl.ApplyAlterPreview(a, preview, "all")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(query.ranSQL) > 0 && len(a.Tabs.Peek()) == 2 && a.Tabs.Peek()[1].Title.Peek() == "db.new_t" {
			break
		}
	}
	if len(query.ranSQL) != 1 || query.ranSQL[0] != "CREATE TABLE `db`.`new_t` (`id` int NOT NULL)" {
		t.Fatalf("ran = %+v", query.ranSQL)
	}
	tabs := a.Tabs.Peek()
	if len(tabs) != 2 || !tabs[0].Pinned || tabs[1].Kind != wtab.TabTable || tabs[1].Table.Creating {
		t.Fatalf("tabs = %+v", tabs)
	}
	if tabs[1].Title.Peek() != "db.new_t" {
		t.Fatalf("title = %q", tabs[1].Title.Peek())
	}
}
