package widgets

import (
	"maps"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/locales"
)

// The data grids (query results, table data and a database's table
// overview) share their column metrics: a column starts as wide as its type
// needs, keeps the row number pinned while the others scroll, and places its
// values by type unless the user aligned the column otherwise: numbers to
// the end, check marks in the middle, text at the start.

// gridStripe is the fill of every other row of a grid, so the eye keeps its
// line across wide rows.
var gridStripe = s.Palette.Text.Alpha(0.04)

// GridColumn is one column of a data grid: how the table sizes and places
// it, and the metadata its header shows.
type GridColumn struct {
	Table ui.TableColumn
	Meta  dbdriver.ColumnMeta
	// Hint explains the column in the header: its text is the hover
	// tooltip for the title.
	Hint string
}

// GridColumnFor makes a column of a result: as wide as its type needs, and
// placed as the user chose or its type says. The header shows the column's
// type beside its name and its sort controls at the end.
func GridColumnFor(c dbdriver.ColumnMeta, id string, aligns map[string]s.Alignment) GridColumn {
	return GridColumn{Table: ui.TableColumn{
		ID:    id,
		Width: GridColumnWidth(c),
		Align: GridAlign(aligns, id, c),
	}, Meta: c}
}

// gridHeaderMinWidth is the narrowest a column shows its header whole in: its
// name, the native type under it, and when the grid sorts, the arrows at its
// end, with the header's padding and its line. The user's resize stops there.
func gridHeaderMinWidth(c dbdriver.ColumnMeta, sort bool) float32 {
	// The width is taken once, as the grid is made: it follows the theme of
	// the window the grid is made in, not later changes.
	return ui.Untrack(func() float32 {
		ctx := ui.Current()
		theme := ctx.Theme()
		name := ctx.ShapeText(c.Name, s.Of(s.FontSize(theme.Rem(12.0/13.0)), s.FontWeight(s.Semibold)), 0).Width
		widest := name
		if detail := gridColumnDetail(c); detail != "" {
			if dw := ctx.ShapeText(detail, s.Of(s.FontSize(theme.Rem(10.0/13.0))), 0).Width; dw > widest {
				widest = dw
			}
		}
		// The header's 10 padding on each side and the line at its end.
		total := widest + 21
		if sort {
			// The gap before the arrows and the arrows themselves.
			total += 4 + 24
		}
		// Generated aliases and enum declarations can span thousands of
		// characters. Keep adjacent columns reachable. The header retains
		// the full text in its tooltip and can still be widened by hand.
		return min(total, theme.Rem(280.0/13))
	})
}

// gridHeaderlessMinWidth is the least width of a column without a header
// title. Such columns hold the grids' controls, so they keep enough room to
// press them even when the column shares the room left. An explicit minimum
// still wins, for a grid whose headerless column is a narrow handle.
const gridHeaderlessMinWidth float32 = 70

// gridColumnMinWidth is the least width a grid column may have: its header's
// content, or 70 for a column without a header title.
func gridColumnMinWidth(c GridColumn, sort bool) float32 {
	if strings.TrimSpace(c.Meta.Name) == "" {
		if c.Table.MinWidth > 0 {
			return c.Table.MinWidth
		}
		return gridHeaderlessMinWidth
	}
	return max(c.Table.MinWidth, gridHeaderMinWidth(c.Meta, sort))
}

var (
	gridHeaderName = s.Of(Fs(12), s.FontWeight(s.Semibold), s.TextColor(ColorTextPrimary), s.SingleLine(true), s.MaxWidth(s.Fill))
	gridHeaderType = s.Of(Fs(10), s.TextColor(ColorTextSecondary), s.SingleLine(true), s.MaxWidth(s.Fill))
)

// GridSort is how a grid's headers read and change the sort order: a
// column's place among the sorted columns (1 first, 0 not sorted) and its
// direction, how many columns sort, and what a click does. extend says the
// grid takes Shift-click to add a column to the sort.
type GridSort struct {
	Order  func(id string) (priority int, desc bool)
	Total  func() int
	Choose func(id string, desc, add bool)
	Clear  func()
	Extend bool
}

