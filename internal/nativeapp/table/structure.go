package table

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/core/schemadiff"
	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/services"
	"catdb/locales"
)

func StartStructureEdit(a *core.App, t *wtab.TableState) {
	if t == nil || t.EditingCols.Peek() {
		return
	}
	sum := t.Structure.Peek()
	if sum == nil {
		return
	}
	draft := make([]wtab.DraftColumn, 0, len(sum.Columns))
	dialect := core.UIDialect(a, t.ConnID)
	for _, c := range sum.Columns {
		t.ColSeq++
		draft = append(draft, newColumnDraft(t.ColSeq, schemadiff.Column{
			OrigName:        c.Name,
			Name:            c.Name,
			NativeType:      c.NativeType,
			Nullable:        c.Nullable,
			Default:         c.Default,
			IsPrimaryKey:    c.IsPrimaryKey,
			IsAutoIncrement: c.IsAutoIncrement,
			Comment:         c.Comment,
		}, dialect))
	}
	var indexes []wtab.DraftIndex
	for _, ix := range sum.Indexes {
		t.IdxSeq++
		indexes = append(indexes, newIndexDraft(t.IdxSeq, schemadiff.Index{
			OrigName: ix.Name, Name: ix.Name, Columns: ix.Columns,
			Unique: ix.Unique, Primary: ix.Primary, Type: ix.Type, Comment: ix.Comment,
		}))
	}
	var fks []wtab.DraftFK
	for _, fk := range sum.ForeignKeys {
		t.FKSeq++
		fks = append(fks, newFKDraft(t.FKSeq, schemadiff.ForeignKey{
			OrigName: fk.Name, Name: fk.Name, Columns: fk.Columns,
			ReferencedSchema: fk.ReferencedSchema, ReferencedTable: fk.ReferencedTable,
			ReferencedColumns: fk.ReferencedColumns, OnUpdate: fk.OnUpdate, OnDelete: fk.OnDelete,
		}))
	}
	t.DraftCols.Set(draft)
	t.DraftIdx.Set(indexes)
	pickStructureIndex(t, indexes)
	t.DraftFKs.Set(fks)
	t.OptEngine.Set(sum.Options["engine"])
	t.OptCharset.Set(sum.Options["charset"])
	t.OptCollate.Set(sum.Options["collation"])
	t.OptComment.Set(sum.Comment)
	t.EditingCols.Set(true)
}

// ResetStructureDraft drops every staged edit and starts again from the
// structure last loaded from the server. A new table goes back to its single
// default column; its name and tab stay.
func ResetStructureDraft(a *core.App, t *wtab.TableState) {
	if t == nil {
		return
	}
	StopStructurePlan(t)
	t.StructurePlan.Set(nil)
	t.CreateSQL.Set("")
	t.PlanErr.Set("")
	if t.Creating {
		t.DraftCols.Set(nil)
		t.DraftIdx.Set(nil)
		t.DraftFKs.Set(nil)
		t.OptEngine.Set("")
		t.OptCharset.Set("")
		t.OptCollate.Set("")
		t.OptComment.Set("")
		t.EditingCols.Set(true)
		AddDraftColumn(a, t)
		return
	}
	if t.Structure.Peek() == nil {
		return
	}
	t.EditingCols.Set(false)
	StartStructureEdit(a, t)
}

// StopStructurePlan cancels a pending preview and makes any build already in
// flight obsolete. The structure editor calls it when it goes away.
func StopStructurePlan(t *wtab.TableState) {
	if t == nil {
		return
	}
	t.PlanGen++
	if t.PlanCancel != nil {
		t.PlanCancel()
		t.PlanCancel = nil
	}
	t.Planning.Set(false)
}

// newColumnDraft makes a row of the structure draft with the inline fields
// that show and edit its column definition.
func newColumnDraft(id int, col schemadiff.Column, dialect dbdriver.UIDialect) wtab.DraftColumn {
	d := wtab.DraftColumn{Id: id, Col: col, Edit: wtab.NewColumnDraftFields()}
	syncColumnDraftFields(d.Edit, col, dialect)
	return d
}

// equalDraftColumns compares the definitions, not the derived inline fields,
// so signaling a slice never churns the table's editable cells.
func equalDraftColumns(a, b []wtab.DraftColumn) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Id != b[i].Id || !reflect.DeepEqual(a[i].Col, b[i].Col) {
			return false
		}
	}
	return true
}

// equalDraftIndexes and equalDraftFKs compare definitions for the same reason.
func equalDraftIndexes(a, b []wtab.DraftIndex) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Id != b[i].Id || !reflect.DeepEqual(a[i].Idx, b[i].Idx) {
			return false
		}
	}
	return true
}

func equalDraftFKs(a, b []wtab.DraftFK) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Id != b[i].Id || !reflect.DeepEqual(a[i].Fk, b[i].Fk) {
			return false
		}
	}
	return true
}

