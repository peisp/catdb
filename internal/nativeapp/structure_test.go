package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
)

func structureApp(t *testing.T) (*App, *fakeMetadata, *fakeQuery, *ui.Tester, *workspaceTab) {
	t.Helper()
	a, meta, _ := tableApp(t, editableBrowse())
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)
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
	tab.table.mode.Set(1)
	a.ensureStructure(tab.table)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.table.structLoaded.Peek() {
			break
		}
	}
	tt.Frame()
	return a, meta, a.deps.Query.(*fakeQuery), tt, tab
}

func TestStructureDraftEdit(t *testing.T) {
	a, _, _, _, tab := structureApp(t)
	tst := tab.table
	a.startStructureEdit(tst)
	draft := tst.draftCols.Peek()
	if len(draft) != 2 || draft[0].col.OrigName != "id" || !draft[0].col.IsAutoIncrement {
		t.Fatalf("draft = %+v", draft)
	}
	if len(tst.draftIdx.Peek()) != 1 || tst.draftIdx.Peek()[0].idx.Name != "idx_name" {
		t.Fatalf("indexes = %+v", tst.draftIdx.Peek())
	}
	if len(tst.draftFKs.Peek()) != 1 || tst.draftFKs.Peek()[0].fk.Name != "fk_other" {
		t.Fatalf("fks = %+v", tst.draftFKs.Peek())
	}
	if tst.optEngine.Peek() != "InnoDB" || tst.optCharset.Peek() != "utf8mb4" ||
		tst.optCollate.Peek() != "utf8mb4_general_ci" || tst.optComment.Peek() != "people" {
		t.Fatalf("options = %q/%q/%q/%q", tst.optEngine.Peek(), tst.optCharset.Peek(),
			tst.optCollate.Peek(), tst.optComment.Peek())
	}

	a.saveDraftColumn(&columnEditRequest{tab: tab, id: 0}, "age", "int", "0", "", false, false, false, true)
	draft = tst.draftCols.Peek()
	if len(draft) != 3 || draft[2].col.Name != "age" || draft[2].col.Default == nil || *draft[2].col.Default != "0" {
		t.Fatalf("add column = %+v", draft)
	}

	a.saveDraftColumn(&columnEditRequest{tab: tab, id: draft[1].id}, "display_name", "varchar(128)", "", "label", true, false, false, false)
	draft = tst.draftCols.Peek()
	if draft[1].col.Name != "display_name" || draft[1].col.OrigName != "name" {
		t.Fatalf("edit column = %+v", draft[1])
	}

	a.deleteDraftColumn(tst, draft[1].id)
	if got := len(tst.draftCols.Peek()); got != 2 {
		t.Fatalf("draft columns = %d after delete", got)
	}

	a.saveDraftIndex(&indexEditRequest{tab: tab, id: 0}, "idx_age", "BTREE", "age, app_id DESC", "by age", true)
	if got := tst.draftIdx.Peek(); len(got) != 2 || got[1].idx.Name != "idx_age" || !got[1].idx.Unique ||
		len(got[1].idx.Columns) != 2 || got[1].idx.Comment != "by age" ||
		got[1].idx.Columns[1].Order != "DESC" {
		t.Fatalf("indexes = %+v", got)
	}
	a.deleteDraftIndex(tst, tst.draftIdx.Peek()[1].id)
	if got := len(tst.draftIdx.Peek()); got != 1 {
		t.Fatalf("indexes = %d after delete", got)
	}

	a.saveDraftFK(&fkEditRequest{tab: tab, id: 0}, "fk_owner", "id", "other", "users", "id", "CASCADE", "SET NULL")
	if got := tst.draftFKs.Peek(); len(got) != 2 || got[1].fk.Name != "fk_owner" ||
		got[1].fk.ReferencedTable != "users" || got[1].fk.OnDelete != "SET NULL" ||
		got[1].fk.ReferencedSchema != "other" {
		t.Fatalf("fks = %+v", got)
	}
	a.deleteDraftFK(tst, tst.draftFKs.Peek()[1].id)
	if got := len(tst.draftFKs.Peek()); got != 1 {
		t.Fatalf("fks = %d after delete", got)
	}
}

func TestStructureAlterPlanAndApply(t *testing.T) {
	a, meta, query, tt, tab := structureApp(t)
	tst := tab.table
	meta.alterPlan = services.AlterPlanResult{All: []string{
		"ALTER TABLE `t` ADD COLUMN `age` int NOT NULL",
		"ALTER TABLE `t` MODIFY COLUMN `name` varchar(128)",
	}}
	a.startStructureEdit(tst)
	tst.optEngine.Set("MyISAM")
	tst.optComment.Set("new comment")
	a.previewStructureEdit(tst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if a.alterPreview.Peek() != nil {
			break
		}
	}
	preview := a.alterPreview.Peek()
	if preview == nil || len(preview.statements) != 2 {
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

	a.applyAlterPreview(preview, "all")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tst.altering.Peek() && len(query.ranSQL) >= 2 {
			break
		}
	}
	if len(query.ranSQL) < 2 || query.ranSQL[0] != preview.statements[0] {
		t.Fatalf("ran = %+v", query.ranSQL)
	}
	if tst.editingCols.Peek() {
		t.Fatal("editing should end after a successful apply")
	}
}