// gridHeader draws a grid column's header into the header cell: its name,
// its type and length under it, and when sort is set, at the end, the
// arrows that sort the rows by it. The native title is left empty, so the
// name and type sit in a column that the column's alignment places, with the
// arrows pinned to the end. A click on the header chooses the column when
// selectColumn is set. With lock, a guard over the header keeps a drag from
// moving the column while its resize edge at the end stays usable.
func gridHeader(cell ui.Element, c GridColumn, sort *GridSort, selectColumn func(id string), selected func() bool, lock bool) {
	meta := c.Meta
	id := c.Table.ID
	align := c.Table.Align
	tooltip := gridColumnTitle(meta)
	if c.Hint != "" {
		tooltip = c.Hint
	}
	cell.Style(gridHeaderStyle(selectColumn != nil)...)
	if meta.Name != "" {
		cell.Label(meta.Name)
	}
	if tooltip != "" {
		cell.Tooltip(tooltip)
	}
	if selectColumn != nil {
		cell.Focusable()
		cell.OnClick(func() { selectColumn(id) })
		cell.OnKey(func(e ui.KeyEvent) bool {
			if e.Key == ui.KeyEnter || e.Key == ui.KeySpace {
				selectColumn(id)
				return true
			}
			return false
		})
	}
	if sort != nil {
		ui.Effect(func() {
			p, desc := sort.Order(id)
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
			s.BorderWidth(0, 1, 0, 0), s.BorderColor(ColorSeparator),
			s.Align(s.Center)}
		if selected != nil {
			frame = append(frame, s.Background(func() s.Color {
				if selected() {
					return ColorSelectionSoft
				}
				return s.Transparent
			}))
		}
		ui.Row().Style(frame...).Children(func() {
			name := meta.Name
			detail := gridColumnDetail(meta)
			if name != "" || detail != "" {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Align(align), s.Justify(s.Center),
					s.Gap(1), s.Overflow(s.Clip)).Children(func() {
					if name != "" {
						ui.Text(name).Style(gridHeaderName)
					}
					if detail != "" {
						ui.Text(detail).Style(gridHeaderType)
					}
				})
			}
			if sort != nil {
				gridSortControl(*sort, id, meta.Name)
			}
		})
		if lock {
			guard := ui.Box().Style(gridHeaderGuardStyle).AccessHidden(true)
			guard.OnPointer(func(ui.PointerEvent) {})
			if tooltip != "" {
				guard.Tooltip(tooltip)
			}
		}
	})
}

// gridHeaderGuardStyle covers a header's title, stopping a drag from moving
// its column during a header drag while leaving the resize edge at the end.
var gridHeaderGuardStyle = s.Of(s.Position(s.Absolute), s.Top(0), s.Bottom(0),
	s.Left(0), s.Right(8))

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
// the rows', and a pointer with a hover for a column that chooses.
func gridHeaderStyle(clickable bool) []s.Attr {
	st := []s.Attr{s.Padding(0), s.Gap(0), s.Background(ColorChrome)}
	if clickable {
		st = append(st, s.Cursor(s.CursorPointer), s.Hover(s.Background(ColorHoverFill)))
	}
	return st
}

// gridHeaderCell is a header cell, and whether it chooses its column. MyGo
// resets a header's style as a column move ends, so the grid puts
// gridHeaderStyle back when its columns change.
type gridHeaderCell struct {
	el        ui.Element
	clickable bool
}

// gridCellFrame is the inside of a grid cell: its content, and at its end
// the line between its column and the next. The cell pads 10 on both sides,
// which the frame takes back to reach the column's edge; it grows, so the
// line stays on the edge whatever its column's alignment.
func gridCellFrame(align s.Alignment) s.Attr {
	return s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Grow(1), s.Margin(0, -10), s.Padding(0, 10),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(ColorSeparator.Alpha(.68)),
		s.Align(s.Center), s.Justify(align))
}

// gridCellClip holds a cell's content and clips it at the frame's content
// box: text too wide for its column stops at the same 10 padding the left
// side starts from, instead of running into the line before the next column.
func gridCellClip(align s.Alignment) s.Attr {
	return s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Overflow(s.Clip),
		s.Align(s.Center), s.Justify(align))
}

// gridSortControl is the pair of arrows at the end of a column's header: the
// upper sorts ascending, the lower descending, and the one of the order the
// rows have clears it. Each takes half the header's height, for a wide
// target.
func gridSortControl(sort GridSort, id, column string) {
	ui.Column().Style(s.Width(24), s.Height(s.Fill), s.NoShrink(true)).Children(func() {
		gridSortArrow(sort, id, column, false)
		gridSortArrow(sort, id, column, true)
	})
}