// syncColumnDraftFields brings a row's editable fields to the state of its
// definition, for the initial draft and after an apply reloads the columns.
func syncColumnDraftFields(f *wtab.ColumnDraftFields, col schemadiff.Column, dialect dbdriver.UIDialect) {
	if f == nil {
		return
	}
	base, params, unsigned := SplitColumnTypeFor(dialect, col.NativeType)
	f.Name.Set(col.Name)
	f.Base.Set(base)
	f.Params.Set(params)
	f.Unsigned.Set(unsigned)
	f.NotNull.Set(!col.Nullable)
	f.PrimaryKey.Set(col.IsPrimaryKey)
	f.AutoIncrement.Set(col.IsAutoIncrement)
	def := ""
	if col.Default != nil {
		def = *col.Default
		if def == "" {
			// The editor spells an empty-string default as '', since a blank
			// input now means that the column has no default at all.
			def = "''"
		}
	}
	f.Default.Set(def)
	f.Comment.Set(col.Comment)
}

func newIndexDraft(id int, idx schemadiff.Index) wtab.DraftIndex {
	d := wtab.DraftIndex{Id: id, Idx: idx, Edit: wtab.NewIndexDraftFields()}
	syncIndexDraftFields(d.Edit, idx)
	return d
}

func syncIndexDraftFields(f *wtab.IndexDraftFields, idx schemadiff.Index) {
	if f == nil {
		return
	}
	f.Name.Set(idx.Name)
	f.Type.Set(idx.Type)
	f.Cols.Set(indexColumnDrafts(idx.Columns))
	f.Comment.Set(idx.Comment)
	f.Unique.Set(idx.Unique)
}

// indexColumnDrafts makes the editable rows of an index's columns.
func indexColumnDrafts(cols []dbdriver.IndexColumn) []wtab.IndexColumnDraft {
	out := make([]wtab.IndexColumnDraft, 0, len(cols))
	for i, c := range cols {
		out = append(out, wtab.IndexColumnDraft{
			Id: i + 1, Name: ui.NewSignal(c.Name), Order: ui.NewSignal(c.Order),
		})
	}
	return out
}

// pickStructureIndex selects the first editable index, or the primary when
// that is all the table has. A selection still present is kept.
func pickStructureIndex(t *wtab.TableState, list []wtab.DraftIndex) {
	if t == nil || t.IndexSel == nil {
		return
	}
	if len(list) == 0 {
		t.IndexSel.Set(0)
		return
	}
	current := t.IndexSel.Peek()
	for _, d := range list {
		if d.Id == current {
			return
		}
	}
	chosen := list[0].Id
	for _, d := range list {
		if !d.Idx.Primary {
			chosen = d.Id
			break
		}
	}
	t.IndexSel.Set(chosen)
}

func newFKDraft(id int, fk schemadiff.ForeignKey) wtab.DraftFK {
	d := wtab.DraftFK{Id: id, Fk: fk, Edit: wtab.NewFKDraftFields()}
	syncFKDraftFields(d.Edit, fk)
	return d
}

func syncFKDraftFields(f *wtab.FKDraftFields, fk schemadiff.ForeignKey) {
	if f == nil {
		return
	}
	f.Name.Set(fk.Name)
	f.Columns.Set(strings.Join(fk.Columns, ", "))
	f.ReferencedSchema.Set(fk.ReferencedSchema)
	f.ReferencedTable.Set(fk.ReferencedTable)
	f.ReferencedColumns.Set(strings.Join(fk.ReferencedColumns, ", "))
	f.OnUpdate.Set(fk.OnUpdate)
	f.OnDelete.Set(fk.OnDelete)
}

// emptyColumnDraft is the next column's definition: the dialect's own default
// type and parameters, as its UIDialect descriptor names them.
func emptyColumnDraft(ui dbdriver.UIDialect) schemadiff.Column {
	base := strings.TrimSpace(ui.DefaultColumnType)
	params := strings.TrimSpace(ui.DefaultColumnParams)
	if base == "" {
		for _, g := range ui.TypeGroups {
			if len(g.Types) > 0 {
				base = g.Types[0]
				break
			}
		}
	}
	if base == "" {
		base = "VARCHAR"
	}
	return schemadiff.Column{
		NativeType: ComposeColumnType(strings.ToUpper(base), params, false),
		Nullable:   true,
	}
}

// AddDraftColumn appends a column with the dialect's default type, ready to be
// named in the inline row.
func AddDraftColumn(a *core.App, t *wtab.TableState) {
	if t == nil || !t.EditingCols.Peek() {
		return
	}
	t.ColSeq++
	list := append([]wtab.DraftColumn(nil), t.DraftCols.Peek()...)
	dialect := core.UIDialect(a, t.ConnID)
	list = append(list, newColumnDraft(t.ColSeq, emptyColumnDraft(dialect), dialect))
	t.DraftCols.Set(list)
}

// AddDraftIndex appends a new index with one empty column slot and shows it
// in the master-detail editor.
func AddDraftIndex(a *core.App, t *wtab.TableState) {
	if t == nil || !t.EditingCols.Peek() {
		return
	}
	t.IdxSeq++
	list := append([]wtab.DraftIndex(nil), t.DraftIdx.Peek()...)
	list = append(list, newIndexDraft(t.IdxSeq, schemadiff.Index{
		Columns: []dbdriver.IndexColumn{{}},
	}))
	t.DraftIdx.Set(list)
	if t.IndexSel != nil {
		t.IndexSel.Set(t.IdxSeq)
	}
}

