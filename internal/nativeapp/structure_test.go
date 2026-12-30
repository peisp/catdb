package nativeapp

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	dbtables "catdb/internal/nativeapp/tables"
	"catdb/internal/registry"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"

	_ "catdb/plugins"
)

func structureApp(t *testing.T) (*core.App, *fakeMetadata, *fakeQuery, *ui.Tester, *wtab.WorkspaceTab) {
	t.Helper()
	return structureAppWithMetadata(t, &fakeMetadata{})
}

func structureAppWithMetadata(t *testing.T, meta *fakeMetadata) (*core.App, *fakeMetadata, *fakeQuery, *ui.Tester, *wtab.WorkspaceTab) {
	t.Helper()
	a, _, _ := tableApp(t, services.BrowseResult{})
	meta.browse = editableBrowse()
	a.Deps.Metadata = meta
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
	meta.ddl = "CREATE TABLE `t` (`id` int NOT NULL, `name` varchar(64))"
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

// structureAppForDriver opens a structure tab for a connection of driver,
// using the UI descriptor that driver registered.
func structureAppForDriver(t *testing.T, driver string, summary services.TableSummary) (*core.App, *fakeMetadata, *ui.Tester, *wtab.WorkspaceTab) {
	t.Helper()
	d, err := registry.Get(driver)
	if err != nil {
		t.Skipf("driver %q is not built: %v", driver, err)
	}
	meta := &fakeMetadata{summary: summary}
	conn := testConn("1", "Local "+driver, "")
	conn.Driver = driver
	a := newTestApp(t, &fakeConnections{
		drivers: []services.DriverInfo{{Name: driver, UI: d.UIDialect()}},
		conns:   []storage.ConnectionProfile{conn},
		live:    []string{"1"},
	})
	a.Deps.Metadata = meta
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewStructureTab(a, "1", "db", "", "t", false)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.Table.StructLoaded.Peek() {
			break
		}
	}
	tt.Frame()
	return a, meta, tt, tab
}

