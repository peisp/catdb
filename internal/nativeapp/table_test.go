package nativeapp

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	dbtables "catdb/internal/nativeapp/tables"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func tableApp(t *testing.T, browse services.BrowseResult) (*core.App, *fakeMetadata, *fakeEdit) {
	t.Helper()
	meta := &fakeMetadata{browse: browse}
	edit := &fakeEdit{result: services.RowChangeResult{RowsAffected: 1, SQL: "UPDATE t SET name='x' WHERE id=1"}}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	})
	a.Deps.Metadata = meta
	a.Deps.Edit = edit
	return a, meta, edit
}

func waitTable(t *testing.T, tt *ui.Tester, tst *wtab.TableState) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tst.Loading.Peek() && tst.Browse.Peek() != nil {
			tt.Frame()
			return
		}
	}
	t.Fatal("table did not load")
}

// hasReadOnlyText reports whether the window shows a read-only code view,
// such as a DDL preview, whose text contains want.
func hasReadOnlyText(tt *ui.Tester, want string) bool {
	for _, a := range tt.AccessAll() {
		if a.ReadOnly && a.Multiline && strings.Contains(a.Value, want) {
			return true
		}
	}
	return false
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
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	for _, want := range []string{"id", "name", "Ada", "Bob", "Page"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in table tab: %q", want, tt.Texts())
		}
	}

	cell := tab.Table.CellFor(0, 2, "Ada", browse.Columns[1])
	tbl.BeginCellEdit(a, tab.Table, cell)
	tab.Table.EditDraft.Set("Ada Lovelace")
	tbl.CommitTableCell(a, tab.Table, cell)
	tt.Frame()
	if tab.Table.PendingCount() != 1 {
		t.Fatalf("pending = %d", tab.Table.PendingCount())
	}
	if !tt.HasText(locales.CommonSave()) {
		t.Fatalf("missing save label: %q", tt.Texts())
	}

	tbl.SaveTableChanges(a, tab.Table)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes.snapshot()) > 0 && !tab.Table.Applying.Peek() {
			break
		}
	}
	saved := edit.changes.snapshot()
	if len(saved) != 1 {
		t.Fatalf("saved = %+v", saved)
	}
	ch := saved[0]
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

// editCell stages the text raw over the cell at row/col of the loaded table.
func editCell(t *testing.T, a *core.App, tst *wtab.TableState, row, col int, raw string) *wtab.TableCell {
	t.Helper()
	br := tst.Browse.Peek()
	cell := tst.CellFor(row, col, br.Rows[row][col-1], br.Columns[col-1])
	tbl.BeginCellEdit(a, tst, cell)
	tst.EditDraft.Set(raw)
	tbl.CommitTableCell(a, tst, cell)
	return cell
}

func TestTableDiscardRestoresTheRows(t *testing.T) {
	a, _, tt, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	editCell(t, a, tst, 0, 2, "Ada Lovelace")
	tt.Frame()
	if tst.PendingCount() != 1 {
		t.Fatalf("pending = %d", tst.PendingCount())
	}

	tbl.ReloadTableData(a, tst)
	waitTable(t, tt, tst)
	tt.Frame()
	if tst.PendingCount() != 0 {
		t.Fatalf("discard left %d pending", tst.PendingCount())
	}
	if tt.HasText("Ada Lovelace") || !tt.HasText("Ada") {
		t.Fatalf("the grid did not go back to the loaded rows: %q", tt.Texts())
	}
	if cell := tst.CellFor(0, 2, "Ada", editableBrowse().Columns[1]); cell.Dirty() || cell.Text.Peek() != "Ada" {
		t.Fatalf("cell text = %q dirty=%v", cell.Text.Peek(), cell.Dirty())
	}
}

func TestTableReloadShowsTheNewRows(t *testing.T) {
	a, _, tt, tab := loadTableFor(t, editableBrowse())
	changed := editableBrowse()
	changed.Rows = [][]any{{int64(1), "Grace"}, {int64(2), "Bob"}}
	a.Deps.Metadata.(*fakeMetadata).browse = changed

	tbl.ReloadTableData(a, tab.Table)
	waitTable(t, tt, tab.Table)
	tt.Frame()
	if !tt.HasText("Grace") || tt.HasText("Ada") {
		t.Fatalf("the grid kept the old rows: %q", tt.Texts())
	}
}

func TestTableRefreshDropsPendingEdits(t *testing.T) {
	a, _, tt, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	editCell(t, a, tst, 0, 2, "Ada Lovelace")
	tt.Frame()

	// The view bar's refresh is the rightmost control of that name: the
	// sidebar keeps its own.
	var refresh ui.AccessInfo
	found := false
	for _, info := range tt.AccessAll() {
		if info.Name != locales.ObjectTreeRefreshTree() {
			continue
		}
		if !found || info.Bounds.X > refresh.Bounds.X {
			refresh, found = info, true
		}
	}
	if !found {
		t.Fatalf("no refresh button: %q", tt.Texts())
	}
	if refresh.Disabled {
		t.Fatal("refresh is disabled while an edit is pending")
	}
	tt.ClickAt(refresh.Bounds.Center())
	waitTable(t, tt, tst)
	tt.Frame()
	if tst.PendingCount() != 0 || tt.HasText("Ada Lovelace") || !tt.HasText("Ada") {
		t.Fatalf("refresh left pending=%d texts=%q", tst.PendingCount(), tt.Texts())
	}
}

func TestNullCellDiffersFromTheWord(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "note", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), nil}, {int64(2), "NULL"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, tt, tab := loadTableFor(t, browse)
	tst := tab.Table
	nullCell := tst.CellFor(0, 2, nil, browse.Columns[1])
	textCell := tst.CellFor(1, 2, "NULL", browse.Columns[1])

	// A NULL starts empty in its editor; the word is the text it is.
	tbl.BeginCellEdit(a, tst, nullCell)
	if got := tst.EditDraft.Peek(); got != "" {
		t.Fatalf("NULL editor seed = %q, want empty", got)
	}
	tbl.CancelTableCell(a, tst)
	tbl.BeginCellEdit(a, tst, textCell)
	if got := tst.EditDraft.Peek(); got != "NULL" {
		t.Fatalf("text editor seed = %q, want NULL", got)
	}
	tbl.CancelTableCell(a, tst)

	// The value dialog marks an actual NULL, and only an actual one.
	core.OpenCellView(a, "note", 1, nil)
	tt.Frame()
	if req := a.CellView.Peek(); req == nil || !req.Null {
		t.Fatalf("NULL view request = %+v", req)
	}
	a.CellView.Set(nil)
	core.OpenCellView(a, "note", 2, "NULL")
	tt.Frame()
	if req := a.CellView.Peek(); req == nil || req.Null {
		t.Fatalf("text view request = %+v", req)
	}
	a.CellView.Set(nil)

	// Typing the word over a NULL stores the string, not the same NULL.
	editCell(t, a, tst, 0, 2, "NULL")
	changes := tst.PendingChanges()
	if len(changes) != 1 || changes[0].Row != 0 || changes[0].Value != "NULL" {
		t.Fatalf("changes = %+v, want the string NULL in row 0", changes)
	}
}

