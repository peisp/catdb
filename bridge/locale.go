package bridge

import (
	"sync"

	"catdb/internal/i18n"
)

// Native strings (window titles, menus, context menus) are built in the
// current UI locale. It is read from app_settings at startup (InitLocale) and
// updated live when the user picks a language (SetMenuLocale).
var (
	localeMu      sync.RWMutex
	currentLocale = i18n.Default
	rebuildMenu   func()
	rebuildMu     sync.RWMutex
)

// InitLocale sets the locale used by native strings without rebuilding
// anything. Call once before the first menu is built.
func InitLocale(locale string) {
	localeMu.Lock()
	currentLocale = i18n.Normalize(locale)
	localeMu.Unlock()
}

// CurrentLocale returns the locale native strings are rendered in.
func CurrentLocale() i18n.Locale {
	localeMu.RLock()
	defer localeMu.RUnlock()
	return currentLocale
}

// Tr translates a native-UI key in the current locale.
func Tr(key string) string {
	return i18n.T(CurrentLocale(), key)
}

// SetMenuRebuilder registers the function that rebuilds the application menu
// in the current locale.
func SetMenuRebuilder(fn func()) {
	rebuildMu.Lock()
	rebuildMenu = fn
	rebuildMu.Unlock()
}

// SetMenuLocale switches the native locale and rebuilds the application menu
// in place. Safe from a service goroutine: the rebuild runs on the UI's main
// thread.
func SetMenuLocale(locale string) {
	localeMu.Lock()
	currentLocale = i18n.Normalize(locale)
	localeMu.Unlock()

	rebuildMu.RLock()
	fn := rebuildMenu
	rebuildMu.RUnlock()
	if fn == nil {
		return
	}
	Post(fn)
}