func TestStructureEditorUI(t *testing.T) {
	_, _, _, tt, tab := structureApp(t)
	_ = tab
	if !tt.HasText(bridge.Tr("structure.editColumns")) {
		t.Fatalf("missing edit button: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("structure.editColumns")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{bridge.Tr("structure.addColumn"), bridge.Tr("structure.applyPlan"), "varchar(64)"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in structure editor: %q", want, tt.Texts())
		}
	}
	if err := tt.Click(bridge.Tr("structure.indexes")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(bridge.Tr("structure.addIndex")) {
		t.Fatalf("missing index tab: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("structure.foreignKeys")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(bridge.Tr("structure.addFK")) {
		t.Fatalf("missing foreign-key tab: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("structure.options")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{bridge.Tr("structure.engine"), bridge.Tr("structure.charset"),
		bridge.Tr("structure.collation"), bridge.Tr("structure.tableComment")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in options tab: %q", want, tt.Texts())
		}
	}
}

func TestColumnTypeParts(t *testing.T) {
	base, params, unsigned := splitColumnType("decimal(10,2) unsigned")
	if base != "decimal" || params != "10,2" || !unsigned {
		t.Fatalf("parts = %q %q %v", base, params, unsigned)
	}
	if got := composeColumnType(base, params, true); got != "decimal(10,2) unsigned" {
		t.Fatalf("composed = %q", got)
	}
	if base, params, unsigned := splitColumnType("text"); base != "text" || params != "" || unsigned {
		t.Fatalf("plain = %q %q %v", base, params, unsigned)
	}
}

func TestColumnRulesAndEmptyDefault(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "", "", "", "", "", "")
	a.tabByID(tab.id).kind = tabTable
	tab.table = newTableState("1", "db", "", "t", false)
	tab.table.tab = tab

	a.saveDraftColumn(&columnEditRequest{tab: tab, id: 0}, "id", "INT", "", "", true, true, true, false)
	a.saveDraftColumn(&columnEditRequest{tab: tab, id: 0}, "name", "varchar(64)", "", "", true, false, false, true)
	draft := tab.table.draftCols.Peek()
	if len(draft) != 2 {
		t.Fatalf("draft = %+v", draft)
	}
	if draft[0].col.Nullable || !draft[0].col.IsAutoIncrement {
		t.Fatalf("id rules not applied: %+v", draft[0].col)
	}
	if draft[1].col.Default == nil || *draft[1].col.Default != "" {
		t.Fatalf("empty default not kept: %+v", draft[1].col.Default)
	}

	a.saveDraftColumn(&columnEditRequest{tab: tab, id: 0}, "code", "varchar(8)", "", "", true, false, true, false)
	draft = tab.table.draftCols.Peek()
	if !draft[0].col.IsAutoIncrement {
		t.Fatal("an invalid new auto column cleared the existing one")
	}
	if draft[2].col.IsAutoIncrement {
		t.Fatal("VARCHAR must not take auto-increment")
	}

	a.saveDraftColumn(&columnEditRequest{tab: tab, id: 0}, "id2", "INT", "", "", false, false, true, false)
	draft = tab.table.draftCols.Peek()
	if draft[0].col.IsAutoIncrement || !draft[3].col.IsAutoIncrement {
		t.Fatalf("auto-increment must move to the newest column: %+v", draft)
	}
}

func TestColumnEditorUsesTypeCatalog(t *testing.T) {
	a, _, _, tt, tab := structureApp(t)
	tst := tab.table
	a.startStructureEdit(tst)
	tt.Frame()
	a.openColumnEditor(tst, 0)
	tt.Frame()
	for _, want := range []string{"String · VARCHAR", bridge.Tr("structure.params"),
		bridge.Tr("structure.hasDefault")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in column editor: %q", want, tt.Texts())
		}
	}
}

func TestAlterSectionKeepsOtherDrafts(t *testing.T) {
	a, meta, _, tt, tab := structureApp(t)
	tst := tab.table
	a.startStructureEdit(tst)
	tst.optComment.Set("new comment")
	a.saveDraftIndex(&indexEditRequest{tab: tab, id: 0}, "idx_new", "BTREE", "name", "", false)
	meta.alterPlan = services.AlterPlanResult{
		Columns: []string{}, Indexes: []string{}, ForeignKeys: []string{},
		Options: []string{"ALTER TABLE `t` COMMENT = 'new comment'"},
		All:     []string{"ALTER TABLE `t` COMMENT = 'new comment'"},
	}
	a.previewStructureEdit(tst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if a.alterPreview.Peek() != nil {
			break
		}
	}
	preview := a.alterPreview.Peek()
	if preview == nil || len(preview.plan.Options) != 1 {
		t.Fatalf("preview = %+v", preview)
	}
	a.applyAlterPreview(preview, "options")
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tst.editingCols.Peek() && !tst.structLoading.Peek() {
			break
		}
	}
	if !tst.editingCols.Peek() {
		t.Fatal("structure editing did not resume after a section apply")
	}
	found := false
	for _, idx := range tst.draftIdx.Peek() {
		if idx.idx.Name == "idx_new" {
			found = true
		}
	}
	if !found {
		t.Fatalf("unapplied index draft lost: %+v", tst.draftIdx.Peek())
	}
}

func TestMoveDraftColumn(t *testing.T) {
	a, _, _, _, tab := structureApp(t)
	tst := tab.table
	a.startStructureEdit(tst)
	draft := tst.draftCols.Peek()
	a.moveDraftColumn(tst, draft[0].id, 1)
	if got := tst.draftCols.Peek(); got[0].col.Name != "name" || got[1].col.Name != "id" {
		t.Fatalf("moved draft = %+v", got)
	}
	cur := tst.draftCols.Peek()
	a.moveDraftColumn(tst, cur[1].id, -1)
	if got := tst.draftCols.Peek(); got[0].col.Name != "id" {
		t.Fatalf("moved back = %+v", got)
	}
	a.moveDraftColumn(tst, draft[0].id, -1)
}
