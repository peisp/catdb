package nativeapp

import (
	"context"
	"strconv"
	"strings"

	"catdb/internal/core/schemadiff"
	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/services"
	"catdb/locales"
)

func startStructureEdit(a *core.App, t *wtab.TableState) {
	if t == nil || t.EditingCols.Peek() {
		return
	}
	sum := t.Structure.Peek()
	if sum == nil {
		return
	}
	draft := make([]wtab.DraftColumn, 0, len(sum.Columns))
	for _, c := range sum.Columns {
		t.ColSeq++
		draft = append(draft, wtab.DraftColumn{Id: t.ColSeq, Col: schemadiff.Column{
			OrigName:        c.Name,
			Name:            c.Name,
			NativeType:      c.NativeType,
			Nullable:        c.Nullable,
			Default:         c.Default,
			IsPrimaryKey:    c.IsPrimaryKey,
			IsAutoIncrement: c.IsAutoIncrement,
			Comment:         c.Comment,
		}})
	}
	var indexes []wtab.DraftIndex
	for _, ix := range sum.Indexes {
		if ix.Primary {
			continue
		}
		t.IdxSeq++
		indexes = append(indexes, wtab.DraftIndex{Id: t.IdxSeq, Idx: schemadiff.Index{
			OrigName: ix.Name, Name: ix.Name, Columns: ix.Columns,
			Unique: ix.Unique, Type: ix.Type, Comment: ix.Comment,
		}})
	}
	var fks []wtab.DraftFK
	for _, fk := range sum.ForeignKeys {
		t.FKSeq++
		fks = append(fks, wtab.DraftFK{Id: t.FKSeq, Fk: schemadiff.ForeignKey{
			OrigName: fk.Name, Name: fk.Name, Columns: fk.Columns,
			ReferencedSchema: fk.ReferencedSchema, ReferencedTable: fk.ReferencedTable,
			ReferencedColumns: fk.ReferencedColumns, OnUpdate: fk.OnUpdate, OnDelete: fk.OnDelete,
		}})
	}
	t.DraftCols.Set(draft)
	t.DraftIdx.Set(indexes)
	t.DraftFKs.Set(fks)
	t.OptEngine.Set(sum.Options["engine"])
	t.OptCharset.Set(sum.Options["charset"])
	t.OptCollate.Set(sum.Options["collation"])
	t.OptComment.Set(sum.Comment)
	t.EditTab.Set(0)
	t.EditingCols.Set(true)
}

func cancelStructureEdit(a *core.App, t *wtab.TableState) {
	if t == nil {
		return
	}
	t.EditingCols.Set(false)
	t.DraftCols.Set(nil)
	t.DraftIdx.Set(nil)
	t.DraftFKs.Set(nil)
	t.OptEngine.Set("")
	t.OptCharset.Set("")
	t.OptCollate.Set("")
	t.OptComment.Set("")
}

func openColumnEditor(a *core.App, t *wtab.TableState, id int) {
	if t == nil || !t.EditingCols.Peek() {
		return
	}
	a.ColEdit.Set(&core.ColumnEditRequest{Tab: t.Tab, Id: id})
}

func saveDraftColumn(a *core.App, req *core.ColumnEditRequest, name, typ, def, comment string, nullable, pk, auto, hasDefault bool) {
	t := req.Tab.Table
	if t == nil {
		return
	}
	name, typ = strings.TrimSpace(name), strings.TrimSpace(typ)
	if name == "" || typ == "" {
		return
	}
	ui := uiDialect(a, t.ConnID)
	base, _, _ := splitColumnType(typ)
	if pk && ui.PrimaryKeyForcesNotNull {
		nullable = false
	}
	// Keep the dialect's auto-increment rules: only the allowed base types,
	// and at most the number of columns it permits.
	if auto && !autoTypeAllowed(ui, base) {
		auto = false
	}
	col := schemadiff.Column{
		Name:            name,
		NativeType:      typ,
		Nullable:        nullable,
		IsPrimaryKey:    pk,
		IsAutoIncrement: auto,
		Comment:         comment,
	}
	if hasDefault {
		d := def
		col.Default = &d
	}
	draft := append([]wtab.DraftColumn(nil), t.DraftCols.Peek()...)
	if auto && ui.AutoIncrement.MaxPerTable == 1 {
		for i := range draft {
			if draft[i].Id != req.Id {
				draft[i].Col.IsAutoIncrement = false
			}
		}
	}
	if req.Id == 0 {
		t.ColSeq++
		draft = append(draft, wtab.DraftColumn{Id: t.ColSeq, Col: col})
	} else {
		for i := range draft {
			if draft[i].Id == req.Id {
				col.OrigName = draft[i].Col.OrigName
				draft[i].Col = col
				break
			}
		}
	}
	t.DraftCols.Set(draft)
	a.ColEdit.Set(nil)
}

