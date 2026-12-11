package bridge

import (
	"sync"

	"github.com/egoist/mygo"
)

// Theme preference plumbing for the services: the user picks light / dark /
// system, the value is persisted in app_settings["ui.theme"], and the app
// seeds it with MyGo (mygo.Theme.SetSource) before the first window, then
// applies it live when the user switches (ApplyTheme).
const (
	ThemeLight  = "light"
	ThemeDark   = "dark"
	ThemeSystem = "system"
)

var (
	themeApplier func(string)
	themeApplyMu sync.RWMutex
)

// NormalizeTheme maps a stored preference onto light, dark or system.
func NormalizeTheme(pref string) string {
	switch pref {
	case ThemeLight, ThemeDark, ThemeSystem:
		return pref
	default:
		return ThemeSystem
	}
}

// SetThemeApplier registers the function that re-themes the open window. The
// app sets it when it creates the window.
func SetThemeApplier(fn func(string)) {
	themeApplyMu.Lock()
	themeApplier = fn
	themeApplyMu.Unlock()
}

// ApplyTheme switches the preference and re-applies it to the open window.
// Safe from a service goroutine: MyGo and the applier run on the UI's main
// thread.
func ApplyTheme(pref string) {
	pref = NormalizeTheme(pref)
	mygo.Theme.SetSource(mygo.ThemeSource(pref))
	themeApplyMu.RLock()
	fn := themeApplier
	themeApplyMu.RUnlock()
	if fn == nil {
		return
	}
	Post(func() { fn(pref) })
}
