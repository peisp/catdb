package agent

import (
	"context"
	"encoding/json"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
)

// Only the identity shown in the drawer affects its connection control.
type panelConnection struct{ ID, Name, Driver, Environment string }

func (w *AgentPanel) connection() panelConnection {
	id := w.connID.Get()
	for _, conn := range w.App.M.Conns.Get() {
		if conn.ID == id {
			return panelConnection{id, conn.Name, conn.Driver, conn.Environment}
		}
	}
	return panelConnection{}
}

func (w *AgentPanel) busy() bool {
	return w.Running.Get() || w.clearing.Get() || w.compacting.Get() || w.txBusy.Get() || w.TxStmts.Get() != nil
}

func (w *AgentPanel) connectionMenu(m *ui.Menu) {
	for _, conn := range w.App.M.Conns.Peek() {
		m.Item(conn.Name).Radio(conn.ID == w.ConnID()).OnClick(func() {
			if w.App.Deps.Agent == nil || w.busy() || conn.ID == w.ConnID() {
				return
			}
			sessions, err := w.App.Deps.Agent.ListSessions(context.Background(), conn.ID)
			if err != nil {
				w.ErrBar.Set(err.Error())
				return
			}
			w.stopMetadata()
			w.connID.Set(conn.ID)
			w.dbNames.Set(nil)
			w.schemaDB = ""
			w.SchemaNames.Set(nil)
			w.Sessions.Set(sessions)
			// Keep the text, never the grants or table chips of another connection.
			w.resetDraft()
		})
	}
}

var scopeButton = s.Of(s.Direction(s.Horizontal), widgets.Gap(4), widgets.Pad(4, 5), s.Align(s.Center), s.MinWidth(0), s.Radius(5), s.Hover(s.Background(widgets.ColorHoverFill)))

func (w *AgentPanel) scopePicker() {
	widgets.NamespaceSelect(widgets.NamespacePicker{
		Value: w.scopeDB, Names: w.availableDBs, DefaultOption: true,
		Disabled: w.busy, Loading: w.dbLoading, Load: w.loadAgentChoices,
		Choose: func(name string) { w.SetScope(name, "") },
	})
	ui.Show(func() bool { return w.scopeDB.Get() != "" && core.DriverCaps(w.App, w.connID.Get()).Schemas }, func() {
		widgets.NamespaceSelect(widgets.NamespacePicker{
			Schema: true, Value: w.scopeSchema, Names: w.SchemaNames.Get, DefaultOption: true,
			Disabled: w.busy, Loading: w.schemaLoading, Load: func() { w.LoadAgentSchemas(w.scopeDB.Peek()) },
			Choose: func(name string) { w.SetScope(w.scopeDB.Peek(), name) },
		})
	}, func() {})
}

func (w *AgentPanel) availableDBs() []string {
	only := w.filterDBs
	if t := w.App.Tree; t != nil && t.ConnID == w.ConnID() {
		only = t.OnlyDBs.Get()
	}
	dbs := w.dbNames.Get()
	if len(only) == 0 {
		return dbs
	}
	out := []string{}
	for _, name := range dbs {
		if name == w.scopeDB.Get() || slices.Contains(only, name) {
			out = append(out, name)
		}
	}
	return out
}

func (w *AgentPanel) loadAgentChoices() {
	meta, settings, id := w.App.Deps.Metadata, w.App.Deps.Settings, w.ConnID()
	if meta == nil {
		return
	}
	if w.cancelDBs != nil {
		w.cancelDBs()
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelDBs = cancel
	w.dbLoading.Set(true)
	c := w.ctx
	go func() {
		dbs, err := meta.ListDatabases(ctx, id)
		var filter []string
		if settings != nil {
			raw, _ := settings.TreeDatabases(ctx, id)
			_ = json.Unmarshal([]byte(raw), &filter)
		}
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			w.dbLoading.Set(false)
			if err != nil {
				w.dbNames.Set(nil)
				w.ErrBar.Set(err.Error())
				return
			}
			w.filterDBs = filter
			w.dbNames.Set(dbs)
		})
	}()
}

func (w *AgentPanel) LoadAgentSchemas(db string) {
	if db == "" || w.App.Deps.Metadata == nil || !core.DriverCaps(w.App, w.ConnID()).Schemas || w.schemaDB == db {
		return
	}
	if w.cancelSchemas != nil {
		w.cancelSchemas()
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelSchemas = cancel
	w.schemaLoading.Set(true)
	w.schemaDB = db
	w.SchemaNames.Set(nil)
	meta, id, c := w.App.Deps.Metadata, w.ConnID(), w.ctx
	go func() {
		names, err := meta.ListSchemas(ctx, id, db)
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			w.schemaLoading.Set(false)
			if err != nil {
				w.schemaDB = ""
				w.ErrBar.Set(err.Error())
				return
			}
			w.SchemaNames.Set(names)
		})
	}()
}

func (w *AgentPanel) stopMetadata() {
	for _, cancel := range []context.CancelFunc{w.cancelDBs, w.cancelSchemas, w.cancelTables} {
		if cancel != nil {
			cancel()
		}
	}
}

func (w *AgentPanel) resetTables() {
	if w.cancelTables != nil {
		w.cancelTables()
	}
	w.tableOpen.Set(false)
	w.tablesLoaded = false
	w.tablesLoading.Set(false)
	w.MenuTables.Set(nil)
	w.atOpen.Set(false)
	w.atOptions.Set(nil)
}

func (w *AgentPanel) loadMentionTables() {
	meta, id, c := w.App.Deps.Metadata, w.ConnID(), w.ctx
	if meta == nil || w.tablesLoading.Peek() || w.connection().ID == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancelTables = cancel
	w.tablesLoading.Set(true)
	db, schema := w.scope()
	go func() {
		tables, err := meta.ListTables(ctx, id, db, schema)
		names := make([]string, 0, len(tables))
		for _, table := range tables {
			names = append(names, table.Name)
		}
		c.Post(func() {
			if ctx.Err() != nil {
				return
			}
			w.tablesLoading.Set(false)
			if err != nil {
				w.atOpen.Set(false)
				w.tableOpen.Set(false)
				w.ErrBar.Set(err.Error())
				return
			}
			w.tablesLoaded = true
			w.MenuTables.Set(names)
			w.syncMentions()
			if w.atOpen.Peek() && w.composerInput != nil {
				w.updateMentionSuggest(w.composerInput)
			}
		})
	}()
}