// uiDialect returns the driver's UI descriptor, or a zero one when the
// connection is gone.
func uiDialect(a *core.App, connID string) dbdriver.UIDialect {
	conn, ok := a.M.Lookup(connID)
	if !ok {
		return dbdriver.UIDialect{}
	}
	return a.Drivers[conn.Driver].UI
}

// splitColumnType reads "VARCHAR(64)" / "int unsigned" into its base type,
// parameters and modifier, as the column editor edits them separately.
func splitColumnType(native string) (base, params string, unsigned bool) {
	text := strings.TrimSpace(native)
	if strings.HasSuffix(strings.ToLower(text), " unsigned") {
		unsigned = true
		text = strings.TrimSpace(text[:len(text)-len(" unsigned")])
	}
	if open := strings.Index(text, "("); open >= 0 && strings.HasSuffix(text, ")") {
		base = strings.TrimSpace(text[:open])
		params = strings.TrimSpace(text[open+1 : len(text)-1])
		return base, params, unsigned
	}
	return text, "", unsigned
}

// composeColumnType builds the native type the editor's parts name.
func composeColumnType(base, params string, unsigned bool) string {
	base, params = strings.TrimSpace(base), strings.TrimSpace(params)
	out := base
	if params != "" {
		out += "(" + params + ")"
	}
	if unsigned {
		out += " unsigned"
	}
	return out
}

// columnTypeFormat finds a base type's params rules, ignoring case.
func columnTypeFormat(ui dbdriver.UIDialect, base string) dbdriver.UITypeFormat {
	for name, f := range ui.TypeFormats {
		if strings.EqualFold(name, base) {
			return f
		}
	}
	return dbdriver.UITypeFormat{}
}

