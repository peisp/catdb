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
		locales.StructureAddColumn(), locales.StructureOptions(), locales.StructureApply(),
		locales.StructureDiscardChanges()} {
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
	draft := tab.Table.DraftCols.Peek()
	if len(draft) != 1 || draft[0].Edit == nil || draft[0].Col.Name != "" ||
		draft[0].Col.NativeType != "VARCHAR" || !draft[0].Col.Nullable {
		t.Fatalf("a new table starts with one editable default column: %+v", draft)
	}
}

func TestCreateTablePreviewAndApply(t *testing.T) {
	a, meta, query, tt := createTableApp(t)
	meta.createSQL = "CREATE TABLE `db`.`new_t` (`id` int NOT NULL);"
	tab := tbl.NewCreateTableTab(a, "1", "db", "")
	tbl.DeleteDraftColumn(a, tab.Table, tab.Table.DraftCols.Peek()[0].Id)
	addTestColumn(a, tab.Table, "id", "int", "", "", false, true, true, false)
	tab.Table.OptEngine.Set("InnoDB")
	tab.Table.OptCharset.Set("utf8mb4")
	tab.Table.OptComment.Set("demo")
	tab.Table.Name.Set("new_t")

	var recorded *services.CreateTableRequest
	awaitStructure(t, tt, "live CREATE TABLE preview", func() bool {
		recorded = meta.createReq.load()
		return !tab.Table.Planning.Peek() && tab.Table.CreateSQL.Peek() != "" &&
			recorded != nil && recorded.Table == "new_t" && recorded.DB == "db"
	})
	tbl.ConfirmStructureApply(a, tab.Table)
	preview := a.AlterPreview.Peek()
	if preview == nil || !preview.Create || len(preview.Statements) != 1 || preview.Section != "all" {
		t.Fatalf("preview = %+v", preview)
	}
	if recorded == nil || recorded.Table != "new_t" || recorded.DB != "db" {
		t.Fatalf("create request = %+v", recorded)
	}
	draft := recorded.Draft
	if draft.Options["engine"] != "InnoDB" || draft.Options["charset"] != "utf8mb4" || draft.Comment != "demo" {
		t.Fatalf("draft = %+v", draft)
	}
	if len(draft.Columns) != 1 || draft.Columns[0].Name != "id" || !draft.Columns[0].IsPrimaryKey {
		t.Fatalf("columns = %+v", draft.Columns)
	}

	tbl.ApplyAlterPreview(a, preview, "all")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(query.runs.snapshot()) > 0 && len(a.Tabs.Peek()) == 2 && a.Tabs.Peek()[1].Title.Peek() == "db.new_t" {
			break
		}
	}
	if runs := query.runs.snapshot(); len(runs) != 1 || runs[0].sql != "CREATE TABLE `db`.`new_t` (`id` int NOT NULL)" {
		t.Fatalf("ran = %+v", runs)
	}
	tabs := a.Tabs.Peek()
	if len(tabs) != 2 || !tabs[0].Pinned || tabs[1].Kind != wtab.TabTable || tabs[1].Table.Creating {
		t.Fatalf("tabs = %+v", tabs)
	}
	if tabs[1].Title.Peek() != "db.new_t" {
		t.Fatalf("title = %q", tabs[1].Title.Peek())
	}
}
