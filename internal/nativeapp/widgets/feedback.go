package widgets

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/locales"
)

// ToolButton keeps the label available to keyboard and screen reader users
// even where a toolbar only has room for the icon.
func ToolButton(icon *ui.SVG, label string, onClick func()) ui.Element {
	return ui.Box().Style(IconButton, s.TextColor(ColorTextPrimary)).
		Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
		OnClick(onClick).Children(func() {
		ui.Icon(icon).Style(s.Width(14), s.Height(14))
	})
}

func PanelToggle(icon *ui.SVG, label string, open *ui.Signal[bool], toggle func()) ui.Element {
	return ToolButton(icon, label, toggle).Expanded(open).Style(s.When(open.Get, ActiveTool))
}

// PaneIcon marks an empty state without competing with its next action.
func PaneIcon(icon *ui.SVG) {
	ui.Box().Style(s.Width(40), s.Height(40), s.Radius(12), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.Background(ColorAccent.Alpha(.09))).Children(func() {
		ui.Icon(icon).Style(s.Width(20), s.Height(20), s.TextColor(ColorAccent))
	})
}

func LoadingPane(label string) {
	ui.Column().Style(ResultHintBox).Children(func() {
		ui.Spinner().Style(s.Width(16), s.Height(16))
		ui.Text(label).Style(ResultHint)
	})
}

// ErrorPane keeps the recovery actions reachable even for a long driver error.
func ErrorPane(message func() string, retry func()) {
	ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), Pad(16)).Children(func() {
			ui.Column().Style(ErrorCard).Children(func() {
				ui.Row().Style(Gap(8), s.Align(s.Center)).Children(func() {
					ui.Icon(Icons.Alert).Style(s.Width(16), s.Height(16), s.TextColor(ColorDanger))
					ui.Button(locales.SidebarRetry()).OnClick(retry)
					ui.Box().Style(s.Grow(1))
					ToolButton(Icons.Copy, locales.CommonCopy(), func() {
						c := ui.Current()
						c.Clipboard().SetText(message())
						c.Toast(locales.CommonCopied())
					})
				})
				ui.Text(message).Style(ErrorCardText).Selectable()
			})
		})
	})
}

// ErrorBar is for a recoverable inline error that leaves the pane usable.
func ErrorBar(message func() string, dismiss func()) {
	ui.Row().Style(Pad(6, 10), Gap(8), s.Align(s.Center), s.NoShrink(true),
		s.Background(ColorDanger.Alpha(.08))).Children(func() {
		ui.Icon(Icons.Alert).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(ColorDanger))
		ui.Text(message).Style(Fs(12), s.TextColor(ColorTextPrimary), s.Grow(1), s.MinWidth(0),
			s.LineHeight(1.4), s.MaxLines(3)).Tooltip(message).Selectable()
		ToolButton(Icons.Close, locales.CommonClose(), dismiss)
	})
}

// EmptyGrid leaves the header and its sort and resize handles interactive.
func EmptyGrid(hint string) {
	ui.Column().Style(s.Position(s.Absolute), s.Top(33), s.Right(0), s.Bottom(0), s.Left(0),
		s.Align(s.Center), s.Justify(s.Center), Gap(6), Pad(0, 10), s.Overflow(s.Clip)).
		PassThrough(true).Children(func() {
		ui.Text(locales.WorkspaceNoRows()).Style(SectionTitle)
		if hint != "" {
			ui.Text(hint).Style(ResultHint)
		}
	})
}

// SidebarError bounds the message independently of its recovery controls.
// A verbose driver diagnostic scrolls without displacing the object tree.
func SidebarError(message func() string, actions func()) {
	ui.Column().Style(Pad(8, 10), Gap(6), s.NoShrink(true),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(ColorSeparator), s.Background(ColorDanger.Alpha(.05))).Children(func() {
		ui.ScrollView().Style(s.MaxHeight(Space(70)), s.MinHeight(0)).Children(func() {
			ui.Text(message).Style(Fs(12), s.TextColor(ColorTextPrimary), s.LineHeight(1.4)).Selectable()
		})
		ui.Row().Style(s.Align(s.Center), Gap(4)).Children(func() {
			actions()
			ui.Box().Style(s.Grow(1))
			ToolButton(Icons.Copy, locales.CommonCopy(), func() {
				c := ui.Current()
				c.Clipboard().SetText(message())
				c.Toast(locales.CommonCopied())
			})
		})
	})
}