func TestTableRowButtonsSitInTheTopBar(t *testing.T) {
	_, _, tt, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	plus, ok := tt.Find(locales.TableAddRow())
	if !ok {
		t.Fatalf("no add row button: %q", tt.Texts())
	}
	minus, ok := tt.Find(locales.TableDeleteRow())
	if !ok {
		t.Fatalf("no delete row button: %q", tt.Texts())
	}
	bob, ok := tt.Find("Bob")
	if !ok {
		t.Fatalf("no rows: %q", tt.Texts())
	}
	if plus.Y >= bob.Y || minus.Y >= bob.Y {
		t.Fatalf("row buttons +%v -%v are not above the grid", plus, minus)
	}
	where, ok := tt.Find(locales.TableFilterWhereLabel())
	if !ok {
		t.Fatalf("no WHERE filter: %q", tt.Texts())
	}
	if plus.X >= where.X || minus.X >= where.X {
		t.Fatalf("row buttons +%v -%v do not lead the filter %v", plus, minus, where)
	}
	if plus.Y+plus.H <= where.Y || where.Y+where.H <= plus.Y {
		t.Fatalf("row buttons +%v and filter %v are not in the same bar", plus, where)
	}
	if tt.HasText(locales.ImportButton()) {
		t.Fatalf("the table toolbar should not offer import: %q", tt.Texts())
	}
	if tt.HasExactText(locales.TableStructure()) {
		t.Fatalf("the data tab should not show the structure switch: %q", tt.Texts())
	}
	placeholder := false
	for _, info := range tt.AccessAll() {
		if info.Placeholder == locales.TableFilterWhereHint() {
			placeholder = true
			break
		}
	}
	if !placeholder {
		t.Fatalf("the WHERE input lacks its hint: %+v", tt.AccessAll())
	}

	if err := tt.Click(locales.TableAddRow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tst.NewRow.Peek() {
		t.Fatal("+ did not add an inline row")
	}
	if tt.HasText(locales.TableAddRowTitle()) {
		t.Fatalf("+ opened the insert dialog: %q", tt.Texts())
	}
	if err := tt.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tst.NewRow.Peek() {
		t.Fatal("cancel left the new row")
	}

	tst.Picked.Replace(0)
	tt.Frame()
	if err := tt.Click(locales.TableDeleteRow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tst.PendingCount() != 1 {
		t.Fatalf("pending = %d after -, want the row marked", tst.PendingCount())
	}
}

func TestTableReadOnlyWithoutUniqueKey(t *testing.T) {
	browse := services.BrowseResult{
		Columns:      []dbdriver.ColumnMeta{{Name: "name", LogicalType: dbdriver.TypeString}},
		Rows:         [][]any{{"Ada"}},
		HasUniqueKey: false,
	}
	a, _, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	if !tt.HasText(locales.TableReadOnlyBanner()) {
		t.Fatalf("missing read-only banner: %q", tt.Texts())
	}
	if !tt.HasText(locales.TableReadOnlyTag()) {
		t.Fatalf("missing read-only tag: %q", tt.Texts())
	}
	cell := tab.Table.CellFor(0, 1, "Ada", browse.Columns[0])
	if cell.Editable {
		t.Fatal("a keyless table must not be editable")
	}
	if tab.Table.PendingCount() != 0 {
		t.Fatalf("pending = %d", tab.Table.PendingCount())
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
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewStructureTab(a, "1", "db", "", "t", false)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.Table.StructLoaded.Peek() {
			tt.Frame()
			break
		}
	}
	if got := tab.Table.Ddl.Peek(); got != "CREATE TABLE `t` (\n  `id` int NOT NULL\n)" {
		t.Fatalf("ddl = %q", got)
	}
	for _, want := range []string{"DDL", "Columns", "Indexes", "Foreign keys", "Options", "Add column"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in structure: %q", want, tt.Texts())
		}
	}
	if err := tt.Click(locales.StructureDdl()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.StructureCopyDdl()) || !hasReadOnlyText(tt, "`id` int NOT NULL") {
		t.Fatalf("the DDL tab is missing its contents: %q", tt.Texts())
	}
	if err := tt.Click(locales.StructureForeignKeys()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"fk_owner", "CASCADE"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in the foreign-key tab: %q", want, tt.Texts())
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
		if got := wtab.CoerceEditValue(c.raw, c.meta); got != c.want {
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
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatalf("cell text not found: %q", tt.Texts())
	}
	// A double click as the platform sends it: a click, then the second
	// one, which chooses the cell for the table's OnActivate.
	tt.ClickCount(rect.Center(), 1)
	tt.ClickCount(rect.Center(), 2)
	tt.Type("Zed")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if tab.Table.PendingCount() != 1 {
		t.Fatalf("pending = %d after inline edit", tab.Table.PendingCount())
	}
	cell := tab.Table.CellFor(0, 2, "Ada", browse.Columns[1])
	if cell.Text.Peek() != "Zed" {
		t.Fatalf("cell = %q", cell.Text.Peek())
	}
}

func TestOpenTableTabDeduplicates(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	selectConn(a, "1")
	node := &core.TreeNode{Kind: core.TreeTable, Db: "db", Table: "t", Label: "t"}
	tbl.OpenTableTab(a, node)
	tbl.OpenTableTab(a, node)
	if n := len(a.Tabs.Peek()); n != 2 {
		t.Fatalf("tabs = %d after opening the same table twice", n)
	}
	tab := a.Tabs.Peek()[1]
	if tab.Kind != wtab.TabTable || tab.Title.Peek() != "db.t" {
		t.Fatalf("tab = %+v title=%q", tab, tab.Title.Peek())
	}
}

func TestTableTabShowsDatabaseAboveTable(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	selectConn(a, "1")
	tab := tbl.NewTableTab(a, "1", "shop", "", "orders", false)
	tt := tester(a)
	tt.Frame()
	for _, want := range []string{"shop (Local MySQL)", "orders"} {
		if !tt.HasText(want) {
			t.Fatalf("tab should show %q: %q", want, tt.Texts())
		}
	}
	scope, hasScope := tt.Find("shop (Local MySQL)")
	name, hasName := tt.Find("orders")
	if !hasScope || !hasName || scope.Y >= name.Y {
		t.Fatalf("the database should sit above the table: shop=%v orders=%v", scope, name)
	}
	if scope.H >= name.H {
		t.Fatalf("the database should be the smaller line: shop=%v orders=%v", scope, name)
	}
	if tab.Title.Peek() != "shop.orders" {
		t.Fatalf("title = %q, want the full title for menus and restore", tab.Title.Peek())
	}
}

func TestTableTabCapsItsWidth(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	selectConn(a, "1")
	tbl.NewTableTab(a, "1", "a_database_with_a_long_name", "", "a_table_with_a_long_name", false)
	tt := tester(a)
	tt.Frame()
	tab, ok := tt.Find("a_database_with_a_long_name.a_table_with_a_long_name")
	if !ok {
		t.Fatalf("tab not found: %q", tt.Texts())
	}
	if tab.W > 220 {
		t.Fatalf("tab width = %v, want at most 220", tab.W)
	}
	close, hasClose := tt.Find(locales.CommonClose())
	if !hasClose || close.X+close.W > tab.X+tab.W {
		t.Fatalf("the close button should stay inside the tab: tab=%v close=%v", tab, close)
	}
}

func loadTableFor(t *testing.T, browse services.BrowseResult) (*core.App, *fakeEdit, *ui.Tester, *wtab.WorkspaceTab) {
	t.Helper()
	a, _, edit := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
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

func TestAddRowSavesInlineInsert(t *testing.T) {
	_, edit, tt, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	if err := tt.Click(locales.TableAddRow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tst.NewRow.Peek() {
		t.Fatalf("+ did not add an inline row: %q", tt.Texts())
	}
	if tt.HasText(locales.TableAddRowTitle()) {
		t.Fatalf("+ opened the insert dialog: %q", tt.Texts())
	}
	save, ok := tt.AccessByRole(ui.RoleButton, locales.CommonSave())
	if !ok {
		t.Fatal("no Save button for the drafted row")
	}
	if !save.Disabled {
		t.Fatal("an empty drafted row should not be saveable")
	}
	// The first field starts in edit mode; Tab skips it so the INSERT omits
	// the auto-increment id, and types only the name.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Type("Grace")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := tst.PendingCount(); got != 1 {
		t.Fatalf("pending = %d after typing the new row, want 1", got)
	}
	if err := tt.Click(locales.CommonSave()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(edit.changes.snapshot()) > 0 && !tst.Applying.Peek() && !tst.Loading.Peek() {
			break
		}
		tt.Advance(2 * time.Millisecond)
	}
	saved := edit.changes.snapshot()
	if len(saved) != 1 {
		t.Fatalf("saved = %+v", saved)
	}
	ch := saved[0]
	if ch.Op != "insert" || ch.Table != "t" {
		t.Fatalf("change = %+v", ch)
	}
	if _, ok := ch.Values["id"]; ok {
		t.Fatalf("blank id should be omitted: %+v", ch.Values)
	}
	if ch.Values["name"] != "Grace" {
		t.Fatalf("values = %+v", ch.Values)
	}
	tt.Frame()
	if tst.NewRow.Peek() {
		t.Fatal("the saved row stayed drafted")
	}
	if tst.PendingCount() != 0 {
		t.Fatalf("pending = %d after saving", tst.PendingCount())
	}
}

func TestAddRowStartsInline(t *testing.T) {
	a, _, tt, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	tbl.BeginAddRow(a, tab)
	tt.Frame()
	if !tst.NewRow.Peek() {
		t.Fatal("no inline new row")
	}
	if tt.HasText(locales.TableAddRowTitle()) || tt.HasText(locales.TableInsert()) {
		t.Fatalf("adding a row opened a dialog: %q", tt.Texts())
	}
	if got := tst.PendingCount(); got != 0 {
		t.Fatalf("an untouched new row has %d pending changes", got)
	}
	if err := tt.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tst.NewRow.Peek() {
		t.Fatal("cancel did not drop the new row")
	}

	// The delete button drops the drafted row too, as removing a loaded row
	// would.
	tbl.BeginAddRow(a, tab)
	tt.Frame()
	if err := tt.Click(locales.TableDeleteRow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tst.NewRow.Peek() {
		t.Fatal("delete did not drop the new row")
	}
}

func TestAddRowSavesWhileEditing(t *testing.T) {
	_, edit, tt, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	if err := tt.Click(locales.TableAddRow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("3")
	tt.Frame()
	save, ok := tt.AccessByRole(ui.RoleButton, locales.CommonSave())
	if !ok || save.Disabled {
		t.Fatalf("Save is not enabled while typing in the new row: %+v", save)
	}
	if err := tt.Click(locales.CommonSave()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(edit.changes.snapshot()) > 0 && !tst.Applying.Peek() && !tst.Loading.Peek() {
			break
		}
		tt.Advance(2 * time.Millisecond)
	}
	saved := edit.changes.snapshot()
	if len(saved) != 1 {
		t.Fatalf("saved = %+v", saved)
	}
	ch := saved[0]
	if ch.Op != "insert" || ch.Values["id"] != int64(3) {
		t.Fatalf("change = %+v", ch)
	}
}

func TestAddRowInsertFailureKeepsTheDraft(t *testing.T) {
	_, edit, tt, tab := loadTableFor(t, editableBrowse())
	edit.err = errors.New("duplicate key")
	tst := tab.Table
	if err := tt.Click(locales.TableAddRow()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Type("Grace")
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if err := tt.Click(locales.CommonSave()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(edit.changes.snapshot()) > 0 && !tst.Applying.Peek() {
			break
		}
		tt.Advance(2 * time.Millisecond)
	}
	tt.Frame()
	if !tst.NewRow.Peek() {
		t.Fatal("a failed insert dropped the drafted row")
	}
	if got := tst.PendingCount(); got != 1 {
		t.Fatalf("pending = %d after the failed insert, want the typed field", got)
	}
	if !tt.HasText(locales.TableInsertFailed("duplicate key")) {
		t.Fatalf("no insert failure toast: %q", tt.Texts())
	}
}

func TestAddRowScrollsToTheBottom(t *testing.T) {
	browse := editableBrowse()
	browse.Rows = make([][]any, 100)
	for i := range browse.Rows {
		browse.Rows[i] = []any{int64(i + 1), "name"}
	}
	a, _, tt, tab := loadTableFor(t, browse)
	tt.Frame()
	tbl.BeginAddRow(a, tab)
	tt.Frame()
	tt.Frame()
	tst := tab.Table
	row := tst.NewRowIndex()
	if row < 0 {
		t.Fatal("no inline new row")
	}
	if got := tst.EditKey.Peek(); got != tbl.CellKey(row, 1) {
		t.Fatalf("edit key = %q, want the first field of row %d", got, row)
	}
	first, last := tst.TableEl.Rows.Visible()
	if row < first || row >= last {
		t.Fatalf("new row %d is not in view (%d..%d)", row, first, last)
	}
}

func TestDeleteRowPendingAndSave(t *testing.T) {
	a, edit, tt, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	tst.Selected.Set(0)
	tbl.TableDeleteSelectedRow(a, tst)
	tt.Frame()
	if tst.PendingCount() != 1 {
		t.Fatalf("pending = %d after marking delete", tst.PendingCount())
	}
	if !tt.HasText(locales.CommonSave()) {
		t.Fatalf("missing save label: %q", tt.Texts())
	}

	tbl.SaveTableChanges(a, tst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes.snapshot()) > 0 && !tst.Applying.Peek() {
			break
		}
	}
	saved := edit.changes.snapshot()
	if len(saved) != 1 {
		t.Fatalf("saved = %+v", saved)
	}
	ch := saved[0]
	if ch.Op != "delete" || ch.PK["id"] != int64(1) {
		t.Fatalf("delete = %+v", ch)
	}
}

func TestDeleteRowUndo(t *testing.T) {
	a, _, _, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	tst.Selected.Set(1)
	tbl.TableDeleteSelectedRow(a, tst)
	if tst.PendingCount() != 1 {
		t.Fatalf("pending = %d", tst.PendingCount())
	}
	tbl.TableDeleteSelectedRow(a, tst)
	if tst.PendingCount() != 0 {
		t.Fatalf("undo left pending = %d", tst.PendingCount())
	}
}

func TestSetCellNull(t *testing.T) {
	a, edit, tt, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	cell := tst.CellFor(0, 2, "Ada", editableBrowse().Columns[1])
	tbl.SetCellNull(a, tst, cell)
	tt.Frame()
	if !cell.Dirty() || tst.PendingCount() != 1 {
		t.Fatalf("null cell: dirty=%v pending=%d", cell.Dirty(), tst.PendingCount())
	}
	changes := tst.PendingChanges()
	if len(changes) != 1 || changes[0].Value != nil {
		t.Fatalf("changes = %+v", changes)
	}

	tbl.SaveTableChanges(a, tst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes.snapshot()) > 0 && !tst.Applying.Peek() {
			break
		}
	}
	saved := edit.changes.snapshot()
	if len(saved) != 1 || saved[0].Values["name"] != nil {
		t.Fatalf("saved = %+v", saved)
	}
}

func TestPendingBlocksPaging(t *testing.T) {
	a, _, _, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	cell := tst.CellFor(0, 2, "Ada", editableBrowse().Columns[1])
	tbl.BeginCellEdit(a, tst, cell)
	tst.EditDraft.Set("Ada2")
	tbl.CommitTableCell(a, tst, cell)
	tbl.TableNextPage(a, tst)
	if tst.Page.Peek() != 1 {
		t.Fatalf("page advanced to %d with pending edits", tst.Page.Peek())
	}
}

func TestTablesOverview(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.tables = map[string][]dbdriver.TableInfo{
		scopeKey("db", ""): {
			{Name: "users", Rows: 10, DataLength: 2048, Comment: "People", Options: map[string]string{"engine": "InnoDB", "collation": "utf8mb4_general_ci"}},
			{Name: "orders", Rows: 3, DataLength: 0, Comment: "Sales", Options: map[string]string{"engine": "InnoDB", "collation": "utf8mb4_bin"}},
		},
	}
	selectConn(a, "1")
	tt := tester(a)
	tab := dbtables.OpenTablesTab(a, &core.TreeNode{Kind: core.TreeDatabase, Db: "db"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.Tables.Loading.Peek() && tab.Tables.Rows.Peek() != nil {
			break
		}
	}
	tt.Frame()
	for _, want := range []string{"users", "orders", "People", "InnoDB", "utf8mb4_general_ci", "2 tables", "2.0 KB"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in tables overview: %q", want, tt.Texts())
		}
	}

	if got := tab.Tables.SortedTables(); got[0].Name != "users" {
		t.Fatalf("default order = %+v", got)
	}
	tab.Tables.Sort.Set(ui.SortOrder{Column: "rows", Descending: true})
	if got := tab.Tables.SortedTables(); got[0].Name != "users" || got[1].Name != "orders" {
		t.Fatalf("rows sort = %+v", got)
	}
	tab.Tables.Chosen.Set("users")
	tab.Tables.Filter.Set("order")
	tt.Frame()
	if got := tab.Tables.Chosen.Peek(); got != "" {
		t.Fatalf("hidden choice kept: %q", got)
	}
	tab.Tables.Filter.Set("user")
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
	var opened *wtab.WorkspaceTab
	for _, tb := range a.Tabs.Peek() {
		if tb.Kind == wtab.TabTable && tb.Title.Peek() == "db.users" {
			opened = tb
		}
	}
	if opened == nil {
		t.Fatalf("double click did not open the table: %v", a.Tabs.Peek())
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
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tst := tab.Table
	tst.Picked.Replace(0, 2)

	tbl.TableDeleteSelectedRow(a, tst)
	if !tst.Deleted[0] || !tst.Deleted[2] || tst.Deleted[1] {
		t.Fatalf("deleted = %+v", tst.Deleted)
	}
	if tst.PendingCount() != 2 {
		t.Fatalf("pending = %d", tst.PendingCount())
	}
	if label := tbl.DeleteRowsLabel(a, tst); !strings.Contains(label, "2") {
		t.Fatalf("label = %q", label)
	}
	tbl.TableDeleteSelectedRow(a, tst)
	if len(tst.Deleted) != 0 || tst.PendingCount() != 0 {
		t.Fatalf("undo left %+v", tst.Deleted)
	}
}

func TestGridCopyText(t *testing.T) {
	names := []string{"id", "name", "note"}
	rows := [][]any{
		{int64(1), "a\tb", nil},
		{"NULL", true, "x\ny"},
	}
	got := wtab.GridCopyText(names, rows, true)
	want := "id\tname\tnote\n1\t\"a\tb\"\tNULL\n\"NULL\"\ttrue\t\"x\ny\""
	if got != want {
		t.Fatalf("TSV:\n got: %q\nwant: %q", got, want)
	}
	if wtab.GridCopyText(names, nil, false) != "" {
		t.Fatal("empty rows should produce empty text")
	}
	if got := wtab.GridCopyText(names[:1], [][]any{{"a\nb"}}, false); got != "a\nb" {
		t.Fatalf("single cell = %q, want it whole", got)
	}
	if got := wtab.GridCopyText(names[:2], rows[:1], true); got != "id\tname\n1\t\"a\tb\"" {
		t.Fatalf("headers of a block = %q", got)
	}
}

func TestTableGridSelectionCopy(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}, {int64(2), "Bob"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tt.Frame()

	// A click chooses its cell, and Copy takes its value.
	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no Ada cell")
	}
	tt.ClickAt(rect.Center())
	tt.Frame()
	if got := tab.Table.SelectionText(); got != "Ada" {
		t.Fatalf("cell copy = %q", got)
	}

	// A click on the row number chooses the whole row.
	tt.ClickAt(ui.Point{X: 240, Y: rect.Y + rect.H/2})
	tt.Frame()
	if cols := tab.Table.TableEl.SelectedColumns(); len(cols) != 2 {
		t.Fatalf("row header chose %v columns, want the whole row", cols)
	}
	if got := tab.Table.Picked.PeekKeys(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("row header picked %v", got)
	}

	// A block of columns copies as TSV, the pending text of edited cells
	// included.
	tab.Table.TableEl.SelectColumns("c0", "c1")
	tt.Frame()
	if got := tab.Table.SelectionText(); got != "1\tAda\n2\tBob" {
		t.Fatalf("block copy = %q", got)
	}
	cell := tab.Table.CellFor(0, 2, "Ada", browse.Columns[1])
	cell.Text.Set("Ada Lovelace")
	if got := tab.Table.SelectionText(); got != "1\tAda Lovelace\n2\tBob" {
		t.Fatalf("pending copy = %q", got)
	}
}

func TestTableHeaderSelectsTheColumn(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}, {int64(2), "Bob"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	// A click on the header highlights its column, and sorts nothing:
	// that is what the arrows at its end do.
	if err := tt.Click("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tab.Table.ColPick.Peek(); got != "c1" {
		t.Fatalf("chosen column = %q, want c1", got)
	}
	if got := tab.Table.Picked.Len(); got != 0 {
		t.Fatalf("the click chose %d rows, want none", got)
	}
	if sorts := tab.Table.Sort.Peek(); len(sorts) != 0 {
		t.Fatalf("the header sorted: %+v", sorts)
	}
	if call := meta.lastBrowse.load(); call.firstColumn != "" {
		t.Fatalf("the click reloaded with an order: %q", call.firstColumn)
	}
	if got, want := tab.Table.SelectionText(), "Ada\nBob"; got != want {
		t.Fatalf("column copy = %q, want %q", got, want)
	}
}

func TestTableHeaderShowsTypesAndSortsWithArrows(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR(80)", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}, {int64(2), "Bob"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tt.Frame()

	// The type and length show in the header itself.
	if !tt.HasText("INT") || !tt.HasText("VARCHAR(80)") {
		t.Fatalf("the headers show no types: %q", tt.Texts())
	}

	// The arrows at the header's end sort both ways, without the menu.
	clickArrow := func(label, wantDir string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Advance(2 * time.Millisecond)
			if call := meta.lastBrowse.load(); call.firstColumn == "name" && call.direction == wantDir && !tab.Table.Loading.Peek() {
				return
			}
		}
		t.Fatalf("the arrow did not sort %q (%q)", label, meta.lastBrowse.load().direction)
	}
	clickArrow(locales.TableSortAscBy("name"), "ASC")
	clickArrow(locales.TableSortDescBy("name"), "DESC")
	if sorts := tab.Table.Sort.Peek(); len(sorts) != 1 || sorts[0].Column != "c1" || !sorts[0].Descending {
		t.Fatalf("sort signal = %+v", sorts)
	}

	// The active arrow again clears the order, and the rows load unordered
	// again; the arrows are the only sort controls.
	if err := tt.Click(locales.TableClearSort()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.Table.Sort.Peek()) == 0 && meta.lastBrowse.load().firstColumn == "" && !tab.Table.Loading.Peek() {
			return
		}
	}
	t.Fatalf("the sort did not clear: sort=%+v meta=%q", tab.Table.Sort.Peek(), meta.lastBrowse.load().firstColumn)
}

// A table with many columns scrolls sideways; sorting a column far right
// must reorder the rows under the view, not jump back to the first column.
func TestTableSortKeepsHorizontalScroll(t *testing.T) {
	cols := make([]dbdriver.ColumnMeta, 12)
	rows := make([][]any, 30)
	for i := range cols {
		cols[i] = dbdriver.ColumnMeta{Name: "c" + strconv.Itoa(i), NativeType: "VARCHAR", LogicalType: dbdriver.TypeString}
	}
	for r := range rows {
		cells := make([]any, len(cols))
		for i := range cells {
			cells[i] = "value-" + strconv.Itoa(r) + "-" + strconv.Itoa(i)
		}
		rows[r] = cells
	}
	browse := services.BrowseResult{Columns: cols, Rows: rows, HasUniqueKey: true}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	// Scroll right, so a column in the middle is where the view starts.
	tt.Scroll(ui.Point{X: 700, Y: 250}, 600, 0)
	before, ok := tt.Find("value-0-4")
	if !ok {
		t.Fatalf("no cell in view after scrolling: %q", tt.Texts())
	}

	tbl.TableChooseSort(a, tab.Table, "c10", false, false)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.Table.Loading.Peek() {
			break
		}
	}
	tt.Frame()
	if call := meta.lastBrowse.load(); call.firstColumn != "c10" {
		t.Fatalf("sort = %q, want c10", call.firstColumn)
	}
	after, ok := tt.Find("value-0-4")
	if !ok {
		t.Fatalf("the cell left the view after sorting: %q", tt.Texts())
	}
	if after.X != before.X {
		t.Fatalf("sorting moved the grid sideways: x %v -> %v", before.X, after.X)
	}
}

// A reload that brings new columns (a structure edit) must make the grid
// again, rather than keep showing the old columns.
func TestTableReloadShowsNewColumns(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	meta.browse = services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
			{Name: "note", NativeType: "TEXT", LogicalType: dbdriver.TypeText},
		},
		Rows:         [][]any{{int64(1), "Ada", "added"}},
		HasUniqueKey: true,
	}
	tbl.LoadTableData(a, tab.Table)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.Table.Loading.Peek() {
			break
		}
	}
	tt.Frame()
	if !tt.HasText("note") || !tt.HasText("added") {
		t.Fatalf("the reloaded columns are missing: %q", tt.Texts())
	}
}

