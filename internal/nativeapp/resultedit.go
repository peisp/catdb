package nativeapp

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/services"
	"catdb/locales"
)

// resultCell is one cell of the query result being edited: the text typed and
// whether it differs from the value loaded.
type resultCell struct {
	row, col int
	text     *ui.Signal[string]
	orig     any
	origText string
	null     *ui.Signal[bool]
	meta     dbdriver.ColumnMeta
}

func (c *resultCell) dirty() bool {
	return c.null.Get() && c.orig != nil || !c.null.Get() && c.text.Get() != c.origText
}

// canEditResult reports whether the result can be edited in place: a single
// table with a primary key, every key column selected, and no manual
// transaction (the edit service runs on the pool).
func (t *workspaceTab) canEditResult() bool {
	if t == nil || t.editTable == nil || len(t.editPK) == 0 || t.txnID != "" {
		return false
	}
	cols := t.columns.Peek()
	for _, key := range t.editPK {
		found := false
		for _, c := range cols {
			if strings.EqualFold(c.Name, key) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// resultCellFor returns the cell state for row:col, creating it from v.
func (t *workspaceTab) resultCellFor(row, col int, v any, meta dbdriver.ColumnMeta) *resultCell {
	key := strconv.Itoa(row) + ":" + strconv.Itoa(col)
	if c, ok := t.editCells[key]; ok {
		return c
	}
	if t.editCells == nil {
		t.editCells = map[string]*resultCell{}
	}
	c := &resultCell{
		row: row, col: col,
		text:     ui.NewSignal(displayCell(v)),
		orig:     v,
		origText: displayCell(v),
		null:     ui.NewSignal(false),
		meta:     meta,
	}
	t.editCells[key] = c
	return c
}

// beginResultEdit opens the inline editor over an editable result cell.
func (a *App) beginResultEdit(t *workspaceTab, cell *resultCell) {
	if t == nil || cell == nil || !t.canEditResult() || cell.meta.LogicalType == dbdriver.TypeBytes {
		return
	}
	text := cell.text.Peek()
	if cell.orig == nil || cell.null.Peek() {
		text = ""
	}
	t.editDraft.Set(text)
	t.editKey.Set(resultCellKey(cell.row, cell.col))
}

func resultCellKey(row, col int) string {
	return strconv.Itoa(row) + ":" + strconv.Itoa(col)
}

// commitResultEdit keeps the typed text as a pending change.
func (a *App) commitResultEdit(t *workspaceTab, cell *resultCell) {
	if t == nil || cell == nil {
		return
	}
	raw := t.editDraft.Peek()
	switch {
	case cell.null.Peek() && raw == "":
	case raw == "" && cell.orig == nil:
		cell.null.Set(false)
		cell.text.Set(displayCell(cell.orig))
	case raw == "" && !textualType(cell.meta.LogicalType):
		cell.null.Set(true)
		cell.text.Set("NULL")
	default:
		cell.null.Set(false)
		if raw != cell.text.Peek() {
			cell.text.Set(raw)
		}
	}
	t.editKey.Set("")
	t.pendingRev.Update(func(v int) int { return v + 1 })
}

// revertResultCells drops every pending result edit.
func (a *App) revertResultCells(t *workspaceTab) {
	if t == nil {
		return
	}
	t.editCells = nil
	t.editKey.Set("")
	t.pendingRev.Update(func(v int) int { return v + 1 })
	t.shape.Update(func(v int) int { return v + 1 })
}

// resultChanges lists the edited cells, in row then column order.
func (t *workspaceTab) resultChanges() []cellChange {
	t.pendingRev.Get()
	var out []cellChange
	cols := t.columns.Peek()
	for _, c := range t.editCells {
		if c.col < 0 || c.col >= len(cols) || !c.dirty() {
			continue
		}
		value := any(nil)
		if !c.null.Peek() {
			value = coerceEditValue(c.text.Peek(), c.meta)
		}
		out = append(out, cellChange{row: c.row, col: c.col, column: cols[c.col].Name, value: value})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].row != out[j].row {
			return out[i].row < out[j].row
		}
		return out[i].col < out[j].col
	})
	return out
}

// pendingResultCount is how many result cells changed.
func (t *workspaceTab) pendingResultCount() int {
	return len(t.resultChanges())
}

// setResultCellNull stages a NULL for one result cell.
func (a *App) setResultCellNull(t *workspaceTab, cell *resultCell) {
	if t == nil || cell == nil || !t.canEditResult() || cell.orig == nil || cell.null.Peek() {
		return
	}
	cell.null.Set(true)
	cell.text.Set("NULL")
	t.editKey.Set("")
	t.pendingRev.Update(func(v int) int { return v + 1 })
}

// saveResultChanges writes the pending edits as one UPDATE per row, keyed by
// the row's primary key, then updates the grid in place.
func (a *App) saveResultChanges(t *workspaceTab) {
	if t == nil || a.deps.Edit == nil || !t.canEditResult() || t.resultApplying.Peek() {
		return
	}
	changes := t.resultChanges()
	if len(changes) == 0 {
		return
	}
	rows := t.rows.Peek()
	cols := t.columns.Peek()
	ref := *t.editTable
	schema := t.schema
	if schema == "" {
		schema = ref.DB
	}
	pkOf := func(row int) map[string]any {
		pk := map[string]any{}
		if row < 0 || row >= len(rows) {
			return pk
		}
		for _, key := range t.editPK {
			for i, c := range cols {
				if strings.EqualFold(c.Name, key) && i < len(rows[row].cells) {
					pk[c.Name] = rows[row].cells[i]
					break
				}
			}
		}
		return pk
	}
	values := map[int]map[string]any{}
	for _, ch := range changes {
		if values[ch.row] == nil {
			values[ch.row] = map[string]any{}
		}
		values[ch.row][ch.column] = ch.value
	}
	rowNums := make([]int, 0, len(values))
	for row := range values {
		rowNums = append(rowNums, row)
	}
	sort.Ints(rowNums)

	t.resultApplying.Set(true)
	connID, edit := t.connID, a.deps.Edit
	go func() {
		var firstErr error
		for _, row := range rowNums {
			if _, err := edit.ApplyChange(context.Background(), connID, services.RowChange{
				Op: "update", DB: ref.DB, Schema: schema, Table: ref.Table,
				PK: pkOf(row), Values: values[row],
			}); err != nil {
				firstErr = err
				break
			}
		}
		a.post(func() {
			t.resultApplying.Set(false)
			if firstErr != nil {
				a.toastError(locales.CommonSaveFailed(firstErr.Error()))
				return
			}
			// Update the loaded rows so the grid shows what was saved. The
			// slice is mutated in place and the grid rebuilt, because the
			// rows signal compares length only.
			for i := range rows {
				for col, value := range values[i] {
					for ci, c := range cols {
						if c.Name == col && ci < len(rows[i].cells) {
							rows[i].cells[ci] = value
						}
					}
				}
			}
			t.editCells = nil
			t.editKey.Set("")
			t.pendingRev.Update(func(v int) int { return v + 1 })
			t.shape.Update(func(v int) int { return v + 1 })
			a.toast(locales.TableSavedChanges(strconv.Itoa(len(changes))))
		})
	}()
}

// loadResultEditKey finds the result table's primary key and enables editing
// when every key column is selected.
func (a *App) loadResultEditKey(t *workspaceTab) {
	if t == nil || a.deps.Metadata == nil || t.editTable == nil {
		return
	}
	connID, ref, schema := t.connID, *t.editTable, t.schema
	if schema == "" {
		schema = ref.DB
	}
	meta := a.deps.Metadata
	go func() {
		sum, err := meta.GetTableSummary(context.Background(), connID, ref.DB, schema, ref.Table)
		if err != nil {
			return
		}
		var pk []string
		for _, c := range sum.Columns {
			if c.IsPrimaryKey {
				pk = append(pk, c.Name)
			}
		}
		a.post(func() {
			if a.tabByID(t.id) != t {
				return
			}
			t.editPK = pk
			t.shape.Update(func(v int) int { return v + 1 })
		})
	}()
}

// loadResultDialect caches the connection's dialect for Copy as INSERT /
// UPDATE from the result.
func (a *App) loadResultDialect(t *workspaceTab) {
	if t == nil || a.deps.Metadata == nil || t.editTable == nil {
		return
	}
	connID := t.connID
	meta := a.deps.Metadata
	go func() {
		dia, err := meta.Dialect(context.Background(), connID)
		if err != nil {
			return
		}
		a.post(func() {
			if a.tabByID(t.id) == t {
				t.editDialect = dia
			}
		})
	}()
}
