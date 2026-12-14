package widgets

import (
	"testing"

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
