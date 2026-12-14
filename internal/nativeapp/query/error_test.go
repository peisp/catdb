package query

import "testing"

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
