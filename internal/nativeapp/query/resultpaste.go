package query

import (
	"slices"
	"sort"
	"strconv"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/locales"
)

// PasteResultCells fills the chosen result cells from the clipboard, the same
// way PasteTableCells fills the table data grid.
func PasteResultCells(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil {
		return
	}
	PasteResultText(a, t, ui.Current().Clipboard().Text())
}

// PasteResultText is PasteResultCells with the text at hand, for tests.
func PasteResultText(a *core.App, t *wtab.WorkspaceTab, text string) {
	if t == nil || text == "" || !t.CanEditResult() {
		return
	}
	rows := t.Rows.Peek()
	cols := t.Columns.Peek()
	if len(rows) == 0 || len(cols) == 0 {
		return
	}

	pasteRows := resultPasteRows(t, rows)
	pasteCols := resultPasteColumns(t)
	if len(pasteRows) == 0 || len(pasteCols) == 0 {
		core.Toast(a, locales.TablePasteNoCell())
		return
	}
	grid := wtab.ParseTSV(text)
	width := 0
	for _, line := range grid {
		width = max(width, len(line))
	}
	if len(grid) == 0 || width == 0 {
		return
	}
	pasted := 0
	write := func(row, ci int, value wtab.PasteCell) {
		if row < 0 || row >= len(rows) || ci < 0 || ci >= len(cols) {
			return
		}
		meta := cols[ci]
		if meta.LogicalType == dbdriver.TypeBytes {
			return
		}
		var orig any
		if ci < len(rows[row].Cells) {
			orig = rows[row].Cells[ci]
		}
		cell := t.ResultCellFor(row, ci, orig, meta)
		if setPastedResultCell(cell, value, meta) {
			pasted++
		}
	}
	if len(pasteRows) == 1 && len(pasteCols) == 1 {
		visible := resultVisibleColumns(t, cols)
		targetCols := []int{pasteCols[0]}
		if start := slices.Index(visible, pasteCols[0]); start >= 0 {
			targetCols = visible[start:]
		}
		for i, line := range grid {
			row := pasteRows[0] + i
			if row >= len(rows) {
				break
			}
			for j := 0; j < len(line) && j < len(targetCols); j++ {
				write(row, targetCols[j], line[j])
			}
		}
	} else {
		for ri, row := range pasteRows {
			line := grid[ri%len(grid)]
			for ci, col := range pasteCols {
				value := wtab.PasteCell{Text: ""}
				if k := ci % width; k < len(line) {
					value = line[k]
				}
				write(row, col, value)
			}
		}
	}
	if pasted == 0 {
		return
	}
	t.EditKey.Set("")
	t.PendingRev.Update(func(v int) int { return v + 1 })
	core.Toast(a, locales.TablePasted(strconv.Itoa(pasted)))
}

// resultPasteRows is every loaded row when a column was picked by its header,
// otherwise the chosen rows.
func resultPasteRows(t *wtab.WorkspaceTab, rows []wtab.QueryRow) []int {
	if t.ColPick.Peek() != "" {
		out := make([]int, len(rows))
		for i, r := range rows {
			out[i] = r.Index
		}
		return out
	}
	picked := t.Picked.Keys()
	sort.Ints(picked)
	return picked
}

// resultPasteColumns is the picked column, or the columns of the cell block.
func resultPasteColumns(t *wtab.WorkspaceTab) []int {
	cols := t.Columns.Peek()
	if id := t.ColPick.Peek(); id != "" {
		if ci := wtab.GridColumnIndex(id); ci >= 0 && ci < len(cols) {
			return []int{ci}
		}
		return nil
	}
	if t.ResultTable == nil {
		return nil
	}
	var out []int
	for _, id := range t.ResultTable.SelectedColumns() {
		if ci := wtab.GridColumnIndex(id); ci >= 0 && ci < len(cols) {
			out = append(out, ci)
		}
	}
	return out
}

// resultVisibleColumns lists result columns in layout order.
func resultVisibleColumns(t *wtab.WorkspaceTab, cols []dbdriver.ColumnMeta) []int {
	seen := make(map[int]bool, len(cols))
	out := make([]int, 0, len(cols))
	add := func(ci int) {
		if ci < 0 || ci >= len(cols) || seen[ci] {
			return
		}
		seen[ci] = true
		out = append(out, ci)
	}
	for _, id := range t.Layout.Peek().Order {
		add(wtab.GridColumnIndex(id))
	}
	for ci := range cols {
		add(ci)
	}
	return out
}

// setPastedResultCell gives a result cell a clipboard value and reports
// whether it changed. A bare NULL pasted onto a loaded NULL drops any pending
// edit; an empty field in a text column is an empty string, even over NULL;
// in any other column an empty field means NULL.
func setPastedResultCell(c *wtab.ResultCell, value wtab.PasteCell, meta dbdriver.ColumnMeta) bool {
	nullBefore, emptyBefore, textBefore := c.Null.Peek(), c.EmptyString.Peek(), c.Text.Peek()
	switch {
	case value.Null || value.Text == "" && !wtab.TextualType(meta.LogicalType):
		if c.Orig == nil {
			c.Null.Set(false)
			c.EmptyString.Set(false)
			if c.Text.Peek() != c.OrigText {
				c.Text.Set(c.OrigText)
			}
		} else {
			c.Null.Set(true)
			c.EmptyString.Set(false)
			if c.Text.Peek() != "NULL" {
				c.Text.Set("NULL")
			}
		}
	case c.Orig == nil && value.Text == "":
		c.Null.Set(false)
		c.EmptyString.Set(true)
		if c.Text.Peek() != c.OrigText {
			c.Text.Set(c.OrigText)
		}
	default:
		c.Null.Set(false)
		c.EmptyString.Set(false)
		if c.Text.Peek() != value.Text {
			c.Text.Set(value.Text)
		}
	}
	return c.Null.Peek() != nullBefore || c.EmptyString.Peek() != emptyBefore || c.Text.Peek() != textBefore
}