func TestTableSortWaitsForPendingChanges(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	cell := tab.Table.CellFor(0, 2, "Ada", browse.Columns[1])
	cell.Text.Set("Ada Lovelace")
	tab.Table.PendingRev.Update(func(v int) int { return v + 1 })
	tt.Frame()

	if err := tt.Click(locales.TableSortAscBy("name")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if call := meta.lastBrowse.load(); call.firstColumn != "" {
		t.Fatalf("sorted with edits pending: %q %q", call.firstColumn, call.direction)
	}
	if sorts := tab.Table.Sort.Peek(); len(sorts) != 0 {
		t.Fatalf("the sort arrow stayed on %+v", sorts)
	}
}

func TestTableClearSortWaitsForPendingChanges(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}, {int64(2), "Bob"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	if err := tt.Click(locales.TableSortAscBy("name")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if meta.lastBrowse.load().direction == "ASC" && !tab.Table.Loading.Peek() {
			break
		}
	}

	// With an edit pending, the active arrow does not clear the sort and
	// reload over the edit.
	cell := tab.Table.CellFor(0, 2, "Ada", browse.Columns[1])
	cell.Text.Set("Ada Lovelace")
	tab.Table.PendingRev.Update(func(v int) int { return v + 1 })
	tt.Frame()
	if err := tt.Click(locales.TableClearSort()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if sorts := tab.Table.Sort.Peek(); len(sorts) != 1 || sorts[0].Column != "c1" || sorts[0].Descending {
		t.Fatalf("the sort cleared with edits pending: %+v", sorts)
	}
	if call := meta.lastBrowse.load(); call.direction != "ASC" {
		t.Fatalf("the table reloaded: %q %q", call.firstColumn, call.direction)
	}
}

func TestTableColumnLayoutPersists(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	settings := &fakeSettings{}
	a, _, _ := tableApp(t, browse)
	a.Deps.Settings = settings
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	lay := ui.TableLayout{Order: []string{"row", "c1", "c0"}, Widths: map[string]float32{"c1": 240}}
	tab.Table.Layout.Set(lay)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if settings.layout(tab.Table.LayoutKey) != "" {
			break
		}
	}
	raw := settings.layout(tab.Table.LayoutKey)
	if raw == "" {
		t.Fatal("the column layout was not saved")
	}
	var saved ui.TableLayout
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.Equal(lay) {
		t.Fatalf("saved layout = %+v, want %+v", saved, lay)
	}

	// A new tab of the same table starts with the saved arrangement.
	tab2 := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab2.Table)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab2.Table.Layout.Peek().Equal(lay) {
			return
		}
	}
	t.Fatalf("the new tab took %+v", tab2.Table.Layout.Peek())
}