// autoTypeAllowed reports whether the dialect allows auto-increment on base.
func autoTypeAllowed(ui dbdriver.UIDialect, base string) bool {
	if !ui.AutoIncrement.Supported {
		return false
	}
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

func deleteDraftColumn(a *core.App, t *wtab.TableState, id int) {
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

// optionMap reads the options tab, leaving blank fields for the diff to skip.
func optionMap(t *wtab.TableState) map[string]string {
	out := map[string]string{}
	if v := strings.TrimSpace(t.OptEngine.Peek()); v != "" {
		out["engine"] = v
	}
	if v := strings.TrimSpace(t.OptCharset.Peek()); v != "" {
		out["charset"] = v
	}
	if v := strings.TrimSpace(t.OptCollate.Peek()); v != "" {
		out["collation"] = v
	}
	return out
}

func previewStructureEdit(a *core.App, t *wtab.TableState) {
	if t == nil || t.Planning.Peek() || a.Deps.Metadata == nil {
		return
	}
	if t.Creating {
		previewCreateTable(a, t)
		return
	}
	sum := t.Structure.Peek()
	if sum == nil {
		return
	}
	req := services.AlterPlanRequest{
		DB: t.Db, Schema: t.Schema, Table: t.Table,
		Orig: *sum, OrigComment: sum.Comment,
		Draft: draftTable(t.DraftCols.Peek(), t.DraftIdx.Peek(), t.DraftFKs.Peek(),
			strings.TrimSpace(t.OptComment.Peek()), optionMap(t)),
	}
	t.Planning.Set(true)
	connID := t.ConnID
	meta := a.Deps.Metadata
	go func() {
		plan, err := meta.BuildAlterPlan(context.Background(), connID, req)
		core.Post(a, func() {
			t.Planning.Set(false)
			if err != nil {
				core.ToastError(a, locales.StructurePlanFailed(err.Error()))
				return
			}
			if len(plan.All) == 0 {
				core.Toast(a, locales.StructurePlanEmpty())
				return
			}
			a.AlterPreview.Set(&core.AlterPreviewState{Tab: t.Tab, Statements: plan.All, Plan: plan})
		})
	}()
}

// previewCreateTable renders the CREATE TABLE from the draft, with the same
// read-only preview and explicit apply step as ALTER.
func previewCreateTable(a *core.App, t *wtab.TableState) {
	if t == nil || a.Deps.Metadata == nil {
		return
	}
	name := strings.TrimSpace(t.Name.Peek())
	if name == "" {
		core.Toast(a, locales.StructureNeedName())
		return
	}
	draft := draftTable(t.DraftCols.Peek(), t.DraftIdx.Peek(), t.DraftFKs.Peek(),
		strings.TrimSpace(t.OptComment.Peek()), optionMap(t))
	req := services.CreateTableRequest{DB: t.Db, Schema: t.Schema, Table: name, Draft: draft}
	t.Planning.Set(true)
	connID := t.ConnID
	meta := a.Deps.Metadata
	go func() {
		sqlText, err := meta.BuildCreateTable(context.Background(), connID, req)
		core.Post(a, func() {
			t.Planning.Set(false)
			if err != nil {
				core.ToastError(a, locales.StructureCreateFailed(err.Error()))
				return
			}
			if strings.TrimSpace(sqlText) == "" {
				core.Toast(a, locales.StructureNeedColumns())
				return
			}
			a.AlterPreview.Set(&core.AlterPreviewState{
				Tab: t.Tab, Statements: []string{sqlText}, Create: true,
				Title: locales.StructureCreateTitle(),
			})
		})
	}()
}

func applyAlterPreview(a *core.App, st *core.AlterPreviewState, section string) {
	if st == nil || a.Deps.Query == nil {
		return
	}
	t := st.Tab.Table
	if t == nil || t.Altering.Peek() {
		return
	}
	stmts := st.Statements
	if !st.Create {
		stmts = alterSectionStatements(st.Plan, section)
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
	query := a.Deps.Query
	go func() {
		executed := 0
		var firstErr error
		for _, raw := range stmts {
			stmt := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), ";"))
			if stmt == "" {
				continue
			}
			res, err := query.RunQuery(context.Background(), connID, stmt, services.QueryOptions{})
			if res.Handle != "" {
				_ = query.Close(context.Background(), res.Handle)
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
				closeTabNow(a, t.Tab)
				reloadTableScope(a, db, schema)
				openTableTabAt(a, connID, db, schema, name, false)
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
			reloadStructure(a, t)
			loadTableData(a, t)
		})
	}()
}

// openIndexEditor opens the index editor: id 0 adds one.
func openIndexEditor(a *core.App, t *wtab.TableState, id int) {
	if t == nil || !t.EditingCols.Peek() {
		return
	}
	a.IndexEdit.Set(&core.IndexEditRequest{Tab: t.Tab, Id: id})
}

func saveDraftIndex(a *core.App, req *core.IndexEditRequest, name, typ, columns, comment string, unique bool) {
	t := req.Tab.Table
	if t == nil {
		return
	}
	name = strings.TrimSpace(name)
	cols := parseIndexColumns(columns)
	if name == "" || len(cols) == 0 {
		return
	}
	idx := schemadiff.Index{Name: name, Unique: unique, Type: strings.TrimSpace(typ),
		Comment: strings.TrimSpace(comment)}
	idx.Columns = cols
	list := append([]wtab.DraftIndex(nil), t.DraftIdx.Peek()...)
	if req.Id == 0 {
		t.IdxSeq++
		list = append(list, wtab.DraftIndex{Id: t.IdxSeq, Idx: idx})
	} else {
		for i := range list {
			if list[i].Id == req.Id {
				idx.OrigName = list[i].Idx.OrigName
				// Keep the order of a column whose direction the editor's
				// text does not name, and the index properties it does not
				// edit.
				idx.Primary = list[i].Idx.Primary
				for j := range idx.Columns {
					if idx.Columns[j].Order != "" {
						continue
					}
					for _, old := range list[i].Idx.Columns {
						if old.Name == idx.Columns[j].Name {
							idx.Columns[j].Order = old.Order
							break
						}
					}
				}
				list[i].Idx = idx
				break
			}
		}
	}
	t.DraftIdx.Set(list)
	a.IndexEdit.Set(nil)
}

