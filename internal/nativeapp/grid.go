package nativeapp

import (
	"cmp"
	"fmt"
	"maps"
	"sort"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
)

// The grids (query results and table data) share their column metrics: a
// column starts as wide as its type needs, keeps the row number pinned while
// the others scroll, and places its values by type unless the user aligned
// the column otherwise: numbers to the end, check marks in the middle, text
// at the start.

// gridStripe is the fill of every other row of a grid choosing cells, so the
// eye keeps its line across wide rows.
var gridStripe = s.Palette.Text.Alpha(0.04)

// gridColumn is the table column of a result column; aligns overrides the
// alignment the column's type gives it, by column ID. The title is drawn by
// gridHeader, which shows the column's type beside its name and its sort
// controls at the end.
func gridColumn(c dbdriver.ColumnMeta, id string, aligns map[string]s.Alignment) ui.TableColumn {
	return ui.TableColumn{
		ID:       id,
		Width:    gridColumnWidth(c),
		MinWidth: 60,
		Align:    gridAlign(aligns, id, c),
	}
}

var (
	gridHeaderName = s.Of(fs(12), s.FontWeight(s.Semibold), s.TextColor(colorTextSecondary), s.NoWrap(true))
	gridHeaderType = s.Of(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true))
)

// gridSort is how a grid's headers read and change the sort order: a
// column's place among the sorted columns (1 first, 0 not sorted) and its
// direction, how many columns sort, and what a click does. extend says the
// grid takes Shift-click to add a column to the sort.
type gridSort struct {
	order  func(id string) (priority int, desc bool)
	total  func() int
	choose func(id string, desc, add bool)
	clear  func()
	extend bool
}

// gridHeader draws a grid column's header into the header cell: its name,
// its type and length under it, and at the end the arrows that sort the rows
// by it. The native title is left empty, so the name and type sit in a column
// that the column's alignment places, with the arrows pinned to the end. A
// click on the header selects the column; selectColumn does that.
func gridHeader(cell ui.Element, c dbdriver.ColumnMeta, id string, align s.Alignment, sort gridSort, sortable bool, selectColumn func(id string), selected func() bool) {
	cell.Style(gridHeaderStyle(sortable)...)
	cell.Label(c.Name)
	cell.Tooltip(gridColumnTitle(c))
	if sortable {
		cell.Focusable()
		cell.OnClick(func() { selectColumn(id) })
		cell.OnKey(func(e ui.KeyEvent) bool {
			if e.Key == ui.KeyEnter || e.Key == ui.KeySpace {
				selectColumn(id)
				return true
			}
			return false
		})

		ui.Effect(func() {
			p, desc := sort.order(id)
			switch {
			case p == 0:
				cell.Sort(ui.SortNone)
			case desc:
				cell.Sort(ui.SortDescending)
			default:
				cell.Sort(ui.SortAscending)
			}
		})
	}
	cell.Children(func() {
		frame := []s.Attr{s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 10), s.Gap(4),
			s.BorderWidth(0, 1, 0, 0), s.BorderColor(colorSeparator),
			s.Align(s.Center)}
		if selected != nil {
			frame = append(frame, s.Background(func() s.Color {
				if selected() {
					return colorSelectionSoft
				}
				return s.Transparent
			}))
		}
		ui.Row().Style(frame...).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(align), s.Justify(s.Center),
				s.Gap(1), s.Overflow(s.Clip)).Children(func() {
				ui.Text(c.Name).Style(gridHeaderName)
				if detail := gridColumnDetail(c); detail != "" {
					ui.Text(detail).Style(gridHeaderType)
				}
			})
			if sortable {
				gridSortControl(sort, id, c.Name)
			}
		})
	})
}

// gridColumnDetail is the small line under a column's name: its native
// type, marked when the column is part of the primary key.
func gridColumnDetail(c dbdriver.ColumnMeta) string {
	detail := c.NativeType
	if c.IsPrimaryKey {
		if detail == "" {
			return "PK"
		}
		return detail + " · PK"
	}
	return detail
}

