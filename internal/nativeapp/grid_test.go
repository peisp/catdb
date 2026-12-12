package nativeapp

import (
	"testing"

	s "github.com/egoist/mygo/style"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/widgets"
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
		if got := widgets.GridColumnWidth(meta); got != c.width {
			t.Errorf("%q: width = %v, want %v", c.logical, got, c.width)
		}
		if got := widgets.GridColumnAlign(meta); got != c.align {
			t.Errorf("%q: align = %v, want %v", c.logical, got, c.align)
		}
	}
	if h := widgets.GridRowHeader(); !h.RowHeader || !h.Fixed || !h.Frozen {
		t.Fatalf("the row numbers should stay pinned: %+v", h)
	}
}

func TestGridColumnAlignmentOverride(t *testing.T) {
	num := dbdriver.ColumnMeta{Name: "n", LogicalType: dbdriver.TypeInt}
	override := map[string]s.Alignment{"c0": s.Center}
	if got := widgets.GridColumnFor(num, "c0", nil).Table.Align; got != s.End {
		t.Fatalf("default align = %v, want end", got)
	}
	if got := widgets.GridColumnFor(num, "c0", override).Table.Align; got != s.Center {
		t.Fatalf("chosen align = %v, want center", got)
	}
	if got := widgets.GridColumnFor(num, "c1", override).Table.Align; got != s.End {
		t.Fatalf("another column's align = %v, want end", got)
	}
}

func TestGridAlignmentNames(t *testing.T) {
	aligns := map[string]s.Alignment{"c0": s.Center, "c1": s.End}
	names := widgets.GridAlignNames(aligns)
	if names["c0"] != "center" || names["c1"] != "end" {
		t.Fatalf("names = %v", names)
	}
	if back := widgets.GridAlignments(names); !widgets.EqualAligns(back, aligns) {
		t.Fatalf("round trip = %v, want %v", back, aligns)
	}
	if widgets.GridAlignments(nil) != nil || widgets.GridAlignNames(nil) != nil {
		t.Fatal("an untouched grid should save no alignment")
	}
}