// AddDraftIndexColumn appends an empty column row to an index.
func AddDraftIndexColumn(a *core.App, t *wtab.TableState, indexID int) {
	if t == nil || !t.EditingCols.Peek() {
		return
	}
	list := append([]wtab.DraftIndex(nil), t.DraftIdx.Peek()...)
	for i := range list {
		if list[i].Id != indexID || list[i].Edit == nil {
			continue
		}
		rows := append([]wtab.IndexColumnDraft(nil), list[i].Edit.Cols.Peek()...)
		next := 1
		for _, row := range rows {
			if row.Id >= next {
				next = row.Id + 1
			}
		}
		rows = append(rows, wtab.IndexColumnDraft{Id: next, Name: ui.NewSignal(""), Order: ui.NewSignal("")})
		list[i].Edit.Cols.Set(rows)
		t.DraftIdx.Set(list)
		ApplyDraftIndexEdit(a, t, indexID)
		t.DraftIdx.Notify()
		return
	}
}

// DeleteDraftIndexColumn removes one column row from an index.
func DeleteDraftIndexColumn(a *core.App, t *wtab.TableState, indexID, columnID int) {
	if t == nil || !t.EditingCols.Peek() {
		return
	}
	list := append([]wtab.DraftIndex(nil), t.DraftIdx.Peek()...)
	for i := range list {
		if list[i].Id != indexID || list[i].Edit == nil || list[i].Idx.Primary {
			continue
		}
		rows := make([]wtab.IndexColumnDraft, 0, len(list[i].Edit.Cols.Peek()))
		for _, row := range list[i].Edit.Cols.Peek() {
			if row.Id != columnID {
				rows = append(rows, row)
			}
		}
		list[i].Edit.Cols.Set(rows)
		t.DraftIdx.Set(list)
		ApplyDraftIndexEdit(a, t, indexID)
		t.DraftIdx.Notify()
		return
	}
}

// MoveDraftIndexColumn moves an index column one place up or down. The order
// is the order the index is declared in.
func MoveDraftIndexColumn(a *core.App, t *wtab.TableState, indexID, columnID, delta int) {
	if t == nil || delta == 0 || !t.EditingCols.Peek() {
		return
	}
	list := append([]wtab.DraftIndex(nil), t.DraftIdx.Peek()...)
	for i := range list {
		if list[i].Id != indexID || list[i].Edit == nil || list[i].Idx.Primary {
			continue
		}
		rows := append([]wtab.IndexColumnDraft(nil), list[i].Edit.Cols.Peek()...)
		for j := range rows {
			if rows[j].Id != columnID {
				continue
			}
			k := j + delta
			if k < 0 || k >= len(rows) {
				return
			}
			rows[j], rows[k] = rows[k], rows[j]
			list[i].Edit.Cols.Set(rows)
			t.DraftIdx.Set(list)
			ApplyDraftIndexEdit(a, t, indexID)
			t.DraftIdx.Notify()
			return
		}
		return
	}
}

// ReorderDraftIndexColumns moves index columns to the place a drag dropped
// them, keeping the order the index declares.
func ReorderDraftIndexColumns(a *core.App, t *wtab.TableState, indexID int, rows []int, to int) {
	if t == nil || len(rows) == 0 || !t.EditingCols.Peek() {
		return
	}
	list := append([]wtab.DraftIndex(nil), t.DraftIdx.Peek()...)
	for i := range list {
		if list[i].Id != indexID || list[i].Edit == nil || list[i].Idx.Primary {
			continue
		}
		cols := append([]wtab.IndexColumnDraft(nil), list[i].Edit.Cols.Peek()...)
		cols = ui.MoveItems(cols, rows, to)
		list[i].Edit.Cols.Set(cols)
		t.DraftIdx.Set(list)
		ApplyDraftIndexEdit(a, t, indexID)
		t.DraftIdx.Notify()
		return
	}
}

// AddDraftFK appends an empty foreign key whose referenced schema starts at
// this table's namespace, as the legacy editor did.
func AddDraftFK(a *core.App, t *wtab.TableState) {
	if t == nil || !t.EditingCols.Peek() {
		return
	}
	t.FKSeq++
	list := append([]wtab.DraftFK(nil), t.DraftFKs.Peek()...)
	list = append(list, newFKDraft(t.FKSeq, schemadiff.ForeignKey{
		ReferencedSchema: draftNamespace(t),
	}))
	t.DraftFKs.Set(list)
}

func draftNamespace(t *wtab.TableState) string {
	if t == nil {
		return ""
	}
	if t.Schema != "" {
		return t.Schema
	}
	return t.Db
}

