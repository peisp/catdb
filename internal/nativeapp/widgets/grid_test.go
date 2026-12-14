package widgets

import (
	"testing"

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