// gridHeaderStyle is the style of a grid column's header cell: no padding,
// so its content reaches the column's edges and its divider lines up with
// the rows', and a pointer with a hover for a column that selects.
func gridHeaderStyle(sortable bool) []s.Attr {
	st := []s.Attr{s.Padding(0), s.Gap(0)}
	if sortable {
		st = append(st, s.Cursor(s.CursorPointer), s.Hover(s.Background(colorHoverFill)))
	}
	return st
}

// gridHeaderCell is a header cell, and whether it selects its column. MyGo
// resets a header's style as a column move ends, so the grid puts
// gridHeaderStyle back when its columns change.
type gridHeaderCell struct {
	el       ui.Element
	sortable bool
}

// gridCellFrame is the inside of a grid cell: its content, and at its end
// the line between its column and the next. The cell pads 10 on both sides,
// which the frame takes back to reach the column's edge; it grows, so the
// line stays on the edge whatever its column's alignment.
func gridCellFrame(align s.Alignment) s.Attr {
	return s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Margin(0, -10), s.Padding(0, 10),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(colorSeparator),
		s.Align(s.Center), s.Justify(align))
}

// gridSortControl is the pair of arrows at the end of a column's header: the
// upper sorts ascending, the lower descending, and the one of the order the
// rows have clears it. Each takes half the header's height, for a wide
// target.
func gridSortControl(sort gridSort, id, column string) {
	ui.Column().Style(s.Width(24), s.Height(s.Fill), s.NoShrink(true)).Children(func() {
		gridSortArrow(sort, id, column, false)
		gridSortArrow(sort, id, column, true)
	})
}

// gridSortRank is the number beside a sorted column's arrow: its place in a
// sort of several columns.
var gridSortRank = s.Of(fs(9), s.FontWeight(s.Semibold), s.TextColor(colorAccent))

func gridSortArrow(sort gridSort, id, column string, desc bool) {
	sortLabel := tr("table.sortAscBy", "column", column)
	rotate := float32(180)
	if desc {
		sortLabel = tr("table.sortDescBy", "column", column)
		rotate = 0
	}
	active := func() bool {
		p, d := sort.order(id)
		return p > 0 && d == desc
	}
	// The place of the column in a sort of several, 0 when it has none.
	rank := func() int {
		p, d := sort.order(id)
		if p > 0 && d == desc && sort.total() > 1 {
			return p
		}
		return 0
	}
	label := func() string {
		if active() {
			return bridge.Tr("table.clearSort")
		}
		return sortLabel
	}
	tooltip := func() string {
		if !active() && sort.extend {
			return label() + "\n" + bridge.Tr("table.sortExtendHint")
		}
		return label()
	}
	ui.Box().Style(s.Width(24), s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(colorHoverFill))).
		Label(label).Tooltip(tooltip).OnClick(func() {
		sort.choose(id, desc, ui.Current().Modifiers()&ui.Shift != 0)
	}).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(1)).Children(func() {
			ui.Icon(icons.chevronDown).Style(s.Width(10), s.Height(10), s.Rotate(rotate),
				s.TextColor(func() s.Color {
					if active() {
						return colorAccent
					}
					return colorTextTertiary
				}))
			ui.Show(func() bool { return rank() > 0 }, func() {
				ui.Text(func() string { return strconv.Itoa(rank()) }).Style(gridSortRank)
			})
		})
	})
}

// gridSortMenu adds a column's sort items to its header menu: order by it
// ascending or descending, and clear the order when it has one. p is the
// column's place in the sort at the time the menu opens, 0 when it has none.
func gridSortMenu(m *ui.Menu, id string, p int, desc bool, sort gridSort) {
	m.Item(bridge.Tr("table.sortAsc")).Checked(p > 0 && !desc).OnClick(func() { sort.choose(id, false, false) })
	m.Item(bridge.Tr("table.sortDesc")).Checked(p > 0 && desc).OnClick(func() { sort.choose(id, true, false) })
	if p > 0 {
		m.Item(bridge.Tr("table.clearSort")).OnClick(func() { sort.clear() })
	}
}

// gridAlign is the alignment of a column: the one the user chose, or the one
// its type gives it.
func gridAlign(aligns map[string]s.Alignment, id string, c dbdriver.ColumnMeta) s.Alignment {
	if a, ok := aligns[id]; ok {
		return a
	}
	return gridColumnAlign(c)
}

