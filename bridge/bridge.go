// Package bridge is the SOLE place in the Go codebase that talks to the UI
// framework (github.com/egoist/mygo). Services, core and plugins reach the
// window, dialogs, menus and clipboard through it, so that a framework
// upgrade only changes this package (see CLAUDE.md #1).
//
// It replaced wailsbridge when the app moved from Wails v3 to MyGo native UI.
// Unlike the WebView version, native UI is in-process: "events" here are an
// in-process publish/subscribe bus whose listeners run on the UI's main
// thread.
package bridge

import (
	"log"
	"sync"

	"github.com/egoist/mygo"
)

type subscription struct {
	id int64
	fn func(any)
}

var (
	mu     sync.RWMutex
	win    *mygo.Window
	ready  bool
	subs   = map[string][]subscription{}
	nextID int64
)

// SetMainWindow records the shell window and lets Emit/Post reach its main
// thread. Called once, after mygo.NewWindow returns.
func SetMainWindow(w *mygo.Window) {
	mu.Lock()
	defer mu.Unlock()
	win = w
	ready = w != nil
}

// ClearMainWindow is called when the shell window is gone: events posted
// afterwards are dropped instead of touching a destroyed window.
func ClearMainWindow() {
	mu.Lock()
	defer mu.Unlock()
	win = nil
	ready = false
}

// MainWindow returns the shell window, or nil before it is created and after
// it closes.
func MainWindow() *mygo.Window {
	mu.RLock()
	defer mu.RUnlock()
	return win
}

// Post runs fn on the UI's main thread, after the current frame. Safe from any
// goroutine. It is dropped when the app has no window to run it in.
func Post(fn func()) {
	mu.RLock()
	w, ok := win, ready
	mu.RUnlock()
	if !ok || w == nil {
		return
	}
	w.Update(fn)
}

// Emit publishes data to every listener of the named event. Safe before the
// window exists: the event is dropped, as Wails dropped events with no window.
func Emit(name string, data any) {
	mu.RLock()
	hs := append([]subscription(nil), subs[name]...)
	mu.RUnlock()
	if len(hs) == 0 {
		return
	}
	Post(func() {
		for _, h := range hs {
			h.fn(data)
		}
	})
}

// Subscribe listens for an event until the returned function is called.
// Listeners run on the UI's main thread.
func Subscribe(name string, fn func(any)) (off func()) {
	mu.Lock()
	nextID++
	id := nextID
	subs[name] = append(subs[name], subscription{id: id, fn: fn})
	mu.Unlock()
	return func() {
		mu.Lock()
		defer mu.Unlock()
		hs := subs[name]
		for i, h := range hs {
			if h.id == id {
				subs[name] = append(hs[:i], hs[i+1:]...)
				return
			}
		}
	}
}

// FocusMainWindow brings the shell to the front.
func FocusMainWindow() {
	w := MainWindow()
	if w == nil {
		return
	}
	w.Show()
	w.Focus()
}

// Quit asks the app to shut down cleanly, used by the updater once the OS
// installer is running.
func Quit() {
	mygo.App.Quit()
}

// OpenURL opens url in the user's default browser.
func OpenURL(url string) error {
	return mygo.Shell.OpenExternal(url)
}

// Logf writes a diagnostic to stderr. Technical only; user-visible strings
// belong in the catalogs under locales/.
func Logf(format string, args ...any) {
	log.Printf(format, args...)
}
