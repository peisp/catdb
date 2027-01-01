package nativeapp

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/services"
	"catdb/locales"
)

func tableCopyApp(t *testing.T) (*core.App, *ui.Tester, *wtab.TableState) {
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
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	waitTableDialect(t, tt, tab.Table)
	tt.Frame()
	return a, tt, tab.Table
}

// waitTableDialect waits for the table's driver dialect, which Copy as INSERT
// and UPDATE need.
func waitTableDialect(t *testing.T, tt *ui.Tester, table *wtab.TableState) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if table.Dialect != nil {
			return
		}
	}
	t.Fatal("the table's dialect did not load")
}

// waitTableRowKeys waits for the unique key Copy as UPDATE matches rows by
// when the table has no primary key.
func waitTableRowKeys(t *testing.T, tt *ui.Tester, table *wtab.TableState) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(table.RowKeys) > 0 {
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

	if got := table.Picked.PeekKeys(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("the right-click chose %v rows, want [0]", got)
	}
	if !table.Block.Peek().All {
		t.Fatalf("the row header chose block %+v, want every column", table.Block.Peek())
	}
	menu := tt.Menu()
	for _, want := range []string{
		locales.TableCopyRow(),
		locales.TableCopyRowsColumns(),
		locales.TableDeleteRow(),
	} {
		if !slices.Contains(menu, want) {
			t.Fatalf("row menu %q lacks %q", menu, want)
		}
	}
	if err := tt.ChooseMenuItem(locales.TableCopyRow()); err != nil {
		t.Fatal(err)
	}
}

func TestTableRowHeaderKeepsChosenRows(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.Picked.Replace(0, 1)
	table.Block.Set(ui.ColumnRange{All: true})
	tt.Frame()

	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no row")
	}
	tt.RightClickAt(ui.Point{X: 240, Y: rect.Y + rect.H/2})
	tt.Frame()
	if got := table.Picked.PeekKeys(); len(got) != 2 {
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

	if got := table.Picked.PeekKeys(); len(got) != 2 {
		t.Fatalf("Shift-click chose %v rows, want both", got)
	}
	if got, want := table.SelectionText(), "1\tAda\tx\n2\tBob\ty"; got != want {
		t.Fatalf("rows copy = %q, want %q", got, want)
	}
}

func TestTableRowNumberHeaderMenuChoosesEveryRow(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	if err := tt.RightClick("#"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(table.Picked.PeekKeys()); got != 2 {
		t.Fatalf("the row-number header chose %d rows, want 2", got)
	}
	if !table.Block.Peek().All {
		t.Fatalf("the row-number header chose block %+v, want every column", table.Block.Peek())
	}
	if !slices.Contains(tt.Menu(), locales.TableCopyRowsN("2")) {
		t.Fatalf("row-number menu %q lacks the rows copy", tt.Menu())
	}
}

func TestTableCellRightClickChoosesItsCell(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	table.TableEl.SelectColumns("c0", "c0")
	tt.Frame()

	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no Ada cell")
	}
	tt.RightClickAt(rect.Center())
	tt.Frame()
	if got := table.Picked.PeekKeys(); len(got) != 1 || got[0] != 0 {
		t.Fatalf("the right-click chose %v, want [0]", got)
	}
	if got := table.Block.Peek().Cursor; got != "c1" {
		t.Fatalf("the right-click left the block on %q, want c1", got)
	}
	if !slices.Contains(tt.Menu(), locales.CommonCopy()) {
		t.Fatalf("cell menu %q lacks Copy", tt.Menu())
	}
	if err := tt.ChooseMenuItem(locales.CommonCopy()); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "Ada" {
		t.Fatalf("cell menu clipboard = %q, want Ada", got)
	}
}

func TestTableHeaderRightClickPicksColumn(t *testing.T) {
	a, tt, table := tableCopyApp(t)
	if err := tt.RightClick("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := table.ColPick.Peek(); got != "c1" {
		t.Fatalf("right-click picked %q, want c1", got)
	}
	if got := table.Picked.Len(); got != 0 {
		t.Fatalf("the header chose %d rows, want none", got)
	}
	if !slices.Contains(tt.Menu(), locales.TableCopyColumnValues()) {
		t.Fatalf("header menu %q lacks the column values", tt.Menu())
	}
	if err := tt.ChooseMenuItem(locales.TableCopyColumnValues()); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != "Ada\nBob" {
		t.Fatalf("column copy clipboard = %q, want Ada\\nBob", got)
	}

	// Hiding the column picked drops the pick with it.
	tbl.ToggleTableColumn(a, table, "c1")
	tt.Frame()
	if got := table.ColPick.Peek(); got != "" {
		t.Fatalf("hiding the column left %q picked", got)
	}
}