// gridSortRank is the number beside a sorted column's arrow: its place in a
// sort of several columns.
var gridSortRank = s.Of(Fs(9), s.FontWeight(s.Semibold), s.TextColor(ColorAccent))

func gridSortArrow(sort GridSort, id, column string, desc bool) {
	sortLabel := locales.TableSortAscBy(column)
	rotate := float32(180)
	if desc {
		sortLabel = locales.TableSortDescBy(column)
		rotate = 0
	}
	active := func() bool {
		p, d := sort.Order(id)
		return p > 0 && d == desc
	}
	// The place of the column in a sort of several, 0 when it has none.
	rank := func() int {
		p, d := sort.Order(id)
		if p > 0 && d == desc && sort.Total() > 1 {
			return p
		}
		return 0
	}
	label := func() string {
		if active() {
			return locales.TableClearSort()
		}
		return sortLabel
	}
	tooltip := func() string {
		if !active() && sort.Extend {
			return label() + "\n" + locales.TableSortExtendHint()
		}
		return label()
	}
	// The arrows hover a step deeper than the header under them, which
	// hovers in SurfaceHover, so the control they are stays visible.
	ui.Box().Style(s.Width(24), s.Grow(1), s.Align(s.Center), s.Justify(s.Center),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(ColorPressedFill))).
		Label(label).Tooltip(tooltip).OnClick(func() {
		sort.Choose(id, desc, ui.Current().Modifiers()&ui.Shift != 0)
	}).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Justify(s.Center), s.Gap(1)).Children(func() {
			ui.Icon(Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.Rotate(rotate),
				s.TextColor(func() s.Color {
					if active() {
						return ColorAccent
					}
					return ColorTextTertiary
				}))
			ui.Show(func() bool { return rank() > 0 }, func() {
				ui.Text(func() string { return strconv.Itoa(rank()) }).Style(gridSortRank)
			})
		})
	})
}

// GridSortMenu adds a column's sort items to its header menu: order by it
// ascending or descending, and clear the order when it has one. p is the
// column's place in the sort at the time the menu opens, 0 when it has none.
func GridSortMenu(m *ui.Menu, id string, p int, desc bool, sort GridSort) {
	m.Item(locales.TableSortAsc()).Checked(p > 0 && !desc).OnClick(func() { sort.Choose(id, false, false) })
	m.Item(locales.TableSortDesc()).Checked(p > 0 && desc).OnClick(func() { sort.Choose(id, true, false) })
	if p > 0 {
		m.Item(locales.TableClearSort()).OnClick(func() { sort.Clear() })
	}
}

// GridAlign is the alignment of a column: the one the user chose, or the one
// its type gives it.
func GridAlign(aligns map[string]s.Alignment, id string, c dbdriver.ColumnMeta) s.Alignment {
	if a, ok := aligns[id]; ok {
		return a
	}
	return GridColumnAlign(c)
}

// GridColumnAlign places a column's values: numbers to the end, check marks
// in the middle, the rest at the start.
func GridColumnAlign(c dbdriver.ColumnMeta) s.Alignment {
	switch c.LogicalType {
	case dbdriver.TypeInt, dbdriver.TypeFloat, dbdriver.TypeDecimal:
		return s.End
	case dbdriver.TypeBool:
		return s.Center
	}
	return s.Start
}

// GridAlignValue reads an alignment the settings keep, start for a name it
// does not know.
func GridAlignValue(name string) s.Alignment {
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

// EqualAligns compares the alignments the user chose, by column.
func EqualAligns(a, b map[string]s.Alignment) bool { return maps.Equal(a, b) }

// GridAlignments reads the alignments the settings keep.
func GridAlignments(in map[string]string) map[string]s.Alignment {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]s.Alignment, len(in))
	for id, name := range in {
		out[id] = GridAlignValue(name)
	}
	return out
}

// GridAlignNames maps the alignments the user chose to the names the
// settings keep.
func GridAlignNames(in map[string]s.Alignment) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for id, a := range in {
		out[id] = gridAlignName(a)
	}
	return out
}