// parseIndexColumns reads "col_a, col_b DESC" into index columns: an ASC or
// DESC suffix sets the direction, anything else is part of the name.
func parseIndexColumns(text string) []dbdriver.IndexColumn {
	parts := strings.Split(text, ",")
	out := make([]dbdriver.IndexColumn, 0, len(parts))
	for _, part := range parts {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		col := dbdriver.IndexColumn{}
		last := strings.ToUpper(fields[len(fields)-1])
		if len(fields) > 1 && (last == "ASC" || last == "DESC") {
			col.Order = last
			fields = fields[:len(fields)-1]
		}
		col.Name = strings.Join(fields, " ")
		if col.Name != "" {
			out = append(out, col)
		}
	}
	return out
}

func deleteDraftIndex(a *core.App, t *wtab.TableState, id int) {
	if t == nil {
		return
	}
	list := t.DraftIdx.Peek()
	out := make([]wtab.DraftIndex, 0, len(list))
	for _, d := range list {
		if d.Id != id {
			out = append(out, d)
		}
	}
	t.DraftIdx.Set(out)
}

func openFKEditor(a *core.App, t *wtab.TableState, id int) {
	if t == nil || !t.EditingCols.Peek() {
		return
	}
	a.FKEdit.Set(&core.FKEditRequest{Tab: t.Tab, Id: id})
}

func saveDraftFK(a *core.App, req *core.FKEditRequest, name, columns, refSchema, refTable, refColumns, onUpdate, onDelete string) {
	t := req.Tab.Table
	if t == nil {
		return
	}
	name = strings.TrimSpace(name)
	refTable = strings.TrimSpace(refTable)
	cols, refCols := splitNames(columns), splitNames(refColumns)
	if name == "" || refTable == "" || len(cols) == 0 || len(refCols) == 0 {
		return
	}
	fk := schemadiff.ForeignKey{
		Name: name, Columns: cols, ReferencedSchema: strings.TrimSpace(refSchema),
		ReferencedTable: refTable, ReferencedColumns: refCols,
		OnUpdate: strings.TrimSpace(onUpdate), OnDelete: strings.TrimSpace(onDelete),
	}
	list := append([]wtab.DraftFK(nil), t.DraftFKs.Peek()...)
	if req.Id == 0 {
		t.FKSeq++
		list = append(list, wtab.DraftFK{Id: t.FKSeq, Fk: fk})
	} else {
		for i := range list {
			if list[i].Id == req.Id {
				fk.OrigName = list[i].Fk.OrigName
				list[i].Fk = fk
				break
			}
		}
	}
	t.DraftFKs.Set(list)
	a.FKEdit.Set(nil)
}

func deleteDraftFK(a *core.App, t *wtab.TableState, id int) {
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

// alterSectionKeys are the preview's sections in execution order.
var alterSectionKeys = []string{"all", "columns", "indexes", "fks", "options"}

// alterSectionStatements returns the statements of one preview section.
func alterSectionStatements(plan services.AlterPlanResult, section string) []string {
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
		t.OptEngine.Set(resume.Engine)
		t.OptCharset.Set(resume.Charset)
		t.OptCollate.Set(resume.Collate)
		t.OptComment.Set(resume.Comment)
	case "options":
		t.DraftCols.Set(resume.Cols)
		t.DraftIdx.Set(resume.Idx)
		t.DraftFKs.Set(resume.Fks)
	}
}

// moveDraftColumn moves a column draft one place up or down, which changes
// the column order in the generated DDL.
func moveDraftColumn(a *core.App, t *wtab.TableState, id, delta int) {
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
