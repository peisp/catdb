package nativeapp

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
)

func TestGridColumnMetrics(t *testing.T) {
	cases := []struct {
		logical dbdriver.LogicalType
		width   float32
		align   s.Alignment
	}{
		{dbdriver.TypeInt, 140, s.End},
		{dbdriver.TypeFloat, 140, s.End},
		{dbdriver.TypeDecimal, 140, s.End},
		{dbdriver.TypeBool, 120, s.Center},
		{dbdriver.TypeString, 220, s.Start},
		{dbdriver.TypeTimestamp, 190, s.Start},
		{dbdriver.TypeJSON, 200, s.Start},
		{"", 220, s.Start},
	}
	for _, c := range cases {
		meta := dbdriver.ColumnMeta{Name: "c", LogicalType: c.logical}
		if got := gridColumnWidth(meta); got != c.width {
			t.Errorf("%q: width = %v, want %v", c.logical, got, c.width)
		}
		if got := gridColumnAlign(meta); got != c.align {
			t.Errorf("%q: align = %v, want %v", c.logical, got, c.align)
		}
	}
	if h := gridRowHeader(); !h.RowHeader || !h.Fixed || !h.Frozen {
		t.Fatalf("the row numbers should stay pinned: %+v", h)
	}
}

func TestSortQueryRows(t *testing.T) {
	cols := []dbdriver.ColumnMeta{
		{Name: "n", LogicalType: dbdriver.TypeDecimal},
		{Name: "s", LogicalType: dbdriver.TypeString},
	}
	rows := []queryRow{
		{index: 0, cells: []any{[]byte("9.5"), "b"}},
		{index: 1, cells: []any{[]byte("10.25"), "a"}},
		{index: 2, cells: []any{nil, "c"}},
	}
	byN := sortQueryRows(rows, cols, ui.SortOrder{Column: "c0"})
	if got := []int{byN[0].index, byN[1].index, byN[2].index}; got[0] != 2 || got[1] != 0 || got[2] != 1 {
		t.Fatalf("numeric order = %v (nil first, decimals by value)", got)
	}
	desc := sortQueryRows(rows, cols, ui.SortOrder{Column: "c0", Descending: true})
	if got := []int{desc[0].index, desc[1].index, desc[2].index}; got[0] != 1 || got[1] != 0 || got[2] != 2 {
		t.Fatalf("descending order = %v", got)
	}
	byS := sortQueryRows(rows, cols, ui.SortOrder{Column: "c1"})
	if got := []int{byS[0].index, byS[1].index, byS[2].index}; got[0] != 1 || got[1] != 0 || got[2] != 2 {
		t.Fatalf("text order = %v", got)
	}
}

func TestGridColumnAlignmentOverride(t *testing.T) {
	num := dbdriver.ColumnMeta{Name: "n", LogicalType: dbdriver.TypeInt}
	override := map[string]s.Alignment{"c0": s.Center}
	if got := gridColumn(num, "c0", nil).Align; got != s.End {
		t.Fatalf("default align = %v, want end", got)
	}
	if got := gridColumn(num, "c0", override).Align; got != s.Center {
		t.Fatalf("chosen align = %v, want center", got)
	}
	if got := gridColumn(num, "c1", override).Align; got != s.End {
		t.Fatalf("another column's align = %v, want end", got)
	}
}

func TestGridAlignmentNames(t *testing.T) {
	aligns := map[string]s.Alignment{"c0": s.Center, "c1": s.End}
	names := gridAlignNames(aligns)
	if names["c0"] != "center" || names["c1"] != "end" {
		t.Fatalf("names = %v", names)
	}
	if back := gridAlignments(names); !equalAligns(back, aligns) {
		t.Fatalf("round trip = %v, want %v", back, aligns)
	}
	if gridAlignments(nil) != nil || gridAlignNames(nil) != nil {
		t.Fatal("an untouched grid should save no alignment")
	}
}
