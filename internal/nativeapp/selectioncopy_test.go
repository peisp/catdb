package nativeapp

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
)

func tableCopyApp(t *testing.T) (*App, *ui.Tester, *tableState) {
	t.Helper()
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
			{Name: "note", NativeType: "TEXT", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "Ada", "x"}, {int64(2), "Bob", "y"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, _ := tableApp(t, browse)
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)
	waitTableDialect(t, tt, tab.table)
	tt.Frame()
	return a, tt, tab.table
}

// waitTableDialect waits for the table's driver dialect, which Copy as INSERT
// and UPDATE need.
func waitTableDialect(t *testing.T, tt *ui.Tester, table *tableState) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if table.dialect != nil {
			return
		}
	}
	t.Fatal("the table's dialect did not load")
}

// waitTableRowKeys waits for the unique key Copy as UPDATE matches rows by
// when the table has no primary key.
func waitTableRowKeys(t *testing.T, tt *ui.Tester, table *tableState) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(table.rowKeys) > 0 {
			return
		}
	}
	t.Fatal("the table's row key did not load")
}

func TestTableRowHeaderContextMenu(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatalf("no row: %q", tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: 240, Y: rect.Y + rect.H/2})
	tt.Frame()

	if got := table.picked.PeekKeys(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("the right-click chose %v rows, want [0]", got)
	}
	if !table.block.Peek().All {
		t.Fatalf("the row header chose block %+v, want every column", table.block.Peek())
	}
	menu := tt.Menu()
	for _, want := range []string{
		bridge.Tr("table.copyRow"),
		bridge.Tr("table.copyRowsColumns"),
		bridge.Tr("table.deleteRow"),
	} {
		if !slices.Contains(menu, want) {
			t.Fatalf("row menu %q lacks %q", menu, want)
		}
	}
	if err := tt.ChooseMenuItem(bridge.Tr("table.copyRow")); err != nil {
		t.Fatal(err)
	}
}

func TestTableRowHeaderKeepsChosenRows(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.picked.Replace(0, 1)
	table.block.Set(ui.ColumnRange{All: true})
	tt.Frame()

	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no row")
	}
	tt.RightClickAt(ui.Point{X: 240, Y: rect.Y + rect.H/2})
	tt.Frame()
	if got := table.picked.PeekKeys(); len(got) != 2 {
		t.Fatalf("the right-click collapsed the chosen rows to %v", got)
	}
}

func TestTableRowHeaderShiftExtendsRows(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	ada, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no Ada row")
	}
	bob, ok := tt.Find("Bob")
	if !ok {
		t.Fatal("no Bob row")
	}
	tt.ClickAt(ui.Point{X: 240, Y: ada.Y + ada.H/2})
	tt.Frame()
	tt.HoldModifiers(ui.Shift)
	tt.ClickAt(ui.Point{X: 240, Y: bob.Y + bob.H/2})
	tt.HoldModifiers(0)
	tt.Frame()

	if got := table.picked.PeekKeys(); len(got) != 2 {
		t.Fatalf("Shift-click chose %v rows, want both", got)
	}
	if got, want := table.selectionText(), "1\tAda\tx\n2\tBob\ty"; got != want {
		t.Fatalf("rows copy = %q, want %q", got, want)
	}
}

func TestTableRowNumberHeaderMenuChoosesEveryRow(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	if err := tt.RightClick("#"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(table.picked.PeekKeys()); got != 2 {
		t.Fatalf("the row-number header chose %d rows, want 2", got)
	}
	if !table.block.Peek().All {
		t.Fatalf("the row-number header chose block %+v, want every column", table.block.Peek())
	}
	if !slices.Contains(tt.Menu(), tr("table.copyRowsN", "n", "2")) {
		t.Fatalf("row-number menu %q lacks the rows copy", tt.Menu())
	}
}

func TestTableCellRightClickChoosesItsCell(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.tableEl.SelectColumns("c0", "c0")
	tt.Frame()

	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no Ada cell")
	}
	tt.RightClickAt(rect.Center())
	tt.Frame()
	if got := table.picked.PeekKeys(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("the right-click chose %v, want [0]", got)
	}
	if got := table.block.Peek().Cursor; got != "c1" {
		t.Fatalf("the right-click left the block on %q, want c1", got)
	}
	if !slices.Contains(tt.Menu(), bridge.Tr("common.copy")) {
		t.Fatalf("cell menu %q lacks Copy", tt.Menu())
	}
}

func TestTableHeaderRightClickPicksColumn(t *testing.T) {
	a, tt, table := tableCopyApp(t)
	if err := tt.RightClick("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := table.colPick.Peek(); got != "c1" {
		t.Fatalf("right-click picked %q, want c1", got)
	}
	if got := table.picked.Len(); got != 0 {
		t.Fatalf("the header chose %d rows, want none", got)
	}
	if !slices.Contains(tt.Menu(), bridge.Tr("table.copyColumnValues")) {
		t.Fatalf("header menu %q lacks the column values", tt.Menu())
	}
	if err := tt.ChooseMenuItem(bridge.Tr("table.copyColumnValues")); err != nil {
		t.Fatal(err)
	}
	if got := table.copySelectionLabel(); got != bridge.Tr("table.copyColumn") {
		t.Fatalf("copy button = %q, want the column", got)
	}

	// Hiding the column picked drops the pick with it.
	a.toggleTableColumn(table, "c1")
	tt.Frame()
	if got := table.colPick.Peek(); got != "" {
		t.Fatalf("hiding the column left %q picked", got)
	}
}

