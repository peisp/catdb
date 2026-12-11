package bridge

import (
	"sync"

	"github.com/egoist/mygo"
)

// The app shows one language, from the catalogs in the locales directory: the
// one stored in app_settings, else the user's. MyGo shows it in its own menus,
// controls and dialogs, and the catalogs say their messages in it.
var (
	localeMu      sync.RWMutex
	currentLocale string
	rebuildMenu   func()
	rebuildMu     sync.RWMutex
)

// InitLocale makes the app show the language of tag, or the user's languages
// when it is "". Call once before the first menu is built.
func InitLocale(tag string) {
	localeMu.Lock()
	currentLocale = tag
	localeMu.Unlock()
	mygo.App.SetLocale(tag)
}

// CurrentLocale returns the language the app shows, as "en-US" or "zh-CN",
// and "" while it follows the user's languages.
func CurrentLocale() string {
	localeMu.RLock()
	defer localeMu.RUnlock()
	return currentLocale
}

// SetMenuRebuilder registers the function that rebuilds the application menu
// in the current language.
func SetMenuRebuilder(fn func()) {
	rebuildMu.Lock()
	rebuildMenu = fn
	rebuildMu.Unlock()
}

// SetLocale switches the app's language at once and rebuilds the application
// menu in place; the windows rebuild too, as a view builds its texts once.
// Safe from a service goroutine: the rebuild runs on the UI's main thread.
func SetLocale(tag string) {
	localeMu.Lock()
	currentLocale = tag
	localeMu.Unlock()

	mygo.App.SetLocale(tag)

	rebuildMu.RLock()
	fn := rebuildMenu
	rebuildMu.RUnlock()
	if fn != nil {
		Post(fn)
	}
}
