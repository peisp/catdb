package backup

import (
	"context"
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/locales"
)

// Open keeps file management available independently of the current driver.
func Open(a *core.App) {
	if a.Deps.Backups == nil {
		return
	}
	var conn, db string
	if c, ok := a.M.Selected(); ok && a.Deps.Backups.Supported(c.Driver) {
		conn = c.ID
		if a.Tree.ConnID == conn {
			db, _ = core.TreeScope(a)
		}
		if t := core.ActiveTab(a); db == "" && t != nil && t.ConnID == conn {
			db = t.Db
		}
	}
	a.Backup.Set(&services.BackupRequest{Connection: conn, Options: dbdriver.RestoreOptions{Database: db}})
}

type endpoint struct {
	conn, db  *ui.Signal[string]
	ids       []string
	names     map[string]string
	databases *ui.Signal[[]string]
	loadError *ui.Signal[string]
}

func newEndpoint(a *core.App, req *services.BackupRequest, driver string) *endpoint {
	conn, db := req.Connection, req.Options.Database
	if c, ok := a.M.Lookup(conn); !ok || (driver != "" && c.Driver != driver) {
		conn, db = "", ""
	}
	e := &endpoint{
		conn: ui.NewSignal(conn), db: ui.NewSignal(db),
		names:     map[string]string{"": locales.BackupChooseConnection()},
		databases: ui.NewSignalFunc[[]string](nil, core.EqualSlices[string]),
		loadError: ui.NewSignal(""),
	}
	for _, c := range a.M.Conns.Peek() {
		if (driver == "" || driver == c.Driver) && a.Deps.Backups.Supported(c.Driver) {
			e.ids = append(e.ids, c.ID)
			e.names[c.ID] = fmt.Sprintf("%s · %s:%d", c.Name, c.Host, c.Port)
		}
	}
	// Browsing archives must never open a disconnected session.
	c := ui.Current()
	ui.Watch(func() string {
		id := e.conn.Get()
		if !a.M.Live.Has(id) {
			return ""
		}
		return id
	}, func(id, _ string) {
		e.databases.Set(nil)
		e.loadError.Set("")
		if id == "" || a.Deps.Metadata == nil {
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		go func() {
			dbs, err := a.Deps.Metadata.ListDatabases(ctx, id)
			c.Post(func() {
				if ctx.Err() != nil || id != e.conn.Peek() {
					return
				}
				if err != nil {
					e.loadError.Set(err.Error())
					return
				}
				e.databases.Set(dbs)
			})
		}()
	})
	return e
}

func (e *endpoint) incomplete() bool {
	return e.conn.Get() == "" || strings.TrimSpace(e.db.Get()) == ""
}

func (e *endpoint) fields(a *core.App, label string) {
	ui.Text(label).Style(widgets.SectionTitle)
	ui.Row().Style(widgets.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
		ui.SelectNamed(e.conn, e.ids, func(id string) string { return e.names[id] }).Label(locales.BackupConnection()).Disabled(func() bool { return len(e.ids) == 0 }).Style(s.Width(295)).OnChange(func() { e.db.Set("") })
		ui.Autocomplete(e.db, e.databases.Get, ui.AutocompleteOptions{OpenOnClick: true}).Label(locales.ToolsDatabase()).Placeholder(locales.ToolsDatabase()).Disabled(func() bool { return e.conn.Get() == "" }).Style(s.Grow(1), s.MinWidth(0))
	})
	hint := ui.NewMemo(func() string {
		switch {
		case len(e.ids) == 0:
			return locales.BackupNoConnection()
		case e.loadError.Get() != "":
			return locales.BackupChooseDatabase() + " · " + e.loadError.Get()
		case e.conn.Get() != "" && !a.M.Live.Has(e.conn.Get()):
			return locales.BackupOffline()
		case e.incomplete():
			return locales.BackupChooseDatabase()
		default:
			return ""
		}
	})
	ui.Show(func() bool { return hint.Get() != "" }, func() {
		ui.Text(hint.Get).Style(widgets.WelcomeHint, s.SingleLine(true)).TooltipTruncated()
	}, func() {})
}
