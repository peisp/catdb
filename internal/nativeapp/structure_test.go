package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	dbtables "catdb/internal/nativeapp/tables"
	"catdb/internal/services"
	"catdb/locales"
)

func structureApp(t *testing.T) (*core.App, *fakeMetadata, *fakeQuery, *ui.Tester, *wtab.WorkspaceTab) {
	t.Helper()
	a, meta, _ := tableApp(t, editableBrowse())
	selectConn(a, "1")
	tt := tester(a)
	meta.summary = services.TableSummary{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "int", LogicalType: dbdriver.TypeInt, IsPrimaryKey: true, IsAutoIncrement: true},
			{Name: "name", NativeType: "varchar(64)", LogicalType: dbdriver.TypeString, Nullable: true},
		},
		Indexes: []dbdriver.IndexInfo{{Name: "idx_name", Columns: []dbdriver.IndexColumn{{Name: "name"}}}},
		ForeignKeys: []dbdriver.ForeignKeyInfo{{Name: "fk_other", Columns: []string{"id"},
			ReferencedTable: "other", ReferencedColumns: []string{"id"}, OnDelete: "CASCADE"}},
		Options: map[string]string{"engine": "InnoDB", "charset": "utf8mb4", "collation": "utf8mb4_general_ci"},
		Comment: "people",
	}
	tab := tbl.NewStructureTab(a, "1", "db", "", "t", false)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.Table.StructLoaded.Peek() {
			break
		}
	}
	tt.Frame()
	return a, meta, a.Deps.Query.(*fakeQuery), tt, tab
}

func TestStructureDraftEdit(t *testing.T) {
	a, _, _, _, tab := structureApp(t)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	draft := tst.DraftCols.Peek()
	if len(draft) != 2 || draft[0].Col.OrigName != "id" || !draft[0].Col.IsAutoIncrement {
		t.Fatalf("draft = %+v", draft)
	}
	if len(tst.DraftIdx.Peek()) != 1 || tst.DraftIdx.Peek()[0].Idx.Name != "idx_name" {
		t.Fatalf("indexes = %+v", tst.DraftIdx.Peek())
	}
	if len(tst.DraftFKs.Peek()) != 1 || tst.DraftFKs.Peek()[0].Fk.Name != "fk_other" {
		t.Fatalf("fks = %+v", tst.DraftFKs.Peek())
	}
	if tst.OptEngine.Peek() != "InnoDB" || tst.OptCharset.Peek() != "utf8mb4" ||
		tst.OptCollate.Peek() != "utf8mb4_general_ci" || tst.OptComment.Peek() != "people" {
		t.Fatalf("options = %q/%q/%q/%q", tst.OptEngine.Peek(), tst.OptCharset.Peek(),
			tst.OptCollate.Peek(), tst.OptComment.Peek())
	}

	tbl.SaveDraftColumn(a, &core.ColumnEditRequest{Tab: tab, Id: 0}, "age", "int", "0", "", false, false, false, true)
	draft = tst.DraftCols.Peek()
	if len(draft) != 3 || draft[2].Col.Name != "age" || draft[2].Col.Default == nil || *draft[2].Col.Default != "0" {
		t.Fatalf("add column = %+v", draft)
	}

	tbl.SaveDraftColumn(a, &core.ColumnEditRequest{Tab: tab, Id: draft[1].Id}, "display_name", "varchar(128)", "", "label", true, false, false, false)
	draft = tst.DraftCols.Peek()
	if draft[1].Col.Name != "display_name" || draft[1].Col.OrigName != "name" {
		t.Fatalf("edit column = %+v", draft[1])
	}

	tbl.DeleteDraftColumn(a, tst, draft[1].Id)
	if got := len(tst.DraftCols.Peek()); got != 2 {
		t.Fatalf("draft columns = %d after delete", got)
	}

	tbl.SaveDraftIndex(a, &core.IndexEditRequest{Tab: tab, Id: 0}, "idx_age", "BTREE", "age, app_id DESC", "by age", true)
	if got := tst.DraftIdx.Peek(); len(got) != 2 || got[1].Idx.Name != "idx_age" || !got[1].Idx.Unique ||
		len(got[1].Idx.Columns) != 2 || got[1].Idx.Comment != "by age" ||
		got[1].Idx.Columns[1].Order != "DESC" {
		t.Fatalf("indexes = %+v", got)
	}
	tbl.DeleteDraftIndex(a, tst, tst.DraftIdx.Peek()[1].Id)
	if got := len(tst.DraftIdx.Peek()); got != 1 {
		t.Fatalf("indexes = %d after delete", got)
	}

	tbl.SaveDraftFK(a, &core.FKEditRequest{Tab: tab, Id: 0}, "fk_owner", "id", "other", "users", "id", "CASCADE", "SET NULL")
	if got := tst.DraftFKs.Peek(); len(got) != 2 || got[1].Fk.Name != "fk_owner" ||
		got[1].Fk.ReferencedTable != "users" || got[1].Fk.OnDelete != "SET NULL" ||
		got[1].Fk.ReferencedSchema != "other" {
		t.Fatalf("fks = %+v", got)
	}
	tbl.DeleteDraftFK(a, tst, tst.DraftFKs.Peek()[1].Id)
	if got := len(tst.DraftFKs.Peek()); got != 1 {
		t.Fatalf("fks = %d after delete", got)
	}
}

