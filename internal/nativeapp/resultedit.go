package nativeapp

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/services"
	"catdb/locales"
)

// beginResultEdit opens the inline editor over an editable result cell.
func beginResultEdit(a *core.App, t *wtab.WorkspaceTab, cell *wtab.ResultCell) {
	if t == nil || cell == nil || !t.CanEditResult() || cell.Meta.LogicalType == dbdriver.TypeBytes {
		return
	}
	text := cell.Text.Peek()
	if cell.Orig == nil || cell.Null.Peek() {
		text = ""
	}
	t.EditDraft.Set(text)
	t.EditKey.Set(wtab.ResultCellKey(cell.Row, cell.Col))
}

// commitResultEdit keeps the typed text as a pending change.
func commitResultEdit(a *core.App, t *wtab.WorkspaceTab, cell *wtab.ResultCell) {
	if t == nil || cell == nil {
		return
	}
	raw := t.EditDraft.Peek()
	switch {
	case cell.Null.Peek() && raw == "":
	case raw == "" && cell.Orig == nil:
		cell.Null.Set(false)
		cell.Text.Set(wtab.DisplayCell(cell.Orig))
	case raw == "" && !wtab.TextualType(cell.Meta.LogicalType):
		cell.Null.Set(true)
		cell.Text.Set("NULL")
	default:
		cell.Null.Set(false)
		if raw != cell.Text.Peek() {
			cell.Text.Set(raw)
		}
	}
	t.EditKey.Set("")
	t.PendingRev.Update(func(v int) int { return v + 1 })
}

// revertResultCells drops every pending result edit.
func revertResultCells(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil {
		return
	}
	t.EditCells = nil
	t.EditKey.Set("")
	t.PendingRev.Update(func(v int) int { return v + 1 })
	t.Shape.Update(func(v int) int { return v + 1 })
}

// setResultCellNull stages a NULL for one result cell.
func setResultCellNull(a *core.App, t *wtab.WorkspaceTab, cell *wtab.ResultCell) {
	if t == nil || cell == nil || !t.CanEditResult() || cell.Orig == nil || cell.Null.Peek() {
		return
	}
	cell.Null.Set(true)
	cell.Text.Set("NULL")
	t.EditKey.Set("")
	t.PendingRev.Update(func(v int) int { return v + 1 })
}

// saveResultChanges writes the pending edits as one UPDATE per row, keyed by
// the row's primary key, then updates the grid in place.
func saveResultChanges(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Edit == nil || !t.CanEditResult() || t.ResultApplying.Peek() {
		return
	}
	changes := t.ResultChanges()
	if len(changes) == 0 {
		return
	}
	rows := t.Rows.Peek()
	cols := t.Columns.Peek()
	ref := *t.EditTable
	schema := t.Schema
	if schema == "" {
		schema = ref.DB
	}
	pkOf := func(row int) map[string]any {
		pk := map[string]any{}
		if row < 0 || row >= len(rows) {
			return pk
		}
		for _, key := range t.EditPK {
			for i, c := range cols {
				if strings.EqualFold(c.Name, key) && i < len(rows[row].Cells) {
					pk[c.Name] = rows[row].Cells[i]
					break
				}
			}
		}
		return pk
	}
	values := map[int]map[string]any{}
	for _, ch := range changes {
		if values[ch.Row] == nil {
			values[ch.Row] = map[string]any{}
		}
		values[ch.Row][ch.Column] = ch.Value
	}
	rowNums := make([]int, 0, len(values))
	for row := range values {
		rowNums = append(rowNums, row)
	}
	sort.Ints(rowNums)

	t.ResultApplying.Set(true)
	connID, edit := t.ConnID, a.Deps.Edit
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
		core.Post(a, func() {
			t.ResultApplying.Set(false)
			if firstErr != nil {
				core.ToastError(a, locales.CommonSaveFailed(firstErr.Error()))
				return
			}
			// Update the loaded rows so the grid shows what was saved. The
			// slice is mutated in place and the grid rebuilt, because the
			// rows signal compares length only.
			for i := range rows {
				for col, value := range values[i] {
					for ci, c := range cols {
						if c.Name == col && ci < len(rows[i].Cells) {
							rows[i].Cells[ci] = value
						}
					}
				}
			}
			t.EditCells = nil
			t.EditKey.Set("")
			t.PendingRev.Update(func(v int) int { return v + 1 })
			t.Shape.Update(func(v int) int { return v + 1 })
			core.Toast(a, locales.TableSavedChanges(strconv.Itoa(len(changes))))
		})
	}()
}

// loadResultEditKey finds the result table's primary key and enables editing
// when every key column is selected.
func loadResultEditKey(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Metadata == nil || t.EditTable == nil {
		return
	}
	connID, ref, schema := t.ConnID, *t.EditTable, t.Schema
	if schema == "" {
		schema = ref.DB
	}
	meta := a.Deps.Metadata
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
		core.Post(a, func() {
			if core.TabByID(a, t.Id) != t {
				return
			}
			t.EditPK = pk
			t.Shape.Update(func(v int) int { return v + 1 })
		})
	}()
}

// loadResultDialect caches the connection's dialect for Copy as INSERT /
// UPDATE from the result.
func loadResultDialect(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || a.Deps.Metadata == nil || t.EditTable == nil {
		return
	}
	connID := t.ConnID
	meta := a.Deps.Metadata
	go func() {
		dia, err := meta.Dialect(context.Background(), connID)
		if err != nil {
			return
		}
		core.Post(a, func() {
			if core.TabByID(a, t.Id) == t {
				t.EditDialect = dia
			}
		})
	}()
}
