package agent

import (
	"slices"
	"testing"
)

func TestInlineTableRanges(t *testing.T) {
	names := []string{"users", "order details", "a`b"}
	text := "🔎看看@users、" + tableToken(names[1]) + " 和 " + tableToken(names[2]) + "；@users_log"
	if got := ExtractMentions(text, names, nil); !slices.Equal(got, names) {
		t.Fatalf("mentions = %v", got)
	}
	ranges := inlineRanges(text, names)
	if len(ranges) != len(names) {
		t.Fatalf("ranges = %v", ranges)
	}
	for i, r := range ranges {
		if got := string([]rune(text)[r.Start:r.End]); got != tableToken(names[i]) {
			t.Fatalf("range %d = %q", i, got)
		}
	}
	if got := withTableRefs(text, names); got != text {
		t.Fatal("duplicated inline table", got)
	}
}
