package core

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/services"
	"catdb/locales"
)

// CellViewReq is one value a dialog shows whole, as the grids clip long
// values to one line.
type CellViewReq struct {
	Column string
	Row    int // 1-based, 0 for none
	Value  string
	// Null says the value is SQL NULL rather than the text "NULL", which the
	// dialog marks so the two do not read the same.
	Null bool
}

// CellEditRequest is one long value being edited in a sheet: the table cell
// and where it sits, for the title.
type CellEditRequest struct {
	Tab    *wtab.WorkspaceTab
	Cell   *wtab.TableCell
	Column string
	Row    int
}

// DataToolRequest opens the data tools dialog: transfer, structure sync or
// data sync, prefilled from the active table tab when there is one.
type DataToolRequest struct {
	Mode         int
	SourceConnID string
	SourceDB     string
	SourceSchema string
	Table        string
}

// DBEditorRequest is the create/edit-database dialog's state. The driver
// describes the option form (charset/collation for MySQL, owner/template for
// Postgres); the values live in one signal per field.
type DBEditorRequest struct {
	ConnID string
	Mode   string // "create" | "edit"
	Db     string

	Fields []*DBField
	Orig   map[string]string

	Name  *ui.Signal[string]
	Ddl   *ui.Signal[string]
	Err   *ui.Signal[string]
	Busy  *ui.Signal[bool]
	Seq   int
	Ready *ui.Signal[bool]
	Dirty *ui.Signal[bool]
}

// DBField is one option row: the driver's descriptor plus the chosen value
// and the label shown by the select (the empty value reads as "server
// default").
type DBField struct {
	Def  dbdriver.DatabaseOptionField
	Val  *ui.Signal[string]
	Pick *ui.Signal[string]
}

func (r *DBEditorRequest) FieldByKey(key string) *DBField {
	for _, f := range r.Fields {
		if f.Def.Key == key {
			return f
		}
	}
	return nil
}

// Choices are the labels the select offers: the empty "server default" entry
// followed by the driver's values (narrowed by the parent field, if any).
func (r *DBEditorRequest) Choices(f *DBField) []string {
	out := []string{DBDefaultPick()}
	var raw []string
	if f.Def.DependsOn != "" {
		if p := r.FieldByKey(f.Def.DependsOn); p != nil {
			raw = f.Def.OptionsBy[p.Val.Get()]
		}
	} else {
		raw = f.Def.Options
	}
	return append(out, raw...)
}

// SetField writes a value and keeps the select label in sync.
func (r *DBEditorRequest) SetField(f *DBField, v string) {
	f.Val.Set(v)
	if v == "" {
		f.Pick.Set(DBDefaultPick())
		return
	}
	f.Pick.Set(v)
}

// PickField runs after the user chooses a label.
func (r *DBEditorRequest) PickField(f *DBField) {
	v := f.Pick.Peek()
	if v == DBDefaultPick() {
		v = ""
	}
	r.SetField(f, v)
	r.SyncDependents()
}

// SyncDependents snaps a dependent field to the parent's default when the
// current pick no longer belongs (MySQL charset → collation).
func (r *DBEditorRequest) SyncDependents() {
	for _, f := range r.Fields {
		if f.Def.DependsOn == "" {
			continue
		}
		parent := r.FieldByKey(f.Def.DependsOn)
		if parent == nil {
			continue
		}
		pv := parent.Val.Peek()
		if pv == "" {
			if f.Val.Peek() != "" {
				r.SetField(f, "")
			}
			continue
		}
		options := f.Def.OptionsBy[pv]
		cur := f.Val.Peek()
		if cur != "" && slices.Contains(options, cur) {
			continue
		}
		def := f.Def.DefaultBy[pv]
		if def != "" && slices.Contains(options, def) {
			r.SetField(f, def)
		} else {
			r.SetField(f, "")
		}
	}
}

// Values returns every field's current value.
func (r *DBEditorRequest) Values() map[string]string {
	out := make(map[string]string, len(r.Fields))
	for _, f := range r.Fields {
		out[f.Def.Key] = f.Val.Peek()
	}
	return out
}

// Changed returns only the values that differ from the loaded ones (edit
// mode), which is exactly what AlterDatabaseSQL takes.
func (r *DBEditorRequest) Changed() map[string]string {
	out := map[string]string{}
	for _, f := range r.Fields {
		if f.Val.Peek() != r.Orig[f.Def.Key] {
			out[f.Def.Key] = f.Val.Peek()
		}
	}
	return out
}

// LaunchAuthRequest is one pending `-con` authentication prompt. The broker
// parked the launch until resolveLaunchAuth answers it.
type LaunchAuthRequest struct {
	ID     string
	Name   string
	User   string
	Passwd *ui.Signal[string]
}

// BulkCloseRequest is a pending close of several tabs, some with unsaved
// changes.
type BulkCloseRequest struct {
	Tabs  []*wtab.WorkspaceTab
	Dirty int
}

// ConnectRunRequest is a pending "connect and run" prompt for a query tab
// whose connection is not open. Explain asks for the plan instead of rows.
type ConnectRunRequest struct {
	ConnID        string
	Tab           *wtab.WorkspaceTab
	SelectionOnly bool
	Explain       bool
}

// ColumnEditRequest opens the column editor: id 0 adds a column.
type ColumnEditRequest struct {
	Tab *wtab.WorkspaceTab
	Id  int
}

type IndexEditRequest struct {
	Tab *wtab.WorkspaceTab
	Id  int
}

type FKEditRequest struct {
	Tab *wtab.WorkspaceTab
	Id  int
}

// AlterPreviewState carries the generated ALTER statements to their dialog.
type AlterPreviewState struct {
	Tab        *wtab.WorkspaceTab
	Statements []string
	Plan       services.AlterPlanResult
	Create     bool
	Title      string
}

// TableRenameRequest names the table being renamed and, when the dialog was
// opened from its table tab, that tab. open controls whether the renamed table
// is opened afterwards (false for the overview, which stays put).
type TableRenameRequest struct {
	ConnID, Db, Schema, Table string
	Tab                       *wtab.WorkspaceTab
	Open                      bool
	Name                      *ui.Signal[string]
}

// TableDropRequest names the table to drop and its tab, when open.
type TableDropRequest struct {
	ConnID, Db, Schema, Table string
	Tab                       *wtab.WorkspaceTab
}

// TableTruncateRequest names the table to clear and its tab, when open.
type TableTruncateRequest struct {
	ConnID, Db, Schema, Table string
	Tab                       *wtab.WorkspaceTab
}

// ExportRequest is one export: a table tab, or a query tab's SQL.
type ExportRequest struct {
	Tab *wtab.WorkspaceTab
	Sql string
}

// DBDefaultPick is the select label that stands for an empty option value.
func DBDefaultPick() string { return locales.DatabaseDefaultOption() }