func TestTableCopyReadsPendingAndShownColumns(t *testing.T) {
	a, tt, table := tableCopyApp(t)
	a.toggleTableColumn(table, "c2")
	tt.Frame()

	cell := table.cellFor(0, 2, "Ada", dbdriver.ColumnMeta{Name: "name", LogicalType: dbdriver.TypeString})
	cell.text.Set("Ada Lovelace")
	tt.Frame()

	if got, want := table.rowSelectionText(0, false), "1\tAda Lovelace"; got != want {
		t.Fatalf("row copy = %q, want %q", got, want)
	}
	if got, want := table.rowSelectionText(0, true), "id\tname\n1\tAda Lovelace"; got != want {
		t.Fatalf("row copy with names = %q, want %q", got, want)
	}
	if got, want := table.columnText(1, false), "Ada Lovelace\nBob"; got != want {
		t.Fatalf("column copy = %q, want %q", got, want)
	}

	table.tableEl.SelectColumns("c0", "c0")
	tt.Frame()
	if got, want := table.selectionTextWithHeader(true), "id\n1\n2"; got != want {
		t.Fatalf("block copy with names = %q, want %q", got, want)
	}
	table.tableEl.SelectColumns("c0", "c1")
	tt.Frame()
	if got, want := table.selectionText(), "1\tAda Lovelace\n2\tBob"; got != want {
		t.Fatalf("block copy = %q, want %q", got, want)
	}
	if got := table.copySelectionLabel(); got != bridge.Tr("table.copySelection") {
		t.Fatalf("copy button = %q, want the selection", got)
	}

	// Every row chosen by the row numbers copies whole rows, names first or
	// not.
	table.picked.Replace(0, 1)
	table.block.Set(ui.ColumnRange{All: true})
	tt.Frame()
	if got, want := table.selectionTextWithHeader(true), "id\tname\n1\tAda Lovelace\n2\tBob"; got != want {
		t.Fatalf("rows copy with names = %q, want %q", got, want)
	}
	if got := table.copySelectionLabel(); got != tr("table.copyRowsN", "n", "2") {
		t.Fatalf("copy button = %q, want the rows", got)
	}

	// A row copied follows the order the columns are shown in.
	table.layout.Set(ui.TableLayout{Order: []string{"c1", "c0"}})
	tt.Frame()
	if got, want := table.rowSelectionText(0, false), "Ada Lovelace\t1"; got != want {
		t.Fatalf("row copy after a column move = %q, want %q", got, want)
	}
}

func TestTableCopyButtonNamesTheSelection(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no Ada cell")
	}
	tt.ClickAt(rect.Center())
	tt.Frame()
	if !tt.HasText(bridge.Tr("table.copySelection")) {
		t.Fatalf("no selection copy button: %q", tt.Texts())
	}

	tt.ClickAt(ui.Point{X: 240, Y: rect.Y + rect.H/2})
	tt.Frame()
	if !tt.HasText(tr("table.copyRowsN", "n", "1")) {
		t.Fatalf("no rows copy button: %q", tt.Texts())
	}

	if err := tt.Click("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := table.colPick.Peek(); got != "c1" {
		t.Fatalf("the header picked %q, want c1", got)
	}
	if !tt.HasText(bridge.Tr("table.copyColumn")) {
		t.Fatalf("no column copy button: %q", tt.Texts())
	}
}

func TestTableCopyKeepsWholeValues(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "note", NativeType: "TEXT", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), "first line\nsecond line"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, _, _ := tableApp(t, browse)
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newTableTab("1", "db", "", "t", false)
	waitTable(t, tt, tab.table)
	tt.Frame()

	tab.table.picked.Replace(0)
	tab.table.block.Set(ui.ColumnRange{Cursor: "c1", Anchor: "c1"})
	tt.Frame()
	if got, want := tab.table.selectionText(), "first line\nsecond line"; got != want {
		t.Fatalf("cell copy = %q, want %q", got, want)
	}
}

func TestResultCopyFollowsDisplayedOrder(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	a.applyRunResult(tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "name", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(3), "Zoe"}, {int64(1), "Ada"}, {int64(2), "Bob"}},
		RowsTotal: 3, Done: true, IsResultSet: true,
	})
	tab.status.Set(int(queryDone))
	tt := ui.NewTester(a.view, 1200, 760)
	tt.Frame()

	tab.sort.Set(ui.SortOrder{Column: "c1"})
	tt.Frame()
	tab.resultTable.SelectColumns("c0", "c1")
	tt.Frame()
	if got, want := tab.resultSelectionText(), "1\tAda\n2\tBob\n3\tZoe"; got != want {
		t.Fatalf("block copy = %q, want the shown order %q", got, want)
	}
	if got, want := tab.resultRowsText(0, false), "3\tZoe"; got != want {
		t.Fatalf("row copy = %q, want %q", got, want)
	}
	if got, want := tab.resultColumnText(1, false), "Ada\nBob\nZoe"; got != want {
		t.Fatalf("column copy = %q, want %q", got, want)
	}

	if err := tt.RightClick("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tab.colPick.Peek(); got != "c1" {
		t.Fatalf("right-click picked %q, want c1", got)
	}
	if !slices.Contains(tt.Menu(), bridge.Tr("table.copyColumnValues")) {
		t.Fatalf("header menu %q lacks the column values", tt.Menu())
	}

	if err := tt.RightClick("#"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(tab.picked.PeekKeys()); got != 3 {
		t.Fatalf("the row-number header chose %d rows, want 3", got)
	}
	if !slices.Contains(tt.Menu(), tr("table.copyRowsN", "n", "3")) {
		t.Fatalf("row-number menu %q lacks the rows copy", tt.Menu())
	}
}