func TestTableColumnAlignmentPersists(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	settings := &fakeSettings{}
	a, _, _ := tableApp(t, browse)
	a.Deps.Settings = settings
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	// The header menu places the column in the middle, its header too.
	if err := tt.RightClick("name"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.TableAlign(), locales.TableAlignCenter()); err != nil {
		t.Fatal(err)
	}
	if got := tab.Table.Aligns.Peek()["c1"]; got != s.Center {
		t.Fatalf("alignment = %v, want center", got)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if settings.layout(tab.Table.LayoutKey) != "" {
			break
		}
	}
	var saved wtab.GridLayout
	if err := json.Unmarshal([]byte(settings.layout(tab.Table.LayoutKey)), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Align["c1"] != "center" {
		t.Fatalf("saved alignment = %v, want center", saved.Align)
	}

	// Another tab of the table starts with it.
	tab2 := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab2.Table)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab2.Table.Aligns.Peek()["c1"] == s.Center {
			break
		}
	}
	if got := tab2.Table.Aligns.Peek()["c1"]; got != s.Center {
		t.Fatalf("restored alignment = %v, want center", got)
	}

	// "Follow Column Type" takes it back to the alignment its type gives it.
	if err := tt.RightClick("name"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(locales.TableAlign(), locales.TableAlignDefault()); err != nil {
		t.Fatal(err)
	}
	if aligns := tab2.Table.Aligns.Peek(); len(aligns) != 0 {
		t.Fatalf("alignment after following the type = %v, want none", aligns)
	}
}

