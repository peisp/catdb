package query

import (
	"testing"

	"github.com/egoist/mygo/ui"

	wtab "catdb/internal/nativeapp/tab"
)

func TestQueryErrorParts(t *testing.T) {
	cases := []struct {
		in       string
		wantText string
		wantCode string
	}{
		{"Error 1046 (3D000): No database selected", "No database selected", "1046 · 3D000"},
		{`ERROR: relation "t" does not exist (SQLSTATE 42P01)`, `relation "t" does not exist`, "42P01"},
		{"no such table: t", "no such table: t", ""},
	}
	for _, c := range cases {
		text, code := queryErrorParts(c.in)
		if text != c.wantText || code != c.wantCode {
			t.Errorf("queryErrorParts(%q) = %q, %q; want %q, %q", c.in, text, code, c.wantText, c.wantCode)
		}
	}
}

func TestQueryStatusTextHidesError(t *testing.T) {
	tab := &wtab.WorkspaceTab{
		Status:  ui.NewSignal(int(queryError)),
		Message: ui.NewSignal("Error 1046 (3D000): No database selected"),
	}
	if got := QueryStatusText(tab); got != "" {
		t.Fatalf("error status text = %q, want empty", got)
	}
}
