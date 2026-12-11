package nativeapp

import (
	"context"
	"strconv"
	"strings"

	"catdb/bridge"
	"catdb/internal/core/schemadiff"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
)

// draftColumn is one editable column of the structure draft; id keeps its
// identity while the user renames it.
type draftColumn struct {
	id  int
	col schemadiff.Column
}

// columnEditRequest opens the column editor: id 0 adds a column.
type columnEditRequest struct {
	tab *workspaceTab
	id  int
}

type draftIndex struct {
	id  int
	idx schemadiff.Index
}

type draftFK struct {
	id int
	fk schemadiff.ForeignKey
}

type indexEditRequest struct {
	tab *workspaceTab
	id  int
}

type fkEditRequest struct {
	tab *workspaceTab
	id  int
}

// alterPreviewState carries the generated ALTER statements to their dialog.
type alterPreviewState struct {
	tab        *workspaceTab
	statements []string
	plan       services.AlterPlanResult
	create     bool
	title      string
}

// structureResume keeps the drafts a per-section ALTER must not lose when
// the structure reloads; applied names the section to take fresh instead.
type structureResume struct {
	applied string
	cols    []draftColumn
	idx     []draftIndex
	fks     []draftFK
	engine  string
	charset string
	collate string
	comment string
}

func (a *App) startStructureEdit(t *tableState) {
	if t == nil || t.editingCols.Peek() {
		return
	}
	sum := t.structure.Peek()
	if sum == nil {
		return
	}
	draft := make([]draftColumn, 0, len(sum.Columns))
	for _, c := range sum.Columns {
		t.colSeq++
		draft = append(draft, draftColumn{id: t.colSeq, col: schemadiff.Column{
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
	var indexes []draftIndex
	for _, ix := range sum.Indexes {
		if ix.Primary {
			continue
		}
		t.idxSeq++
		indexes = append(indexes, draftIndex{id: t.idxSeq, idx: schemadiff.Index{
			OrigName: ix.Name, Name: ix.Name, Columns: ix.Columns,
			Unique: ix.Unique, Type: ix.Type, Comment: ix.Comment,
		}})
	}
	var fks []draftFK
	for _, fk := range sum.ForeignKeys {
		t.fkSeq++
		fks = append(fks, draftFK{id: t.fkSeq, fk: schemadiff.ForeignKey{
			OrigName: fk.Name, Name: fk.Name, Columns: fk.Columns,
			ReferencedSchema: fk.ReferencedSchema, ReferencedTable: fk.ReferencedTable,
			ReferencedColumns: fk.ReferencedColumns, OnUpdate: fk.OnUpdate, OnDelete: fk.OnDelete,
		}})
	}
	t.draftCols.Set(draft)
	t.draftIdx.Set(indexes)
	t.draftFKs.Set(fks)
	t.optEngine.Set(sum.Options["engine"])
	t.optCharset.Set(sum.Options["charset"])
	t.optCollate.Set(sum.Options["collation"])
	t.optComment.Set(sum.Comment)
	t.editTab.Set(0)
	t.editingCols.Set(true)
}

func (a *App) cancelStructureEdit(t *tableState) {
	if t == nil {
		return
	}
	t.editingCols.Set(false)
	t.draftCols.Set(nil)
	t.draftIdx.Set(nil)
	t.draftFKs.Set(nil)
	t.optEngine.Set("")
	t.optCharset.Set("")
	t.optCollate.Set("")
	t.optComment.Set("")
}

func (a *App) openColumnEditor(t *tableState, id int) {
	if t == nil || !t.editingCols.Peek() {
		return
	}
	a.colEdit.Set(&columnEditRequest{tab: t.tab, id: id})
}

func (a *App) saveDraftColumn(req *columnEditRequest, name, typ, def, comment string, nullable, pk, auto, hasDefault bool) {
	t := req.tab.table
	if t == nil {
		return
	}
	name, typ = strings.TrimSpace(name), strings.TrimSpace(typ)
	if name == "" || typ == "" {
		return
	}
	ui := a.uiDialect(t.connID)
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
	draft := append([]draftColumn(nil), t.draftCols.Peek()...)
	if auto && ui.AutoIncrement.MaxPerTable == 1 {
		for i := range draft {
			if draft[i].id != req.id {
				draft[i].col.IsAutoIncrement = false
			}
		}
	}
	if req.id == 0 {
		t.colSeq++
		draft = append(draft, draftColumn{id: t.colSeq, col: col})
	} else {
		for i := range draft {
			if draft[i].id == req.id {
				col.OrigName = draft[i].col.OrigName
				draft[i].col = col
				break
			}
		}
	}
	t.draftCols.Set(draft)
	a.colEdit.Set(nil)
}

// uiDialect returns the driver's UI descriptor, or a zero one when the
// connection is gone.
func (a *App) uiDialect(connID string) dbdriver.UIDialect {
	conn, ok := a.m.lookup(connID)
	if !ok {
		return dbdriver.UIDialect{}
	}
	return a.drivers[conn.Driver].UI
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

func (a *App) deleteDraftColumn(t *tableState, id int) {
	if t == nil {
		return
	}
	draft := t.draftCols.Peek()
	out := make([]draftColumn, 0, len(draft))
	for _, d := range draft {
		if d.id != id {
			out = append(out, d)
		}
	}
	t.draftCols.Set(out)
}

// draftTable turns the column draft into the full table draft BuildAlterPlan
// expects, keeping the loaded indexes and foreign keys untouched so the diff
// cannot drop them.
func draftTable(draft []draftColumn, indexes []draftIndex, fks []draftFK, comment string, options map[string]string) schemadiff.Table {
	out := schemadiff.Table{Comment: comment, Options: options}
	for _, d := range draft {
		out.Columns = append(out.Columns, d.col)
	}
	for _, d := range indexes {
		out.Indexes = append(out.Indexes, d.idx)
	}
	for _, d := range fks {
		out.ForeignKeys = append(out.ForeignKeys, d.fk)
	}
	return out
}

// optionMap reads the options tab, leaving blank fields for the diff to skip.
func optionMap(t *tableState) map[string]string {
	out := map[string]string{}
	if v := strings.TrimSpace(t.optEngine.Peek()); v != "" {
		out["engine"] = v
	}
	if v := strings.TrimSpace(t.optCharset.Peek()); v != "" {
		out["charset"] = v
	}
	if v := strings.TrimSpace(t.optCollate.Peek()); v != "" {
		out["collation"] = v
	}
	return out
}

func (a *App) previewStructureEdit(t *tableState) {
	if t == nil || t.planning.Peek() || a.deps.Metadata == nil {
		return
	}
	if t.creating {
		a.previewCreateTable(t)
		return
	}
	sum := t.structure.Peek()
	if sum == nil {
		return
	}
	req := services.AlterPlanRequest{
		DB: t.db, Schema: t.schema, Table: t.table,
		Orig: *sum, OrigComment: sum.Comment,
		Draft: draftTable(t.draftCols.Peek(), t.draftIdx.Peek(), t.draftFKs.Peek(),
			strings.TrimSpace(t.optComment.Peek()), optionMap(t)),
	}
	t.planning.Set(true)
	connID := t.connID
	meta := a.deps.Metadata
	go func() {
		plan, err := meta.BuildAlterPlan(context.Background(), connID, req)
		a.post(func() {
			t.planning.Set(false)
			if err != nil {
				a.toastError(tr("structure.planFailed", "error", err.Error()))
				return
			}
			if len(plan.All) == 0 {
				a.toast(bridge.Tr("structure.planEmpty"))
				return
			}
			a.alterPreview.Set(&alterPreviewState{tab: t.tab, statements: plan.All, plan: plan})
		})
	}()
}

// previewCreateTable renders the CREATE TABLE from the draft, with the same
// read-only preview and explicit apply step as ALTER.
func (a *App) previewCreateTable(t *tableState) {
	if t == nil || a.deps.Metadata == nil {
		return
	}
	name := strings.TrimSpace(t.name.Peek())
	if name == "" {
		a.toast(bridge.Tr("structure.needName"))
		return
	}
	draft := draftTable(t.draftCols.Peek(), t.draftIdx.Peek(), t.draftFKs.Peek(),
		strings.TrimSpace(t.optComment.Peek()), optionMap(t))
	req := services.CreateTableRequest{DB: t.db, Schema: t.schema, Table: name, Draft: draft}
	t.planning.Set(true)
	connID := t.connID
	meta := a.deps.Metadata
	go func() {
		sqlText, err := meta.BuildCreateTable(context.Background(), connID, req)
		a.post(func() {
			t.planning.Set(false)
			if err != nil {
				a.toastError(tr("structure.createFailed", "error", err.Error()))
				return
			}
			if strings.TrimSpace(sqlText) == "" {
				a.toast(bridge.Tr("structure.needColumns"))
				return
			}
			a.alterPreview.Set(&alterPreviewState{
				tab: t.tab, statements: []string{sqlText}, create: true,
				title: bridge.Tr("structure.createTitle"),
			})
		})
	}()
}

func (a *App) applyAlterPreview(st *alterPreviewState, section string) {
	if st == nil || a.deps.Query == nil {
		return
	}
	t := st.tab.table
	if t == nil || t.altering.Peek() {
		return
	}
	stmts := st.statements
	if !st.create {
		stmts = alterSectionStatements(st.plan, section)
	}
	if len(stmts) == 0 {
		a.toast(bridge.Tr("structure.planEmpty"))
		return
	}
	if !st.create && section != "all" {
		resume := snapshotStructureDrafts(t)
		resume.applied = section
		t.resumeDraft = resume
	}
	a.alterPreview.Set(nil)
	t.altering.Set(true)
	connID := t.connID
	query := a.deps.Query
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
		a.post(func() {
			t.altering.Set(false)
			if st.create {
				if firstErr != nil {
					a.toastError(tr("structure.createFailed", "error", firstErr.Error()))
					return
				}
				name := strings.TrimSpace(t.name.Peek())
				connID, db, schema := t.connID, t.db, t.schema
				a.closeTabNow(t.tab)
				a.reloadTableScope(db, schema)
				a.openTableTabAt(connID, db, schema, name, false)
				a.toast(tr("structure.tableCreated", "name", name))
				return
			}
			if firstErr != nil {
				t.resumeDraft = nil
				a.toastError(tr("structure.applyFailed", "n", strconv.Itoa(executed),
					"total", strconv.Itoa(len(stmts)), "error", firstErr.Error()))
				return
			}
			a.toast(tr("structure.applied", "n", strconv.Itoa(executed)))
			t.editingCols.Set(false)
			a.reloadStructure(t)
			a.loadTableData(t)
		})
	}()
}

// openIndexEditor opens the index editor: id 0 adds one.
func (a *App) openIndexEditor(t *tableState, id int) {
	if t == nil || !t.editingCols.Peek() {
		return
	}
	a.indexEdit.Set(&indexEditRequest{tab: t.tab, id: id})
}

func (a *App) saveDraftIndex(req *indexEditRequest, name, typ, columns, comment string, unique bool) {
	t := req.tab.table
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
	list := append([]draftIndex(nil), t.draftIdx.Peek()...)
	if req.id == 0 {
		t.idxSeq++
		list = append(list, draftIndex{id: t.idxSeq, idx: idx})
	} else {
		for i := range list {
			if list[i].id == req.id {
				idx.OrigName = list[i].idx.OrigName
				// Keep the order of a column whose direction the editor's
				// text does not name, and the index properties it does not
				// edit.
				idx.Primary = list[i].idx.Primary
				for j := range idx.Columns {
					if idx.Columns[j].Order != "" {
						continue
					}
					for _, old := range list[i].idx.Columns {
						if old.Name == idx.Columns[j].Name {
							idx.Columns[j].Order = old.Order
							break
						}
					}
				}
				list[i].idx = idx
				break
			}
		}
	}
	t.draftIdx.Set(list)
	a.indexEdit.Set(nil)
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

func (a *App) deleteDraftIndex(t *tableState, id int) {
	if t == nil {
		return
	}
	list := t.draftIdx.Peek()
	out := make([]draftIndex, 0, len(list))
	for _, d := range list {
		if d.id != id {
			out = append(out, d)
		}
	}
	t.draftIdx.Set(out)
}

func (a *App) openFKEditor(t *tableState, id int) {
	if t == nil || !t.editingCols.Peek() {
		return
	}
	a.fkEdit.Set(&fkEditRequest{tab: t.tab, id: id})
}

func (a *App) saveDraftFK(req *fkEditRequest, name, columns, refSchema, refTable, refColumns, onUpdate, onDelete string) {
	t := req.tab.table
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
	list := append([]draftFK(nil), t.draftFKs.Peek()...)
	if req.id == 0 {
		t.fkSeq++
		list = append(list, draftFK{id: t.fkSeq, fk: fk})
	} else {
		for i := range list {
			if list[i].id == req.id {
				fk.OrigName = list[i].fk.OrigName
				list[i].fk = fk
				break
			}
		}
	}
	t.draftFKs.Set(list)
	a.fkEdit.Set(nil)
}

func (a *App) deleteDraftFK(t *tableState, id int) {
	if t == nil {
		return
	}
	list := t.draftFKs.Peek()
	out := make([]draftFK, 0, len(list))
	for _, d := range list {
		if d.id != id {
			out = append(out, d)
		}
	}
	t.draftFKs.Set(out)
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
func snapshotStructureDrafts(t *tableState) *structureResume {
	return &structureResume{
		cols:    append([]draftColumn(nil), t.draftCols.Peek()...),
		idx:     append([]draftIndex(nil), t.draftIdx.Peek()...),
		fks:     append([]draftFK(nil), t.draftFKs.Peek()...),
		engine:  t.optEngine.Peek(),
		charset: t.optCharset.Peek(),
		collate: t.optCollate.Peek(),
		comment: t.optComment.Peek(),
	}
}

// restoreStructureResume puts back the drafts of the sections the user did
// not apply, after startStructureEdit rebuilt all of them from the server.
func (a *App) restoreStructureResume(t *tableState, resume *structureResume) {
	if t == nil || resume == nil {
		return
	}
	switch resume.applied {
	case "columns":
		t.draftIdx.Set(resume.idx)
		t.draftFKs.Set(resume.fks)
		t.optEngine.Set(resume.engine)
		t.optCharset.Set(resume.charset)
		t.optCollate.Set(resume.collate)
		t.optComment.Set(resume.comment)
	case "indexes":
		t.draftCols.Set(resume.cols)
		t.draftFKs.Set(resume.fks)
		t.optEngine.Set(resume.engine)
		t.optCharset.Set(resume.charset)
		t.optCollate.Set(resume.collate)
		t.optComment.Set(resume.comment)
	case "fks":
		t.draftCols.Set(resume.cols)
		t.draftIdx.Set(resume.idx)
		t.optEngine.Set(resume.engine)
		t.optCharset.Set(resume.charset)
		t.optCollate.Set(resume.collate)
		t.optComment.Set(resume.comment)
	case "options":
		t.draftCols.Set(resume.cols)
		t.draftIdx.Set(resume.idx)
		t.draftFKs.Set(resume.fks)
	}
}

// moveDraftColumn moves a column draft one place up or down, which changes
// the column order in the generated DDL.
func (a *App) moveDraftColumn(t *tableState, id, delta int) {
	if t == nil || delta == 0 {
		return
	}
	list := append([]draftColumn(nil), t.draftCols.Peek()...)
	for i := range list {
		if list[i].id != id {
			continue
		}
		j := i + delta
		if j < 0 || j >= len(list) {
			return
		}
		list[i], list[j] = list[j], list[i]
		t.draftCols.Set(list)
		return
	}
}
