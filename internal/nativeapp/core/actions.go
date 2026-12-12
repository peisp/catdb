package core

import (
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/locales"
)

// Post runs fn on the UI thread when the window is up.
func Post(a *App, fn func()) {
	if c := a.Ctx; c != nil {
		c.Post(fn)
	}
}

func Toast(a *App, message string) {
	if c := a.Ctx; c != nil {
		c.Toast(message)
	}
}

// DriverCaps returns the capabilities of the connection's driver, or zero
// when the profile is gone.
func DriverCaps(a *App, connID string) dbdriver.Capabilities {
	conn, ok := a.M.Lookup(connID)
	if !ok {
		return dbdriver.Capabilities{}
	}
	return a.Drivers[conn.Driver].Capabilities
}

// ActiveTab returns the tab showing in the workspace, if any.
func ActiveTab(a *App) *wtab.WorkspaceTab {
	id := a.ActiveTabID.Get()
	if id == "" {
		return nil
	}
	t := TabByID(a, id)
	if t == nil {
		return nil
	}
	conn, ok := a.M.Selected()
	if !ok || t.ConnID != conn.ID {
		return nil
	}
	return t
}

// TreeScope returns the database/schema of the selected tree node, so a new
// tab runs and saves under the object the user was looking at.
func TreeScope(a *App) (string, string) {
	t := a.Tree
	if t == nil || t.ConnID == "" {
		return "", ""
	}
	key := t.Sel.Peek()
	if key == "" {
		return "", ""
	}
	if n := t.Find(key); n != nil {
		return n.Db, n.Schema
	}
	return "", ""
}

func EnvLabel(key string) string {
	if key == "" {
		key = "unmarked"
	}
	return TrOr("connection.form.environments."+key, key)
}

// TrOr translates key, falling back to fallback when the catalog has no entry
// (driver-provided English labels stay usable for future drivers).
func TrOr(key, fallback string) string {
	if v := locales.Say(key, nil); v != key {
		return v
	}
	return fallback
}

func TabByID(a *App, id string) *wtab.WorkspaceTab {
	for _, t := range a.Tabs.Peek() {
		if t.Id == id {
			return t
		}
	}
	return nil
}

// ToastError shows a failure long enough to read, in the theme's danger
// color.
func ToastError(a *App, message string) {
	if c := a.Ctx; c != nil {
		c.AddToast(ui.Toast{Title: message, Type: "error", Timeout: 6 * time.Second})
	}
}

// TableTitle is the tab title of a table, used by tests.
func TableTitle(db, schema, table string) string {
	switch {
	case db != "":
		return db + "." + table
	case schema != "":
		return schema + "." + table
	}
	return table
}