func TestTableColumnsHideAndShow(t *testing.T) {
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
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	tbl.ToggleTableColumn(a, tab.Table, "c1")
	tt.Frame()
	if tt.HasText("Ada") || tt.HasText("name") {
		t.Fatalf("the hidden column still shows: %q", tt.Texts())
	}

	tbl.ShowAllTableColumns(a, tab.Table)
	tt.Frame()
	if !tt.HasText("Ada") || !tt.HasText("name") {
		t.Fatalf("the column did not come back: %q", tt.Texts())
	}

	// An edit keeps its cell as columns come and go.
	cell := tab.Table.CellFor(0, 2, "Ada", browse.Columns[1])
	cell.Text.Set("Ada Lovelace")
	tab.Table.PendingRev.Update(func(v int) int { return v + 1 })
	tbl.ToggleTableColumn(a, tab.Table, "c1")
	tt.Frame()
	tbl.ShowAllTableColumns(a, tab.Table)
	tt.Frame()
	if !tt.HasText("Ada Lovelace") {
		t.Fatalf("the pending edit did not survive hiding: %q", tt.Texts())
	}
}

func TestTableEmptyState(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
		},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tt.Frame()
	if !tt.HasText(locales.WorkspaceNoRows()) || !tt.HasText(locales.TableEmptyHint()) {
		t.Fatalf("no empty state: %q", tt.Texts())
	}
}

func TestTableSortAddsColumnsWithShift(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}, {int64(2), "Bob"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	header, ok := tt.Find("name")
	if !ok {
		t.Fatalf("no header: %q", tt.Texts())
	}

	if err := tt.Click(locales.TableSortAscBy("name")); err != nil {
		t.Fatal(err)
	}
	if !waitSorts(t, tt, meta, []services.BrowseSort{{Column: "name"}}) {
		t.Fatalf("first sort = %#v", meta.lastBrowse.load().Sorts)
	}
	tt.HoldModifiers(ui.Shift)
	if err := tt.Click(locales.TableSortAscBy("id")); err != nil {
		t.Fatal(err)
	}
	tt.HoldModifiers(0)
	if !waitSorts(t, tt, meta, []services.BrowseSort{{Column: "name"}, {Column: "id"}}) {
		t.Fatalf("added sort = %#v", meta.lastBrowse.load().Sorts)
	}
	if sorts := tab.Table.Sort.Peek(); len(sorts) != 2 || sorts[1].Column != "c0" {
		t.Fatalf("sort state = %+v", sorts)
	}
	// Sorting shows in the headers' arrows alone: nothing is added above
	// them, so the rows stay where they are.
	tt.Frame()
	after, ok := tt.Find("name")
	if !ok {
		t.Fatalf("the header went away: %q", tt.Texts())
	}
	if after.Y != header.Y {
		t.Fatalf("a sort bar pushed the headers down: y %v -> %v", header.Y, after.Y)
	}
}

// waitSorts advances the tester until the metadata saw the sorts.
func waitSorts(t *testing.T, tt *ui.Tester, meta *fakeMetadata, want []services.BrowseSort) bool {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if reflect.DeepEqual(meta.lastBrowse.load().Sorts, want) {
			return true
		}
	}
	return false
}

func TestTableFilterRunsSQLAndKeepsRowsOnError(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}, {int64(2), "Bob"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	// The typed SQL is trimmed of its semicolon and run.
	tab.Table.Where.Set("id > 1;")
	tt.Frame()
	if err := tt.Click(locales.TableFilterApply()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if meta.lastBrowse.load().Where == "id > 1" && !tab.Table.Loading.Peek() {
			break
		}
	}
	if call := meta.lastBrowse.load(); call.Where != "id > 1" {
		t.Fatalf("where = %q", call.Where)
	}
	if got := tab.Table.Where.Peek(); got != "id > 1" {
		t.Fatalf("input = %q", got)
	}
	if h := tab.Table.History.Peek(); len(h) != 1 || h[0].Where != "id > 1" {
		t.Fatalf("history = %#v", h)
	}

	// A query the database refuses keeps the rows and reports in the bar.
	meta.browseErr = errors.New(`Unknown column 'nope' in 'where clause'`)
	tab.Table.Where.Set("nope = 1")
	tt.Frame()
	if err := tt.Click(locales.TableFilterApply()); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.Table.FilterErr.Peek() != "" && !tab.Table.Loading.Peek() {
			break
		}
	}
	if !strings.Contains(tab.Table.FilterErr.Peek(), "Unknown column") {
		t.Fatalf("filter error = %q", tab.Table.FilterErr.Peek())
	}
	if br := tab.Table.Browse.Peek(); br == nil || len(br.Rows) != 2 {
		t.Fatalf("the rows went away: %#v", br)
	}
	if !tt.HasText(locales.TableFilterFailed(tab.Table.FilterErr.Peek())) {
		t.Fatalf("no inline error: %q", tt.Texts())
	}
	if tab.Table.Page.Peek() != 1 {
		t.Fatalf("page = %d", tab.Table.Page.Peek())
	}

	// The history menu puts a past filter back and runs it.
	meta.browseErr = nil
	if err := tt.Click(locales.TableFilterHistory()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	entryLabel := tbl.FilterEntryLabel(tab.Table.History.Peek()[0])
	if err := tt.ChooseMenuItem(entryLabel); err != nil {
		t.Fatalf("choose history entry %q: %v (menu %q)", entryLabel, err, tt.Menu())
	}
	tt.Frame()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if meta.lastBrowse.load().Where == "id > 1" && tab.Table.FilterErr.Peek() == "" {
			break
		}
	}
	if call := meta.lastBrowse.load(); call.Where != "id > 1" || tab.Table.FilterErr.Peek() != "" {
		t.Fatalf("history apply: where=%q err=%q", call.Where, tab.Table.FilterErr.Peek())
	}
}

func TestTableTypedOrderByReplacesTheSort(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
		},
		Rows:         [][]any{{int64(1)}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	if err := tt.Click(locales.TableSortAscBy("id")); err != nil {
		t.Fatal(err)
	}
	if !waitSorts(t, tt, meta, []services.BrowseSort{{Column: "id"}}) {
		t.Fatalf("sort = %#v", meta.lastBrowse.load().Sorts)
	}

	tab.Table.OrderBy.Set("id DESC")
	tt.Frame()
	if err := tt.Click(locales.TableFilterApply()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if call := meta.lastBrowse.load(); call.OrderBy == "id DESC" && len(call.Sorts) == 0 && !tab.Table.Loading.Peek() {
			break
		}
	}
	if call := meta.lastBrowse.load(); call.OrderBy != "id DESC" || len(call.Sorts) != 0 {
		t.Fatalf("order applied: order=%q sorts=%#v", call.OrderBy, call.Sorts)
	}
	if sorts := tab.Table.Sort.Peek(); len(sorts) != 0 {
		t.Fatalf("the chips stayed: %+v", sorts)
	}
}