// ApplyDraftColumnEdit copies a row's inline fields into its column
// definition, enforcing the dialect's primary-key, unsigned and
// auto-increment rules on the way. It reports whether the definition changed.
func ApplyDraftColumnEdit(a *core.App, t *wtab.TableState, id int) bool {
	if t == nil {
		return false
	}
	draft := t.DraftCols.Peek()
	idx := -1
	for i := range draft {
		if draft[i].Id == id {
			idx = i
			break
		}
	}
	if idx < 0 || draft[idx].Edit == nil {
		return false
	}
	d := &draft[idx]
	before := d.Col
	f := d.Edit
	dialect := core.UIDialect(a, t.ConnID)
	name := strings.TrimSpace(f.Name.Peek())
	base := strings.TrimSpace(f.Base.Peek())
	params := strings.TrimSpace(f.Params.Peek())
	format := ColumnTypeFormat(dialect, base)

	// Moving to a type that carries no parameters, or a different kind of
	// parameter, drops what was typed for the previous type.
	oldBase, _, _ := SplitColumnTypeFor(dialect, d.Col.NativeType)
	if !strings.EqualFold(oldBase, base) {
		oldFormat := ColumnTypeFormat(dialect, oldBase)
		if format.Kind == "none" || oldFormat.Kind != format.Kind {
			if params != "" {
				params = ""
				f.Params.Set("")
			}
		}
	}
	unsigned := f.Unsigned.Peek() && dialect.HasUnsigned && format.SupportsUnsigned
	if unsigned != f.Unsigned.Peek() {
		f.Unsigned.Set(unsigned)
	}
	nullable := !f.NotNull.Peek()
	pk := f.PrimaryKey.Peek()
	if pk && dialect.PrimaryKeyForcesNotNull {
		nullable = false
		f.NotNull.Set(true)
	}
	auto := f.AutoIncrement.Peek()
	if auto && !AutoTypeAllowed(dialect, base) {
		auto = false
		f.AutoIncrement.Set(false)
	}
	if auto && dialect.AutoIncrement.MaxPerTable == 1 {
		for i := range draft {
			if draft[i].Id == id {
				continue
			}
			other := &draft[i]
			if other.Edit != nil && other.Edit.AutoIncrement.Peek() {
				other.Edit.AutoIncrement.Set(false)
			}
			other.Col.IsAutoIncrement = false
		}
	}
	col := schemadiff.Column{
		OrigName:        d.Col.OrigName,
		Name:            name,
		NativeType:      ComposeColumnType(base, params, unsigned),
		Nullable:        nullable,
		IsPrimaryKey:    pk,
		IsAutoIncrement: auto,
		Comment:         f.Comment.Peek(),
	}
	if def := strings.TrimSpace(f.Default.Peek()); def != "" {
		if def == "''" {
			def = ""
		}
		col.Default = &def
	}
	d.Col = col
	return !reflect.DeepEqual(before, d.Col)
}

// ApplyDraftIndexEdit copies an index's fields and column rows into its
// definition. It reports whether the definition changed.
func ApplyDraftIndexEdit(a *core.App, t *wtab.TableState, id int) bool {
	if t == nil {
		return false
	}
	draft := t.DraftIdx.Peek()
	idx := -1
	for i := range draft {
		if draft[i].Id == id {
			idx = i
			break
		}
	}
	if idx < 0 || draft[idx].Edit == nil {
		return false
	}
	d := &draft[idx]
	before := d.Idx
	f := d.Edit
	cols := make([]dbdriver.IndexColumn, 0, len(f.Cols.Peek()))
	for _, c := range f.Cols.Peek() {
		name := strings.TrimSpace(c.Name.Peek())
		if name == "" {
			continue
		}
		cols = append(cols, dbdriver.IndexColumn{
			Name: name, Order: strings.ToUpper(strings.TrimSpace(c.Order.Peek())),
		})
	}
	d.Idx = schemadiff.Index{
		OrigName: d.Idx.OrigName,
		Name:     strings.TrimSpace(f.Name.Peek()),
		Columns:  cols,
		Unique:   f.Unique.Peek(),
		Primary:  d.Idx.Primary,
		Type:     strings.TrimSpace(f.Type.Peek()),
		Comment:  strings.TrimSpace(f.Comment.Peek()),
	}
	return !reflect.DeepEqual(before, d.Idx)
}

// ApplyDraftFKEdit copies a foreign-key row's text and actions into its
// definition. It reports whether the definition changed.
func ApplyDraftFKEdit(a *core.App, t *wtab.TableState, id int) bool {
	if t == nil {
		return false
	}
	list := t.DraftFKs.Peek()
	at := -1
	for i := range list {
		if list[i].Id == id {
			at = i
			break
		}
	}
	if at < 0 || list[at].Edit == nil {
		return false
	}
	d := &list[at]
	before := d.Fk
	f := d.Edit
	d.Fk = schemadiff.ForeignKey{
		OrigName:          d.Fk.OrigName,
		Name:              strings.TrimSpace(f.Name.Peek()),
		Columns:           splitNames(f.Columns.Peek()),
		ReferencedSchema:  strings.TrimSpace(f.ReferencedSchema.Peek()),
		ReferencedTable:   strings.TrimSpace(f.ReferencedTable.Peek()),
		ReferencedColumns: splitNames(f.ReferencedColumns.Peek()),
		OnUpdate:          strings.TrimSpace(f.OnUpdate.Peek()),
		OnDelete:          strings.TrimSpace(f.OnDelete.Peek()),
	}
	return !reflect.DeepEqual(before, d.Fk)
}

// SplitColumnType reads "VARCHAR(64)" / "int unsigned" into its base type,
// parameters and modifier, as the column editor edits them separately. It
// also understands trailing array and time-zone modifiers, so a PostgreSQL
// "timestamp(6) with time zone" edits as "timestamp with time zone" + "6".
func SplitColumnType(native string) (base, params string, unsigned bool) {
	text := strings.TrimSpace(native)
	if strings.HasSuffix(strings.ToLower(text), " unsigned") {
		unsigned = true
		text = strings.TrimSpace(text[:len(text)-len(" unsigned")])
	}
	core, suffix := splitTypeModifiers(text)
	if open := strings.Index(core, "("); open >= 0 && strings.HasSuffix(core, ")") {
		base = strings.TrimSpace(core[:open]) + suffix
		params = strings.TrimSpace(core[open+1 : len(core)-1])
		return base, params, unsigned
	}
	return text, "", unsigned
}

