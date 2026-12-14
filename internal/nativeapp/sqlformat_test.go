package nativeapp

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/query"
	"catdb/locales"
)

// A full-width semicolon is kept as text, not split byte by byte into
// invalid UTF-8 that cannot be copied or crashes the clipboard.
func TestFormatQueryKeepsFullWidthSemicolonCopyable(t *testing.T) {
	a := liveApp(t)
	in := "INSERT INTO `didida`.`apps` (`app_id`) VALUES ('111')；"
	tab := query.NewQueryTab(a, "1", in, "", "db", "", "", "")
	tt := tester(a)
	tt.Frame()
	tt.Frame()
	query.FormatQuery(a, tab)
	tt.Frame()
	tt.Frame()
	formatted := tab.Buffer.String()
	if !utf8.ValidString(formatted) {
		t.Fatalf("formatted SQL is invalid UTF-8: % x", []byte(formatted))
	}
	if !strings.Contains(formatted, "；") {
		t.Fatalf("formatted SQL lost the full-width semicolon: %q", formatted)
	}

	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	editor, ok := tt.AccessByRole(ui.RoleTextField, "")
	if !ok {
		t.Fatalf("no editor field in %+v", tt.AccessAll())
	}
	tt.RightClickAt(ui.Point{X: editor.Bounds.X + 80, Y: editor.Bounds.Y + 24})
	tt.Frame()
	if err := tt.ChooseMenuItem(locales.CommonCopy()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != formatted {
		t.Fatalf("right-click copied %q, want the formatted SQL %q", got, formatted)
	}
}
