package nativeapp

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/services"
	"catdb/locales"
)

func pasteTableWithBrowse(t *testing.T, browse services.BrowseResult) (*core.App, *ui.Tester, *wtab.TableState, *fakeEdit) {
	t.Helper()
	a, _, edit := tableApp(t, browse)
	selectConn(a, "1")
	tt := tester(a)
	tab := tbl.NewTableTab(a, "1", "db", "", "t", false)
	waitTable(t, tt, tab.Table)
	tt.Frame()
	return a, tt, tab.Table, edit
}

func TestParseTSV(t *testing.T) {
	text := func(s string) wtab.PasteCell { return wtab.PasteCell{Text: s} }
	null := wtab.PasteCell{Null: true}
	cases := []struct {
		name string
		text string
		want [][]wtab.PasteCell
	}{
		{"rows and columns", "a\tb\nc\td", [][]wtab.PasteCell{{text("a"), text("b")}, {text("c"), text("d")}}},
		{"quotes keep tabs", "\"a\tb\"\tc", [][]wtab.PasteCell{{text("a\tb"), text("c")}}},
		{"quotes keep newlines", "\"a\nb\"\tc", [][]wtab.PasteCell{{text("a\nb"), text("c")}}},
		{"doubled quotes", "\"a\"\"b\"", [][]wtab.PasteCell{{text("a\"b")}}},
		{"NULL and quoted NULL", "NULL\t\"NULL\"\t", [][]wtab.PasteCell{{null, text("NULL"), text("")}}},
		{"trailing newline", "a\tb\n", [][]wtab.PasteCell{{text("a"), text("b")}}},
	}
	for _, tc := range cases {
		if got := wtab.ParseTSV(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

func TestPasteCopiedNullKeepsTheCellClean(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), nil}, {int64(2), "Bob"}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, tt, table, _ := pasteTableWithBrowse(t, browse)
	table.Picked.Replace(0)
	table.Block.Set(ui.ColumnRange{Cursor: "c1", Anchor: "c1"})
	tt.Frame()
	if got := table.SelectionText(); got != "NULL" {
		t.Fatalf("NULL cell copies as %q", got)
	}
	tbl.PasteTableText(a, table, "NULL")
	if got := table.PendingCount(); got != 0 {
		t.Fatalf("pasting NULL back onto a NULL cell queued %d change(s)", got)
	}
	cell := table.CellFor(0, 2, nil, browse.Columns[1])
	if cell.Dirty() || cell.Null.Peek() || cell.EmptyString.Peek() {
		t.Fatalf("pasting NULL changed the cell: null=%v empty=%v text=%q",
			cell.Null.Peek(), cell.EmptyString.Peek(), cell.Text.Peek())
	}

	table.Picked.Replace(1)
	table.Block.Set(ui.ColumnRange{Cursor: "c1", Anchor: "c1"})
	tt.Frame()
	tbl.PasteTableText(a, table, table.SelectionText())
	if got := table.PendingCount(); got != 0 {
		t.Fatalf("pasting the same value queued %d change(s)", got)
	}
}

func TestPasteFillsWholeRowAndColumn(t *testing.T) {
	a, tt, table := tableCopyApp(t)
	table.Picked.Replace(0)
	table.Block.Set(ui.ColumnRange{All: true})
	tt.Frame()
	tbl.PasteTableText(a, table, "Q")
	br := table.Browse.Peek()
	for ci := range br.Columns {
		cell := table.CellFor(0, ci+1, br.Rows[0][ci], br.Columns[ci])
		if got := cell.Text.Peek(); got != "Q" {
			t.Fatalf("row cell %d = %q, want Q", ci, got)
		}
	}
	if got := table.PendingCount(); got != len(br.Columns) {
		t.Fatalf("whole-row paste queued %d changes, want %d", got, len(br.Columns))
	}

	a, tt, table = tableCopyApp(t)
	table.ColPick.Set("c1")
	tt.Frame()
	tbl.PasteTableText(a, table, "Z")
	br = table.Browse.Peek()
	for row := range br.Rows {
		cell := table.CellFor(row, 2, br.Rows[row][1], br.Columns[1])
		if got := cell.Text.Peek(); got != "Z" {
			t.Fatalf("column cell %d = %q, want Z", row, got)
		}
	}
	if got := table.PendingCount(); got != len(br.Rows) {
		t.Fatalf("whole-column paste queued %d changes, want %d", got, len(br.Rows))
	}
}

func TestPasteTilesOverABlock(t *testing.T) {
	a, tt, table := tableCopyApp(t)
	table.TableEl.SelectColumns("c1", "c2")
	tt.Frame()
	tbl.PasteTableText(a, table, "A\tB")
	br := table.Browse.Peek()
	for row := range br.Rows {
		name := table.CellFor(row, 2, br.Rows[row][1], br.Columns[1])
		note := table.CellFor(row, 3, br.Rows[row][2], br.Columns[2])
		if name.Text.Peek() != "A" || note.Text.Peek() != "B" {
			t.Fatalf("row %d = %q %q, want A B", row, name.Text.Peek(), note.Text.Peek())
		}
	}
	if got := table.PendingCount(); got != 4 {
		t.Fatalf("block paste queued %d changes, want 4", got)
	}

	tbl.PasteTableText(a, table, "X")
	for row := range br.Rows {
		name := table.CellFor(row, 2, br.Rows[row][1], br.Columns[1])
		note := table.CellFor(row, 3, br.Rows[row][2], br.Columns[2])
		if name.Text.Peek() != "X" || note.Text.Peek() != "X" {
			t.Fatalf("row %d = %q %q, want X X", row, name.Text.Peek(), note.Text.Peek())
		}
	}
}

func TestPasteEmptyStringOverNullAndSetNullClearsIt(t *testing.T) {
	browse := services.BrowseResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:         [][]any{{int64(1), nil}},
		PrimaryKey:   []string{"id"},
		HasUniqueKey: true,
	}
	a, tt, table, edit := pasteTableWithBrowse(t, browse)
	table.Picked.Replace(0)
	table.Block.Set(ui.ColumnRange{Cursor: "c1", Anchor: "c1"})
	tt.Frame()
	tbl.PasteTableText(a, table, `""`)
	cell := table.CellFor(0, 2, nil, browse.Columns[1])
	if !cell.EmptyString.Peek() || cell.Null.Peek() || cell.Text.Peek() != "" {
		t.Fatalf("empty paste: empty=%v null=%v text=%q",
			cell.EmptyString.Peek(), cell.Null.Peek(), cell.Text.Peek())
	}
	changes := table.PendingChanges()
	if len(changes) != 1 || changes[0].Value != "" {
		t.Fatalf("changes = %+v, want one empty string", changes)
	}
	if got := wtab.CellValueOf(cell, nil); got != "" {
		t.Fatalf("cell value = %#v, want empty string", got)
	}

	tbl.SetCellNull(a, table, cell)
	if cell.EmptyString.Peek() || cell.Dirty() || table.PendingCount() != 0 {
		t.Fatalf("Set NULL left empty=%v dirty=%v pending=%d",
			cell.EmptyString.Peek(), cell.Dirty(), table.PendingCount())
	}
	tbl.SetCellEmptyString(a, table, cell)
	if !cell.EmptyString.Peek() || !cell.Dirty() {
		t.Fatalf("Set empty string left empty=%v dirty=%v", cell.EmptyString.Peek(), cell.Dirty())
	}
	tbl.SaveTableChanges(a, table)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(edit.changes.snapshot()) > 0 && !table.Applying.Peek() {
			break
		}
	}
	changes := edit.changes.snapshot()
	if len(changes) != 1 {
		t.Fatalf("saved changes = %+v, want one", changes)
	}
	if got, ok := changes[0].Values["name"]; !ok || got != "" {
		t.Fatalf("saved value = %#v (present=%v), want an empty string", got, ok)
	}
}

