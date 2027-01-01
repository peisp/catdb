package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/locales"
)

// ButtonStyle is the look of the small labeled buttons the views share.
var ButtonStyle = s.Of(KeyboardFocus, s.Direction(s.Horizontal), s.Align(s.Center), s.Height(24), Pad(0, 8), s.Radius(6), Gap(5),
	s.Background(s.Transparent), s.Hover(s.Background(ColorHoverFill)), s.Pressed(s.Background(ColorPressedFill)),
	s.Disabled(s.Opacity(0.4)), Fs(12), s.TextColor(ColorTextPrimary))

// DropdownStyle is the look of a bordered button that opens a menu, as the
// table's Export does. Its corners are MyGo's own for a select (the theme's
// radius), so every dropdown in the app rounds alike.
var DropdownStyle = s.Of(ButtonStyle, s.Background(ColorContent), s.BorderWidth(1), s.BorderColor(ColorSeparator))

func Button(label string, onClick func()) {
	ui.Box().Style(ButtonStyle).Role(ui.RoleButton).Focusable().Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
}

// ButtonWhen is Button with a disabled binding.
func ButtonWhen(label string, disabled func() bool, onClick func()) {
	ui.Box().Style(ButtonStyle).Role(ui.RoleButton).Focusable().Label(label).
		Disabled(disabled).OnClick(onClick).Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
}

// CredentialToggle controls the password mask of its adjacent input.
func CredentialToggle(visible *ui.Signal[bool]) {
	ui.Button(func() string {
		if visible.Get() {
			return locales.CommonHideCredential()
		}
		return locales.CommonShowCredential()
	}).OnClick(func() { visible.Set(!visible.Peek()) })
}

func YesNo(v bool) string {
	if v {
		return locales.CommonYes()
	}
	return locales.CommonNo()
}

// WorkspaceToolbar keeps actions reachable when a side panel narrows the editor.
func WorkspaceToolbar(content func()) {
	scrollingBar(QueryBar, content)
}

// ResultFooter clips the SQL preview first. For exceptionally wide counts
// or larger system text the pager and export controls can still scroll.
func ResultFooter(content func()) { scrollingBar(ResultFooterBar, content) }

func scrollingBar(style s.Attr, content func()) {
	bar := ui.Row().Style(s.Width(s.Fill), s.MinWidth(0), s.NoShrink(true), s.Overflow(s.ScrollX), s.Background(ColorChrome)).
		Role(ui.RoleToolbar).
		ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 5, ThumbWidth: 3, Flush: true})
	size := bar.Size()
	bar.Children(func() {
		ui.Row().Style(style, s.MinWidth(func() float32 { return size.Get().Width })).Children(content)
	})
}

// DialogSize leaves an outside margin on a small window, including when
// the UI is zoomed. The dialog's scrollable content takes any reduction.
func DialogSize(width, height float32) s.Attr {
	size := ui.Current().Size()
	return s.Of(s.Width(func() float32 { return min(width, max(0, size.Get().Width-32)) }),
		s.MaxHeight(func() float32 { return min(height, max(0, size.Get().Height-32)) }))
}
