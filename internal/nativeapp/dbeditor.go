package nativeapp

import (
	"context"
	"slices"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
)

// dbEditorRequest is the create/edit-database dialog's state. The driver
// describes the option form (charset/collation for MySQL, owner/template for
// Postgres); the values live in one signal per field.
type dbEditorRequest struct {
	connID string
	mode   string // "create" | "edit"
	db     string

	fields []*dbField
	orig   map[string]string

	name  *ui.Signal[string]
	ddl   *ui.Signal[string]
	err   *ui.Signal[string]
	busy  *ui.Signal[bool]
	seq   int
	ready *ui.Signal[bool]
	dirty *ui.Signal[bool]
}

// dbField is one option row: the driver's descriptor plus the chosen value
// and the label shown by the select (the empty value reads as "server
// default").
type dbField struct {
	def  dbdriver.DatabaseOptionField
	val  *ui.Signal[string]
	pick *ui.Signal[string]
}

// dbDefaultPick is the select label that stands for an empty option value.
func dbDefaultPick() string { return bridge.Tr("database.defaultOption") }

// openDatabaseEditor loads the driver's option form, then shows the dialog.
// db empty means create mode.
func (a *App) openDatabaseEditor(connID, db string) {
	if a.deps.Metadata == nil || connID == "" || a.dbEditor.Peek() != nil {
		return
	}
	req := &dbEditorRequest{
		connID: connID,
		mode:   "create",
		db:     db,
		name:   ui.NewSignal(""),
		ddl:    ui.NewSignal("-- …"),
		err:    ui.NewSignal(""),
		busy:   ui.NewSignal(false),
		ready:  ui.NewSignal(false),
		dirty:  ui.NewSignal(false),
		orig:   map[string]string{},
	}
	if db != "" {
		req.mode = "edit"
		req.name.Set(db)
	}
	meta := a.deps.Metadata
	go func() {
		ctx := context.Background()
		fields, err := meta.ListDatabaseOptionFields(ctx, connID)
		var values map[string]string
		if err == nil && db != "" {
			values, err = meta.GetDatabaseOptions(ctx, connID, db)
		}
		a.post(func() {
			if err != nil {
				a.toastError(tr("database.loadFailed", "error", err.Error()))
				return
			}
			for _, def := range fields {
				pick := def.Default
				if v, ok := values[def.Key]; ok {
					pick = v
				}
				if req.mode == "edit" {
					req.orig[def.Key] = pick
				}
				f := &dbField{def: def, val: ui.NewSignal(pick), pick: ui.NewSignal(pick)}
				if pick == "" {
					f.pick.Set(dbDefaultPick())
				}
				req.fields = append(req.fields, f)
			}
			req.syncDependents()
			req.ready.Set(true)
			a.dbEditor.Set(req)
			a.refreshDBPreview(req)
		})
	}()
}

// askNewDatabase opens the editor for a new database on the given connection.
func (a *App) askNewDatabase(connID string) { a.openDatabaseEditor(connID, "") }

// askEditDatabase opens the editor prefilled with db's options.
func (a *App) askEditDatabase(connID, db string) { a.openDatabaseEditor(connID, db) }

func (r *dbEditorRequest) fieldByKey(key string) *dbField {
	for _, f := range r.fields {
		if f.def.Key == key {
			return f
		}
	}
	return nil
}

// choices are the labels the select offers: the empty "server default" entry
// followed by the driver's values (narrowed by the parent field, if any).
func (r *dbEditorRequest) choices(f *dbField) []string {
	out := []string{dbDefaultPick()}
	var raw []string
	if f.def.DependsOn != "" {
		if p := r.fieldByKey(f.def.DependsOn); p != nil {
			raw = f.def.OptionsBy[p.val.Get()]
		}
	} else {
		raw = f.def.Options
	}
	return append(out, raw...)
}

// setField writes a value and keeps the select label in sync.
func (r *dbEditorRequest) setField(f *dbField, v string) {
	f.val.Set(v)
	if v == "" {
		f.pick.Set(dbDefaultPick())
		return
	}
	f.pick.Set(v)
}

// pickField runs after the user chooses a label.
func (r *dbEditorRequest) pickField(f *dbField) {
	v := f.pick.Peek()
	if v == dbDefaultPick() {
		v = ""
	}
	r.setField(f, v)
	r.syncDependents()
}

// syncDependents snaps a dependent field to the parent's default when the
// current pick no longer belongs (MySQL charset → collation).
func (r *dbEditorRequest) syncDependents() {
	for _, f := range r.fields {
		if f.def.DependsOn == "" {
			continue
		}
		parent := r.fieldByKey(f.def.DependsOn)
		if parent == nil {
			continue
		}
		pv := parent.val.Peek()
		if pv == "" {
			if f.val.Peek() != "" {
				r.setField(f, "")
			}
			continue
		}
		options := f.def.OptionsBy[pv]
		cur := f.val.Peek()
		if cur != "" && slices.Contains(options, cur) {
			continue
		}
		def := f.def.DefaultBy[pv]
		if def != "" && slices.Contains(options, def) {
			r.setField(f, def)
		} else {
			r.setField(f, "")
		}
	}
}

// values returns every field's current value.
func (r *dbEditorRequest) values() map[string]string {
	out := make(map[string]string, len(r.fields))
	for _, f := range r.fields {
		out[f.def.Key] = f.val.Peek()
	}
	return out
}