// splitTypeModifiers peels a native type's trailing modifier off its core:
// array suffixes ("[]") and PostgreSQL's "with(out) time zone". The suffix
// keeps its original spelling so Compose can put it back.
func splitTypeModifiers(text string) (core, suffix string) {
	core = strings.TrimSpace(text)
	arrays := ""
	for strings.HasSuffix(core, "[]") {
		arrays = "[]" + arrays
		core = strings.TrimSpace(strings.TrimSuffix(core, "[]"))
	}
	low := strings.ToLower(core)
	for _, tail := range []string{" with time zone", " without time zone"} {
		if strings.HasSuffix(low, tail) {
			suffix = core[len(core)-len(tail):]
			core = strings.TrimSpace(core[:len(core)-len(tail)])
			break
		}
	}
	return core, suffix + arrays
}

// ComposeColumnType builds the native type the editor's parts name.
func ComposeColumnType(base, params string, unsigned bool) string {
	base, params = strings.TrimSpace(base), strings.TrimSpace(params)
	core, suffix := splitTypeModifiers(base)
	out := core
	if params != "" {
		out += "(" + params + ")"
	}
	out += suffix
	if unsigned {
		out += " unsigned"
	}
	return out
}

// SplitColumnTypeFor is SplitColumnType with the dialect's type aliases
// applied, so the editor shows a catalog type (PostgreSQL's "character
// varying" as VARCHAR).
func SplitColumnTypeFor(ui dbdriver.UIDialect, native string) (base, params string, unsigned bool) {
	base, params, unsigned = SplitColumnType(native)
	return canonicalTypeBase(ui, base), params, unsigned
}

// canonicalTypeBase folds a dialect type alias while keeping its array
// suffix. The editor composes the canonical spelling from then on; the
// driver's NormalizeType keeps an unchanged column from diffing.
func canonicalTypeBase(ui dbdriver.UIDialect, base string) string {
	base = strings.TrimSpace(base)
	if len(ui.TypeAliases) == 0 {
		return base
	}
	core, arrays := base, ""
	for strings.HasSuffix(core, "[]") {
		arrays += "[]"
		core = strings.TrimSpace(strings.TrimSuffix(core, "[]"))
	}
	if alias, ok := ui.TypeAliases[strings.ToUpper(core)]; ok {
		return alias + arrays
	}
	return base
}

// ColumnTypeFormat finds a base type's params rules, ignoring case.
func ColumnTypeFormat(ui dbdriver.UIDialect, base string) dbdriver.UITypeFormat {
	base = canonicalTypeBase(ui, base)
	for strings.HasSuffix(base, "[]") {
		base = strings.TrimSpace(strings.TrimSuffix(base, "[]"))
	}
	for name, f := range ui.TypeFormats {
		if strings.EqualFold(name, base) {
			if f.Kind == "" {
				f.Kind = "none"
			}
			return f
		}
	}
	return dbdriver.UITypeFormat{Kind: "none"}
}

// AutoTypeAllowed reports whether the dialect allows auto-increment on base.
func AutoTypeAllowed(ui dbdriver.UIDialect, base string) bool {
	if !ui.AutoIncrement.Supported {
		return false
	}
	base = canonicalTypeBase(ui, base)
	if len(ui.AutoIncrement.BaseTypes) == 0 {
		return true
	}
	for _, t := range ui.AutoIncrement.BaseTypes {
		if strings.EqualFold(t, base) {
			return true
		}
	}
	return false
}

// draftColumnError names the first thing that keeps the column draft from
// making valid DDL, or "" when it is ready.
func draftColumnError(a *core.App, t *wtab.TableState) string {
	if t == nil {
		return ""
	}
	draft := t.DraftCols.Peek()
	if len(draft) == 0 {
		return locales.StructureNeedColumns()
	}
	dialect := core.UIDialect(a, t.ConnID)
	for _, d := range draft {
		name, base, params := d.Col.Name, "", ""
		if d.Edit != nil {
			name, base, params = d.Edit.Name.Peek(), d.Edit.Base.Peek(), d.Edit.Params.Peek()
		} else {
			base, params, _ = SplitColumnTypeFor(dialect, d.Col.NativeType)
		}
		name, base = strings.TrimSpace(name), strings.TrimSpace(base)
		if name == "" {
			return locales.StructureColumnNameRequired()
		}
		if base == "" {
			return locales.StructureColumnTypeRequired(name)
		}
		if ColumnTypeFormat(dialect, base).ParamsRequired && strings.TrimSpace(params) == "" {
			return locales.StructureColumnParamsRequired(name)
		}
	}
	return ""
}

func draftIndexError(t *wtab.TableState) string {
	for _, d := range t.DraftIdx.Peek() {
		if d.Idx.Primary {
			continue
		}
		name, columns := d.Idx.Name, len(d.Idx.Columns)
		if d.Edit != nil {
			name, columns = d.Edit.Name.Peek(), 0
			for _, row := range d.Edit.Cols.Peek() {
				if strings.TrimSpace(row.Name.Peek()) != "" {
					columns++
				}
			}
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return locales.StructureIndexNameRequired()
		}
		if columns == 0 {
			return locales.StructureIndexColumnsRequired(name)
		}
	}
	return ""
}

