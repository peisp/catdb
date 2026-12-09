package nativeapp

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
	"catdb/internal/storage"
)

func tableApp(t *testing.T, browse services.BrowseResult) (*App, *fakeMetadata, *fakeEdit) {
	t.Helper()
	meta := &fakeMetadata{browse: browse}
	edit := &fakeEdit{result: services.RowChangeResult{RowsAffected: 1, SQL: "UPDATE t SET name='x' WHERE id=1"}}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	})
	a.deps.Metadata = meta
	a.deps.Edit = edit
	return a, meta, edit
}

func waitTable(t *testing.T, tt *ui.Tester, tst *tableState) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tst.loading.Peek() && tst.browse.Peek() != nil {
			tt.Frame()
			return
		}
	}
	t.Fatal("table did not load")
}

func TestTableBrowseAndSaveEdits(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}, {int64(2), "Bob"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, edit := tableApp(t, browse)
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)

	for _, want := range []string{"Data", "Structure", "id", "name", "Ada", "Bob", "Page 1"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in table tab: %q", want, tt.Texts())
		}
	}

	cell := tab.table.cellFor(0, 2, "Ada", browse.Columns[1])
	a.beginCellEdit(tab.table, cell)
	tab.table.editDraft.Set("Ada Lovelace")
	a.commitTableCell(tab.table, cell)
	tt.Frame()
	if tab.table.pendingCount() != 1 {
		t.Fatalf("pending = %d", tab.table.pendingCount())
	}
	if !tt.HasText("Save 1 change(s)") {
		t.Fatalf("missing save label: %q", tt.Texts())
	}

	a.saveTableChanges(tab.table)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes) > 0 && !tab.table.applying.Peek() {
			break
		}
	}
	if len(edit.changes) != 1 {
		t.Fatalf("changes = %+v", edit.changes)
	}
	ch := edit.changes[0]
	if ch.Op != "update" || ch.DB != "db" || ch.Table != "t" {
		t.Fatalf("change = %+v", ch)
	}
	if ch.PK["id"] != int64(1) {
		t.Fatalf("pk = %+v", ch.PK)
	}
	if ch.Values["name"] != "Ada Lovelace" {
		t.Fatalf("values = %+v", ch.Values)
	}
}

func TestTableReadOnlyWithoutUniqueKey(t *testing.T) {
	browse := services.BrowseResult{
		Columns:      []dbdriver.ColumnMeta{{Name: "name", LogicalType: dbdriver.TypeString}},
		Rows:         [][]any{{"Ada"}},
		HasUniqueKey: false,
	}
	a, _, _ := tableApp(t, browse)
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)

	if !tt.HasText(bridge.Tr("table.readOnlyBanner")) {
		t.Fatalf("missing read-only banner: %q", tt.Texts())
	}
	cell := tab.table.cellFor(0, 1, "Ada", browse.Columns[0])
	if cell.editable {
		t.Fatal("a keyless table must not be editable")
	}
	if tab.table.pendingCount() != 0 {
		t.Fatalf("pending = %d", tab.table.pendingCount())
	}
}

func TestTableStructureRenders(t *testing.T) {
	browse := services.BrowseResult{
		Columns:      []dbdriver.ColumnMeta{{Name: "id", LogicalType: dbdriver.TypeInt}},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	meta.summary = services.TableSummary{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt, IsPrimaryKey: true},
			{Name: "name", NativeType: "VARCHAR(64)", LogicalType: dbdriver.TypeString, Nullable: true},
		},
		Indexes:     []dbdriver.IndexInfo{{Name: "PRIMARY", Unique: true, Primary: true, Columns: []dbdriver.IndexColumn{{Name: "id"}}}},
		ForeignKeys: []dbdriver.ForeignKeyInfo{{Name: "fk_owner", Columns: []string{"owner_id"}, ReferencedTable: "users", ReferencedColumns: []string{"id"}, OnDelete: "CASCADE"}},
	}
	meta.ddl = "CREATE TABLE `t` (\n  `id` int NOT NULL\n)"
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)

	tab.table.mode.Set(1)
	a.ensureStructure(tab.table)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.table.structLoaded.Peek() {
			tt.Frame()
			break
		}
	}
	if got := tab.table.ddl.Peek(); got != "CREATE TABLE `t` (\n  `id` int NOT NULL\n)" {
		t.Fatalf("ddl = %q", got)
	}
	for _, want := range []string{"DDL", "Copy DDL", "Columns", "Indexes", "Foreign keys", "fk_owner", "CASCADE"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in structure: %q", want, tt.Texts())
		}
	}
}

