package nativeapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
)

// catdb's design tokens from DESIGN.md, as theme-following colors: each pair
// resolves to its light or dark value from the window's theme, so a style made
// once follows theme switches without a binding.
var (
	colorChrome        = s.LightDark(s.Hex("#f6f6f7"), s.Hex("#2c2c2e")) // titlebar/toolbar/statusbar/tab strip
	colorSidebar       = s.LightDark(s.Hex("#eeeef0"), s.Hex("#242428")) // connection list + object tree
	colorContent       = s.LightDark(s.Hex("#ffffff"), s.Hex("#1d1d20")) // editor/grid/form
	colorRaised        = s.LightDark(s.Hex("#ffffff"), s.Hex("#323236")) // menus/popovers/dialogs
	colorTextPrimary   = s.LightDark(s.RGBA(0, 0, 0, 0.88), s.RGBA(255, 255, 255, 0.90))
	colorTextSecondary = s.LightDark(s.RGBA(0, 0, 0, 0.52), s.RGBA(255, 255, 255, 0.55))
	colorTextTertiary  = s.LightDark(s.RGBA(0, 0, 0, 0.28), s.RGBA(255, 255, 255, 0.28))
	colorSeparator     = s.LightDark(s.RGBA(0, 0, 0, 0.10), s.RGBA(255, 255, 255, 0.12))
	colorAccent        = s.LightDark(s.Hex("#007aff"), s.Hex("#0a84ff"))
	colorHoverFill     = s.LightDark(s.RGBA(0, 0, 0, 0.05), s.RGBA(255, 255, 255, 0.07))
	colorPressedFill   = s.LightDark(s.RGBA(0, 0, 0, 0.10), s.RGBA(255, 255, 255, 0.12))
	colorAccentSoft    = s.LightDark(s.RGBA(0, 122, 255, 0.10), s.RGBA(10, 132, 255, 0.20))
	colorDanger        = s.LightDark(s.Hex("#ff3b30"), s.Hex("#ff453a"))
	colorSuccess       = s.LightDark(s.Hex("#28cd41"), s.Hex("#32d74b"))

	// Source-list selection (DESIGN.md): solid accent while the list has the
	// focus and the window is active, neutral gray otherwise.
	colorSelectionFocused   = s.LightDark(s.Hex("#007aff"), s.Hex("#0a84ff"))
	colorSelectionUnfocused = s.LightDark(s.Hex("#e1e1e4"), s.Hex("#3a3a3f"))
	colorTextOnAccent       = s.LightDark(s.Hex("#ffffff"), s.Hex("#ffffff"))
	colorTextOnAccentMuted  = s.LightDark(s.RGBA(255, 255, 255, 0.78), s.RGBA(255, 255, 255, 0.78))
)

// catdbLightTheme and catdbDarkTheme map DESIGN.md onto the widget theme, so
// controls, menus and dialogs MyGo draws itself use catdb's metrics.
func catdbLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = s.Hex("#ffffff")
	t.Surface = s.Hex("#ffffff")
	t.SurfaceHover = s.Hex("#f2f2f4")
	t.SurfacePressed = s.Hex("#e9e9ec")
	t.Border = s.RGBA(0, 0, 0, 0.15)
	t.BorderStrong = s.RGBA(0, 0, 0, 0.25)
	t.Text = s.RGBA(0, 0, 0, 0.88)
	t.TextMuted = s.RGBA(0, 0, 0, 0.52)
	t.Accent = s.Hex("#007aff")
	t.AccentHover = s.Hex("#1a86ff")
	t.AccentPressed = s.Hex("#0062cc")
	t.AccentText = s.Hex("#ffffff")
	t.InactiveAccent = s.Hex("#dcdce0")
	t.Danger = s.Hex("#ff3b30")
	t.Warning = s.Hex("#ff9500")
	t.Success = s.Hex("#28cd41")
	t.Selection = s.RGBA(0, 122, 255, 0.25)
	t.Focus = s.RGBA(0, 122, 255, 0.35)
	t.FocusRingWidth = 3
	t.FocusRingOffset = 0
	t.Scrollbar = s.RGBA(0, 0, 0, 0.28)
	t.ScrollbarWidth = 10
	t.Inverse = s.Hex("#2c2c2e")
	t.InverseText = s.Hex("#ffffff")
	t.Radius = 6
	t.FontSize = 13
	t.Spacing = 4
	return t
}

func catdbDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Dark = true
	t.Background = s.Hex("#1d1d20")
	t.Surface = s.RGBA(255, 255, 255, 0.09)
	t.SurfaceHover = s.RGBA(255, 255, 255, 0.13)
	t.SurfacePressed = s.RGBA(255, 255, 255, 0.17)
	t.Border = s.RGBA(255, 255, 255, 0.16)
	t.BorderStrong = s.RGBA(255, 255, 255, 0.28)
	t.Text = s.RGBA(255, 255, 255, 0.90)
	t.TextMuted = s.RGBA(255, 255, 255, 0.55)
	t.Accent = s.Hex("#0a84ff")
	t.AccentHover = s.Hex("#409cff")
	t.AccentPressed = s.Hex("#409cff")
	t.AccentText = s.Hex("#ffffff")
	t.InactiveAccent = s.Hex("#3a3a3f")
	t.Danger = s.Hex("#ff453a")
	t.Warning = s.Hex("#ff9f0a")
	t.Success = s.Hex("#32d74b")
	t.Selection = s.RGBA(10, 132, 255, 0.28)
	t.Focus = s.RGBA(10, 132, 255, 0.40)
	t.FocusRingWidth = 3
	t.FocusRingOffset = 0
	t.Scrollbar = s.RGBA(255, 255, 255, 0.28)
	t.ScrollbarWidth = 10
	t.Inverse = s.Hex("#f6f6f7")
	t.InverseText = s.Hex("#1d1d20")
	t.Radius = 6
	t.FontSize = 13
	t.Spacing = 4
	return t
}

// applyTheme is the bridge's theme applier: it records the preference for
// the status bar and repaints every native window on the UI's main thread.
func (a *App) applyTheme(pref string) {
	a.themePref.Set(pref)
	a.paintThemeOn(a.ctx, pref)
	if a.editorCtx != nil && a.editorCtx != a.ctx {
		a.paintThemeOn(a.editorCtx, pref)
	}
	if a.settingsCtx != nil && a.settingsCtx != a.ctx {
		a.paintThemeOn(a.settingsCtx, pref)
	}
	if a.agentCtx != nil && a.agentCtx != a.ctx {
		a.paintThemeOn(a.agentCtx, pref)
	}
}

// paintTheme sets the main window's theme from the persisted preference.
func (a *App) paintTheme(pref string) {
	a.paintThemeOn(a.ctx, pref)
}

// paintThemeOn sets a window's theme: light or dark pin it, system follows the
// desktop with both palettes installed.
func (a *App) paintThemeOn(c *ui.Context, pref string) {
	if c == nil {
		return
	}
	switch pref {
	case bridge.ThemeLight:
		c.SetTheme(catdbLightTheme())
	case bridge.ThemeDark:
		c.SetTheme(catdbDarkTheme())
	default:
		c.SetThemes(catdbLightTheme(), catdbDarkTheme())
	}
}