// GridHeaderAlignMenu adds the alignment submenu to a column's header menu.
// It marks the alignment the column has; a column the user placed themselves
// can go back to what its type gives it.
func GridHeaderAlignMenu(m *ui.Menu, aligns map[string]s.Alignment, id string, c dbdriver.ColumnMeta, choose func(name string)) {
	current, custom := aligns[id]
	if !custom {
		current = GridColumnAlign(c)
	}
	m.Submenu(locales.TableAlign(), func(m *ui.Menu) {
		if custom {
			m.Item(locales.TableAlignDefault()).OnClick(func() { choose("") })
			m.Separator()
		}
		m.Item(locales.TableAlignStart()).Radio(current == s.Start).OnClick(func() { choose("start") })
		m.Item(locales.TableAlignCenter()).Radio(current == s.Center).OnClick(func() { choose("center") })
		m.Item(locales.TableAlignEnd()).Radio(current == s.End).OnClick(func() { choose("end") })
	})
}

// GridRowHeader is the table column of the row numbers.
func GridRowHeader() ui.TableColumn {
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

// GridColumnWidth is the width a column starts at, by its type.
func GridColumnWidth(c dbdriver.ColumnMeta) float32 {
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

// gridRowHeight is the row height all data grids use.
const gridRowHeight float32 = 24

// gridCellsStyle is the one selection and stripe look of the data grids.
var gridCellsStyle = ui.CellsStyle{
	Cell:     ColorSelectionSoft,
	CellText: s.Transparent,
	Row:      ColorSelectionRow,
	Stripe:   gridStripe,
}

// GridSpec is a data grid: its columns and what a cell shows. Every data
// grid shares the row height, the stripes and chosen rows, the lines between
// cells and the row numbers; Sort, when set, adds the headers' sorting, and a
// grid whose rows the server orders, as a query's results, leaves it nil.
type GridSpec[T any, K comparable] struct {
	Key func(T) K
	// Columns are the data columns; the grid adds the row numbers first
	// unless NoRowHeader is set.
	Columns []GridColumn
	// Cell draws a cell's content into the frame it is given, col 0 being
	// the row number and the others the columns in order, or with
	// NoRowHeader the columns in order from 0.
	Cell func(row T, col int, frame ui.Element)
	// Picked and Cells are the rows and the block of cells the user
	// chooses; without them the grid chooses nothing.
	Picked *ui.Set[K]
	Cells  *ui.Signal[ui.ColumnRange]
	// NoRowHeader leaves out the row numbers, for a grid whose columns
	// include their own.
	NoRowHeader bool
	// RowHeight is the height of every row; 0 uses the data grids' height.
	RowHeight float32
	// LockHeaders stops a header drag from moving its column; the resize
	// edge at its end still resizes it.
	LockHeaders bool
	// Stripe marks the rows that take the alternate fill. A grid that
	// chooses cells stripes its rows itself, from CellsStyle.
	Stripe func(row T) bool
	// Sort, when set, lets the headers' arrows sort the rows.
	Sort *GridSort
	// Layout, when set, is the columns' arrangement the user keeps; a move
	// resets the headers' own style, so the grid puts it back.
	Layout *ui.Signal[ui.TableLayout]
	// PickColumn, when set, makes a click on a header choose its column;
	// ColumnPicked says whether a header shows its column chosen.
	PickColumn   func(id string)
	ColumnPicked func(id string) bool
}

// gridLast is the key of a grid's last row, when it has one. It lets each
// row's cells learn whether it is the last through one memo instead of
// following the whole list separately.
type gridLast[K comparable] struct {
	Key K
	OK  bool
}

// gridRows reads rows as the binding reading it asks: a function, signal,
// memo or Async is followed, so the last row follows what the grid shows.
func gridRows[T any, V ui.ListValue[T]](rows V) func() []T {
	switch x := any(rows).(type) {
	case []T:
		return func() []T { return x }
	case func() []T:
		return x
	case *ui.Signal[[]T]:
		return x.Get
	case *ui.Memo[[]T]:
		return x.Get
	case *ui.Async[[]T]:
		return x.Get
	}
	return func() []T { return nil }
}

// GridCheckRows is the single-column, headerless variant for choosing named
// rows. The checkbox spans the cell so keyboard and pointer use the same action.
func GridCheckRows(rows *ui.Memo[[]string], checked func(string) *ui.Signal[bool], change func()) *ui.ListElement[string, string] {
	return ui.List(rows, func(name string) string { return name }, func(name string, _ ui.ListRow) {
		ui.Checkbox(checked(name), name).Style(gridCellClip(s.Start), s.Padding(0, 10), s.Hover(s.Background(ColorHoverFill))).OnChange(change).Tooltip(name)
	}).RowHeight(28).RowStyle(s.Padding(0)).Style(s.BorderWidth(1), s.BorderColor(ColorSeparator), s.Radius(5))
}

// GridView makes a data grid with the shared look: the row height, the
// stripes and chosen rows when given, the lines between cells, the row
// numbers unless NoRowHeader is set, and the headers. Callers add their
// menus, their activation and their sorting.
func GridView[T any, K comparable, V ui.ListValue[T]](rows V, spec GridSpec[T, K]) *ui.TableElement[T, K] {
	cols := make([]ui.TableColumn, 0, len(spec.Columns)+1)
	if !spec.NoRowHeader {
		cols = append(cols, GridRowHeader())
	}
	for _, c := range spec.Columns {
		col := c.Table
		if min := gridColumnMinWidth(c, spec.Sort != nil); min > col.MinWidth {
			col.MinWidth = min
		}
		cols = append(cols, col)
	}
	readRows := gridRows[T](rows)
	last := ui.NewMemo(func() gridLast[K] {
		items := readRows()
		if len(items) == 0 {
			return gridLast[K]{}
		}
		return gridLast[K]{Key: spec.Key(items[len(items)-1]), OK: true}
	})
	rowHeight := spec.RowHeight
	if rowHeight <= 0 {
		rowHeight = gridRowHeight
	}
	table := ui.Table(rows, spec.Key, cols, func(row T, col int) {
		dataCol := col
		if !spec.NoRowHeader {
			dataCol = col - 1
		}
		align := s.End
		if dataCol >= 0 && dataCol < len(spec.Columns) {
			align = spec.Columns[dataCol].Table.Align
		}
		frame := ui.Row().Style(gridCellFrame(align))
		key := spec.Key(row)
		frame.Style(s.When(func() bool {
			tail := last.Get()
			return tail.OK && tail.Key == key
		}, s.BorderWidth(0, 1, 1, 0)))
		if spec.Stripe != nil {
			frame.Style(s.Background(func() s.Color {
				if spec.Stripe(row) {
					return gridStripe
				}
				return s.Transparent
			}))
		}
		frame.Children(func() {
			ui.Row().Style(gridCellClip(align)).Children(func() { spec.Cell(row, col, frame) })
		})
	}).RowHeight(rowHeight).CellsStyle(gridCellsStyle)
	if spec.Picked != nil {
		table.SelectMany(spec.Picked)
	}
	if spec.Cells != nil && spec.Picked != nil {
		table.CellSelect(spec.Cells)
	}
	if spec.Layout != nil {
		// A table's own Columns method, not the style attribute of that name:
		// it keeps the order and the widths the user gives the columns.
		table.Columns(spec.Layout)
	}
	var heads []gridHeaderCell
	table.HeaderCell(func(cell ui.Element, col int) {
		if !spec.NoRowHeader && col == 0 {
			gridHeader(cell, GridColumn{
				Table: ui.TableColumn{ID: "row", Align: s.End},
				Meta:  dbdriver.ColumnMeta{Name: "#"},
			}, nil, nil, nil, false)
			heads = append(heads, gridHeaderCell{el: cell})
			return
		}
		idx := col
		if !spec.NoRowHeader {
			idx--
		}
		if idx < 0 || idx >= len(spec.Columns) {
			return
		}
		c := spec.Columns[idx]
		var picked func() bool
		if spec.ColumnPicked != nil {
			picked = func() bool { return spec.ColumnPicked(c.Table.ID) }
		}
		gridHeader(cell, c, spec.Sort, spec.PickColumn, picked, spec.LockHeaders)
		heads = append(heads, gridHeaderCell{el: cell, clickable: spec.PickColumn != nil})
	})
	if spec.Layout != nil {
		ui.WatchFunc(func() ui.TableLayout { return spec.Layout.Get() }, func(_, _ ui.TableLayout) {
			for _, h := range heads {
				h.el.Style(gridHeaderStyle(h.clickable)...)
			}
		}, ui.TableLayout.Equal)
	}
	return table
}
