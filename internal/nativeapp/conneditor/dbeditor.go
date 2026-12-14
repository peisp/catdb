package conneditor

import (
	"context"
	"strings"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// openDatabaseEditor loads the driver's option form, then shows the dialog.
// db empty means create mode.
func openDatabaseEditor(a *core.App, connID, db string) {
	if a.Deps.Metadata == nil || connID == "" || a.DBEditor.Peek() != nil {
		return
	}
	req := &core.DBEditorRequest{
		ConnID: connID,
		Mode:   "create",
		Db:     db,
		Name:   ui.NewSignal(""),
		Ddl:    ui.NewSignal("-- …"),
		Err:    ui.NewSignal(""),
		Busy:   ui.NewSignal(false),
		Ready:  ui.NewSignal(false),
		Dirty:  ui.NewSignal(false),
		Orig:   map[string]string{},
	}
	if db != "" {
		req.Mode = "edit"
		req.Name.Set(db)
	}
	meta := a.Deps.Metadata
	go func() {
		ctx := context.Background()
		fields, err := meta.ListDatabaseOptionFields(ctx, connID)
		var values map[string]string
		if err == nil && db != "" {
			values, err = meta.GetDatabaseOptions(ctx, connID, db)
		}
		core.Post(a, func() {
			if err != nil {
				core.ToastError(a, locales.DatabaseLoadFailed(err.Error()))
				return
			}
			for _, def := range fields {
				pick := def.Default
				if v, ok := values[def.Key]; ok {
					pick = v
				}
				if req.Mode == "edit" {
					req.Orig[def.Key] = pick
				}
				f := &core.DBField{Def: def, Val: ui.NewSignal(pick), Pick: ui.NewSignal(pick)}
				if pick == "" {
					f.Pick.Set(core.DBDefaultPick())
				}
				req.Fields = append(req.Fields, f)
			}
			req.SyncDependents()
			req.Ready.Set(true)
			a.DBEditor.Set(req)
			refreshDBPreview(a, req)
		})
	}()
}

// AskNewDatabase opens the editor for a new database on the given connection.
func AskNewDatabase(a *core.App, connID string) { openDatabaseEditor(a, connID, "") }

// AskEditDatabase opens the editor prefilled with db's options.
func AskEditDatabase(a *core.App, connID, db string) { openDatabaseEditor(a, connID, db) }

// refreshDBPreview renders the driver's DDL for the current form. Results of
// older requests are dropped by the sequence number.
func refreshDBPreview(a *core.App, req *core.DBEditorRequest) {
	if a.Deps.Metadata == nil {
		return
	}
	name := strings.TrimSpace(req.Name.Peek())
	if name == "" {
		req.Ddl.Set("-- " + locales.DatabaseEnterName())
		return
	}
	opts := req.Values()
	if req.Mode == "edit" {
		opts = req.Changed()
		req.Dirty.Set(len(opts) > 0)
		if len(opts) == 0 {
			req.Ddl.Set("-- " + locales.DatabaseNoChanges())
			return
		}
	}
	req.Seq++
	seq := req.Seq
	meta := a.Deps.Metadata
	connID, mode := req.ConnID, req.Mode
	go func() {
		ctx := context.Background()
		var stmt string
		var err error
		if mode == "create" {
			stmt, err = meta.BuildCreateDatabase(ctx, connID, name, opts)
		} else {
			stmt, err = meta.BuildAlterDatabase(ctx, connID, name, opts)
		}
		core.Post(a, func() {
			if seq != req.Seq {
				return
			}
			if err != nil {
				req.Ddl.Set("-- " + err.Error())
				return
			}
			req.Ddl.Set(strings.TrimSpace(stmt))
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

func SubmitDBEditor(a *core.App, req *core.DBEditorRequest) {
	if req == nil || req.Busy.Peek() || a.Deps.Metadata == nil {
		return
	}
	name := strings.TrimSpace(req.Name.Peek())
	if name == "" {
		req.Err.Set(locales.DatabaseNameRequired())
		return
	}
	if !validDatabaseName(name) {
		req.Err.Set(locales.DatabaseNameInvalid())
		return
	}
	opts := req.Values()
	if req.Mode == "edit" {
		opts = req.Changed()
		if len(opts) == 0 {
			return
		}
	}
	req.Busy.Set(true)
	req.Err.Set("")
	meta := a.Deps.Metadata
	mode, connID := req.Mode, req.ConnID
	go func() {
		ctx := context.Background()
		var err error
		if mode == "create" {
			_, err = meta.CreateDatabase(ctx, connID, name, opts)
		} else {
			_, err = meta.AlterDatabase(ctx, connID, name, opts)
		}
		core.Post(a, func() {
			req.Busy.Set(false)
			if err != nil {
				req.Err.Set(err.Error())
				return
			}
			a.DBEditor.Set(nil)
			if mode == "create" {
				core.Toast(a, locales.DatabaseCreated(name))
				a.Actions.ReloadTreeRoots()
			} else {
				core.Toast(a, locales.DatabaseUpdated(name))
			}
		})
	}()
}

// DBDialogs installs the database editor dialog.
func DBDialogs(a *core.App) {
	ui.DialogFor(a.DBEditor, func(req *core.DBEditorRequest, panel ui.Element) {
		panel.Style(s.Width(560))
		close := func() { a.DBEditor.Set(nil) }
		title := locales.DatabaseNewTitle()
		if req.Mode == "edit" {
			title = locales.DatabaseEditTitle(req.Db)
		}
		okLabel := locales.DatabaseCreate()
		if req.Mode == "edit" {
			okLabel = locales.CommonSave()
		}
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(title).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))

			ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(locales.DatabaseName()).Style(s.Width(90), widgets.Fs(12),
					s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
				ui.TextInput(req.Name).
					Placeholder(locales.DatabaseNamePlaceholder()).
					Disabled(req.Mode == "edit").
					OnChange(func() { refreshDBPreview(a, req) }).
					Style(s.Grow(1))
			})

			for _, f := range req.Fields {
				f := f
				ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text(core.TrOr("databaseEditor.field."+f.Def.Key, f.Def.Label)).Style(s.Width(90), widgets.Fs(12),
						s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
					ui.Select(f.Pick, func() []string { return req.Choices(f) }).
						Disabled(req.Mode == "edit" && f.Def.FixedOnAlter).
						Style(s.Grow(1)).
						OnChange(func() { req.PickField(f); refreshDBPreview(a, req) })
				})
			}

			ui.Text(locales.DatabasePreview()).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
			widgets.DDLCode(req.Ddl, locales.DatabasePreview()).
				Style(s.Width(s.Fill), s.Height(150), s.Radius(6), s.BorderWidth(1),
					s.BorderColor(widgets.ColorSeparator), s.Overflow(s.Clip))

			ui.Show(func() bool { return req.Err.Get() != "" }, func() {
				ui.Text(func() string { return req.Err.Get() }).Style(widgets.Fs(11),
					s.TextColor(widgets.ColorDanger), s.LineHeight(1.35))
			}, func() {})

			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return req.Busy.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(okLabel).Disabled(func() bool {
					return req.Busy.Get() || (req.Mode == "edit" && !req.Dirty.Get())
				}).
					OnClick(func() { SubmitDBEditor(a, req) })
			})
		})
	})
}
