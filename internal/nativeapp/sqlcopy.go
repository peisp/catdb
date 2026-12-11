package nativeapp

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"catdb/internal/dbdriver"
)

// sqlCopyColumns returns the data columns Copy as INSERT / UPDATE takes: the
// columns chosen, or every column shown for whole rows.
func (t *tableState) sqlCopyColumns(all bool) []int {
	if all {
		cols, _ := t.visibleColumns()
		return cols
	}
	return t.selectedColumns()
}

// sqlCopyRows returns the rows those statements take: the rows chosen, or
// every row of the page for a column picked by its header.
func (t *tableState) sqlCopyRows() []int {
	br := t.browse.Peek()
	if br == nil {
		return nil
	}
	if t.colPick.Peek() != "" {
		rows := make([]int, len(br.Rows))
		for i := range rows {
			rows[i] = i
		}
		return rows
	}
	return t.pickedRows()
}

// keyColumns returns the columns Copy as UPDATE matches a row by: the
// primary key when the table has one, else the unique key the driver reported
// for the rows (one whose columns allow NULL too, skipped where a key value is
// NULL).
func (t *tableState) keyColumns() []string {
	br := t.browse.Peek()
	if br == nil {
		return nil
	}
	if len(br.PrimaryKey) > 0 {
		return br.PrimaryKey
	}
	return t.rowKeys
}

// keySet names the key columns, lowercased to match the columns the grid
// lists.
func (t *tableState) keySet() map[string]bool {
	set := map[string]bool{}
	for _, name := range t.keyColumns() {
		set[strings.ToLower(name)] = true
	}
	return set
}

// canCopyInsert reports whether Copy as INSERT has rows and columns to
// render.
func (t *tableState) canCopyInsert(all bool) bool {
	return t.dialect != nil && len(t.sqlCopyRows()) > 0 && len(t.sqlCopyColumns(all)) > 0
}

// canCopyUpdate reports whether Copy as UPDATE can render a SET clause: the
// table has a key, and a chosen column outside it.
func (t *tableState) canCopyUpdate(all bool) bool {
	br := t.browse.Peek()
	keys := t.keyColumns()
	if br == nil || t.dialect == nil || len(keys) == 0 || len(t.sqlCopyRows()) == 0 {
		return false
	}
	key := t.keySet()
	set := false
	for _, ci := range t.sqlCopyColumns(all) {
		if ci >= 0 && ci < len(br.Columns) && !key[strings.ToLower(br.Columns[ci].Name)] {
			set = true
			break
		}
	}
	if !set {
		return false
	}
	// A row whose key value is NULL identifies no row, so it renders no
	// statement.
	for _, r := range t.sqlCopyRows() {
		complete := true
		for _, name := range keys {
			ci := columnIndexByName(br.Columns, name)
			if ci < 0 || t.sqlValue(r, ci) == nil {
				complete = false
				break
			}
		}
		if complete {
			return true
		}
	}
	return false
}

// insertSQL renders the rows as one multi-row INSERT with the chosen
// columns, as the clipboard shows it.
func (t *tableState) insertSQL(all bool) string {
	br := t.browse.Peek()
	dia := t.dialect
	rows, cols := t.sqlCopyRows(), t.sqlCopyColumns(all)
	if br == nil || dia == nil || len(rows) == 0 || len(cols) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("INSERT INTO ")
	b.WriteString(dbdriver.QualifyTable(dia, t.db, t.schema, t.table))
	b.WriteString(" (")
	for i, ci := range cols {
		if ci < 0 || ci >= len(br.Columns) {
			return ""
		}
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(dia.QuoteIdentifier(br.Columns[ci].Name))
	}
	b.WriteString(") VALUES\n")
	for i, r := range rows {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("(")
		for j, ci := range cols {
			if j > 0 {
				b.WriteString(", ")
			}
			b.WriteString(t.sqlLiteral(dia, r, ci))
		}
		b.WriteString(")")
	}
	b.WriteString(";")
	return b.String()
}

// updateSQL renders one UPDATE per row, setting the chosen columns outside
// the row key and matching the row by every key column — the primary key when
// the table has one, else the unique key — however few of them the selection
// holds. A row whose key value is NULL identifies no row, so it is left out.
func (t *tableState) updateSQL(all bool) string {
	br := t.browse.Peek()
	dia := t.dialect
	keys := t.keyColumns()
	rows, cols := t.sqlCopyRows(), t.sqlCopyColumns(all)
	if br == nil || dia == nil || len(keys) == 0 || len(rows) == 0 || len(cols) == 0 {
		return ""
	}
	key := t.keySet()
	table := dbdriver.QualifyTable(dia, t.db, t.schema, t.table)
	stmts := make([]string, 0, len(rows))
	for _, r := range rows {
		sets := make([]string, 0, len(cols))
		for _, ci := range cols {
			if ci < 0 || ci >= len(br.Columns) {
				continue
			}
			name := br.Columns[ci].Name
			if key[strings.ToLower(name)] {
				continue
			}
			sets = append(sets, dia.QuoteIdentifier(name)+" = "+t.sqlLiteral(dia, r, ci))
		}
		if len(sets) == 0 {
			continue
		}
		wheres := make([]string, 0, len(keys))
		skipped := false
		for _, name := range keys {
			ci := columnIndexByName(br.Columns, name)
			if ci < 0 || t.sqlValue(r, ci) == nil {
				skipped = true
				break
			}
			wheres = append(wheres, dia.QuoteIdentifier(name)+" = "+t.sqlLiteral(dia, r, ci))
		}
		if skipped || len(wheres) != len(keys) {
			continue
		}
		stmts = append(stmts, "UPDATE "+table+" SET "+strings.Join(sets, ", ")+
			" WHERE "+strings.Join(wheres, " AND ")+";")
	}
	return strings.Join(stmts, "\n")
}

// sqlValue reads a cell for a copied statement, with what the user typed into
// it when it was edited.
func (t *tableState) sqlValue(row, col int) any {
	br := t.browse.Peek()
	var v any
	if br != nil && row >= 0 && row < len(br.Rows) && col >= 0 && col < len(br.Rows[row]) {
		v = br.Rows[row][col]
	}
	return t.cellValue(row, col+1, v)
}

// sqlLiteral renders a cell as a SQL literal of the table's driver.
func (t *tableState) sqlLiteral(dia dbdriver.Dialect, row, col int) string {
	return sqlLiteralOfValue(dia, t.sqlValue(row, col))
}

// sqlLiteralOfValue renders one Go value as a SQL literal of dia.
func sqlLiteralOfValue(dia dbdriver.Dialect, v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return dia.QuoteString(x)
	case []byte:
		return dia.QuoteBytes(x)
	case bool:
		if x {
			return "TRUE"
		}
		return "FALSE"
	case time.Time:
		return dia.QuoteString(x.Format("2006-01-02 15:04:05.999999"))
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32)
	}
	return dia.QuoteString(fmt.Sprint(v))
}

// columnIndexByName finds a column by its name, case-insensitively, -1 when
// the result has none of that name.
func columnIndexByName(cols []dbdriver.ColumnMeta, name string) int {
	for i, c := range cols {
		if strings.EqualFold(c.Name, name) {
			return i
		}
	}
	return -1
}