func TestDataAndStructureUseSeparateTabs(t *testing.T) {
	a, meta, _ := tableApp(t, editableBrowse())
	selectConn(a, "1")
	tt := tester(a)
	data := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, data.Table)
	meta.summary = services.TableSummary{Columns: []dbdriver.ColumnMeta{{Name: "id"}}}

	dbtables.OpenTableStructure(a, "1", "db", "", "t")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		tabs := core.TabsForConn(a, "1")
		if len(tabs) == 3 && tabs[2].Kind == wtab.TabStructure && tabs[2].Table.StructLoaded.Peek() {
			break
		}
	}
	tabs := core.TabsForConn(a, "1")
	if len(tabs) != 3 || tabs[0].Kind != wtab.TabTables || tabs[1].Kind != wtab.TabTable ||
		tabs[2].Kind != wtab.TabStructure || tabs[2].Table.Mode.Peek() != 1 {
		t.Fatalf("tabs = %+v", tabs)
	}
	if tabs[1] != data || tabs[2] == data {
		t.Fatalf("the structure reused the data tab: %+v", tabs)
	}
	if core.ActiveTab(a) != tabs[2] {
		t.Fatal("the structure tab should be active")
	}

	dbtables.OpenTableStructure(a, "1", "db", "", "t")
	if got := len(core.TabsForConn(a, "1")); got != 3 {
		t.Fatalf("a second structure open added a tab: %d", got)
	}
	core.ActivateTab(a, data.Id)
	tt.Frame()
	if !tt.HasText("Bob") {
		t.Fatalf("the data tab lost its preview: %q", tt.Texts())
	}
}

func TestStructureAlterPlanAndApply(t *testing.T) {
	a, meta, query, tt, tab := structureApp(t)
	tst := tab.Table
	meta.alterPlan = services.AlterPlanResult{All: []string{
		"ALTER TABLE `t` ADD COLUMN `age` int NOT NULL",
		"ALTER TABLE `t` MODIFY COLUMN `name` varchar(128)",
	}}
	tbl.StartStructureEdit(a, tst)
	tst.OptEngine.Set("MyISAM")
	tst.OptComment.Set("new comment")
	tbl.PreviewStructureEdit(a, tst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if a.AlterPreview.Peek() != nil {
			break
		}
	}
	preview := a.AlterPreview.Peek()
	if preview == nil || len(preview.Statements) != 2 {
		t.Fatalf("preview = %+v", preview)
	}
	if meta.alterReq == nil || meta.alterReq.Table != "t" {
		t.Fatalf("alter request = %+v", meta.alterReq)
	}
	if len(meta.alterReq.Draft.Indexes) != 1 || len(meta.alterReq.Draft.ForeignKeys) != 1 {
		t.Fatalf("draft lost indexes/FKs: %+v", meta.alterReq.Draft)
	}
	if meta.alterReq.Draft.Options["engine"] != "MyISAM" || meta.alterReq.Draft.Comment != "new comment" {
		t.Fatalf("draft options = %+v comment=%q", meta.alterReq.Draft.Options, meta.alterReq.Draft.Comment)
	}
	if meta.alterReq.Orig.Options["engine"] != "InnoDB" || meta.alterReq.OrigComment != "people" {
		t.Fatalf("orig options = %+v comment=%q", meta.alterReq.Orig.Options, meta.alterReq.OrigComment)
	}

	tbl.ApplyAlterPreview(a, preview, "all")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tst.Altering.Peek() && len(query.ranSQL) >= 2 {
			break
		}
	}
	if len(query.ranSQL) < 2 || query.ranSQL[0] != preview.Statements[0] {
		t.Fatalf("ran = %+v", query.ranSQL)
	}
	if tst.EditingCols.Peek() {
		t.Fatal("editing should end after a successful apply")
	}
}

func TestStructureEditorUI(t *testing.T) {
	_, _, _, tt, tab := structureApp(t)
	_ = tab
	if !tt.HasText(locales.StructureEditColumns()) {
		t.Fatalf("missing edit button: %q", tt.Texts())
	}
	if err := tt.Click(locales.StructureEditColumns()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{locales.StructureAddColumn(), locales.StructureApplyPlan(), "varchar(64)"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in structure editor: %q", want, tt.Texts())
		}
	}
	if err := tt.Click(locales.StructureIndexes()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.StructureAddIndex()) {
		t.Fatalf("missing index tab: %q", tt.Texts())
	}
	if err := tt.Click(locales.StructureForeignKeys()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.StructureAddFK()) {
		t.Fatalf("missing foreign-key tab: %q", tt.Texts())
	}
	if err := tt.Click(locales.StructureOptions()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{locales.StructureEngine(), locales.StructureCharset(),
		locales.StructureCollation(), locales.StructureTableComment()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in options tab: %q", want, tt.Texts())
		}
	}
}

