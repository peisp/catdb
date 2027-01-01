package nativeapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/services"
)

func pasteResultApp(t *testing.T) (*core.App, *wtab.WorkspaceTab, *ui.Tester) {
	t.Helper()
	a := liveApp(t)
	a.Deps.Metadata = nil
	tab := query.NewQueryTab(a, "1", "SELECT id, name, note FROM t", "Query 1", "db", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns: []dbdriver.ColumnMeta{
			{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt},
			{Name: "name", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
			{Name: "note", NativeType: "VARCHAR", LogicalType: dbdriver.TypeString},
		},
		Rows:        [][]any{{int64(1), nil, "n1"}, {int64(2), "Bob", "n2"}},
		RowsTotal:   2,
		Done:        true,
		IsResultSet: true,
		EditTable:   &services.TableRef{DB: "db", Table: "t"},
	})
	tab.EditPK = []string{"id"}
	tab.Status.Set(int(query.QueryDone))
	tt := tester(a)
	tt.Frame()
	return a, tab, tt
}

func TestResultPasteBlockFromOneCell(t *testing.T) {
	a, tab, tt := pasteResultApp(t)
	tab.Picked.Replace(0)
	tab.Cells.Set(ui.ColumnRange{Cursor: "c1", Anchor: "c1"})
	query.PasteResultText(a, tab, "A\tB\nC\tD")
	tt.Frame()
	for _, tc := range []struct {
		row, col int
		want     string
	}{{0, 1, "A"}, {0, 2, "B"}, {1, 1, "C"}, {1, 2, "D"}} {
		rows := tab.Rows.Peek()
		cell := tab.ResultCellFor(tc.row, tc.col, rows[tc.row].Cells[tc.col], tab.Columns.Peek()[tc.col])
		if got := cell.Text.Peek(); got != tc.want {
			t.Fatalf("cell %d:%d = %q, want %q", tc.row, tc.col, got, tc.want)
		}
	}
	if got := len(tab.ResultChanges()); got != 4 {
		t.Fatalf("pending changes = %d, want 4", got)
	}
}

func TestResultPasteSelectedRow(t *testing.T) {
	a, tab, tt := pasteResultApp(t)
	tab.Picked.Replace(0)
	tab.Cells.Set(ui.ColumnRange{All: true})
	query.PasteResultText(a, tab, "10\tAda\tx")
	tt.Frame()
	row := tab.Rows.Peek()[0]
	for ci, want := range []string{"10", "Ada", "x"} {
		cell := tab.ResultCellFor(0, ci, row.Cells[ci], tab.Columns.Peek()[ci])
		if got := cell.Text.Peek(); got != want {
			t.Fatalf("row cell %d = %q, want %q", ci, got, want)
		}
	}
	if got := len(tab.ResultChanges()); got != 3 {
		t.Fatalf("pending changes = %d, want 3", got)
	}
}

func TestResultPasteSelectedColumn(t *testing.T) {
	a, tab, tt := pasteResultApp(t)
	tab.Picked.Clear()
	tab.Cells.Set(ui.ColumnRange{})
	tab.ColPick.Set("c1")
	query.PasteResultText(a, tab, "X\nY")
	tt.Frame()
	rows := tab.Rows.Peek()
	for row, want := range []string{"X", "Y"} {
		cell := tab.ResultCellFor(row, 1, rows[row].Cells[1], tab.Columns.Peek()[1])
		if got := cell.Text.Peek(); got != want {
			t.Fatalf("row %d name = %q, want %q", row, got, want)
		}
	}
}

func TestResultPasteQuotedNullOverNullIsText(t *testing.T) {
	a, tab, tt := pasteResultApp(t)
	tab.Picked.Replace(0)
	tab.Cells.Set(ui.ColumnRange{Cursor: "c1", Anchor: "c1"})
	query.PasteResultText(a, tab, `"NULL"`)
	tt.Frame()
	rows := tab.Rows.Peek()
	cell := tab.ResultCellFor(0, 1, rows[0].Cells[1], tab.Columns.Peek()[1])
	if !cell.Dirty() || cell.Null.Peek() || cell.Value() != "NULL" {
		t.Fatalf("quoted NULL: dirty=%v null=%v value=%#v", cell.Dirty(), cell.Null.Peek(), cell.Value())
	}
	if changes := tab.ResultChanges(); len(changes) != 1 || changes[0].Value != "NULL" {
		t.Fatalf("changes = %+v", changes)
	}
}

func TestResultPasteKeyShortcut(t *testing.T) {
	_, tab, tt := pasteResultApp(t)
	tt.SetClipboard("X\nY")
	if err := tt.Click("name"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	rows := tab.Rows.Peek()
	for row, want := range []string{"X", "Y"} {
		cell := tab.ResultCellFor(row, 1, rows[row].Cells[1], tab.Columns.Peek()[1])
		if got := cell.Text.Peek(); got != want {
			t.Fatalf("row %d name = %q, want %q", row, got, want)
		}
	}
}
