package bridge

import (
	"sync"

	"github.com/egoist/mygo"
)

// The app shows one language, from the catalogs in the locales directory: the
// one stored in app_settings, else the user's. MyGo shows it in its own menus,
// controls and dialogs, and the catalogs say their messages in it; the choice
// itself is MyGo's (App.SetLocale, App.ChosenLocale), not a second copy here.
var (
	rebuildMenu func()
	rebuildMu   sync.RWMutex
)

// InitLocale makes the app show the language of tag, or the user's languages
// when it is "". Call once before the first menu is built.
func InitLocale(tag string) { mygo.App.SetLocale(tag) }

// CurrentLocale returns the language the app shows: the one chosen, or the
// user's when none is. It is "" before the app runs, as in its tests, where
// the catalogs say their source language.
func CurrentLocale() string {
	if !mygo.App.IsReady() {
		return ""
	}
	if chosen := mygo.App.ChosenLocale(); chosen != "" {
		return chosen
	}
	return mygo.App.Locale()
}

// SetMenuRebuilder registers the function that rebuilds the application menu
// in the current language.
func SetMenuRebuilder(fn func()) {
	rebuildMu.Lock()
	rebuildMenu = fn
	rebuildMu.Unlock()
}

// SetLocale switches the app's language at once and rebuilds the application
// menu in place; the views say their catalogs' messages again by themselves.
// Safe from a service goroutine: the rebuild runs on the UI's main thread.
func SetLocale(tag string) {
	mygo.App.SetLocale(tag)

	rebuildMu.RLock()
	fn := rebuildMenu
	rebuildMu.RUnlock()
	if fn != nil {
		Post(fn)
	}
}