func draftFKError(t *wtab.TableState) string {
	for _, d := range t.DraftFKs.Peek() {
		name := d.Fk.Name
		columns, refTable, refColumns := strings.Join(d.Fk.Columns, ", "), d.Fk.ReferencedTable, strings.Join(d.Fk.ReferencedColumns, ", ")
		if d.Edit != nil {
			name = d.Edit.Name.Peek()
			columns = d.Edit.Columns.Peek()
			refTable = d.Edit.ReferencedTable.Peek()
			refColumns = d.Edit.ReferencedColumns.Peek()
		}
		name = strings.TrimSpace(name)
		if name == "" {
			return locales.StructureFkNameRequired()
		}
		if len(splitNames(columns)) == 0 {
			return locales.StructureFkColumnsRequired(name)
		}
		if strings.TrimSpace(refTable) == "" {
			return locales.StructureFkRefTableRequired(name)
		}
		if len(splitNames(refColumns)) == 0 {
			return locales.StructureFkRefColumnsRequired(name)
		}
	}
	return ""
}

// DraftError names the first missing part of the whole structure draft, or ""
// when it is ready to preview.
func DraftError(a *core.App, t *wtab.TableState) string {
	if t == nil {
		return ""
	}
	if problem := draftColumnError(a, t); problem != "" {
		return problem
	}
	if problem := draftIndexError(t); problem != "" {
		return problem
	}
	return draftFKError(t)
}

// syncDraftStructure materializes every inline row before a plan is built, so
// a field whose cell is out of view still reaches the DDL.
func syncDraftStructure(a *core.App, t *wtab.TableState) {
	for _, d := range t.DraftCols.Peek() {
		ApplyDraftColumnEdit(a, t, d.Id)
	}
	for _, d := range t.DraftIdx.Peek() {
		ApplyDraftIndexEdit(a, t, d.Id)
	}
	for _, d := range t.DraftFKs.Peek() {
		ApplyDraftFKEdit(a, t, d.Id)
	}
}

func DeleteDraftColumn(a *core.App, t *wtab.TableState, id int) {
	if t == nil {
		return
	}
	draft := t.DraftCols.Peek()
	out := make([]wtab.DraftColumn, 0, len(draft))
	for _, d := range draft {
		if d.Id != id {
			out = append(out, d)
		}
	}
	t.DraftCols.Set(out)
}

// draftTable turns the column draft into the full table draft BuildAlterPlan
// expects, keeping the loaded indexes and foreign keys untouched so the diff
// cannot drop them.
func draftTable(draft []wtab.DraftColumn, indexes []wtab.DraftIndex, fks []wtab.DraftFK, comment string, options map[string]string) schemadiff.Table {
	out := schemadiff.Table{Comment: comment, Options: options}
	for _, d := range draft {
		out.Columns = append(out.Columns, d.Col)
	}
	for _, d := range indexes {
		out.Indexes = append(out.Indexes, d.Idx)
	}
	for _, d := range fks {
		out.ForeignKeys = append(out.ForeignKeys, d.Fk)
	}
	return out
}

// optionMap reads the options tab's dialect-supported fields, leaving blank
// fields for the diff to skip.
func optionMap(t *wtab.TableState, dialect dbdriver.UIDialect) map[string]string {
	out := map[string]string{}
	for _, key := range dialect.TableOptions {
		var sig *ui.Signal[string]
		switch key {
		case "engine":
			sig = t.OptEngine
		case "charset":
			sig = t.OptCharset
		case "collation":
			sig = t.OptCollate
		}
		if sig == nil {
			continue
		}
		if v := strings.TrimSpace(sig.Peek()); v != "" {
			out[key] = v
		}
	}
	return out
}

// ScheduleStructurePlan refreshes the live SQL after a short pause, so a
// keystroke does not ask the backend to diff the whole table for every
// character typed. The timer runs on the window's main thread.
func ScheduleStructurePlan(a *core.App, t *wtab.TableState) {
	if t == nil || a == nil || a.Deps.Metadata == nil || !t.EditingCols.Peek() {
		return
	}
	t.PlanGen++
	gen := t.PlanGen
	if t.PlanCancel != nil {
		t.PlanCancel()
		t.PlanCancel = nil
	}
	t.Planning.Set(true)
	t.PlanCancel = ui.Current().After(180*time.Millisecond, func() {
		t.PlanCancel = nil
		if t.PlanGen != gen {
			return
		}
		buildStructurePlan(a, t, gen)
	})
}

