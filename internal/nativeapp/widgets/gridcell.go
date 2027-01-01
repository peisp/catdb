package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// GridCellDisplay draws one standard data-grid cell: a NULL badge for SQL
// NULL, otherwise its preview text, with the highlight of a pending edit.
// The feature page supplies the bindings and keeps ownership of its editor.
func GridCellDisplay(null, dirty func() bool, text func() string, align s.Alignment) {
	if null == nil {
		null = func() bool { return false }
	}
	if text == nil {
		text = func() string { return "" }
	}
	background := func() s.Color {
		if dirty != nil && dirty() {
			return ColorAccentSoft
		}
		return s.Transparent
	}
	ui.Show(null, func() {
		ui.Row().Style(s.Grow(1), s.Justify(align), s.Background(background)).Children(func() {
			ui.Text("NULL").Style(GridNullBadge)
		})
	}, func() {
		ui.Text(text).Style(GridPreview, s.Grow(1), s.TextAlign(align), s.Background(background)).TooltipTruncated()
	})
}
