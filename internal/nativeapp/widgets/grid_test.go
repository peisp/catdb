package widgets

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
)

// A grid column may shrink only to its header's content: the name, the type
// under it, the sort arrows when the grid sorts, and their padding.
func TestGridHeaderMinWidth(t *testing.T) {
	var short, long, typed, withArrows, withoutArrows float32
	ui.NewTester(func() {
		short = gridHeaderMinWidth(dbdriver.ColumnMeta{Name: "id", NativeType: "INT", LogicalType: dbdriver.TypeInt}, true)
		long = gridHeaderMinWidth(dbdriver.ColumnMeta{Name: "user_profile_preferences", NativeType: "TEXT", LogicalType: dbdriver.TypeText}, true)
		typed = gridHeaderMinWidth(dbdriver.ColumnMeta{Name: "id", NativeType: "VARCHAR(255)", LogicalType: dbdriver.TypeString}, true)
		withArrows = gridHeaderMinWidth(dbdriver.ColumnMeta{Name: "name", LogicalType: dbdriver.TypeString}, true)
		withoutArrows = gridHeaderMinWidth(dbdriver.ColumnMeta{Name: "name", LogicalType: dbdriver.TypeString}, false)
	}, 400, 300)

	if long <= short {
		t.Fatalf("a longer header is not wider: id=%v long=%v", short, long)
	}
	if typed <= short {
		t.Fatalf("the type line does not widen the minimum: id=%v typed=%v", short, typed)
	}
	if got := withArrows - withoutArrows; got <= 0 {
		t.Fatalf("the sort arrows take no room: %v vs %v", withArrows, withoutArrows)
	}
}

// A column without a header title holds the grid's controls: it never gets
// narrower than 70, and an explicit minimum still wins for a narrow handle.
func TestGridHeaderlessColumnMinWidth(t *testing.T) {
	if got := gridColumnMinWidth(GridColumn{}, false); got != 70 {
		t.Fatalf("headerless min width = %v, want 70", got)
	}
	if got := gridColumnMinWidth(GridColumn{Table: ui.TableColumn{MinWidth: 24}}, false); got != 24 {
		t.Fatalf("explicit headerless min width = %v, want 24", got)
	}
	if got := gridColumnMinWidth(GridColumn{Table: ui.TableColumn{MinWidth: 90}}, false); got != 90 {
		t.Fatalf("wider explicit headerless min width = %v, want 90", got)
	}
}

// The structure editor's grids use the shared grid without the row numbers
// and with the same tooltip hints as their headers.
func TestGridViewHeaderOptions(t *testing.T) {
	col := -1
	tt := ui.NewTester(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			GridView([]gridResizeRow{{key: 1, name: "Ada"}}, GridSpec[gridResizeRow, int]{
				Key: func(r gridResizeRow) int { return r.key },
				Columns: []GridColumn{{
					Table: ui.TableColumn{ID: "name", Width: 180},
					Meta:  dbdriver.ColumnMeta{Name: "Name"},
					Hint:  "Column help",
				}},
				NoRowHeader: true,
				LockHeaders: true,
				Cell: func(_ gridResizeRow, c int, _ ui.Element) {
					col = c
					ui.Text("Ada")
				},
			}).Style(s.Grow(1), s.Width(s.Fill))
		})
	}, 400, 160)
	tt.Frame()
	if col != 0 {
		t.Fatalf("first column index = %d, want 0 without the row header", col)
	}
	headers := 0
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleColumnHeader {
			continue
		}
		headers++
		if info.Name != "Name" || info.Description != "Column help" {
			t.Fatalf("header = %+v, want its title and hint", info)
		}
	}
	if headers != 1 {
		t.Fatalf("headers = %d, want only the data column", headers)
	}
	if err := tt.Hover("Name"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(700 * time.Millisecond)
	if !tt.HasText("Column help") {
		t.Fatalf("hovering the header did not show its hint: %q", tt.Texts())
	}
}

type gridResizeRow struct {
	key  int
	name string
}

// Dragging a column's edge stops at the header's own content width: the
// widest of its text lines, the sort arrows and the padding.
func TestGridViewResizeStopsAtHeaderContent(t *testing.T) {
	meta := dbdriver.ColumnMeta{Name: "customer_email_address", NativeType: "varchar(255)", LogicalType: dbdriver.TypeString}
	layout := ui.NewSignalFunc(ui.TableLayout{}, ui.TableLayout.Equal)
	var want float32
	sortState := &GridSort{
		Order:  func(string) (int, bool) { return 0, false },
		Total:  func() int { return 0 },
		Choose: func(string, bool, bool) {},
		Clear:  func() {},
	}
	tt := ui.NewTester(func() {
		col := GridColumnFor(meta, "c0", nil)
		want = gridHeaderMinWidth(col.Meta, true)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			GridView([]gridResizeRow{{key: 1, name: "Ada"}}, GridSpec[gridResizeRow, int]{
				Key:     func(r gridResizeRow) int { return r.key },
				Columns: []GridColumn{col},
				Cell: func(r gridResizeRow, c int, _ ui.Element) {
					if c == 1 {
						ui.Text(r.name).Style(GridCell)
					}
				},
				Picked: ui.NewSet[int](),
				Cells:  ui.NewSignal(ui.ColumnRange{}),
				Sort:   sortState,
				Layout: layout,
			}).Style(s.Grow(1), s.Width(s.Fill))
		})
	}, 900, 300)
	tt.Frame()
	rect, ok := tt.Find(meta.Name)
	if !ok {
		t.Fatalf("no header: %q", tt.Texts())
	}
	from := ui.Point{X: rect.X + rect.W - 4, Y: rect.Y + rect.H/2}
	tt.Drag(from, ui.Point{X: from.X - 300, Y: from.Y})
	got := layout.Peek().Widths["c0"]
	if got < want-0.01 || got > want+0.01 {
		t.Fatalf("resizing stopped at %v, want the header's content width %v", got, want)
	}
}