// changed returns only the values that differ from the loaded ones (edit
// mode), which is exactly what AlterDatabaseSQL takes.
func (r *dbEditorRequest) changed() map[string]string {
	out := map[string]string{}
	for _, f := range r.fields {
		if f.val.Peek() != r.orig[f.def.Key] {
			out[f.def.Key] = f.val.Peek()
		}
	}
	return out
}

// refreshDBPreview renders the driver's DDL for the current form. Results of
// older requests are dropped by the sequence number.
func (a *App) refreshDBPreview(req *dbEditorRequest) {
	if a.deps.Metadata == nil {
		return
	}
	name := strings.TrimSpace(req.name.Peek())
	if name == "" {
		req.ddl.Set("-- " + bridge.Tr("database.enterName"))
		return
	}
	opts := req.values()
	if req.mode == "edit" {
		opts = req.changed()
		req.dirty.Set(len(opts) > 0)
		if len(opts) == 0 {
			req.ddl.Set("-- " + bridge.Tr("database.noChanges"))
			return
		}
	}
	req.seq++
	seq := req.seq
	meta := a.deps.Metadata
	connID, mode := req.connID, req.mode
	go func() {
		ctx := context.Background()
		var stmt string
		var err error
		if mode == "create" {
			stmt, err = meta.BuildCreateDatabase(ctx, connID, name, opts)
		} else {
			stmt, err = meta.BuildAlterDatabase(ctx, connID, name, opts)
		}
		a.post(func() {
			if seq != req.seq {
				return
			}
			if err != nil {
				req.ddl.Set("-- " + err.Error())
				return
			}
			req.ddl.Set(strings.TrimSpace(stmt))
		})
	}()
}

// validDatabaseName rejects the names the legacy editor rejected: spaces and
// dots would be misread as qualification, quotes/backticks as injection.
func validDatabaseName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if unicode.IsSpace(r) || r == '.' || r == '`' || r == '"' || r == '\'' {
			return false
		}
	}
	return true
}

func (a *App) submitDBEditor(req *dbEditorRequest) {
	if req == nil || req.busy.Peek() || a.deps.Metadata == nil {
		return
	}
	name := strings.TrimSpace(req.name.Peek())
	if name == "" {
		req.err.Set(bridge.Tr("database.nameRequired"))
		return
	}
	if !validDatabaseName(name) {
		req.err.Set(bridge.Tr("database.nameInvalid"))
		return
	}
	opts := req.values()
	if req.mode == "edit" {
		opts = req.changed()
		if len(opts) == 0 {
			return
		}
	}
	req.busy.Set(true)
	req.err.Set("")
	meta := a.deps.Metadata
	mode, connID := req.mode, req.connID
	go func() {
		ctx := context.Background()
		var err error
		if mode == "create" {
			_, err = meta.CreateDatabase(ctx, connID, name, opts)
		} else {
			_, err = meta.AlterDatabase(ctx, connID, name, opts)
		}
		a.post(func() {
			req.busy.Set(false)
			if err != nil {
				req.err.Set(err.Error())
				return
			}
			a.dbEditor.Set(nil)
			if mode == "create" {
				a.toast(tr("database.created", "name", name))
				a.loadTreeRoots()
			} else {
				a.toast(tr("database.updated", "name", name))
			}
		})
	}()
}

// dbDialogs installs the database editor dialog.
func (a *App) dbDialogs() {
	ui.DialogFor(a.dbEditor, func(req *dbEditorRequest, panel ui.Element) {
		panel.Style(s.Width(560))
		close := func() { a.dbEditor.Set(nil) }
		title := bridge.Tr("database.newTitle")
		if req.mode == "edit" {
			title = tr("database.editTitle", "name", req.db)
		}
		okLabel := bridge.Tr("database.create")
		if req.mode == "edit" {
			okLabel = bridge.Tr("common.save")
		}
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))

			ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(bridge.Tr("database.name")).Style(s.Width(90), fs(12),
					s.TextColor(colorTextSecondary), s.NoWrap(true))
				ui.TextInput(req.name).
					Placeholder(bridge.Tr("database.namePlaceholder")).
					Disabled(req.mode == "edit").
					OnChange(func() { a.refreshDBPreview(req) }).
					Style(s.Grow(1))
			})

			for _, f := range req.fields {
				f := f
				ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(trOr("databaseEditor.field."+f.def.Key, f.def.Label)).Style(s.Width(90), fs(12),
						s.TextColor(colorTextSecondary), s.NoWrap(true))
					ui.Select(f.pick, func() []string { return req.choices(f) }).
						Disabled(req.mode == "edit" && f.def.FixedOnAlter).
						Style(s.Grow(1)).
						OnChange(func() { req.pickField(f); a.refreshDBPreview(req) })
				})
			}

			ui.Text(bridge.Tr("database.preview")).Style(fs(11), s.TextColor(colorTextSecondary))
			ui.TextArea(req.ddl).ReadOnly(true).Lines(6, 12).
				Style(ddlText, s.Width(s.Fill), s.MinHeight(120), s.MaxHeight(260))

			ui.Show(func() bool { return req.err.Get() != "" }, func() {
				ui.Text(func() string { return req.err.Get() }).Style(fs(11),
					s.TextColor(colorDanger), s.LineHeight(1.35))
			}, func() {})

			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return req.busy.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Box().Style(s.Grow(1))
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(okLabel).Disabled(func() bool {
					return req.busy.Get() || (req.mode == "edit" && !req.dirty.Get())
				}).
					OnClick(func() { a.submitDBEditor(req) })
			})
		})
	})
}
