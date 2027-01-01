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
	if c := a.Ctx.Load(); c != nil {
		c.Post(fn)
	}
}

func Toast(a *App, message string) {
	if c := a.Ctx.Load(); c != nil {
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
// color, with Copy for the whole message: a driver's error can be longer
// than what the screen shows, and the report is what a user needs.
func ToastError(a *App, message string) {
	if c := a.Ctx.Load(); c != nil {
		c.AddToast(ui.Toast{
			Title:   message,
			Type:    "error",
			Timeout: 6 * time.Second,
			Action:  locales.CommonCopy(),
			OnAction: func() {
				ui.Current().Clipboard().SetText(message)
				Toast(a, locales.CommonCopied())
			},
		})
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

// UIDialect returns the driver's UI descriptor, or a zero one when the
// connection is gone.
func UIDialect(a *App, connID string) dbdriver.UIDialect {
	conn, ok := a.M.Lookup(connID)
	if !ok {
		return dbdriver.UIDialect{}
	}
	return a.Drivers[conn.Driver].UI
}

func NodeScope(db, schema string) string {
	if schema == "" {
		return db
	}
	return db + "/" + schema
}

// OpenCellView shows value whole, named by its column and row.
func OpenCellView(a *App, column string, row int, value any) {
	a.CellView.Set(&CellViewReq{Column: column, Row: row, Value: wtab.CopyCell(value), Null: value == nil})
}

// CopyWithToast puts text on the clipboard and says it copied.
func CopyWithToast(a *App, text string) {
	if text == "" {
		return
	}
	ui.Current().Clipboard().SetText(text)
	Toast(a, locales.TableCopied())
}

// OpenCellEdit edits a TEXT/JSON value in a dialog rather than one line in
// the grid, which cannot hold its newlines.
func OpenCellEdit(a *App, t *wtab.TableState, cell *wtab.TableCell) {
	if t == nil || cell == nil || !cell.Editable {
		return
	}
	br := t.Browse.Peek()
	if br == nil || cell.Col-1 >= len(br.Columns) {
		return
	}
	a.CellEdit.Set(&CellEditRequest{
		Tab: t.Tab, Cell: cell, Column: br.Columns[cell.Col-1].Name, Row: cell.Row + 1,
	})
}