func TestPastedValueShowsInTheGrid(t *testing.T) {
	a, tt, table := tableCopyApp(t)
	table.Picked.Replace(0)
	table.Block.Set(ui.ColumnRange{Cursor: "c1", Anchor: "c1"})
	tt.Frame()
	tbl.PasteTableText(a, table, "Zoe")
	tt.Frame()
	if !tt.HasText("Zoe") || tt.HasText("Ada") {
		t.Fatalf("the grid still shows the old value: %q", tt.Texts())
	}
	if got := table.PendingCount(); got != 1 {
		t.Fatalf("paste queued %d change(s), want 1", got)
	}
}

func TestTableCellMenuOffersEmptyStringBelowNull(t *testing.T) {
	_, tt, table := tableCopyApp(t)
	rect, ok := tt.Find("Ada")
	if !ok {
		t.Fatalf("no Ada cell: %q", tt.Texts())
	}
	tt.RightClickAt(rect.Center())
	tt.Frame()
	menu := tt.Menu()
	atNull := slices.Index(menu, locales.TableSetNull())
	atEmpty := slices.Index(menu, locales.TableSetEmptyString())
	if atNull < 0 || atEmpty != atNull+1 {
		t.Fatalf("menu %q has NULL at %d and empty string at %d", menu, atNull, atEmpty)
	}
	if err := tt.ChooseMenuItem(locales.TableSetEmptyString()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	br := table.Browse.Peek()
	cell := table.CellFor(0, 2, "Ada", br.Columns[1])
	if cell.Text.Peek() != "" || cell.Null.Peek() || cell.EmptyString.Peek() || !cell.Dirty() {
		t.Fatalf("Set empty string left null=%v empty=%v text=%q dirty=%v",
			cell.Null.Peek(), cell.EmptyString.Peek(), cell.Text.Peek(), cell.Dirty())
	}
	if tt.HasText("Ada") {
		t.Fatalf("the grid still shows the old value: %q", tt.Texts())
	}
}