// buildStructurePlan gathers the draft, validates it and asks the metadata
// service for the matching DDL. A result whose generation is no longer current
// belongs to an older draft and is thrown away.
func buildStructurePlan(a *core.App, t *wtab.TableState, gen int) {
	syncDraftStructure(a, t)
	if t.PlanGen != gen {
		return
	}
	if t.Altering.Peek() {
		t.Planning.Set(false)
		return
	}
	dialect := core.UIDialect(a, t.ConnID)
	if problem := DraftError(a, t); problem != "" {
		t.Planning.Set(false)
		t.StructurePlan.Set(nil)
		t.CreateSQL.Set("")
		t.PlanErr.Set(problem)
		return
	}
	if t.Creating {
		name := strings.TrimSpace(t.Name.Peek())
		if name == "" {
			t.Planning.Set(false)
			t.StructurePlan.Set(nil)
			t.CreateSQL.Set("")
			t.PlanErr.Set(locales.StructureNeedName())
			return
		}
		draft := draftTable(t.DraftCols.Peek(), t.DraftIdx.Peek(), t.DraftFKs.Peek(),
			strings.TrimSpace(t.OptComment.Peek()), optionMap(t, dialect))
		req := services.CreateTableRequest{DB: t.Db, Schema: t.Schema, Table: name, Draft: draft}
		connID := t.ConnID
		meta := a.Deps.Metadata
		go func() {
			sqlText, err := meta.BuildCreateTable(context.Background(), connID, req)
			core.Post(a, func() {
				if t.PlanGen != gen {
					return
				}
				t.Planning.Set(false)
				if err != nil {
					t.StructurePlan.Set(nil)
					t.CreateSQL.Set("")
					t.PlanErr.Set(locales.StructureCreateFailed(err.Error()))
					return
				}
				t.StructurePlan.Set(nil)
				t.CreateSQL.Set(strings.TrimSpace(sqlText))
				t.PlanErr.Set("")
			})
		}()
		return
	}
	sum := t.Structure.Peek()
	if sum == nil {
		t.Planning.Set(false)
		return
	}
	req := services.AlterPlanRequest{
		DB: t.Db, Schema: t.Schema, Table: t.Table,
		Orig: *sum, OrigComment: sum.Comment,
		Draft: draftTable(t.DraftCols.Peek(), t.DraftIdx.Peek(), t.DraftFKs.Peek(),
			strings.TrimSpace(t.OptComment.Peek()), optionMap(t, dialect)),
	}
	connID := t.ConnID
	meta := a.Deps.Metadata
	go func() {
		plan, err := meta.BuildAlterPlan(context.Background(), connID, req)
		core.Post(a, func() {
			if t.PlanGen != gen {
				return
			}
			t.Planning.Set(false)
			if err != nil {
				t.StructurePlan.Set(nil)
				t.CreateSQL.Set("")
				t.PlanErr.Set(locales.StructurePlanFailed(err.Error()))
				return
			}
			t.CreateSQL.Set("")
			t.PlanErr.Set("")
			t.StructurePlan.Set(&plan)
		})
	}()
}

// StructureSection maps the visible editor tab to the plan section its SQL
// applies. The DDL tab has none.
func StructureSection(editTab int) string {
	switch editTab {
	case 0:
		return "columns"
	case 1:
		return "indexes"
	case 2:
		return "fks"
	case 3:
		return "options"
	}
	return ""
}

// ConfirmStructureApply opens the confirmation for the active tab's live
// section. It never re-plans: the panel already shows exactly what will run.
func ConfirmStructureApply(a *core.App, t *wtab.TableState) {
	if t == nil || t.Planning.Peek() || t.Altering.Peek() {
		return
	}
	if t.Creating {
		sqlText := strings.TrimSpace(t.CreateSQL.Peek())
		if sqlText == "" {
			if problem := t.PlanErr.Peek(); problem != "" {
				core.Toast(a, problem)
			} else {
				core.Toast(a, locales.StructurePlanEmpty())
			}
			return
		}
		a.AlterPreview.Set(&core.AlterPreviewState{
			Tab: t.Tab, Statements: []string{sqlText}, Create: true,
			Section: "all", Title: locales.StructureCreateTable(),
		})
		return
	}
	plan := t.StructurePlan.Peek()
	section := StructureSection(t.EditTab.Peek())
	if plan == nil || section == "" {
		core.Toast(a, locales.StructurePlanEmpty())
		return
	}
	stmts := AlterSectionStatements(*plan, section)
	if len(stmts) == 0 {
		core.Toast(a, locales.StructurePlanEmpty())
		return
	}
	a.AlterPreview.Set(&core.AlterPreviewState{
		Tab: t.Tab, Statements: stmts, Plan: *plan, Section: section,
		Title: structureApplyTitle(section),
	})
}

// structureApplyTitle says which tab's changes the confirmation will apply.
func structureApplyTitle(section string) string {
	switch section {
	case "columns":
		return locales.StructureApplyColumnChanges()
	case "indexes":
		return locales.StructureApplyIndexChanges()
	case "fks":
		return locales.StructureApplyForeignKeyChanges()
	case "options":
		return locales.StructureApplyTableOptions()
	}
	return locales.StructureApply()
}

func ApplyAlterPreview(a *core.App, st *core.AlterPreviewState, section string) {
	if st == nil || a.Deps.Query == nil {
		return
	}
	t := st.Tab.Table
	if t == nil || t.Altering.Peek() {
		return
	}
	stmts := st.Statements
	if !st.Create {
		stmts = AlterSectionStatements(st.Plan, section)
	}
	if len(stmts) == 0 {
		core.Toast(a, locales.StructurePlanEmpty())
		return
	}
	if !st.Create && section != "all" {
		resume := snapshotStructureDrafts(t)
		resume.Applied = section
		t.ResumeDraft = resume
	}
	a.AlterPreview.Set(nil)
	t.Altering.Set(true)
	connID := t.ConnID
	svc := a.Deps.Query
	go func() {
		executed := 0
		var firstErr error
		for _, raw := range stmts {
			stmt := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), ";"))
			if stmt == "" {
				continue
			}
			res, err := svc.RunQuery(context.Background(), connID, stmt, services.QueryOptions{})
			if res.Handle != "" {
				_ = svc.Close(context.Background(), res.Handle)
			}
			if err != nil {
				firstErr = err
				break
			}
			executed++
		}
		core.Post(a, func() {
			t.Altering.Set(false)
			if st.Create {
				if firstErr != nil {
					core.ToastError(a, locales.StructureCreateFailed(firstErr.Error()))
					return
				}
				name := strings.TrimSpace(t.Name.Peek())
				connID, db, schema := t.ConnID, t.Db, t.Schema
				query.CloseTabNow(a, t.Tab)
				reloadTableScope(a, db, schema)
				OpenTableTabAt(a, connID, db, schema, name, false)
				core.Toast(a, locales.StructureTableCreated(name))
				return
			}
			if firstErr != nil {
				t.ResumeDraft = nil
				core.ToastError(a, locales.StructureApplyFailed(strconv.Itoa(executed), strconv.Itoa(len(stmts)), firstErr.Error()))
				return
			}
			core.Toast(a, locales.StructureApplied(strconv.Itoa(executed)))
			t.EditingCols.Set(false)
			ReloadStructure(a, t)
			reloadOpenDataTabs(a, t.ConnID, t.Db, t.Schema, t.Table)
		})
	}()
}

