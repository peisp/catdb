package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/locales"
)

// searchFieldBox is the look of a search field: a surface with a hairline.
// SearchField gives it the accent line while its input has the focus.
var searchFieldBox = s.Of(s.Height(24), s.Padding(0, 6, 0, 8), Gap(4), s.Align(s.Center),
	s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(6))

// searchFieldInput is the input inside a search field: a box of its own no
// longer, it fills the room between the magnifier and the clear button, and
// clips its text there. MyGo's SearchField pads for its icons but paints long
// text across that padding, under them.
var searchFieldInput = s.Of(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill),
	s.Padding(0, 0, 3, 0), s.BorderWidth(0), s.Radius(0), s.Background(s.Transparent))

// clearButtonStyle is the round × inside a field. It stays its own size
// while the field narrows, so the text gives way instead.
var clearButtonStyle = s.Of(s.Width(16), s.Height(16), s.NoShrink(true), s.Radius(8),
	s.Align(s.Center), s.Justify(s.Center),
	s.Background(ColorTextSecondary.Alpha(0.5)), s.Hover(s.Background(ColorTextSecondary.Alpha(0.7))),
	s.Disabled(s.Opacity(0.4)), s.Cursor(s.CursorDefault))

// ClearButton is the × that clears a field from inside its border. The
// caller shows it while the field has a value; disabled keeps it out of
// reach while the app is busy, and a click still checks it.
func ClearButton(label string, disabled func() bool, onClick func()) {
	btn := ui.Box().Style(clearButtonStyle).Role(ui.RoleButton).Focusable().
		Label(label).Tooltip(label)
	if disabled != nil {
		btn = btn.Disabled(disabled)
	}
	btn.OnClick(func() {
		if disabled != nil && disabled() {
			return
		}
		onClick()
	}).Children(func() {
		ui.Icon(Icons.Close).Style(s.Width(8), s.Height(8), s.TextColor(ColorContent))
	})
}

// SearchField returns a search field with a magnifier at its start and a
// Clear button at its end when it holds a value, the input between them.
// box sets the field's size (Width, Grow, …); the returned input takes the
// caller's style, such as its font size.
func SearchField(value *ui.Signal[string], placeholder, label string, box ...s.Attr) *ui.TextInputElement {
	row := ui.Row().Style(append([]s.Attr{searchFieldBox}, box...)...)
	row.Style(s.BorderColor(func() s.Color {
		if row.FocusWithin() {
			return s.Palette.Accent
		}
		return s.Palette.Border
	}))
	var input *ui.TextInputElement
	row.Children(func() {
		ui.Icon(Icons.Search).Style(s.Width(13), s.Height(13), s.TextColor(ColorTextSecondary))
		input = ui.TextInput(value)
		input.Placeholder(placeholder)
		input.Label(label)
		input.Search()
		input.Style(searchFieldInput)
		ui.Show(func() bool { return value.Get() != "" }, func() {
			ClearButton(locales.TableFilterClear(), nil, func() { value.Set("") })
		})
	})
	return input
}
