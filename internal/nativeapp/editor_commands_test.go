package nativeapp

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/query"
)

// changedPixels counts the pixels two frames differ in.
func changedPixels(a, b *image.RGBA) int {
	if a.Bounds() != b.Bounds() {
		return -1
	}
	n := 0
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				n++
			}
		}
	}
	return n
}

// The Edit menu's Select All command changes only the selection, so the
// editor must repaint itself for the highlight to show without a click.
func TestEditorSelectAllMenuRepaints(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT 1;\nSELECT 2;", "", "db", "", "", "")
	tt := tester(a)
	tt.Frame()
	tt.Frame()
	before := tt.Image()
	if !tt.Command("selectAll") {
		t.Fatal("the editor did not take Select All")
	}
	tt.Frame()
	after := tt.Image()
	if got, want := tab.State.SelectedText(), "SELECT 1;\nSELECT 2;"; got != want {
		t.Fatalf("selected = %q, want %q", got, want)
	}
	if n := changedPixels(before, after); n < 500 {
		t.Fatalf("Select All changed %d pixels; the selection did not repaint", n)
	}
}

// Paste and Cut through the Edit menu change the buffer, which must show
// without waiting for a pointer event.
func TestEditorPasteAndCutMenuRepaint(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "", "db", "", "", "")
	tt := tester(a)
	tt.Frame()
	tt.Frame()
	tab.State.Select(8, 8)
	tt.Frame()
	tt.SetClipboard(" + 2")
	before := tt.Image()
	if !tt.Command("paste") {
		t.Fatal("the editor did not take Paste")
	}
	tt.Frame()
	after := tt.Image()
	if got, want := tab.Buffer.String(), "SELECT 1 + 2"; got != want {
		t.Fatalf("pasted buffer = %q, want %q", got, want)
	}
	if n := changedPixels(before, after); n < 100 {
		t.Fatalf("Paste changed %d pixels; the pasted text did not repaint", n)
	}

	tt.Key(ui.Cmd, ui.KeyA)
	tt.Frame()
	before = tt.Image()
	if !tt.Command("cut") {
		t.Fatal("the editor did not take Cut")
	}
	tt.Frame()
	after = tt.Image()
	if got := tab.Buffer.String(); got != "" {
		t.Fatalf("cut buffer = %q, want empty", got)
	}
	if got := tt.Clipboard(); got != "SELECT 1 + 2" {
		t.Fatalf("clipboard = %q", got)
	}
	if n := changedPixels(before, after); n < 500 {
		t.Fatalf("Cut changed %d pixels; the cleared text did not repaint", n)
	}
}
