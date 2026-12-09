package bridge

import "sync"

// Theme preference plumbing. The user picks light / dark / system; the value
// is persisted in app_settings["ui.theme"] and seeded here at startup
// (InitTheme) so the window is drawn in the right appearance from the first
// frame, then applied live when the user switches (ApplyTheme).
const (
	ThemeLight  = "light"
	ThemeDark   = "dark"
	ThemeSystem = "system"
)

var (
	themeMu      sync.RWMutex
	currentTheme = ThemeSystem
	themeApplier func(string)
	themeApplyMu sync.RWMutex
)

func normalizeTheme(pref string) string {
	switch pref {
	case ThemeLight, ThemeDark, ThemeSystem:
		return pref
	default:
		return ThemeSystem
	}
}

// InitTheme seeds the preference without touching the UI. Call once before the
// first window is created.
func InitTheme(pref string) {
	themeMu.Lock()
	currentTheme = normalizeTheme(pref)
	themeMu.Unlock()
}

// CurrentTheme returns the active theme preference.
func CurrentTheme() string {
	themeMu.RLock()
	defer themeMu.RUnlock()
	return currentTheme
}

// SetThemeApplier registers the function that re-themes the open window. The
// app sets it when it creates the window.
func SetThemeApplier(fn func(string)) {
	themeApplyMu.Lock()
	themeApplier = fn
	themeApplyMu.Unlock()
}

// ApplyTheme switches the preference and re-applies it to the open window.
// Safe from a service goroutine: the applier runs on the UI's main thread.
func ApplyTheme(pref string) {
	themeMu.Lock()
	currentTheme = normalizeTheme(pref)
	themeMu.Unlock()
	themeApplyMu.RLock()
	fn := themeApplier
	themeApplyMu.RUnlock()
	if fn == nil {
		return
	}
	Post(func() { fn(CurrentTheme()) })
}

// WindowBackgroundColor is the pre-paint window background. It mirrors
// surface-content in DESIGN.md so a dark-mode launch does not flash white.
func WindowBackgroundColor() string {
	switch CurrentTheme() {
	case ThemeDark:
		return "#1d1d20"
	case ThemeLight:
		return "#ffffff"
	default:
		return "light-dark(#ffffff, #1d1d20)"
	}
}