func TestCoerceEditValue(t *testing.T) {
	cases := []struct {
		raw  string
		meta dbdriver.ColumnMeta
		want any
	}{
		{"42", dbdriver.ColumnMeta{LogicalType: dbdriver.TypeInt}, int64(42)},
		{"3.5", dbdriver.ColumnMeta{LogicalType: dbdriver.TypeDecimal}, 3.5},
		{"true", dbdriver.ColumnMeta{LogicalType: dbdriver.TypeBool}, true},
		{"0", dbdriver.ColumnMeta{LogicalType: dbdriver.TypeBool}, false},
		{"hello", dbdriver.ColumnMeta{LogicalType: dbdriver.TypeString}, "hello"},
	}
	for _, c := range cases {
		if got := coerceEditValue(c.raw, c.meta); got != c.want {
			t.Errorf("coerce(%q) = %#v, want %#v", c.raw, got, c.want)
		}
	}
}

func TestTableCellDoubleClickEditsInline(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, _ := tableApp(t, browse)
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)

	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatalf("cell text not found: %q", tt.Texts())
	}
	tt.ClickCount(rect.Center(), 2)
	tt.Type("Zed")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if tab.table.pendingCount() != 1 {
		t.Fatalf("pending = %d after inline edit", tab.table.pendingCount())
	}
	cell := tab.table.cellFor(0, 2, "Ada", browse.Columns[1])
	if cell.text.Peek() != "Zed" {
		t.Fatalf("cell = %q", cell.text.Peek())
	}
}

func TestOpenTableTabDeduplicates(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	a.selectConn("1")
	node := &treeNode{kind: treeTable, db: "db", table: "t", label: "t"}
	a.openTableTab(node)
	a.openTableTab(node)
	if n := len(a.tabs.Peek()); n != 1 {
		t.Fatalf("tabs = %d after opening the same table twice", n)
	}
	tab := a.tabs.Peek()[0]
	if tab.kind != tabTable || tab.title.Peek() != "db.t" {
		t.Fatalf("tab = %+v title=%q", tab, tab.title.Peek())
	}
}

func loadTable(t *testing.T, browse services.BrowseResult) (*App, *fakeEdit, *ui.Tester, *workspaceTab) {
	t.Helper()
	a, _, edit := tableApp(t, browse)
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)
	return a, edit, tt, tab
}

func editableBrowse() services.BrowseResult {
	return services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}, {int64(2), "Bob"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
}

func TestInsertTableRow(t *testing.T) {
	a, edit, _, tab := loadTable(t, editableBrowse())
	drafts := []*ui.Signal[string]{ui.NewSignal(""), ui.NewSignal("Grace")}
	a.insertTableRow(tab, drafts)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(edit.changes) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(edit.changes) != 1 {
		t.Fatalf("changes = %+v", edit.changes)
	}
	ch := edit.changes[0]
	if ch.Op != "insert" || ch.Table != "t" {
		t.Fatalf("change = %+v", ch)
	}
	if _, ok := ch.Values["id"]; ok {
		t.Fatalf("blank id should be omitted: %+v", ch.Values)
	}
	if ch.Values["name"] != "Grace" {
		t.Fatalf("values = %+v", ch.Values)
	}
}

func TestInsertDialogOpens(t *testing.T) {
	a, _, tt, tab := loadTable(t, editableBrowse())
	a.beginAddRow(tab)
	tt.Frame()
	if !tt.HasText(bridge.Tr("table.addRowTitle")) || !tt.HasText(bridge.Tr("table.insert")) {
		t.Fatalf("insert dialog missing: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("common.cancel")); err != nil {
		t.Fatal(err)
	}
	if a.addRow.Peek() != nil {
		t.Fatal("cancel should close the insert dialog")
	}
}

func TestDeleteRowPendingAndSave(t *testing.T) {
	a, edit, tt, tab := loadTable(t, editableBrowse())
	tst := tab.table
	tst.selected.Set(0)
	a.tableDeleteSelectedRow(tst)
	tt.Frame()
	if tst.pendingCount() != 1 {
		t.Fatalf("pending = %d after marking delete", tst.pendingCount())
	}
	if !tt.HasText("Save 1 change(s)") {
		t.Fatalf("missing save label: %q", tt.Texts())
	}

	a.saveTableChanges(tst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes) > 0 && !tst.applying.Peek() {
			break
		}
	}
	if len(edit.changes) != 1 {
		t.Fatalf("changes = %+v", edit.changes)
	}
	ch := edit.changes[0]
	if ch.Op != "delete" || ch.PK["id"] != int64(1) {
		t.Fatalf("delete = %+v", ch)
	}
}

func TestDeleteRowUndo(t *testing.T) {
	a, _, _, tab := loadTable(t, editableBrowse())
	tst := tab.table
	tst.selected.Set(1)
	a.tableDeleteSelectedRow(tst)
	if tst.pendingCount() != 1 {
		t.Fatalf("pending = %d", tst.pendingCount())
	}
	a.tableDeleteSelectedRow(tst)
	if tst.pendingCount() != 0 {
		t.Fatalf("undo left pending = %d", tst.pendingCount())
	}
}

