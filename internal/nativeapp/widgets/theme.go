package widgets

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
)

// The native UI takes MyGo's themes and palette: the window colors, accent,
// focus ring, selection and scroll bars are MyGo's, following the desktop's
// appearance (light and dark installed together in system mode, with its
// accent color, contrast and text size). The names below say what a view
// means by a color; each is a Palette token, so it follows the window's theme.
var (
	ColorChrome        = s.Palette.Surface    // toolbar/statusbar/tab strip
	ColorSidebar       = s.Palette.Surface    // connection list + object tree
	ColorContent       = s.Palette.Background // editor/grid/form
	ColorTextPrimary   = s.Palette.Text
	ColorTextSecondary = s.Palette.TextMuted
	// The palette has two levels of text; placeholders, hints and NULL read
	// in the muted one, faded.
	ColorTextTertiary = s.Palette.TextMuted.Alpha(0.82)
	ColorSeparator    = s.Palette.Border
	ColorAccent       = s.Palette.Accent
	ColorHoverFill    = s.Palette.SurfaceHover
	ColorPressedFill  = s.Palette.SurfacePressed
	ColorAccentSoft   = s.Palette.Selection
	// Selected rows and columns, and the row of a selected cell: light
	// enough to keep the palette's text color, deep enough to see.
	ColorSelectionSoft = s.Palette.Accent.Alpha(0.28)
	ColorSelectionRow  = s.Palette.Accent.Alpha(0.16)
	ColorDanger        = s.Palette.Danger
	ColorSuccess       = s.Palette.Success

	// Source-list selection: the accent while the list has the focus, a
	// neutral fill otherwise, as macOS grays a list that lost the focus.
	ColorSelectionFocused   = s.Palette.Accent
	ColorSelectionUnfocused = s.Palette.SurfacePressed
	ColorTextOnAccent       = s.Palette.AccentText
	ColorTextOnAccentMuted  = s.Palette.AccentText.Alpha(0.78)
)

// TabRow is every tab row's look, and it is MyGo's: ui.Tabs says how a tab
// is drawn (a muted label, the chosen one in the text color, semibold,
// over the accent's underline). The app only tightens the row's gap, as
// the connection editor's sections and the table's Data/Structure tabs
// already are.
var TabRow = Gap(2)

// ApplyTheme is the bridge's theme applier: it records the preference for the
// status bar and gives the app its appearance, which MyGo paints every window
// in. The windows set no theme of their own, so each shows MyGo's light or
// dark theme, following the desktop's accent, contrast and text size.
func ApplyTheme(a *core.App, pref string) {
	a.ThemePref.Set(pref)
	mygo.Theme.SetSource(mygo.ThemeSource(pref))
}

// The views size their text and their room in the theme's own metrics, so
// that they follow its FontSize and Spacing (and the desktop's text size),
// rather than the DIPs they were drawn at.

// Fs is FontSize at the theme's text size: n DIPs of a theme of 13, as
// Theme.Rem, so text follows the theme's FontSize (14 by default on Windows,
// and the desktop's text size).
func Fs(n float32) s.Attr {
	return s.FontSize(func() float32 { return ui.Current().Theme().Rem(n / 13) })
}

// Tracking is LetterSpacing in the theme's text size, as fs.
func Tracking(n float32) s.Attr {
	return s.LetterSpacing(func() float32 { return ui.Current().Theme().Rem(n / 13) })
}

// Gap is Gap at the theme's spacing: n DIPs of a theme of Spacing 4, as
// Theme.Space.
func Gap(n float32) s.Attr {
	return s.Gap(func() float32 { return ui.Current().Theme().Space(n / 4) })
}

// Pad is Padding at the theme's spacing: one value for every edge, two for
// the vertical and the horizontal, three more one at a time, or four.
func Pad(v float32, more ...float32) s.Attr {
	top, right, bottom, left := v, v, v, v
	switch len(more) {
	case 1:
		right, left = more[0], more[0]
	case 2:
		right, left, bottom = more[0], more[0], more[1]
	case 3:
		right, bottom, left = more[0], more[1], more[2]
	}
	return s.Of(
		s.PaddingTop(Space(top)),
		s.PaddingRight(Space(right)),
		s.PaddingBottom(Space(bottom)),
		s.PaddingLeft(Space(left)),
	)
}

// Space is n DIPs of a theme of Spacing 4, as Theme.Space.
func Space(n float32) func() float32 {
	return func() float32 { return ui.Current().Theme().Space(n / 4) }
}