func TestColumnTypeParts(t *testing.T) {
	base, params, unsigned := tbl.SplitColumnType("decimal(10,2) unsigned")
	if base != "decimal" || params != "10,2" || !unsigned {
		t.Fatalf("parts = %q %q %v", base, params, unsigned)
	}
	if got := tbl.ComposeColumnType(base, params, true); got != "decimal(10,2) unsigned" {
		t.Fatalf("composed = %q", got)
	}
	if base, params, unsigned := tbl.SplitColumnType("text"); base != "text" || params != "" || unsigned {
		t.Fatalf("plain = %q %q %v", base, params, unsigned)
	}
}

func TestColumnRulesAndEmptyDefault(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "", "", "", "", "", "")
	core.TabByID(a, tab.Id).Kind = wtab.TabTable
	tab.Table = tbl.NewTableState("1", "db", "", "t", false)
	tab.Table.Tab = tab

	tbl.SaveDraftColumn(a, &core.ColumnEditRequest{Tab: tab, Id: 0}, "id", "INT", "", "", true, true, true, false)
	tbl.SaveDraftColumn(a, &core.ColumnEditRequest{Tab: tab, Id: 0}, "name", "varchar(64)", "", "", true, false, false, true)
	draft := tab.Table.DraftCols.Peek()
	if len(draft) != 2 {
		t.Fatalf("draft = %+v", draft)
	}
	if draft[0].Col.Nullable || !draft[0].Col.IsAutoIncrement {
		t.Fatalf("id rules not applied: %+v", draft[0].Col)
	}
	if draft[1].Col.Default == nil || *draft[1].Col.Default != "" {
		t.Fatalf("empty default not kept: %+v", draft[1].Col.Default)
	}

	tbl.SaveDraftColumn(a, &core.ColumnEditRequest{Tab: tab, Id: 0}, "code", "varchar(8)", "", "", true, false, true, false)
	draft = tab.Table.DraftCols.Peek()
	if !draft[0].Col.IsAutoIncrement {
		t.Fatal("an invalid new auto column cleared the existing one")
	}
	if draft[2].Col.IsAutoIncrement {
		t.Fatal("VARCHAR must not take auto-increment")
	}

	tbl.SaveDraftColumn(a, &core.ColumnEditRequest{Tab: tab, Id: 0}, "id2", "INT", "", "", false, false, true, false)
	draft = tab.Table.DraftCols.Peek()
	if draft[0].Col.IsAutoIncrement || !draft[3].Col.IsAutoIncrement {
		t.Fatalf("auto-increment must move to the newest column: %+v", draft)
	}
}

func TestColumnEditorUsesTypeCatalog(t *testing.T) {
	a, _, _, tt, tab := structureApp(t)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	tt.Frame()
	tbl.OpenColumnEditor(a, tst, 0)
	tt.Frame()
	for _, want := range []string{"String · VARCHAR", locales.StructureParams(),
		locales.StructureHasDefault()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in column editor: %q", want, tt.Texts())
		}
	}
}

func TestAlterSectionKeepsOtherDrafts(t *testing.T) {
	a, meta, _, tt, tab := structureApp(t)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	tst.OptComment.Set("new comment")
	tbl.SaveDraftIndex(a, &core.IndexEditRequest{Tab: tab, Id: 0}, "idx_new", "BTREE", "name", "", false)
	meta.alterPlan = services.AlterPlanResult{
		Columns: []string{}, Indexes: []string{}, ForeignKeys: []string{},
		Options: []string{"ALTER TABLE `t` COMMENT = 'new comment'"},
		All:     []string{"ALTER TABLE `t` COMMENT = 'new comment'"},
	}
	tbl.PreviewStructureEdit(a, tst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if a.AlterPreview.Peek() != nil {
			break
		}
	}
	preview := a.AlterPreview.Peek()
	if preview == nil || len(preview.Plan.Options) != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	tbl.ApplyAlterPreview(a, preview, "options")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tst.EditingCols.Peek() && !tst.StructLoading.Peek() {
			break
		}
	}
	if !tst.EditingCols.Peek() {
		t.Fatal("structure editing did not resume after a section apply")
	}
	found := false
	for _, idx := range tst.DraftIdx.Peek() {
		if idx.Idx.Name == "idx_new" {
			found = true
		}
	}
	if !found {
		t.Fatalf("unapplied index draft lost: %+v", tst.DraftIdx.Peek())
	}
}

func TestMoveDraftColumn(t *testing.T) {
	a, _, _, _, tab := structureApp(t)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	draft := tst.DraftCols.Peek()
	tbl.MoveDraftColumn(a, tst, draft[0].Id, 1)
	if got := tst.DraftCols.Peek(); got[0].Col.Name != "name" || got[1].Col.Name != "id" {
		t.Fatalf("moved draft = %+v", got)
	}
	cur := tst.DraftCols.Peek()
	tbl.MoveDraftColumn(a, tst, cur[1].Id, -1)
	if got := tst.DraftCols.Peek(); got[0].Col.Name != "id" {
		t.Fatalf("moved back = %+v", got)
	}
	tbl.MoveDraftColumn(a, tst, draft[0].Id, -1)
}