func DeleteDraftIndex(a *core.App, t *wtab.TableState, id int) {
	if t == nil {
		return
	}
	list := t.DraftIdx.Peek()
	for _, d := range list {
		if d.Id == id && d.Idx.Primary {
			return
		}
	}
	out := make([]wtab.DraftIndex, 0, len(list))
	for _, d := range list {
		if d.Id != id {
			out = append(out, d)
		}
	}
	t.DraftIdx.Set(out)
	pickStructureIndex(t, out)
}

func DeleteDraftFK(a *core.App, t *wtab.TableState, id int) {
	if t == nil {
		return
	}
	list := t.DraftFKs.Peek()
	out := make([]wtab.DraftFK, 0, len(list))
	for _, d := range list {
		if d.Id != id {
			out = append(out, d)
		}
	}
	t.DraftFKs.Set(out)
}

// splitNames parses comma/space separated names.
func splitNames(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\n' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// AlterSectionKeys are the preview's sections in execution order.
var AlterSectionKeys = []string{"all", "columns", "indexes", "fks", "options"}

// AlterSectionStatements returns the statements of one preview section.
func AlterSectionStatements(plan services.AlterPlanResult, section string) []string {
	switch section {
	case "columns":
		return plan.Columns
	case "indexes":
		return plan.Indexes
	case "fks":
		return plan.ForeignKeys
	case "options":
		return plan.Options
	}
	return plan.All
}

// snapshotStructureDrafts records every draft before a reload, so the
// sections the user did not apply keep their edits.
func snapshotStructureDrafts(t *wtab.TableState) *wtab.StructureResume {
	return &wtab.StructureResume{
		Cols:    append([]wtab.DraftColumn(nil), t.DraftCols.Peek()...),
		Idx:     append([]wtab.DraftIndex(nil), t.DraftIdx.Peek()...),
		Fks:     append([]wtab.DraftFK(nil), t.DraftFKs.Peek()...),
		Engine:  t.OptEngine.Peek(),
		Charset: t.OptCharset.Peek(),
		Collate: t.OptCollate.Peek(),
		Comment: t.OptComment.Peek(),
	}
}

// restoreStructureResume puts back the drafts of the sections the user did
// not apply, after startStructureEdit rebuilt all of them from the server.
func restoreStructureResume(a *core.App, t *wtab.TableState, resume *wtab.StructureResume) {
	if t == nil || resume == nil {
		return
	}
	switch resume.Applied {
	case "columns":
		t.DraftIdx.Set(resume.Idx)
		pickStructureIndex(t, resume.Idx)
		t.DraftFKs.Set(resume.Fks)
		t.OptEngine.Set(resume.Engine)
		t.OptCharset.Set(resume.Charset)
		t.OptCollate.Set(resume.Collate)
		t.OptComment.Set(resume.Comment)
	case "indexes":
		t.DraftCols.Set(resume.Cols)
		t.DraftFKs.Set(resume.Fks)
		t.OptEngine.Set(resume.Engine)
		t.OptCharset.Set(resume.Charset)
		t.OptCollate.Set(resume.Collate)
		t.OptComment.Set(resume.Comment)
	case "fks":
		t.DraftCols.Set(resume.Cols)
		t.DraftIdx.Set(resume.Idx)
		pickStructureIndex(t, resume.Idx)
		t.OptEngine.Set(resume.Engine)
		t.OptCharset.Set(resume.Charset)
		t.OptCollate.Set(resume.Collate)
		t.OptComment.Set(resume.Comment)
	case "options":
		t.DraftCols.Set(resume.Cols)
		t.DraftIdx.Set(resume.Idx)
		pickStructureIndex(t, resume.Idx)
		t.DraftFKs.Set(resume.Fks)
	}
}

// MoveDraftColumn moves a column draft one place up or down, which changes
// the column order in the generated DDL.
func MoveDraftColumn(a *core.App, t *wtab.TableState, id, delta int) {
	if t == nil || delta == 0 {
		return
	}
	list := append([]wtab.DraftColumn(nil), t.DraftCols.Peek()...)
	for i := range list {
		if list[i].Id != id {
			continue
		}
		j := i + delta
		if j < 0 || j >= len(list) {
			return
		}
		list[i], list[j] = list[j], list[i]
		t.DraftCols.Set(list)
		return
	}
}