// gridColumnAlign places a column's values: numbers to the end, check marks
// in the middle, the rest at the start.
func gridColumnAlign(c dbdriver.ColumnMeta) s.Alignment {
	switch c.LogicalType {
	case dbdriver.TypeInt, dbdriver.TypeFloat, dbdriver.TypeDecimal:
		return s.End
	case dbdriver.TypeBool:
		return s.Center
	}
	return s.Start
}

// gridAlignValue reads an alignment the settings keep, start for a name it
// does not know.
func gridAlignValue(name string) s.Alignment {
	switch name {
	case "center":
		return s.Center
	case "end":
		return s.End
	}
	return s.Start
}

// gridAlignName names an alignment for the settings.
func gridAlignName(a s.Alignment) string {
	switch a {
	case s.Center:
		return "center"
	case s.End:
		return "end"
	}
	return "start"
}

// equalAligns compares the alignments the user chose, by column.
func equalAligns(a, b map[string]s.Alignment) bool { return maps.Equal(a, b) }

// gridAlignments reads the alignments the settings keep.
func gridAlignments(in map[string]string) map[string]s.Alignment {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]s.Alignment, len(in))
	for id, name := range in {
		out[id] = gridAlignValue(name)
	}
	return out
}

// gridAlignNames maps the alignments the user chose to the names the
// settings keep.
func gridAlignNames(in map[string]s.Alignment) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for id, a := range in {
		out[id] = gridAlignName(a)
	}
	return out
}

// gridHeaderAlignMenu adds the alignment submenu to a column's header menu.
// It marks the alignment the column has; a column the user placed themselves
// can go back to what its type gives it.
func gridHeaderAlignMenu(m *ui.Menu, aligns map[string]s.Alignment, id string, c dbdriver.ColumnMeta, choose func(name string)) {
	current, custom := aligns[id]
	if !custom {
		current = gridColumnAlign(c)
	}
	m.Submenu(bridge.Tr("table.align"), func(m *ui.Menu) {
		if custom {
			m.Item(bridge.Tr("table.alignDefault")).OnClick(func() { choose("") })
			m.Separator()
		}
		m.Item(bridge.Tr("table.alignStart")).Radio(current == s.Start).OnClick(func() { choose("start") })
		m.Item(bridge.Tr("table.alignCenter")).Radio(current == s.Center).OnClick(func() { choose("center") })
		m.Item(bridge.Tr("table.alignEnd")).Radio(current == s.End).OnClick(func() { choose("end") })
	})
}

// gridRowHeader is the table column of the row numbers.
func gridRowHeader() ui.TableColumn {
	return ui.TableColumn{
		ID:        "row",
		Width:     48,
		MinWidth:  48,
		MaxWidth:  96,
		Align:     s.End,
		RowHeader: true,
		Fixed:     true,
		Frozen:    true,
	}
}

// gridColumnWidth is the width a column starts at, by its type.
func gridColumnWidth(c dbdriver.ColumnMeta) float32 {
	switch c.LogicalType {
	case dbdriver.TypeBool:
		return 120
	case dbdriver.TypeInt, dbdriver.TypeFloat, dbdriver.TypeDecimal:
		return 140
	case dbdriver.TypeTime, dbdriver.TypeTimestamp:
		return 190
	case dbdriver.TypeBytes, dbdriver.TypeJSON:
		return 200
	default:
		return 220
	}
}

// gridColumnTitle names a column's native type for its header's tooltip.
func gridColumnTitle(c dbdriver.ColumnMeta) string {
	if detail := gridColumnDetail(c); detail != "" {
		return c.Name + " · " + detail
	}
	return c.Name
}