func TestTableFilterCompletesColumnsAndKeywords(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
			{Name: "email", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
			{Name: "created_at", NativeType: "DATETIME", LogicalType: dbdriver.TypeTimestamp},
		},
		Rows:         [][]any{{int64(1), "Ada", "ada@example.com", "2024-01-02 10:00:00"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	// A column name completes from the word being typed.
	if err := tt.Click(locales.TableFilterWhere()); err != nil {
		t.Fatal(err)
	}
	tt.Type("em")
	tt.Frame()
	if !tt.HasText(locales.TableSuggestColumn()) {
		t.Fatalf("no column hint: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tab.Table.Where.Peek(); got != "email " {
		t.Fatalf("column completion = %q", got)
	}
	if call := meta.lastBrowse.load(); call.Where != "" {
		t.Fatalf("Enter applied the filter: %q", call.Where)
	}

	// A keyword completes too, shown as a keyword.
	tt.Type(" = 1 a")
	tt.Frame()
	if !tt.HasText("AND") || !tt.HasText(locales.TableSuggestKeyword()) {
		t.Fatalf("no keyword hint: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tab.Table.Where.Peek(); got != "email  = 1 AND " {
		t.Fatalf("keyword completion = %q", got)
	}

	// The ORDER BY input completes its keywords.
	if err := tt.Click(locales.TableFilterOrder()); err != nil {
		t.Fatal(err)
	}
	tt.Type("created_at d")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tab.Table.OrderBy.Peek(); got != "created_at DESC " {
		t.Fatalf("order completion = %q", got)
	}

	// A click takes a suggestion too.
	tab.Table.OrderBy.Set("")
	tab.Table.Where.Set("")
	tt.Frame()
	if err := tt.Click(locales.TableFilterWhere()); err != nil {
		t.Fatal(err)
	}
	tt.Type("n")
	tt.Frame()
	if err := tt.Click("NULL"); err != nil {
		t.Fatalf("click suggestion: %v", err)
	}
	tt.Frame()
	if got := tab.Table.Where.Peek(); got != "NULL " {
		t.Fatalf("clicked completion = %q", got)
	}
	tab.Table.Where.Set("email = 1 AND")
	tab.Table.OrderBy.Set("created_at DESC")
	tt.Frame()

	// Apply runs the two fragments.
	if err := tt.Click(locales.TableFilterApply()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if call := meta.lastBrowse.load(); call.Where == "email = 1 AND" && call.OrderBy == "created_at DESC" {
			break
		}
	}
	if call := meta.lastBrowse.load(); call.Where != "email = 1 AND" || call.OrderBy != "created_at DESC" {
		t.Fatalf("applied %q %q", call.Where, call.OrderBy)
	}
}

func TestTableFilterCompletesOperatorAndPhraseKeywords(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	if err := tt.Click(locales.TableFilterWhere()); err != nil {
		t.Fatal(err)
	}
	// An operator completes from its symbol.
	tt.Type("!")
	tt.Frame()
	if !tt.HasText("!=") {
		t.Fatalf("no != suggestion: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tab.Table.Where.Peek(); got != "!= " {
		t.Fatalf("operator completion = %q", got)
	}

	// A phrase completes from its first word.
	tab.Table.Where.Set("")
	tt.Frame()
	if err := tt.Click(locales.TableFilterWhere()); err != nil {
		t.Fatal(err)
	}
	tt.Type("is")
	tt.Frame()
	for _, want := range []string{"IS NOT", "IS NULL", "IS NOT NULL"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %q", want, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := tab.Table.Where.Peek(); got != "IS NOT NULL " {
		t.Fatalf("phrase completion = %q", got)
	}

	// NOT offers the phrases it begins.
	tab.Table.Where.Set("")
	tt.Frame()
	if err := tt.Click(locales.TableFilterWhere()); err != nil {
		t.Fatal(err)
	}
	tt.Type("not")
	tt.Frame()
	for _, want := range []string{"NOT IN", "NOT LIKE"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %q", want, tt.Texts())
		}
	}

	// A word shows with the phrase it belongs to.
	tab.Table.Where.Set("")
	tt.Frame()
	if err := tt.Click(locales.TableFilterWhere()); err != nil {
		t.Fatal(err)
	}
	tt.Type("in")
	tt.Frame()
	for _, want := range []string{"IN", "NOT IN"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q for in: %q", want, tt.Texts())
		}
	}

	// A complete word alone leaves no list: Enter runs the filter.
	tab.Table.Where.Set("")
	tt.Frame()
	if err := tt.Click(locales.TableFilterWhere()); err != nil {
		t.Fatal(err)
	}
	tt.Type("and")
	tt.Frame()
	if tt.HasText("AND") {
		t.Fatalf("a complete word still suggested: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if meta.lastBrowse.load().Where == "and" {
			break
		}
	}
	if call := meta.lastBrowse.load(); call.Where != "and" {
		t.Fatalf("Enter did not run the filter: %q", call.Where)
	}
}

func TestCellNullEditing(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "num", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "note", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), int64(5), "hi"}, {int64(2), nil, nil}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tst := tab.Table

	num := tst.CellFor(0, 2, int64(5), browse.Columns[1])
	tbl.BeginCellEdit(a, tst, num)
	if got := tst.EditDraft.Peek(); got != "5" {
		t.Fatalf("numeric seed = %q", got)
	}
	tst.EditDraft.Set("")
	tbl.CommitTableCell(a, tst, num)
	if !num.Null.Peek() || num.Text.Peek() != "NULL" {
		t.Fatalf("empty number = null=%v text=%q", num.Null.Peek(), num.Text.Peek())
	}
	changes := tst.PendingChanges()
	if len(changes) != 1 || changes[0].Value != nil {
		t.Fatalf("changes = %+v", changes)
	}

	note := tst.CellFor(0, 3, "hi", browse.Columns[2])
	tbl.BeginCellEdit(a, tst, note)
	tst.EditDraft.Set("")
	tbl.CommitTableCell(a, tst, note)
	if note.Null.Peek() || note.Text.Peek() != "" {
		t.Fatalf("empty text = null=%v text=%q", note.Null.Peek(), note.Text.Peek())
	}

	nullCell := tst.CellFor(1, 2, nil, browse.Columns[1])
	tbl.BeginCellEdit(a, tst, nullCell)
	if got := tst.EditDraft.Peek(); got != "" {
		t.Fatalf("NULL seed = %q, want empty", got)
	}
	tbl.CommitTableCell(a, tst, nullCell)
	for _, ch := range tst.PendingChanges() {
		if ch.Row == 1 {
			t.Fatalf("committing an untouched NULL queued %+v", ch)
		}
	}
}

func TestSetCellNullSkipsPrimaryKey(t *testing.T) {
	a, _, table := tableCopyApp(t)
	br := table.Browse.Peek()
	id := table.CellFor(0, 1, br.Rows[0][0], br.Columns[0])
	tbl.SetCellNull(a, table, id)
	if id.Null.Peek() {
		t.Fatal("a primary key cell was staged as NULL")
	}
	name := table.CellFor(0, 2, br.Rows[0][1], br.Columns[1])
	tbl.SetCellNull(a, table, name)
	if !name.Null.Peek() {
		t.Fatal("a regular cell was not staged as NULL")
	}
}

func TestTablePageJump(t *testing.T) {
	a, tt, table := tableCopyApp(t)
	table.Total.Set(500)
	tt.Frame()
	if err := tt.Focus(locales.TablePageLabel()); err != nil {
		t.Fatal(err)
	}
	table.PageText.Set("3")
	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(2 * time.Second)
	meta := a.Deps.Metadata.(*fakeMetadata)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if table.Page.Peek() == 3 && meta.lastBrowse.load().Offset == 400 {
			return
		}
	}
	t.Fatalf("page=%d offset=%d", table.Page.Peek(), meta.lastBrowse.load().Offset)
}

// The page field keeps the pager's compact size instead of the input's default
// minimums, which made it stick out of the footer bar.
func TestTableFooterPagerFitsTheBar(t *testing.T) {
	_, _, tt, _ := loadTableFor(t, editableBrowse())
	tt.Frame()
	prev, ok := tt.AccessByRole(ui.RoleButton, locales.ResultFooterPrevPage())
	if !ok {
		t.Fatal("no previous page button")
	}
	page, ok := tt.AccessByRole(ui.RoleTextField, locales.TablePageLabel())
	if !ok {
		t.Fatal("no page field")
	}
	if page.Bounds.W > 34 || page.Bounds.H > prev.Bounds.H {
		t.Fatalf("page field %v is larger than the 18px pager buttons", page.Bounds)
	}
	if page.Bounds.Y < prev.Bounds.Y || page.Bounds.Y+page.Bounds.H > prev.Bounds.Y+prev.Bounds.H {
		t.Fatalf("page field %v sticks out of the pager row %v", page.Bounds, prev.Bounds)
	}
	size, ok := tt.AccessByRole(ui.RolePopUpButton, "200")
	if !ok {
		t.Fatal("no page-size select")
	}
	if size.Bounds.W < 80 {
		t.Fatalf("page-size select is %v wide, want at least 80", size.Bounds)
	}
}

