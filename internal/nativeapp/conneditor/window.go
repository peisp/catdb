package conneditor

import (
	"context"

	"catdb/internal/nativeapp/core"
	"catdb/internal/storage"
)

// openConnectionEditor opens (or re-focuses) the connection editor window.
func Open(a *core.App, driver, id string) {
	if a.Editor != nil {
		if a.Editor.Matches(driver, id) {
			a.Editor.Focus()
			return
		}
		a.Editor.Close()
		a.Editor = nil
	}
	var profile *storage.ConnectionProfile
	if id != "" {
		p, err := a.Deps.Connections.GetConnection(context.Background(), id)
		if err != nil {
			core.ToastError(a, err.Error())
			return
		}
		profile = &p
	}
	ed := NewConnectionEditor(a, driver, profile)
	a.Editor = ed
	ed.open()
}

// editorClosed forgets a closed editor window.
func editorClosed(a *core.App, ed *ConnectionEditor) {
	if a.Editor == ed {
		a.Editor = nil
	}
}