func TestTableCopyReadsPendingAndShownColumns(t *testing.T) {
	a, tt, table := tableCopyApp(t)
	tbl.ToggleTableColumn(a, table, "c2")
	tt.Frame()

	cell := table.CellFor(0, 2, "Ada", dbdriver.ColumnMeta{Name: "name", LogicalType: dbdriver.TypeString})
	cell.Text.Set("Ada Lovelace")
	tt.Frame()

	if got, want := table.RowSelectionText(0, false), "1\tAda Lovelace"; got != want {
		t.Fatalf("row copy = %q, want %q", got, want)
	}
	if got, want := table.RowSelectionText(0, true), "id\tname\n1\tAda Lovelace"; got != want {
		t.Fatalf("row copy with names = %q, want %q", got, want)
	}
	if got, want := table.ColumnText(1, false), "Ada Lovelace\nBob"; got != want {
		t.Fatalf("column copy = %q, want %q", got, want)
	}

	table.TableEl.SelectColumns("c0", "c0")
	tt.Frame()
	if got, want := table.SelectionTextWithHeader(true), "id\n1\n2"; got != want {
		t.Fatalf("block copy with names = %q, want %q", got, want)
	}
	table.TableEl.SelectColumns("c0", "c1")
	tt.Frame()
	if got, want := table.SelectionText(), "1\tAda Lovelace\n2\tBob"; got != want {
		t.Fatalf("block copy = %q, want %q", got, want)
	}

	// Every row chosen by the row numbers copies whole rows, names first or
	// not.
	table.Picked.Replace(0, 1)
	table.Block.Set(ui.ColumnRange{All: true})
	tt.Frame()
	if got, want := table.SelectionTextWithHeader(true), "id\tname\n1\tAda Lovelace\n2\tBob"; got != want {
		t.Fatalf("rows copy with names = %q, want %q", got, want)
	}

	// A row copied follows the order the columns are shown in.
	table.Layout.Set(ui.TableLayout{Order: []string{"c1", "c0"}})
	tt.Frame()
	if got, want := table.RowSelectionText(0, false), "Ada Lovelace\t1"; got != want {
		t.Fatalf("row copy after a column move = %q, want %q", got, want)
	}
}

// The grid copies through Cmd+C and its context menus; its view bar has no
// Copy button, whichever selection it shows.
func TestTableCopyHasNoToolbarButton(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no Ada cell")
	}
	tt.ClickAt(rect.Center())
	tt.Frame()
	if tt.HasText(locales.TableCopySelection()) {
		t.Fatalf("a selection copy button appeared: %q", tt.Texts())
	}

	// Whole rows are copied from their own menu; choosing them does not put a
	// copy button in the view bar.
	tt.ClickAt(ui.Point{X: 240, Y: rect.Y + rect.H/2})
	tt.Frame()
	if tt.HasText(locales.TableCopyRowsN("1")) {
		t.Fatalf("choosing a row offered a copy button: %q", tt.Texts())
	}

	if err := tt.Click("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := table.ColPick.Peek(); got != "c1" {
		t.Fatalf("the header picked %q, want c1", got)
	}
	if tt.HasText(locales.TableCopyColumn()) {
		t.Fatalf("picking a column offered a copy button: %q", tt.Texts())
	}
}

func TestTableCopyShortcutCopiesSelection(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatal("no Ada cell")
	}
	tt.ClickAt(rect.Center())
	tt.Frame()
	if got := table.SelectionText(); got != "Ada" {
		t.Fatalf("selection = %q, want Ada", got)
	}
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "Ada" {
		t.Fatalf("clipboard = %q, want Ada", got)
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
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tt.Frame()

	tab.Table.Picked.Replace(0)
	tab.Table.Block.Set(ui.ColumnRange{Cursor: "c1", Anchor: "c1"})
	tt.Frame()
	if got, want := tab.Table.SelectionText(), "first line\nsecond line"; got != want {
		t.Fatalf("cell copy = %q, want %q", got, want)
	}
}

func TestResultCopyFollowsRowOrder(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", LogicalType: dbdriver.TypeInt},
			{Name: "name", LogicalType: dbdriver.TypeString},
		},
		Rows:      [][]any{{int64(3), "Zoe"}, {int64(1), "Ada"}, {int64(2), "Bob"}},
		RowsTotal: 3, Done: true, IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	tt := tester(a)
	tt.Frame()

	tab.ResultTable.SelectColumns("c0", "c1")
	tt.Frame()
	if got, want := tab.ResultSelectionText(), "3\tZoe\n1\tAda\n2\tBob"; got != want {
		t.Fatalf("block copy = %q, want the shown order %q", got, want)
	}
	if got, want := tab.ResultRowsText(0, false), "3\tZoe"; got != want {
		t.Fatalf("row copy = %q, want %q", got, want)
	}
	if got, want := tab.ResultColumnText(1, false), "Zoe\nAda\nBob"; got != want {
		t.Fatalf("column copy = %q, want %q", got, want)
	}

	if err := tt.RightClick("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tab.ColPick.Peek(); got != "c1" {
		t.Fatalf("right-click picked %q, want c1", got)
	}
	if !slices.Contains(tt.Menu(), locales.TableCopyColumnValues()) {
		t.Fatalf("header menu %q lacks the column values", tt.Menu())
	}

	if err := tt.RightClick("#"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(tab.Picked.PeekKeys()); got != 3 {
		t.Fatalf("the row-number header chose %d rows, want 3", got)
	}
	if !slices.Contains(tt.Menu(), locales.TableCopyRowsN("3")) {
		t.Fatalf("row-number menu %q lacks the rows copy", tt.Menu())
	}
}