func TestTableFooterShowsTheSQLAndCopiesIt(t *testing.T) {
	browse := editableBrowse()
	browse.SQL = "SELECT id, name FROM `db`.`t` LIMIT 200 OFFSET 0"
	_, _, tt, _ := loadTableFor(t, browse)
	tt.Frame()

	sql, ok := tt.Find(browse.SQL)
	if !ok {
		t.Fatalf("the footer does not show the SQL: %q", tt.Texts())
	}
	bob, ok := tt.Find("Bob")
	if !ok {
		t.Fatalf("no rows: %q", tt.Texts())
	}
	if sql.Y <= bob.Y {
		t.Fatalf("the SQL %v is not in the footer below the rows %v", sql, bob)
	}
	size, ok := tt.Find("200")
	if !ok {
		t.Fatalf("no page size: %q", tt.Texts())
	}
	if sql.X >= size.X {
		t.Fatalf("the page size %v should follow the SQL %v", size, sql)
	}

	if err := tt.Click(locales.CommonCopy()); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != browse.SQL {
		t.Fatalf("clipboard = %q, want the SQL", got)
	}
}

// A multi-line browse statement reads whole in the footer's one-line preview;
// Copy keeps the statement as written.
func TestTableFooterFoldsMultilineSQLPreview(t *testing.T) {
	browse := editableBrowse()
	browse.SQL = "SELECT id,\n  name\nFROM `db`.`t`"
	_, _, tt, _ := loadTableFor(t, browse)
	tt.Frame()
	if !tt.HasText("SELECT id, name FROM `db`.`t`") {
		t.Fatalf("the footer cut the multi-line SQL at its first line: %q", tt.Texts())
	}
	if err := tt.Click(locales.CommonCopy()); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != browse.SQL {
		t.Fatalf("clipboard = %q, want the statement as written", got)
	}
}

func TestTableFooterShowsTheLastSavedDML(t *testing.T) {
	a, edit, tt, tab := loadTableFor(t, editableBrowse())
	tst := tab.Table
	editCell(t, a, tst, 0, 2, "Ada Lovelace")
	tbl.SaveTableChanges(a, tst)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes.snapshot()) > 0 && !tst.Applying.Peek() && !tst.Loading.Peek() && tst.Dml.Peek() != "" {
			break
		}
	}
	tt.Frame()
	if !tt.HasText(edit.result.SQL) {
		t.Fatalf("the footer does not show the saved SQL %q: %q", edit.result.SQL, tt.Texts())
	}
	if !tt.HasText("UPDATE") {
		t.Fatalf("the saved SQL has no statement tag: %q", tt.Texts())
	}
	if err := tt.Click(locales.CommonCopy()); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != edit.result.SQL {
		t.Fatalf("clipboard = %q, want the saved SQL", got)
	}
}

func TestPasteTableCells(t *testing.T) {
	a, _, table := tableCopyApp(t)
	table.Picked.Replace(0)
	table.Block.Set(ui.ColumnRange{Cursor: "c1", Anchor: "c1"})
	tbl.PasteTableText(a, table, "A\tB\nC\tD")
	br := table.Browse.Peek()
	for _, tc := range []struct {
		row, col int
		want     string
	}{{0, 1, "A"}, {0, 2, "B"}, {1, 1, "C"}, {1, 2, "D"}} {
		cell := table.CellFor(tc.row, tc.col+1, br.Rows[tc.row][tc.col], br.Columns[tc.col])
		if cell.Text.Peek() != tc.want {
			t.Fatalf("cell %d:%d = %q, want %q", tc.row, tc.col, cell.Text.Peek(), tc.want)
		}
	}
	if got := len(table.PendingChanges()); got != 4 {
		t.Fatalf("pending changes = %d", got)
	}
}

func TestLongTextUsesEditorDialog(t *testing.T) {
	a, tt, table := tableCopyApp(t)
	br := table.Browse.Peek()
	cell := table.CellFor(0, 3, "x", br.Columns[2])
	core.OpenCellEdit(a, table, cell)
	tt.Frame()
	if !tt.HasText(locales.TableEditValue()) || !tt.HasText("note") {
		t.Fatalf("missing long-value editor: %q", tt.Texts())
	}
}

func TestMultilineValuePreviewsAndEditDialog(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "note", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "hello\nworld"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)

	if !tt.HasText("hello↵world") {
		t.Fatalf("the grid shows %q, want the one-line preview", tt.Texts())
	}
	tst := tab.Table
	cell := tst.CellFor(0, 2, "hello\nworld", browse.Columns[1])
	tbl.BeginCellEdit(a, tst, cell)
	if tst.EditKey.Peek() != "" {
		t.Fatal("a multi-line value must not open the one-line editor")
	}
	if a.CellEdit.Peek() == nil {
		t.Fatal("a multi-line value should open the value dialog")
	}
	tt.Frame()
	found := false
	for _, n := range tt.AccessAll() {
		if n.Multiline && n.Value == "hello\nworld" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the dialog does not show the whole value: %+v", tt.AccessAll())
	}
	if cell.Dirty() {
		t.Fatal("the whole value seeded as the cell's text must not read as an edit")
	}
}

func TestTableDDLPanel(t *testing.T) {
	browse := services.BrowseResult{
		Columns:      []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt}},
		Rows:         [][]any{{int64(1)}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	meta.summary = services.TableSummary{Columns: browse.Columns}
	meta.ddl = "CREATE TABLE `t` (`id` int NOT NULL)"
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tbl.EnsureStructure(a, tab.Table)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.Table.StructLoaded.Peek() {
			break
		}
	}
	tab.Table.DDLOpen.Set(true)
	tt.Frame()
	if !hasReadOnlyText(tt, "CREATE TABLE `t` (`id` int NOT NULL)") {
		t.Fatalf("DDL panel missing: %q", tt.Texts())
	}
}

