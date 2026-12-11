package nativeapp

import (
	"sort"
	"strings"

	"catdb/internal/dbdriver"
)

// resultCopyRows returns the rows a copied statement takes: the rows chosen,
// or the row the menu opened on.
func (t *workspaceTab) resultCopyRows(row int) []int {
	rows := t.picked.Keys()
	if len(rows) > 0 {
		sort.Ints(rows)
		return rows
	}
	if row >= 0 {
		return []int{row}
	}
	return nil
}

// resultCopyValue reads a result cell for a statement, with an unsaved edit.
func (t *workspaceTab) resultCopyValue(row, col int, meta dbdriver.ColumnMeta) any {
	if c, ok := t.editCells[resultCellKey(row, col)]; ok {
		if c.null.Peek() {
			return nil
		}
		return coerceEditValue(c.text.Peek(), meta)
	}
	rows := t.rows.Peek()
	if row >= 0 && row < len(rows) && col >= 0 && col < len(rows[row].cells) {
		return rows[row].cells[col]
	}
	return nil
}

// resultSQLRowsData renders the chosen rows' values for the result columns.
func (t *workspaceTab) resultSQLRowsData(row int) [][]any {
	rows := t.resultCopyRows(row)
	cols := t.columns.Peek()
	out := make([][]any, 0, len(rows))
	for _, r := range rows {
		vals := make([]any, len(cols))
		for ci, c := range cols {
			vals[ci] = t.resultCopyValue(r, ci, c)
		}
		out = append(out, vals)
	}
	return out
}

// canCopyResultInsert reports whether Copy as INSERT can render the result.
func (t *workspaceTab) canCopyResultInsert(row int) bool {
	return t != nil && t.editTable != nil && t.editDialect != nil &&
		len(t.columns.Peek()) > 0 && len(t.resultCopyRows(row)) > 0
}

// resultInsertSQL renders the chosen rows as one multi-row INSERT.
func (t *workspaceTab) resultInsertSQL(row int) string {
	dia := t.editDialect
	cols := t.columns.Peek()
	data := t.resultSQLRowsData(row)
	if dia == nil || t.editTable == nil || len(cols) == 0 || len(data) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(dbdriver.QualifyTable(dia, t.editTable.DB, t.schema, t.editTable.Table))
	b.WriteString(" (")
	for i, c := range cols {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(dia.QuoteIdentifier(c.Name))
	}
	b.WriteString(") VALUES\n")
	for i, vals := range data {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("(")
		for j, v := range vals {
			if j > 0 {
				b.WriteString(", ")
			}
			b.WriteString(sqlLiteralValue(dia, v))
		}
		b.WriteString(")")
	}
	b.WriteString(";")
	return b.String()
}

// canCopyResultUpdate reports whether Copy as UPDATE can render the result:
// the primary key is known and a selected column is outside it.
func (t *workspaceTab) canCopyResultUpdate(row int) bool {
	if t == nil || t.editDialect == nil || t.editTable == nil || len(t.editPK) == 0 {
		return false
	}
	key := t.resultKeySet()
	cols := t.columns.Peek()
	for _, c := range cols {
		if !key[strings.ToLower(c.Name)] {
			for _, r := range t.resultCopyRows(row) {
				if t.resultRowHasKey(r) {
					return true
				}
			}
			return false
		}
	}
	return false
}

// resultUpdateSQL renders one UPDATE per row, excluding key columns from SET.
func (t *workspaceTab) resultUpdateSQL(row int) string {
	dia := t.editDialect
	cols := t.columns.Peek()
	if dia == nil || t.editTable == nil || len(t.editPK) == 0 || len(cols) == 0 {
		return ""
	}
	key := t.resultKeySet()
	table := dbdriver.QualifyTable(dia, t.editTable.DB, t.schema, t.editTable.Table)
	var stmts []string
	for _, r := range t.resultCopyRows(row) {
		if !t.resultRowHasKey(r) {
			continue
		}
		var sets, wheres []string
		for ci, c := range cols {
			v := t.resultCopyValue(r, ci, c)
			if key[strings.ToLower(c.Name)] {
				wheres = append(wheres, dia.QuoteIdentifier(c.Name)+" = "+sqlLiteralValue(dia, v))
				continue
			}
			sets = append(sets, dia.QuoteIdentifier(c.Name)+" = "+sqlLiteralValue(dia, v))
		}
		if len(sets) == 0 {
			continue
		}
		stmts = append(stmts, "UPDATE "+table+" SET "+strings.Join(sets, ", ")+
			" WHERE "+strings.Join(wheres, " AND ")+";")
	}
	return strings.Join(stmts, "\n")
}

// resultRowHasKey reports whether a row holds every primary-key value.
func (t *workspaceTab) resultRowHasKey(row int) bool {
	cols := t.columns.Peek()
	for _, name := range t.editPK {
		ci := columnIndexByName(cols, name)
		if ci < 0 {
			return false
		}
		if t.resultCopyValue(row, ci, cols[ci]) == nil {
			return false
		}
	}
	return true
}

// resultKeySet names the key columns, lowercased.
func (t *workspaceTab) resultKeySet() map[string]bool {
	set := map[string]bool{}
	for _, name := range t.editPK {
		set[strings.ToLower(name)] = true
	}
	return set
}

// sqlLiteralValue renders a Go value as a literal of dia.
func sqlLiteralValue(dia dbdriver.Dialect, v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return dia.QuoteString(x)
	case []byte:
		return dia.QuoteBytes(x)
	}
	return sqlLiteralOfValue(dia, v)
}
