package nativeapp

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
)

// cellViewReq is one value a dialog shows whole, as the grids clip long
// values to one line.
type cellViewReq struct {
	Column string
	Row    int // 1-based, 0 for none
	Value  string
}

// openCellView shows value whole, named by its column and row.
func (a *App) openCellView(column string, row int, value any) {
	a.cellView.Set(&cellViewReq{Column: column, Row: row, Value: copyCell(value)})
}

// cellViewDialogs shows the value the grids asked to see.
func (a *App) cellViewDialogs() {
	ui.DialogFor(a.cellView, func(req *cellViewReq, panel ui.Element) {
		panel.Style(s.Width(560))
		close := func() { a.cellView.Set(nil) }
		ui.Column().Style(gap(12)).Children(func() {
			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(req.Column).Style(fs(15), s.FontWeight(s.Semibold), s.NoWrap(true))
				if req.Row > 0 {
					ui.Text(tr("workspace.cellRow", "n", strconv.Itoa(req.Row))).Style(fs(11), s.TextColor(colorTextSecondary))
				}
			})
			ui.ScrollView().Style(s.MaxHeight(320), s.MinHeight(48), s.Width(s.Fill)).Children(func() {
				ui.Text(req.Value).Style(fs(12), s.Font("monospace"), s.LineHeight(1.5)).Selectable()
			})
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.copy")).OnClick(func() {
					bridge.SetClipboardText(req.Value)
					close()
				})
				ui.PrimaryButton(bridge.Tr("common.close")).OnClick(close)
			})
		})
	})
}

// cellEditRequest is one long value being edited in a sheet: the table cell
// and where it sits, for the title.
type cellEditRequest struct {
	tab    *workspaceTab
	cell   *tableCell
	column string
	row    int
}

// openCellEdit edits a TEXT/JSON value in a dialog rather than one line in
// the grid, which cannot hold its newlines.
func (a *App) openCellEdit(t *tableState, cell *tableCell) {
	if t == nil || cell == nil || !cell.editable {
		return
	}
	br := t.browse.Peek()
	if br == nil || cell.col-1 >= len(br.Columns) {
		return
	}
	a.cellEdit.Set(&cellEditRequest{
		tab: t.tab, cell: cell, column: br.Columns[cell.col-1].Name, row: cell.row + 1,
	})
}

// cellEditDialogs edits long cell values: a multi-line sheet with Save,
// Cancel and Set NULL, as a one-line grid editor cannot type newlines.
func (a *App) cellEditDialogs() {
	ui.DialogFor(a.cellEdit, func(req *cellEditRequest, panel ui.Element) {
		t := req.tab.table
		if t == nil {
			return
		}
		panel.Style(s.Width(560))
		initial := req.cell.text.Peek()
		if req.cell.orig == nil && !req.cell.null.Peek() {
			initial = ""
		}
		draft := ui.NewSignal(initial)
		close := func() { a.cellEdit.Set(nil) }
		save := func() {
			raw := draft.Peek()
			switch {
			case raw == "" && req.cell.orig == nil:
				req.cell.null.Set(false)
				req.cell.text.Set("NULL")
			default:
				req.cell.null.Set(false)
				req.cell.text.Set(raw)
			}
			t.editKey.Set("")
			t.pendingRev.Update(func(v int) int { return v + 1 })
			close()
		}
		ui.Column().Style(gap(12)).Children(func() {
			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(req.column).Style(fs(15), s.FontWeight(s.Semibold), s.NoWrap(true))
				ui.Text(tr("workspace.cellRow", "n", strconv.Itoa(req.row))).Style(fs(11), s.TextColor(colorTextSecondary))
			})
			area := ui.TextArea(draft).Lines(8, 16).Label(bridge.Tr("table.editValue"))
			area.Style(s.Width(s.Fill), s.MinHeight(180), s.Font("monospace"), fs(12))
			area.Focus()
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.Button(bridge.Tr("table.setNull")).OnClick(func() {
					a.setCellNull(t, req.cell)
					close()
				})
				ui.PrimaryButton(bridge.Tr("common.save")).OnClick(save)
			})
		})
	})
}