// awaitStructure advances the tester until the condition holds, so tests do
// not depend on when a debounced plan lands.
func awaitStructure(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		tt.Advance(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// pickOption chooses one option of a single-choice picker. The metadata a
// picker offers may still be loading, so it opens the picker until the option
// it wants is there.
func pickOption(t *testing.T, tt *ui.Tester, trigger, option string) {
	t.Helper()
	pickOptionEvery(t, tt, trigger, option, false)
}

// toggleOption chooses one option of a multi-choice picker; its popup stays
// open after the choice.
func toggleOption(t *testing.T, tt *ui.Tester, trigger, option string) {
	t.Helper()
	pickOptionEvery(t, tt, trigger, option, true)
}

func pickOptionEvery(t *testing.T, tt *ui.Tester, trigger, option string, multi bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := tt.Click(trigger); err == nil {
			tt.Frame()
			if tt.HasText(option) {
				if err := tt.Click(option); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if multi {
					tt.Key(0, ui.KeyEscape)
					tt.Frame()
				}
				return
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
		}
		tt.Advance(5 * time.Millisecond)
	}
	t.Fatalf("timed out choosing %q from %q", option, trigger)
}

// hasDescription reports whether some element carries want as its tooltip.
func hasDescription(tt *ui.Tester, want string) bool {
	for _, info := range tt.AccessAll() {
		if info.Description == want {
			return true
		}
	}
	return false
}

func hasAccessName(tt *ui.Tester, want string) bool {
	for _, info := range tt.AccessAll() {
		if info.Name == want {
			return true
		}
	}
	return false
}

func hasColumnHeader(tt *ui.Tester, want string) bool {
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleColumnHeader && info.Name == want {
			return true
		}
	}
	return false
}

// addTestColumn appends a column through the same path as the inline editor,
// then fills the signals a user would type into.
func addTestColumn(a *core.App, t *wtab.TableState, name, typ, def, comment string, nullable, pk, auto, hasDefault bool) int {
	tbl.AddDraftColumn(a, t)
	list := t.DraftCols.Peek()
	id := list[len(list)-1].Id
	updateTestColumn(a, t, id, func(f *wtab.ColumnDraftFields) {
		base, params, unsigned := tbl.SplitColumnType(typ)
		f.Name.Set(name)
		f.Base.Set(base)
		f.Params.Set(params)
		f.Unsigned.Set(unsigned)
		f.NotNull.Set(!nullable)
		f.PrimaryKey.Set(pk)
		f.AutoIncrement.Set(auto)
		if hasDefault && def == "" {
			def = "''"
		}
		if !hasDefault {
			def = ""
		}
		f.Default.Set(def)
		f.Comment.Set(comment)
	})
	return id
}

func updateTestColumn(a *core.App, t *wtab.TableState, id int, update func(*wtab.ColumnDraftFields)) {
	for _, d := range t.DraftCols.Peek() {
		if d.Id == id {
			update(d.Edit)
			break
		}
	}
	tbl.ApplyDraftColumnEdit(a, t, id)
}

func addTestIndex(a *core.App, t *wtab.TableState, name, typ, columns, comment string, unique bool) int {
	tbl.AddDraftIndex(a, t)
	list := t.DraftIdx.Peek()
	id := list[len(list)-1].Id
	updateTestIndex(a, t, id, func(f *wtab.IndexDraftFields) {
		f.Name.Set(name)
		f.Type.Set(typ)
		setTestIndexColumns(f, columns)
		f.Comment.Set(comment)
		f.Unique.Set(unique)
	})
	return id
}

func updateTestIndex(a *core.App, t *wtab.TableState, id int, update func(*wtab.IndexDraftFields)) {
	for _, d := range t.DraftIdx.Peek() {
		if d.Id == id {
			update(d.Edit)
			break
		}
	}
	tbl.ApplyDraftIndexEdit(a, t, id)
}

// setTestIndexColumns fills an index's editable column rows from the compact
// "col, other DESC" form the tests use.
func setTestIndexColumns(f *wtab.IndexDraftFields, columns string) {
	var rows []wtab.IndexColumnDraft
	for _, part := range strings.Split(columns, ",") {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		name, order := fields[0], ""
		if len(fields) > 1 {
			order = strings.ToUpper(fields[len(fields)-1])
		}
		rows = append(rows, wtab.IndexColumnDraft{
			Id: len(rows) + 1, Name: ui.NewSignal(name), Order: ui.NewSignal(order),
		})
	}
	f.Cols.Set(rows)
}

func addTestFK(a *core.App, t *wtab.TableState, name, columns, refSchema, refTable, refColumns, onUpdate, onDelete string) int {
	tbl.AddDraftFK(a, t)
	list := t.DraftFKs.Peek()
	id := list[len(list)-1].Id
	updateTestFK(a, t, id, func(f *wtab.FKDraftFields) {
		f.Name.Set(name)
		f.Columns.Set(columns)
		f.ReferencedSchema.Set(refSchema)
		f.ReferencedTable.Set(refTable)
		f.ReferencedColumns.Set(refColumns)
		f.OnUpdate.Set(onUpdate)
		f.OnDelete.Set(onDelete)
	})
	return id
}

func updateTestFK(a *core.App, t *wtab.TableState, id int, update func(*wtab.FKDraftFields)) {
	for _, d := range t.DraftFKs.Peek() {
		if d.Id == id {
			update(d.Edit)
			break
		}
	}
	tbl.ApplyDraftFKEdit(a, t, id)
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

	addTestColumn(a, tst, "age", "INT", "0", "", false, false, false, true)
	draft = tst.DraftCols.Peek()
	if len(draft) != 3 || draft[2].Col.Name != "age" || draft[2].Col.Default == nil || *draft[2].Col.Default != "0" {
		t.Fatalf("add column = %+v", draft)
	}

	updateTestColumn(a, tst, draft[1].Id, func(f *wtab.ColumnDraftFields) {
		f.Name.Set("display_name")
		f.Base.Set("VARCHAR")
		f.Params.Set("128")
		f.Comment.Set("label")
	})
	draft = tst.DraftCols.Peek()
	if draft[1].Col.Name != "display_name" || draft[1].Col.OrigName != "name" {
		t.Fatalf("edit column = %+v", draft[1])
	}

	tbl.DeleteDraftColumn(a, tst, draft[1].Id)
	if got := len(tst.DraftCols.Peek()); got != 2 {
		t.Fatalf("draft columns = %d after delete", got)
	}

	addTestIndex(a, tst, "idx_age", "BTREE", "age, app_id DESC", "by age", true)
	if got := tst.DraftIdx.Peek(); len(got) != 2 || got[1].Idx.Name != "idx_age" || !got[1].Idx.Unique ||
		len(got[1].Idx.Columns) != 2 || got[1].Idx.Comment != "by age" ||
		got[1].Idx.Columns[1].Order != "DESC" {
		t.Fatalf("indexes = %+v", got)
	}
	tbl.DeleteDraftIndex(a, tst, tst.DraftIdx.Peek()[1].Id)
	if got := len(tst.DraftIdx.Peek()); got != 1 {
		t.Fatalf("indexes = %d after delete", got)
	}

	addTestFK(a, tst, "fk_owner", "id", "other", "users", "id", "CASCADE", "SET NULL")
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
	meta.alterPlan.store(services.AlterPlanResult{
		Columns: []string{
			"ALTER TABLE `t` ADD COLUMN `age` int NOT NULL",
			"ALTER TABLE `t` MODIFY COLUMN `name` varchar(128)",
		},
		All: []string{
			"ALTER TABLE `t` ADD COLUMN `age` int NOT NULL",
			"ALTER TABLE `t` MODIFY COLUMN `name` varchar(128)",
		},
	})
	tst.OptEngine.Set("MyISAM")
	tst.OptComment.Set("new comment")
	var recorded *services.AlterPlanRequest
	awaitStructure(t, tt, "column ALTER plan", func() bool {
		recorded = meta.alterReq.load()
		plan := tst.StructurePlan.Peek()
		return !tst.Planning.Peek() && plan != nil && len(plan.Columns) == 2 &&
			recorded != nil && recorded.Draft.Options["engine"] == "MyISAM" &&
			recorded.Draft.Comment == "new comment"
	})
	preview := a.AlterPreview.Peek()
	if preview != nil {
		t.Fatalf("confirm opened before the user asked: %+v", preview)
	}
	if recorded == nil || recorded.Table != "t" {
		t.Fatalf("alter request = %+v", recorded)
	}
	if len(recorded.Draft.Indexes) != 1 || len(recorded.Draft.ForeignKeys) != 1 {
		t.Fatalf("draft lost indexes/FKs: %+v", recorded.Draft)
	}
	if recorded.Draft.Options["engine"] != "MyISAM" || recorded.Draft.Comment != "new comment" {
		t.Fatalf("draft options = %+v comment=%q", recorded.Draft.Options, recorded.Draft.Comment)
	}
	if recorded.Orig.Options["engine"] != "InnoDB" || recorded.OrigComment != "people" {
		t.Fatalf("orig options = %+v comment=%q", recorded.Orig.Options, recorded.OrigComment)
	}
	tbl.ConfirmStructureApply(a, tst)
	preview = a.AlterPreview.Peek()
	if preview == nil || len(preview.Statements) != 2 || preview.Section != "columns" {
		t.Fatalf("confirm = %+v", preview)
	}
	tbl.ApplyAlterPreview(a, preview, preview.Section)
	awaitStructure(t, tt, "column apply", func() bool {
		return !tst.Altering.Peek() && len(query.runs.snapshot()) >= 2 && tst.EditingCols.Peek() &&
			!tst.StructLoading.Peek()
	})
	if runs := query.runs.snapshot(); len(runs) < 2 || runs[0].sql != preview.Statements[0] {
		t.Fatalf("ran = %+v", runs)
	}
	if !tst.EditingCols.Peek() {
		t.Fatal("the structure tab should keep editing after a successful apply")
	}
}

func TestStructureInlineColumnEditRefreshesLiveSQL(t *testing.T) {
	_, meta, _, tt, tab := structureApp(t)
	tst := tab.Table
	awaitStructure(t, tt, "initial plan", func() bool {
		return !tst.Planning.Peek() && tst.StructurePlan.Peek() != nil
	})
	meta.alterPlan.store(services.AlterPlanResult{
		Columns: []string{"ALTER TABLE `t` MODIFY COLUMN `name` varchar(128)"},
		All:     []string{"ALTER TABLE `t` MODIFY COLUMN `name` varchar(128)"},
	})
	if err := tt.Focus("name · " + locales.StructureName()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("display_name")
	var recorded *services.AlterPlanRequest
	awaitStructure(t, tt, "plan after typing a column name", func() bool {
		recorded = meta.alterReq.load()
		return recorded != nil && len(recorded.Draft.Columns) > 1 &&
			recorded.Draft.Columns[1].Name == "display_name"
	})
	awaitStructure(t, tt, "updated live SQL", func() bool {
		return !tst.Planning.Peek() && hasReadOnlyText(tt, "MODIFY COLUMN `name`")
	})

	gen := tst.PlanGen
	if err := tt.Click(locales.StructureIndexes()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.StructureColumns()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasReadOnlyText(tt, "MODIFY COLUMN `name`") {
		t.Fatalf("the live SQL was lost across section tabs: %+v", tt.AccessAll())
	}
	if tst.PlanGen != gen {
		t.Fatalf("switching sections planned new SQL: generation %d → %d", gen, tst.PlanGen)
	}
}

func TestStructurePlanUsesUnflushedInlineColumnEdits(t *testing.T) {
	_, meta, _, tt, tab := structureApp(t)
	tst := tab.Table
	if err := tt.Click(locales.StructureIndexes()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The column cells are unmounted on the Indexes tab, so no cell watch has
	// copied this signal into the draft. The plan must still materialize it.
	tst.DraftCols.Peek()[0].Edit.Name.Set("renamed_id")
	meta.alterPlan.store(services.AlterPlanResult{All: []string{"ALTER TABLE `t` RENAME COLUMN `id` TO `renamed_id`"}})
	tst.OptComment.Set("trigger the plan")
	var recorded *services.AlterPlanRequest
	awaitStructure(t, tt, "plan with unflushed column edit", func() bool {
		recorded = meta.alterReq.load()
		return recorded != nil && len(recorded.Draft.Columns) > 0 &&
			recorded.Draft.Columns[0].Name == "renamed_id" &&
			recorded.Draft.Comment == "trigger the plan"
	})
	if recorded == nil || len(recorded.Draft.Columns) == 0 {
		t.Fatalf("alter request = %+v", recorded)
	}
	if got := recorded.Draft.Columns[0].Name; got != "renamed_id" {
		t.Fatalf("preview used %q, not the inline name", got)
	}
}

func TestStructurePlanUsesUnflushedInlineIndexAndFKEdits(t *testing.T) {
	_, meta, _, tt, tab := structureApp(t)
	tst := tab.Table
	if err := tt.Click(locales.StructureOptions()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Index and FK cells are unmounted on the Options tab: only the plan's
	// materialization can move these signals into the request.
	tst.DraftIdx.Peek()[0].Edit.Name.Set("idx_renamed")
	setTestIndexColumns(tst.DraftIdx.Peek()[0].Edit, "name, id DESC")
	tst.DraftFKs.Peek()[0].Edit.ReferencedTable.Set("users")
	meta.alterPlan.store(services.AlterPlanResult{All: []string{"ALTER TABLE `t` ADD INDEX `idx_renamed` (`name`, `id` DESC)"}})
	tst.OptComment.Set("trigger the plan")
	var recorded *services.AlterPlanRequest
	awaitStructure(t, tt, "plan with unflushed index and FK edits", func() bool {
		recorded = meta.alterReq.load()
		return recorded != nil && len(recorded.Draft.Indexes) > 0 &&
			len(recorded.Draft.ForeignKeys) > 0 &&
			recorded.Draft.Indexes[0].Name == "idx_renamed" &&
			recorded.Draft.ForeignKeys[0].ReferencedTable == "users"
	})
	if recorded == nil || len(recorded.Draft.Indexes) == 0 || len(recorded.Draft.ForeignKeys) == 0 {
		t.Fatalf("alter request = %+v", recorded)
	}
	idx := recorded.Draft.Indexes[0]
	if idx.Name != "idx_renamed" || len(idx.Columns) != 2 || idx.Columns[1].Order != "DESC" {
		t.Fatalf("indexes = %+v", idx)
	}
	if fk := recorded.Draft.ForeignKeys[0]; fk.ReferencedTable != "users" {
		t.Fatalf("foreign key = %+v", fk)
	}
}

func TestStructureEditorUI(t *testing.T) {
	_, meta, _, tt, tab := structureApp(t)
	_ = tab
	var sectionTab ui.AccessInfo
	foundTab := false
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleTab && info.Name == locales.StructureColumns() {
			sectionTab, foundTab = info, true
			break
		}
	}
	if !foundTab {
		t.Fatalf("columns tab is missing: %q", tt.Texts())
	}
	var refresh ui.AccessInfo
	foundRefresh := false
	for _, info := range tt.AccessAll() {
		if info.Name != locales.ObjectTreeRefreshTree() {
			continue
		}
		if !foundRefresh || info.Bounds.X > refresh.Bounds.X {
			refresh, foundRefresh = info, true
		}
	}
	if !foundRefresh {
		t.Fatalf("structure refresh is missing: %q", tt.Texts())
	}
	if sectionTab.Bounds.Y+sectionTab.Bounds.H/2 < refresh.Bounds.Y ||
		sectionTab.Bounds.Y+sectionTab.Bounds.H/2 > refresh.Bounds.Y+refresh.Bounds.H {
		t.Fatalf("section tabs %+v and refresh %+v are not in the same toolbar",
			sectionTab.Bounds, refresh.Bounds)
	}
	if tt.HasText("⋯") {
		t.Fatalf("the structure toolbar still has its table-actions menu: %q", tt.Texts())
	}
	for _, want := range []string{
		locales.StructureParamsHint(), locales.StructureUnsignedHint(),
		locales.StructurePrimaryKeyHint(), locales.StructureNotNullHint(),
		locales.StructureAutoHint(),
	} {
		if !hasDescription(tt, want) {
			t.Fatalf("missing tooltip %q: %+v", want, tt.AccessAll())
		}
	}
	if err := tt.Hover(locales.StructureParamsShort()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(700 * time.Millisecond)
	if !tt.HasText(locales.StructureParamsHint()) {
		t.Fatalf("hovering a header did not show its hint: %q", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: 1100, Y: 700})
	tt.Advance(100 * time.Millisecond)
	if tt.HasText(locales.StructureEdit()) {
		t.Fatalf("the structure tab should edit directly, without an edit button: %q", tt.Texts())
	}
	for _, want := range []string{locales.StructureAddColumn(), locales.StructureDiscardChanges(),
		locales.StructureApply(), locales.StructureSqlEmpty(), "varchar"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in structure editor: %q", want, tt.Texts())
		}
	}
	if err := tt.Click(locales.StructureDdl()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasReadOnlyText(tt, "CREATE TABLE `t`") {
		t.Fatalf("the DDL tab is missing the table DDL: %v", tt.AccessAll())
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
	// The live panel's text follows the plan the backend returned.
	meta.alterPlan.store(services.AlterPlanResult{
		Columns: []string{"ALTER TABLE `t` ADD COLUMN `age` int NOT NULL"},
		All:     []string{"ALTER TABLE `t` ADD COLUMN `age` int NOT NULL"},
	})
	tab.Table.OptComment.Set("trigger the plan")
	awaitStructure(t, tt, "live SQL plan", func() bool {
		plan := tab.Table.StructurePlan.Peek()
		return !tab.Table.Planning.Peek() && plan != nil && len(plan.Columns) == 1
	})
	if err := tt.Click(locales.StructureColumns()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	awaitStructure(t, tt, "live SQL in the panel", func() bool {
		return hasReadOnlyText(tt, "ADD COLUMN `age`")
	})
}

func TestStructureTableHeadersStayPutAndResize(t *testing.T) {
	_, _, _, tt, _ := structureApp(t)
	tt.Frame()
	headers := func() map[string]ui.Rect {
		out := map[string]ui.Rect{}
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleColumnHeader && info.Name != "" {
				out[info.Name] = info.Bounds
			}
		}
		return out
	}
	before := headers()
	typeRect, ok := before[locales.StructureType()]
	nameRect, okName := before[locales.StructureName()]
	if _, okParams := before[locales.StructureParamsShort()]; !ok || !okName || !okParams {
		t.Fatalf("structure headers are missing: %+v", before)
	}
	// Dragging a header's body must not move the column.
	tt.Drag(typeRect.Center(), nameRect.Center())
	afterMove := headers()
	for _, name := range []string{locales.StructureName(), locales.StructureType(), locales.StructureParamsShort()} {
		if afterMove[name] != before[name] {
			t.Fatalf("header %q moved: %+v → %+v", name, before[name], afterMove[name])
		}
	}
	// Dragging its end edge resizes it, without moving it.
	tt.Drag(ui.Point{X: typeRect.X + typeRect.W - 2, Y: typeRect.Y + typeRect.H/2},
		ui.Point{X: typeRect.X + typeRect.W - 60, Y: typeRect.Y + typeRect.H/2})
	resized := headers()[locales.StructureType()]
	if resized.X != typeRect.X {
		t.Fatalf("resizing moved the column: %+v → %+v", typeRect, resized)
	}
	if resized.W >= typeRect.W {
		t.Fatalf("dragging the edge did not resize the column: %+v → %+v", typeRect, resized)
	}
	if err := tt.Click(locales.StructureIndexes()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.StructureColumns()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	reopened := headers()[locales.StructureType()]
	if delta := reopened.W - resized.W; delta > 0.01 || delta < -0.01 {
		t.Fatalf("the resized width did not survive a section switch: %v → %v", resized.W, reopened.W)
	}
	// The drag handle, row number and actions keep their widths: dragging
	// their edges must not resize them.
	allHeaders := func() []ui.Rect {
		var out []ui.Rect
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleColumnHeader {
				out = append(out, info.Bounds)
			}
		}
		slices.SortFunc(out, func(a, b ui.Rect) int {
			switch {
			case a.X < b.X:
				return -1
			case a.X > b.X:
				return 1
			}
			return 0
		})
		return out
	}
	fixed := allHeaders()
	if len(fixed) < 3 {
		t.Fatalf("structure table headers are missing their fixed columns: %+v", fixed)
	}
	for _, at := range []int{0, 1, len(fixed) - 1} {
		rect := fixed[at]
		tt.Drag(ui.Point{X: rect.X + rect.W - 2, Y: rect.Y + rect.H/2},
			ui.Point{X: rect.X + rect.W - 60, Y: rect.Y + rect.H/2})
		tt.Frame()
		after := allHeaders()
		if len(after) != len(fixed) {
			t.Fatalf("resizing header %d changed the columns: %+v → %+v", at, fixed, after)
		}
		if after[at] != rect {
			t.Fatalf("fixed header %d resized: %+v → %+v", at, rect, after[at])
		}
	}
}

func TestStructureRowNumberColumnFitsItsNumbers(t *testing.T) {
	a, _, _, tt, tab := structureApp(t)
	tst := tab.Table
	header := func() (ui.Rect, bool) {
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleColumnHeader && info.Name == "#" {
				return info.Bounds, true
			}
		}
		return ui.Rect{}, false
	}
	before, ok := header()
	if !ok {
		t.Fatalf("the columns table has no row number header: %+v", tt.AccessAll())
	}
	for len(tst.DraftCols.Peek()) < 10 {
		tbl.AddDraftColumn(a, tst)
	}
	tt.Frame()
	after, ok := header()
	if !ok {
		t.Fatalf("the columns table lost its row number header: %+v", tt.AccessAll())
	}
	if after.X != before.X {
		t.Fatalf("widening the row numbers moved the column: %+v → %+v", before, after)
	}
	if after.W <= before.W {
		t.Fatalf("the row number column did not widen for two-digit numbers: %+v → %+v", before, after)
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
	tab.Table.EditingCols.Set(true)

	tst := tab.Table
	addTestColumn(a, tst, "id", "INT", "", "", true, true, true, false)
	addTestColumn(a, tst, "name", "varchar(64)", "", "", true, false, false, true)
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

	addTestColumn(a, tst, "code", "varchar(8)", "", "", true, false, true, false)
	draft = tab.Table.DraftCols.Peek()
	if !draft[0].Col.IsAutoIncrement {
		t.Fatal("an invalid new auto column cleared the existing one")
	}
	if draft[2].Col.IsAutoIncrement {
		t.Fatal("VARCHAR must not take auto-increment")
	}

	addTestColumn(a, tst, "id2", "INT", "", "", false, false, true, false)
	draft = tab.Table.DraftCols.Peek()
	if draft[0].Col.IsAutoIncrement || !draft[3].Col.IsAutoIncrement {
		t.Fatalf("auto-increment must move to the newest column: %+v", draft)
	}
}

func TestStructureInlineColumnEditing(t *testing.T) {
	a, _, _, tt, tab := structureApp(t)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	tt.Frame()
	for _, want := range []string{locales.StructureAddColumn(), locales.StructureName(),
		locales.StructureType(), locales.StructureParams(), locales.StructureNotNullShort(),
		locales.StructureDefault(), locales.StructureAuto()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in inline column editor: %q", want, tt.Texts())
		}
	}

	if err := tt.Click(locales.StructureAddColumn()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	draft := tst.DraftCols.Peek()
	if len(draft) != 3 || draft[2].Edit == nil {
		t.Fatalf("adding a column did not make an inline row: %+v", draft)
	}
	if draft[2].Col.NativeType != "VARCHAR" {
		t.Fatalf("new column type = %q, want the catalog's first type", draft[2].Col.NativeType)
	}

	if err := tt.Focus("name · Name"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("title")
	tt.Frame()
	if got := tst.DraftCols.Peek()[1].Col.Name; got != "title" {
		t.Fatalf("inline name edit = %q, want title", got)
	}
	if tst.DraftCols.Peek()[1].Edit.NotNull.Peek() {
		t.Fatal("a nullable column should leave Not null unchecked")
	}
	if err := tt.Click("title · " + locales.StructureNotNull()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tst.DraftCols.Peek()[1].Col.Nullable; got {
		t.Fatal("inline nullable toggle did not reach the draft")
	}
	if err := tt.Click("id · Type"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, group := range []string{locales.StructureTypeGroupString(),
		locales.StructureTypeGroupInteger()} {
		if !tt.HasText(group) {
			t.Fatalf("type menu lacks group %q: %q", group, tt.Texts())
		}
	}
	if err := tt.Click("TEXT"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	idCol := tst.DraftCols.Peek()[0]
	if idCol.Col.NativeType != "TEXT" || idCol.Edit.Params.Peek() != "" {
		t.Fatalf("inline type change = %q params=%q", idCol.Col.NativeType, idCol.Edit.Params.Peek())
	}
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleTextField && info.Name == "id · "+locales.StructureParams() {
			t.Fatalf("a parameterless type still shows a params field: %+v", info)
		}
	}
	if !hasDescription(tt, locales.StructureParamsUnsupported()) {
		t.Fatalf("the unsupported params cell has no tooltip: %+v", tt.AccessAll())
	}
}

func TestStructureDefaultFieldInfersDefault(t *testing.T) {
	_, _, _, tt, tab := structureApp(t)
	tst := tab.Table
	label := "name · " + locales.StructureDefault()
	if err := tt.Focus(label); err != nil {
		t.Fatal(err)
	}
	tt.Type("Ada")
	tt.Frame()
	def := tst.DraftCols.Peek()[1].Col.Default
	if def == nil || *def != "Ada" {
		t.Fatalf("typing a default did not set it: %+v", def)
	}

	if err := tt.Focus(label); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if got := tst.DraftCols.Peek()[1].Col.Default; got != nil {
		t.Fatalf("clearing the default left %q", *got)
	}

	if err := tt.Focus(label); err != nil {
		t.Fatal(err)
	}
	tt.Type("''")
	tt.Frame()
	def = tst.DraftCols.Peek()[1].Col.Default
	if def == nil || *def != "" {
		t.Fatalf("typing '' did not set an empty-string default: %+v", def)
	}
}

func TestStructureInlineIndexAndFKEditing(t *testing.T) {
	meta := &fakeMetadata{dbs: []string{"db", "archive"}}
	meta.tables = map[string][]dbdriver.TableInfo{
		"db": {{Name: "other"}, {Name: "users"}},
	}
	meta.columns = func(table string) []dbdriver.ColumnMeta {
		switch table {
		case "users":
			return []dbdriver.ColumnMeta{{Name: "id"}, {Name: "full_name"}}
		default:
			return []dbdriver.ColumnMeta{{Name: "id"}}
		}
	}
	a, _, _, tt, tab := structureAppWithMetadata(t, meta)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	tt.Frame()
	if err := tt.Click(locales.StructureIndexes()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, header := range []string{locales.StructureColumns(), locales.StructureIndexOrder()} {
		if !hasColumnHeader(tt, header) {
			t.Fatalf("index columns grid has no %q header", header)
		}
	}
	if err := tt.Click(locales.StructureAddIndex()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(tst.DraftIdx.Peek()); got != 2 {
		t.Fatalf("index rows = %d, want 2", got)
	}
	if err := tt.Click("idx_name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("idx_name · " + locales.StructureName()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("idx_title")
	tt.Frame()
	if got := tst.DraftIdx.Peek()[0].Idx.Name; got != "idx_title" {
		t.Fatalf("inline index name = %q, want idx_title", got)
	}
	if err := tt.Click("idx_title · " + locales.StructureUnique()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tst.DraftIdx.Peek()[0].Idx.Unique {
		t.Fatal("inline index unique toggle did not reach the draft")
	}
	if err := tt.Click(locales.StructureIndexColumnRow("1")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("id"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if cols := tst.DraftIdx.Peek()[0].Idx.Columns; len(cols) != 1 || cols[0].Name != "id" {
		t.Fatalf("index column picker = %+v", cols)
	}
	if err := tt.Click(locales.StructureIndexColumnOrder("1")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("DESC"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if cols := tst.DraftIdx.Peek()[0].Idx.Columns; len(cols) != 1 || cols[0].Order != "DESC" {
		t.Fatalf("index order picker = %+v", cols)
	}

	if err := tt.Click(locales.StructureForeignKeys()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.StructureAddFK()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	fks := tst.DraftFKs.Peek()
	if len(fks) != 2 || fks[1].Fk.ReferencedSchema != "db" {
		t.Fatalf("new foreign key = %+v", fks)
	}
	pickOption(t, tt, "fk_other · Referenced table", "users")
	if got := tst.DraftFKs.Peek()[0].Fk.ReferencedTable; got != "users" {
		t.Fatalf("inline FK referenced table = %q, want users", got)
	}
	toggleOption(t, tt, "fk_other · Local columns", "name")
	if got := tst.DraftFKs.Peek()[0].Fk.Columns; len(got) != 2 || got[0] != "id" || got[1] != "name" {
		t.Fatalf("inline FK local columns = %q", got)
	}
	toggleOption(t, tt, "fk_other · Referenced columns", "full_name")
	if got := tst.DraftFKs.Peek()[0].Fk.ReferencedColumns; len(got) != 2 ||
		got[0] != "id" || got[1] != "full_name" {
		t.Fatalf("inline FK referenced columns = %q", got)
	}
	pickOption(t, tt, "fk_other · Referenced schema", "archive")
	if got := tst.DraftFKs.Peek()[0].Fk.ReferencedSchema; got != "archive" {
		t.Fatalf("inline FK referenced schema = %q, want archive", got)
	}
	if err := tt.Click("fk_other · On delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("SET NULL"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tst.DraftFKs.Peek()[0].Fk.OnDelete; got != "SET NULL" {
		t.Fatalf("inline FK action = %q, want SET NULL", got)
	}
}

func TestStructureIndexColumnRows(t *testing.T) {
	a, _, _, _, tab := structureApp(t)
	tst := tab.Table
	idx := tst.DraftIdx.Peek()[0]
	if idx.Edit == nil || len(idx.Edit.Cols.Peek()) != 1 {
		t.Fatalf("index columns = %+v", idx.Edit)
	}
	if tst.IndexSel.Peek() != idx.Id {
		t.Fatalf("selected index = %d, want %d", tst.IndexSel.Peek(), idx.Id)
	}
	tbl.AddDraftIndexColumn(a, tst, idx.Id)
	rows := tst.DraftIdx.Peek()[0].Edit.Cols.Peek()
	if len(rows) != 2 {
		t.Fatalf("adding an index column = %+v", rows)
	}
	added := rows[1]
	added.Name.Set("id")
	added.Order.Set("DESC")
	tbl.ApplyDraftIndexEdit(a, tst, idx.Id)
	cols := tst.DraftIdx.Peek()[0].Idx.Columns
	if len(cols) != 2 || cols[1].Name != "id" || cols[1].Order != "DESC" {
		t.Fatalf("index columns = %+v", cols)
	}
	tbl.MoveDraftIndexColumn(a, tst, idx.Id, added.Id, -1)
	cols = tst.DraftIdx.Peek()[0].Idx.Columns
	if cols[0].Name != "id" || cols[0].Order != "DESC" || cols[1].Name != "name" {
		t.Fatalf("moved index columns = %+v", cols)
	}
	tbl.ReorderDraftIndexColumns(a, tst, idx.Id, []int{0}, 2)
	cols = tst.DraftIdx.Peek()[0].Idx.Columns
	if cols[0].Name != "name" || cols[1].Name != "id" || cols[1].Order != "DESC" {
		t.Fatalf("reordered index columns = %+v", cols)
	}
	tbl.DeleteDraftIndexColumn(a, tst, idx.Id, added.Id)
	cols = tst.DraftIdx.Peek()[0].Idx.Columns
	if len(cols) != 1 || cols[0].Name != "name" {
		t.Fatalf("removed index column = %+v", cols)
	}
}

func TestStructurePrimaryIndexIsReadOnly(t *testing.T) {
	a, meta, _ := tableApp(t, editableBrowse())
	selectConn(a, "1")
	tt := tester(a)
	meta.summary = services.TableSummary{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "int", LogicalType: dbdriver.TypeInt, IsPrimaryKey: true},
			{Name: "name", NativeType: "varchar(64)", LogicalType: dbdriver.TypeString, Nullable: true},
		},
		Indexes: []dbdriver.IndexInfo{
			{Name: "PRIMARY", Primary: true, Unique: true, Columns: []dbdriver.IndexColumn{{Name: "id"}}},
			{Name: "idx_name", Columns: []dbdriver.IndexColumn{{Name: "name"}}},
		},
	}
	meta.ddl = "CREATE TABLE `t` (`id` int NOT NULL, `name` varchar(64))"
	tab := tbl.NewStructureTab(a, "1", "db", "", "t", false)
	awaitStructure(t, tt, "structure with primary", func() bool {
		return tab.Table.StructLoaded.Peek() && tab.Table.EditingCols.Peek()
	})
	if got := len(tab.Table.DraftIdx.Peek()); got != 2 {
		t.Fatalf("indexes = %+v", tab.Table.DraftIdx.Peek())
	}
	if tab.Table.IndexSel.Peek() != tab.Table.DraftIdx.Peek()[1].Id {
		t.Fatalf("the first editable index should be selected: %d", tab.Table.IndexSel.Peek())
	}
	if err := tt.Click(locales.StructureIndexes()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText(locales.StructureIndexPrimaryReadonly()) {
		t.Fatal("the primary hint should wait for the primary index to be selected")
	}
	if err := tt.Click("PRIMARY"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.StructureIndexPrimaryReadonly()) {
		t.Fatalf("the primary index should be read-only: %q", tt.Texts())
	}
}

func TestStructureApplyConfirmAndDiscard(t *testing.T) {
	a, meta, _, tt, tab := structureApp(t)
	tst := tab.Table
	meta.alterPlan.store(services.AlterPlanResult{
		Columns: []string{"ALTER TABLE `t` MODIFY COLUMN `name` varchar(128)"},
		All:     []string{"ALTER TABLE `t` MODIFY COLUMN `name` varchar(128)"},
	})
	if err := tt.Focus("name · " + locales.StructureName()); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("display_name")
	awaitStructure(t, tt, "column plan after typing", func() bool {
		plan := tst.StructurePlan.Peek()
		return !tst.Planning.Peek() && plan != nil && len(plan.Columns) == 1 &&
			tst.DraftCols.Peek()[1].Col.Name == "display_name"
	})
	if err := tt.Click(locales.StructureApply()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.AlterPreview.Peek() == nil || !tt.HasText(locales.StructureApplyColumnChanges()) {
		t.Fatalf("apply did not ask for confirmation: %+v / %q", a.AlterPreview.Peek(), tt.Texts())
	}
	if err := tt.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.AlterPreview.Peek() != nil {
		t.Fatal("cancelling the confirmation left it open")
	}
	if err := tt.Click(locales.StructureDiscardChanges()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tst.DraftCols.Peek()[1].Col.Name; got != "name" {
		t.Fatalf("discard left the column named %q", got)
	}
}

func TestDraftColumnValidation(t *testing.T) {
	a, _, _, _, tab := structureApp(t)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	if err := tbl.DraftError(a, tst); err != "" {
		t.Fatalf("loaded draft should be valid, got %q", err)
	}
	tbl.AddDraftColumn(a, tst)
	draft := tst.DraftCols.Peek()
	if got := tbl.DraftError(a, tst); got != locales.StructureColumnNameRequired() {
		t.Fatalf("empty column name error = %q", got)
	}
	updateTestColumn(a, tst, draft[len(draft)-1].Id, func(f *wtab.ColumnDraftFields) {
		f.Name.Set("age")
		f.Base.Set("VARCHAR")
		f.Params.Set("")
	})
	if got := tbl.DraftError(a, tst); got != locales.StructureColumnParamsRequired("age") {
		t.Fatalf("missing params error = %q", got)
	}
	updateTestColumn(a, tst, draft[len(draft)-1].Id, func(f *wtab.ColumnDraftFields) {
		f.Params.Set("64")
	})
	if got := tbl.DraftError(a, tst); got != "" {
		t.Fatalf("filled column should be valid, got %q", got)
	}
}

func TestDraftIndexAndFKValidation(t *testing.T) {
	a, _, _, _, tab := structureApp(t)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	if got := tbl.DraftError(a, tst); got != "" {
		t.Fatalf("loaded structure should be valid, got %q", got)
	}

	tbl.AddDraftIndex(a, tst)
	idx := tst.DraftIdx.Peek()
	idxID := idx[len(idx)-1].Id
	if got := tbl.DraftError(a, tst); got != locales.StructureIndexNameRequired() {
		t.Fatalf("blank index name error = %q", got)
	}
	updateTestIndex(a, tst, idxID, func(f *wtab.IndexDraftFields) {
		f.Name.Set("idx_age")
	})
	if got := tbl.DraftError(a, tst); got != locales.StructureIndexColumnsRequired("idx_age") {
		t.Fatalf("missing index columns error = %q", got)
	}
	updateTestIndex(a, tst, idxID, func(f *wtab.IndexDraftFields) {
		setTestIndexColumns(f, "age DESC")
	})
	if got := tbl.DraftError(a, tst); got != "" {
		t.Fatalf("filled index should be valid, got %q", got)
	}

	tbl.AddDraftFK(a, tst)
	fks := tst.DraftFKs.Peek()
	fk := fks[len(fks)-1]
	if fk.Fk.ReferencedSchema != "db" {
		t.Fatalf("new FK schema = %q, want the table namespace", fk.Fk.ReferencedSchema)
	}
	fkID := fk.Id
	if got := tbl.DraftError(a, tst); got != locales.StructureFkNameRequired() {
		t.Fatalf("blank FK name error = %q", got)
	}
	updateTestFK(a, tst, fkID, func(f *wtab.FKDraftFields) {
		f.Name.Set("fk_owner")
	})
	if got := tbl.DraftError(a, tst); got != locales.StructureFkColumnsRequired("fk_owner") {
		t.Fatalf("missing FK columns error = %q", got)
	}
	updateTestFK(a, tst, fkID, func(f *wtab.FKDraftFields) {
		f.Columns.Set("id")
	})
	if got := tbl.DraftError(a, tst); got != locales.StructureFkRefTableRequired("fk_owner") {
		t.Fatalf("missing FK ref table error = %q", got)
	}
	updateTestFK(a, tst, fkID, func(f *wtab.FKDraftFields) {
		f.ReferencedTable.Set("users")
	})
	if got := tbl.DraftError(a, tst); got != locales.StructureFkRefColumnsRequired("fk_owner") {
		t.Fatalf("missing FK ref columns error = %q", got)
	}
	updateTestFK(a, tst, fkID, func(f *wtab.FKDraftFields) {
		f.ReferencedColumns.Set("id")
	})
	if got := tbl.DraftError(a, tst); got != "" {
		t.Fatalf("filled FK should be valid, got %q", got)
	}
}

func TestInlineAutoIncrementMovesBetweenRows(t *testing.T) {
	a, _, _, tt, tab := structureApp(t)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	addTestColumn(a, tst, "age", "INT", "", "", true, false, false, false)
	tt.Frame()
	if err := tt.Click("age · Auto increment"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	draft := tst.DraftCols.Peek()
	if draft[0].Col.IsAutoIncrement || draft[0].Edit.AutoIncrement.Peek() {
		t.Fatalf("the checked auto-increment on another row was not cleared: %+v", draft[0])
	}
	last := draft[len(draft)-1]
	if !last.Col.IsAutoIncrement || !last.Edit.AutoIncrement.Peek() {
		t.Fatalf("the inline auto-increment toggle did not reach the draft: %+v", last)
	}
}

func TestDraftColumnTypeChangeClearsIncompatibleParams(t *testing.T) {
	a, _, _, _, tab := structureApp(t)
	tst := tab.Table
	tbl.StartStructureEdit(a, tst)
	id := addTestColumn(a, tst, "age", "VARCHAR(64)", "", "", true, false, false, false)
	updateTestColumn(a, tst, id, func(f *wtab.ColumnDraftFields) {
		f.Base.Set("TEXT")
	})
	draft := tst.DraftCols.Peek()
	last := draft[len(draft)-1]
	if last.Col.NativeType != "TEXT" {
		t.Fatalf("type = %q, want TEXT", last.Col.NativeType)
	}
	if last.Edit.Params.Peek() != "" {
		t.Fatalf("incompatible params kept: %q", last.Edit.Params.Peek())
	}
	updateTestColumn(a, tst, id, func(f *wtab.ColumnDraftFields) {
		f.Base.Set("INT")
	})
	updateTestColumn(a, tst, id, func(f *wtab.ColumnDraftFields) {
		f.Params.Set("11")
		f.Unsigned.Set(true)
		f.PrimaryKey.Set(true)
	})
	updateTestColumn(a, tst, id, func(f *wtab.ColumnDraftFields) {
		f.PrimaryKey.Set(false)
		f.AutoIncrement.Set(true)
	})
	last = tst.DraftCols.Peek()[len(draft)-1]
	if !last.Col.IsAutoIncrement || last.Col.Nullable {
		t.Fatalf("auto-increment rules not applied: %+v", last.Col)
	}
	if last.Col.NativeType != "INT(11) unsigned" {
		t.Fatalf("composed type = %q", last.Col.NativeType)
	}
	updateTestColumn(a, tst, id, func(f *wtab.ColumnDraftFields) {
		f.Base.Set("TEXT")
	})
	last = tst.DraftCols.Peek()[len(draft)-1]
	if last.Col.IsAutoIncrement || last.Edit.AutoIncrement.Peek() {
		t.Fatal("auto-increment survived switching to TEXT")
	}
	if last.Col.NativeType != "TEXT" || last.Edit.Params.Peek() != "" {
		t.Fatalf("type after switch = %q params=%q", last.Col.NativeType, last.Edit.Params.Peek())
	}
	if last.Edit.Unsigned.Peek() {
		t.Fatal("UNSIGNED survived switching to TEXT")
	}
}

func TestAlterSectionKeepsOtherDrafts(t *testing.T) {
	a, meta, _, tt, tab := structureApp(t)
	tst := tab.Table
	tst.OptComment.Set("new comment")
	addTestIndex(a, tst, "idx_new", "BTREE", "name", "", false)
	meta.alterPlan.store(services.AlterPlanResult{
		Columns: []string{}, Indexes: []string{}, ForeignKeys: []string{},
		Options: []string{"ALTER TABLE `t` COMMENT = 'new comment'"},
		All:     []string{"ALTER TABLE `t` COMMENT = 'new comment'"},
	})
	if err := tt.Click(locales.StructureOptions()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	var recorded *services.AlterPlanRequest
	awaitStructure(t, tt, "options plan", func() bool {
		recorded = meta.alterReq.load()
		plan := tst.StructurePlan.Peek()
		return !tst.Planning.Peek() && plan != nil && len(plan.Options) == 1 &&
			recorded != nil && len(recorded.Draft.Indexes) == 2
	})
	tbl.ConfirmStructureApply(a, tst)
	preview := a.AlterPreview.Peek()
	if preview == nil || len(preview.Plan.Options) != 1 || preview.Section != "options" {
		t.Fatalf("preview = %+v", preview)
	}
	tbl.ApplyAlterPreview(a, preview, "options")
	awaitStructure(t, tt, "options apply reload", func() bool {
		return tst.EditingCols.Peek() && !tst.StructLoading.Peek() && !tst.Altering.Peek()
	})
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

func TestStructureEditorUsesDriverCapabilities(t *testing.T) {
	columns := func(idType, nameType string) []dbdriver.ColumnMeta {
		return []dbdriver.ColumnMeta{
			{Name: "id", NativeType: idType, IsPrimaryKey: true},
			{Name: "name", NativeType: nameType},
		}
	}
	indexes := []dbdriver.IndexInfo{{
		Name: "idx_name", Type: "BTREE", Columns: []dbdriver.IndexColumn{{Name: "name"}},
	}}
	cases := []struct {
		name             string
		driver           string
		summary          services.TableSummary
		wantColumn       bool
		wantTableComment bool
		wantIndexComment bool
		wantIndexType    bool
		wantOptions      []string
		wantHint         string
	}{
		{
			name: "mysql", driver: "mysql",
			summary: services.TableSummary{
				Columns: columns("int", "varchar(64)"),
				Indexes: indexes, Comment: "people",
				Options: map[string]string{"engine": "InnoDB", "charset": "utf8mb4", "collation": "utf8mb4_general_ci"},
			},
			wantColumn: true, wantTableComment: true, wantIndexComment: true,
			wantIndexType: true, wantOptions: []string{
				locales.StructureEngine(), locales.StructureCharset(), locales.StructureCollation(),
			},
			wantHint: locales.StructureOptionsHint(),
		},
		{
			name: "postgres", driver: "postgres",
			summary: services.TableSummary{
				Columns: columns("integer", "character varying(64)"),
				Indexes: indexes, Comment: "people",
			},
			wantColumn: true, wantTableComment: true, wantIndexComment: true,
			wantIndexType: true, wantHint: locales.StructureOptionsCommentHint(),
		},
		{
			name: "dm", driver: "dm",
			summary: services.TableSummary{
				Columns: columns("NUMBER(10,0)", "VARCHAR2(64)"),
				Indexes: indexes, Comment: "people",
			},
			wantColumn: true, wantTableComment: true,
			wantHint: locales.StructureOptionsCommentHint(),
		},
		{
			name: "sqlite", driver: "sqlite",
			summary: services.TableSummary{
				Columns: columns("INTEGER", "TEXT"),
				Indexes: indexes,
			},
			wantHint: locales.StructureOptionsUnsupported(),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, tt, _ := structureAppForDriver(t, tc.driver, tc.summary)
			if got := hasColumnHeader(tt, locales.StructureComment()); got != tc.wantColumn {
				t.Fatalf("column comment header = %v, want %v", got, tc.wantColumn)
			}

			if err := tt.Click(locales.StructureOptions()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			for _, label := range []string{
				locales.StructureEngine(), locales.StructureCharset(), locales.StructureCollation(),
			} {
				if got, want := tt.HasText(label), slices.Contains(tc.wantOptions, label); got != want {
					t.Fatalf("table option %q = %v, want %v", label, got, want)
				}
			}
			if got := tt.HasText(locales.StructureTableComment()); got != tc.wantTableComment {
				t.Fatalf("table comment field = %v, want %v", got, tc.wantTableComment)
			}
			if !tt.HasText(tc.wantHint) {
				t.Fatalf("options hint missing %q: %q", tc.wantHint, tt.Texts())
			}

			if err := tt.Click(locales.StructureIndexes()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if got := hasAccessName(tt, "idx_name · "+locales.StructureComment()); got != tc.wantIndexComment {
				t.Fatalf("index comment field = %v, want %v", got, tc.wantIndexComment)
			}
			if got := hasAccessName(tt, "idx_name · "+locales.StructureType()); got != tc.wantIndexType {
				t.Fatalf("index type field = %v, want %v", got, tc.wantIndexType)
			}
		})
	}
}

// The table options are dropdowns. Charset and collation use the server's
// lists when it reports them, and a charset change moves an incompatible
// collation to that charset's default.
func TestStructureTableOptionDropdowns(t *testing.T) {
	_, meta, tt, tab := structureAppForDriver(t, "mysql", services.TableSummary{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "int", LogicalType: dbdriver.TypeInt, IsPrimaryKey: true},
			{Name: "name", NativeType: "varchar(64)", LogicalType: dbdriver.TypeString},
		},
		Options: map[string]string{
			"engine": "InnoDB", "charset": "utf8mb4", "collation": "utf8mb4_general_ci",
		},
	})
	meta.dbFields = []dbdriver.DatabaseOptionField{
		{Key: "charset", Options: []string{"utf8mb4", "server_only"}},
		{Key: "collation", DependsOn: "charset", OptionsBy: map[string][]string{
			"utf8mb4":     {"utf8mb4_general_ci", "utf8mb4_bin"},
			"server_only": {"server_only_ci", "server_only_bin"},
		}, DefaultBy: map[string]string{
			"utf8mb4":     "utf8mb4_general_ci",
			"server_only": "server_only_ci",
		}},
	}
	tst := tab.Table
	if err := tt.Click(locales.StructureOptions()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pickOption(t, tt, locales.StructureEngine(), "MyISAM")
	if got := tst.OptEngine.Peek(); got != "MyISAM" {
		t.Fatalf("engine picker = %q, want MyISAM", got)
	}
	pickOption(t, tt, locales.StructureCharset(), "server_only")
	if got := tst.OptCharset.Peek(); got != "server_only" {
		t.Fatalf("charset picker = %q, want server_only", got)
	}
	awaitStructure(t, tt, "collation following the charset", func() bool {
		return tst.OptCollate.Peek() == "server_only_ci"
	})
	pickOption(t, tt, locales.StructureCollation(), "server_only_bin")
	if got := tst.OptCollate.Peek(); got != "server_only_bin" {
		t.Fatalf("collation picker = %q, want server_only_bin", got)
	}
}

func TestStructureEditorAppliesPostgresTypeAliases(t *testing.T) {
	_, _, tt, tab := structureAppForDriver(t, "postgres", services.TableSummary{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "integer", IsPrimaryKey: true, IsAutoIncrement: true},
			{Name: "name", NativeType: "character varying(64)"},
			{Name: "at", NativeType: "timestamp(6) with time zone"},
			{Name: "tags", NativeType: "character varying(32)[]"},
		},
	})
	draft := tab.Table.DraftCols.Peek()
	for _, want := range []struct {
		name, base, params string
	}{
		{name: "name", base: "VARCHAR", params: "64"},
		{name: "at", base: "TIMESTAMPTZ", params: "6"},
		{name: "tags", base: "VARCHAR[]", params: "32"},
	} {
		var found bool
		for _, d := range draft {
			if d.Col.Name != want.name {
				continue
			}
			found = true
			if got, base := d.Edit.Base.Peek(), want.base; got != base {
				t.Errorf("%s base type = %q, want %q", want.name, got, base)
			}
			if got, params := d.Edit.Params.Peek(), want.params; got != params {
				t.Errorf("%s params = %q, want %q", want.name, got, params)
			}
		}
		if !found {
			t.Errorf("draft has no column %q", want.name)
		}
	}
	for _, field := range []string{"name", "at", "tags"} {
		if label := field + " · " + locales.StructureParams(); !hasAccessName(tt, label) {
			t.Errorf("params field %q is missing", label)
		}
	}
}