// gridCopyText renders chosen cells for the clipboard: one cell whole,
// otherwise TSV, with the column names first when header is set. names says
// the columns, in the order shown, and each row holds their values in that
// order.
func gridCopyText(names []string, rows [][]any, header bool) string {
	if len(names) == 0 || len(rows) == 0 {
		return ""
	}
	if len(names) == 1 && len(rows) == 1 && !header {
		return copyCell(rows[0][0])
	}
	var b strings.Builder
	if header {
		for i, name := range names {
			if i > 0 {
				b.WriteByte('\t')
			}
			b.WriteString(tsvCell(name))
		}
		b.WriteByte('\n')
	}
	for _, cells := range rows {
		for i := range names {
			if i > 0 {
				b.WriteByte('\t')
			}
			var v any
			if i < len(cells) {
				v = cells[i]
			}
			b.WriteString(tsvCell(v))
		}
		b.WriteByte('\n')
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// gridColumnIndex reads the index of a column of the grids from its ID
// ("c3"), -1 for the row header or another kind of ID.
func gridColumnIndex(id string) int {
	if !strings.HasPrefix(id, "c") {
		return -1
	}
	n, err := strconv.Atoi(id[1:])
	if err != nil {
		return -1
	}
	return n
}

// sortQueryRows orders the result rows by a column's values: the rows
// already fetched, as a page of the result.
func sortQueryRows(rows []queryRow, cols []dbdriver.ColumnMeta, so ui.SortOrder) []queryRow {
	ci := gridColumnIndex(so.Column)
	if ci < 0 || ci >= len(cols) || len(rows) < 2 {
		return rows
	}
	out := append([]queryRow(nil), rows...)
	kind := cols[ci].LogicalType
	sort.SliceStable(out, func(i, j int) bool {
		var a, b any
		if ci < len(out[i].cells) {
			a = out[i].cells[ci]
		}
		if ci < len(out[j].cells) {
			b = out[j].cells[ci]
		}
		d := compareCells(kind, a, b)
		if so.Descending {
			d = -d
		}
		return d < 0
	})
	return out
}

// compareCells orders two values of a column, nil first, by its type:
// numbers by their value, times by the instant, the rest as text.
func compareCells(kind dbdriver.LogicalType, a, b any) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	}
	switch kind {
	case dbdriver.TypeInt, dbdriver.TypeFloat, dbdriver.TypeDecimal:
		if x, ok := cellFloat(a); ok {
			if y, ok := cellFloat(b); ok {
				return cmp.Compare(x, y)
			}
		}
	case dbdriver.TypeTime, dbdriver.TypeTimestamp:
		if x, ok := cellTime(a); ok {
			if y, ok := cellTime(b); ok {
				return x.Compare(y)
			}
		}
	case dbdriver.TypeBool:
		x, xok := a.(bool)
		y, yok := b.(bool)
		if xok && yok {
			switch {
			case x == y:
				return 0
			case !x:
				return -1
			}
			return 1
		}
	}
	return strings.Compare(cellText(a), cellText(b))
}

// cellFloat reads a value as a number, decimals included, which the drivers
// give as text.
func cellFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	case []byte:
		f, err := strconv.ParseFloat(strings.TrimSpace(string(x)), 64)
		return f, err == nil
	}
	return 0, false
}

// cellTime reads a value as an instant, which the drivers give as a time or
// as text.
func cellTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x, true
	case string:
		return parseCellTime(x)
	case []byte:
		return parseCellTime(string(x))
	}
	return time.Time{}, false
}

func parseCellTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02 15:04:05.999999", "2006-01-02 15:04:05", "2006-01-02", time.RFC3339Nano} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// cellText reads a value as text, for the comparisons of other columns.
func cellText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	}
	return fmt.Sprint(v)
}

// gridRowHeight is the row height all data grids use.
const gridRowHeight float32 = 24

// gridCellsStyle is the one selection and stripe look of the data grids.
var gridCellsStyle = ui.CellsStyle{
	Cell:     colorSelectionSoft,
	CellText: s.Transparent,
	Row:      colorSelectionRow,
	Stripe:   gridStripe,
}

// gridTable makes a data grid with the shared row height, zebra stripes and
// selection colors; callers add their own columns, sorting and menus.
func gridTable[T any, K comparable, V ui.ListValue[T]](items V, key func(T) K, cols []ui.TableColumn,
	cell func(T, int)) *ui.TableElement[T, K] {
	return ui.Table(items, key, cols, cell).
		RowHeight(gridRowHeight).
		CellsStyle(gridCellsStyle)
}