func TestSetCellNull(t *testing.T) {
	a, edit, tt, tab := loadTable(t, editableBrowse())
	tst := tab.table
	cell := tst.cellFor(0, 2, "Ada", editableBrowse().Columns[1])
	a.setCellNull(tst, cell)
	tt.Frame()
	if !cell.dirty() || tst.pendingCount() != 1 {
		t.Fatalf("null cell: dirty=%v pending=%d", cell.dirty(), tst.pendingCount())
	}
	changes := tst.pendingChanges()
	if len(changes) != 1 || changes[0].value != nil {
		t.Fatalf("changes = %+v", changes)
	}

	a.saveTableChanges(tst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes) > 0 && !tst.applying.Peek() {
			break
		}
	}
	if len(edit.changes) != 1 || edit.changes[0].Values["name"] != nil {
		t.Fatalf("changes = %+v", edit.changes)
	}
}

func TestPendingBlocksPaging(t *testing.T) {
	a, _, _, tab := loadTable(t, editableBrowse())
	tst := tab.table
	cell := tst.cellFor(0, 2, "Ada", editableBrowse().Columns[1])
	a.beginCellEdit(tst, cell)
	tst.editDraft.Set("Ada2")
	a.commitTableCell(tst, cell)
	a.tableNextPage(tst)
	if tst.page.Peek() != 1 {
		t.Fatalf("page advanced to %d with pending edits", tst.page.Peek())
	}
}

func TestTablesOverview(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	meta := a.deps.Metadata.(*fakeMetadata)
	meta.tables = map[string][]dbdriver.TableInfo{
		scopeKey("db", ""): {
			{Name: "users", Rows: 10, DataLength: 2048, Comment: "People", Options: map[string]string{"engine": "InnoDB"}},
			{Name: "orders", Rows: 3, DataLength: 0, Comment: "Sales", Options: map[string]string{"engine": "InnoDB"}},
		},
	}
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.openTablesTab(&treeNode{kind: treeDatabase, db: "db"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.tables.loading.Peek() && tab.tables.rows.Peek() != nil {
			break
		}
	}
	tt.Frame()
	for _, want := range []string{"users", "orders", "People", "InnoDB", "2 tables", "2.0 KB"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in tables overview: %q", want, tt.Texts())
		}
	}

	tab.tables.filter.Set("user")
	tt.Frame()
	if !tt.HasText("1 table") || !tt.HasText("users") {
		t.Fatalf("filter did not apply: %q", tt.Texts())
	}
	if tt.HasText("orders") {
		t.Fatalf("filter kept orders: %q", tt.Texts())
	}

	rect, ok := tt.Find("users")
	if !ok {
		t.Fatalf("users row missing: %q", tt.Texts())
	}
	tt.ClickCount(rect.Center(), 2)
	tt.Frame()
	var opened *workspaceTab
	for _, tb := range a.tabs.Peek() {
		if tb.kind == tabTable && tb.title.Peek() == "db.users" {
			opened = tb
		}
	}
	if opened == nil {
		t.Fatalf("double click did not open the table: %v", a.tabs.Peek())
	}
}

func TestMultiRowDelete(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}, {int64(2), "Bob"}, {int64(3), "Cid"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	})
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)
	tst := tab.table
	tst.picked.Replace(0, 2)

	a.tableDeleteSelectedRow(tst)
	if !tst.deleted[0] || !tst.deleted[2] || tst.deleted[1] {
		t.Fatalf("deleted = %+v", tst.deleted)
	}
	if tst.pendingCount() != 2 {
		t.Fatalf("pending = %d", tst.pendingCount())
	}
	if label := a.deleteRowsLabel(tst); !strings.Contains(label, "2") {
		t.Fatalf("label = %q", label)
	}
	a.tableDeleteSelectedRow(tst)
	if len(tst.deleted) != 0 || tst.pendingCount() != 0 {
		t.Fatalf("undo left %+v", tst.deleted)
	}
}

func TestTableRowsTSV(t *testing.T) {
	br := &services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{{Name: "id"}, {Name: "name"}, {Name: "note"}},
		Rows: [][]any{
			{int64(1), "a\tb", nil},
			{"NULL", true, "x\ny"},
		},
	}
	got := tableRowsTSV(br, []int{0, 1}, true)
	want := "id\tname\tnote\n1\t\"a\tb\"\tNULL\n\"NULL\"\ttrue\t\"x\ny\""
	if got != want {
		t.Fatalf("TSV:\n got: %q\nwant: %q", got, want)
	}
	if tableRowsTSV(br, nil, false) != "" {
		t.Fatal("empty rows should produce empty text")
	}
}