func TestTableClearFilterFields(t *testing.T) {
	browse := services.BrowseResult{
		Columns:      []dbdriver.ColumnMeta{{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt}},
		Rows:         [][]any{{int64(1)}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, meta, _ := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tab.Table.Where.Set("id = 1")
	tab.Table.OrderBy.Set("id DESC")
	tt.Frame()
	if err := tt.Click(locales.TableClearWhere()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.Table.Where.Peek() == "" && meta.lastBrowse.load().Where == "" && !tab.Table.Loading.Peek() {
			return
		}
	}
	t.Fatalf("where=%q seen=%q", tab.Table.Where.Peek(), meta.lastBrowse.load().Where)
}

func TestTableColumnsDrawerRenders(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.ColumnsOpen.Set(true)
	tt.Frame()
	for _, want := range []string{locales.TableColumns(), "Filter columns", "id", "name", "PK"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in column panel: %q", want, tt.Texts())
		}
	}
	if tt.HasText(locales.TableNoColumnsMatch()) {
		t.Fatal("the empty state showed while columns match")
	}
	// The drawer's title bar is as high as the grid's header, so its list
	// starts on the same line as the grid's first row.
	gridRow, ok := tt.AccessByRole(ui.RoleRow, "1 1 Ada x")
	if !ok {
		t.Fatalf("no grid row in %+v", tt.AccessAll())
	}
	drawerRow, ok := tt.AccessByRole(ui.RoleListItem, "id")
	if !ok {
		t.Fatalf("no drawer row in %+v", tt.AccessAll())
	}
	if gridRow.Bounds.Y != drawerRow.Bounds.Y {
		t.Fatalf("drawer rows start at %.1f, grid rows at %.1f", drawerRow.Bounds.Y, gridRow.Bounds.Y)
	}
	table.ColSearch.Set("note")
	if got := table.FilteredColumnOrder(); len(got) != 1 || got[0] != 2 {
		t.Fatalf("filtered columns = %+v", got)
	}
}

func TestTableColumnsDrawerTogglesVisibility(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.ColumnsOpen.Set(true)
	tt.Frame()
	if err := tt.Click(locales.TableHideColumnNamed("name")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(table.Hidden.Peek(), "c1") {
		t.Fatalf("clicking the eye did not hide the column: %+v", table.Hidden.Peek())
	}
	if err := tt.Click(locales.TableColumnVisibility("name")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if slices.Contains(table.Hidden.Peek(), "c1") {
		t.Fatalf("clicking the eye again did not show the column: %+v", table.Hidden.Peek())
	}
}

func TestTableColumnsFilterMatchesComments(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.Structure.Set(&services.TableSummary{Columns: []dbdriver.ColumnMeta{
		{Name: "id", NativeType: "INT", Comment: "primary key"},
		{Name: "name", NativeType: "VARCHAR", Comment: "user full name"},
		{Name: "note", NativeType: "TEXT"},
	}})
	table.ColumnsOpen.Set(true)
	tt.Frame()
	heights := map[string]float32{}
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleListItem && (n.Name == "id" || n.Name == "note") && n.Bounds.H > 0 {
			heights[n.Name] = n.Bounds.H
		}
	}
	if heights["id"] == 0 || heights["id"] != heights["note"] {
		t.Fatalf("rows with and without a comment differ in height: %+v", heights)
	}
	table.ColSearch.Set("full name")
	tt.Frame()
	if got := table.FilteredColumnOrder(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("comment filter = %+v", got)
	}
	table.ColSearch.Set("nothing like it")
	tt.Frame()
	if !tt.HasText(locales.TableNoColumnsMatch()) {
		t.Fatalf("missing the empty state: %q", tt.Texts())
	}
}

func TestTableColumnsDrawerLocatesAndScrolls(t *testing.T) {
	cols := make([]dbdriver.ColumnMeta, 20)
	rows := make([][]any, 3)
	for i := range cols {
		cols[i] = dbdriver.ColumnMeta{Name: "field" + string(rune('A'+i)), NativeType: "VARCHAR",
			LogicalType: dbdriver.TypeString}
	}
	for r := range rows {
		rows[r] = make([]any, len(cols))
		for c := range rows[r] {
			rows[r][c] = "v"
		}
	}
	a, _, _ := tableApp(t, services.BrowseResult{
		Columns: cols, Rows: rows, PrimaryKey: []string{"fieldA"}, HasUniqueKey: true,
	})
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tab.Table.ColumnsOpen.Set(true)
	tt.Frame()
	before, ok := tt.Find("fieldJ")
	if !ok {
		t.Fatal("the far column's header did not show")
	}
	var row ui.Rect
	found := false
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleListItem && n.Name == "fieldJ" && n.Bounds.X > 800 && n.Bounds.W > 0 {
			row, found = n.Bounds, true
		}
	}
	if !found {
		t.Fatal("the drawer's row for the last field did not show")
	}
	tt.ClickAt(ui.Point{X: row.X + row.W/2, Y: row.Y + row.H/2})
	tt.Frame()
	after, ok := tt.Find("fieldJ")
	if !ok {
		t.Fatal("the far column's header went missing")
	}
	if tab.Table.ColPick.Peek() != "c9" {
		t.Fatalf("locating a field chose %q, want c9", tab.Table.ColPick.Peek())
	}
	if after.X >= before.X {
		t.Fatalf("the column did not scroll sideways: before %+v after %+v", before, after)
	}
}

func TestTableColumnsAndDdlPanelsAreExclusive(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.ColumnsOpen.Set(true)
	tt.Frame()
	if err := tt.Click(locales.StructureDdl()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if table.ColumnsOpen.Peek() || !table.DDLOpen.Peek() {
		t.Fatalf("DDL open = %v, columns open = %v", table.DDLOpen.Peek(), table.ColumnsOpen.Peek())
	}
	if err := tt.Click(locales.TableColumns()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !table.ColumnsOpen.Peek() || table.DDLOpen.Peek() {
		t.Fatalf("DDL open = %v, columns open = %v", table.DDLOpen.Peek(), table.ColumnsOpen.Peek())
	}
	if err := tt.Click(locales.TableCloseColumns()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if table.ColumnsOpen.Peek() {
		t.Fatal("the drawer stayed open after its close button")
	}
}

func TestTabMovesToTheNextEditableCell(t *testing.T) {
	a, _, table := tableCopyApp(t)
	br := table.Browse.Peek()
	first := table.CellFor(0, 1, br.Rows[0][0], br.Columns[0])
	tbl.BeginCellEdit(a, table, first)
	table.EditDraft.Set("11")
	tbl.CommitTableCell(a, table, first)
	tbl.MoveTableCell(a, table, first, false)
	secondKey := tbl.CellKey(0, 2)
	if table.EditKey.Peek() != secondKey {
		t.Fatalf("edit key = %q, want %q", table.EditKey.Peek(), secondKey)
	}
	if !table.Picked.PeekHas(0) {
		t.Fatal("the row of the new cell is not selected")
	}
	second := table.Cells[secondKey]
	tbl.MoveTableCell(a, table, second, true)
	if table.EditKey.Peek() != tbl.CellKey(0, 1) {
		t.Fatalf("back edit key = %q", table.EditKey.Peek())
	}
}

func TestTablesOverviewDDLPanel(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.tables = map[string][]dbdriver.TableInfo{
		scopeKey("db", ""): {{Name: "users"}},
	}
	meta.ddl = "CREATE TABLE `users` (`id` int NOT NULL)"
	selectConn(a, "1")
	tt := tester(a)
	tab := dbtables.OpenTablesTab(a, &core.TreeNode{Kind: core.TreeDatabase, Db: "db"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.Tables.Loading.Peek() && len(tab.Tables.Rows.Peek()) == 1 {
			break
		}
	}
	tt.Frame()
	filterShown := false
	for _, a := range tt.AccessAll() {
		if a.Placeholder == locales.TablesFilter() {
			filterShown = true
			break
		}
	}
	if !filterShown {
		t.Fatalf("table filter missing: %q", tt.Texts())
	}
	tab.Tables.Chosen.Set("users")
	tt.Frame()
	if err := tt.Click("DDL"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tab.Tables.Ddl.Peek() != "" {
			break
		}
	}
	tt.Frame()
	if !tab.Tables.DDLOpen.Peek() || !hasReadOnlyText(tt, "CREATE TABLE `users` (`id` int NOT NULL)") {
		t.Fatalf("DDL panel missing: open=%v texts=%q", tab.Tables.DDLOpen.Peek(), tt.Texts())
	}
}

// The overview's toolbar leads with the scope and table count, then icon
// actions that keep their names for accessibility.
func TestTablesOverviewToolbar(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.tables = map[string][]dbdriver.TableInfo{
		scopeKey("db", ""): {{Name: "users"}},
	}
	selectConn(a, "1")
	tt := tester(a)
	tab := dbtables.OpenTablesTab(a, &core.TreeNode{Kind: core.TreeDatabase, Db: "db"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.Tables.Loading.Peek() && len(tab.Tables.Rows.Peek()) == 1 {
			break
		}
	}
	tt.Frame()
	if got := tab.Tables.Scope.Peek(); got != "db" {
		t.Fatalf("toolbar scope = %q", got)
	}
	for _, name := range []string{
		locales.TablesNewTable(), locales.StructureEdit(),
		locales.TableRename(), locales.StructureDdl(),
	} {
		if !hasAccessName(tt, name) {
			t.Fatalf("toolbar action %q missing: %+v", name, tt.AccessAll())
		}
	}
}

// The overview's filter is a field of its own: its text stops where the clear
// button begins, so a long value runs under neither the magnifier nor the
// clear button.
func TestTablesFilterTextStopsBeforeIcons(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.tables = map[string][]dbdriver.TableInfo{
		scopeKey("db", ""): {{Name: "users", Rows: 10}},
	}
	selectConn(a, "1")
	tt := tester(a)
	tab := dbtables.OpenTablesTab(a, &core.TreeNode{Kind: core.TreeDatabase, Db: "db"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.Tables.Loading.Peek() && tab.Tables.Rows.Peek() != nil {
			break
		}
	}
	tab.Tables.Filter.Set("a-very-long-filter-value-that-overflows-the-field")
	tt.Frame()
	var input, clear *ui.AccessInfo
	for _, n := range tt.AccessAll() {
		n := n
		if n.Placeholder == locales.TablesFilter() {
			input = &n
		}
		if n.Name == locales.TableFilterClear() {
			clear = &n
		}
	}
	if input == nil || clear == nil {
		t.Fatalf("filter input or clear button missing: %+v", tt.AccessAll())
	}
	if input.Bounds.X+input.Bounds.W > clear.Bounds.X {
		t.Fatalf("the filter text runs under an icon: input %+v clear %+v", input.Bounds, clear.Bounds)
	}
}

// The overview chooses tables through the grid's own selection, as the data
// tab does, so its stripes, chosen rows and cell look come from the same
// grid: a click chooses the row the toolbar and the DDL panel act on.
func TestTablesOverviewRowSelection(t *testing.T) {
	a, _, _ := tableApp(t, services.BrowseResult{})
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.tables = map[string][]dbdriver.TableInfo{
		scopeKey("db", ""): {{Name: "users"}, {Name: "orders"}},
	}
	selectConn(a, "1")
	tt := tester(a)
	tab := dbtables.OpenTablesTab(a, &core.TreeNode{Kind: core.TreeDatabase, Db: "db"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !tab.Tables.Loading.Peek() && len(tab.Tables.Rows.Peek()) == 2 {
			break
		}
	}
	tt.Frame()
	rect, ok := tt.Find("orders")
	if !ok {
		t.Fatalf("orders row missing: %q", tt.Texts())
	}
	tt.ClickAt(rect.Center())
	tt.Frame()
	if !tab.Tables.Picked.Has("orders") || tab.Tables.Chosen.Peek() != "orders" {
		t.Fatalf("click chose picked=%v chosen=%q", tab.Tables.Picked.Keys(), tab.Tables.Chosen.Peek())
	}
	if !tt.HasText(locales.StructureDdl()) {
		t.Fatalf("toolbar actions missing: %q", tt.Texts())
	}

	tab.Tables.Filter.Set("user")
	tt.Frame()
	if tab.Tables.Picked.Has("orders") || tab.Tables.Chosen.Peek() != "" {
		t.Fatalf("filter kept hidden row: picked=%v chosen=%q",
			tab.Tables.Picked.Keys(), tab.Tables.Chosen.Peek())
	}
}
