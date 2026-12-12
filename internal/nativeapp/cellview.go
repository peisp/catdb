package nativeapp

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// openCellView shows value whole, named by its column and row.
func openCellView(a *core.App, column string, row int, value any) {
	a.CellView.Set(&core.CellViewReq{Column: column, Row: row, Value: wtab.CopyCell(value)})
}

// cellViewDialogs shows the value the grids asked to see.
func cellViewDialogs(a *core.App) {
	ui.DialogFor(a.CellView, func(req *core.CellViewReq, panel ui.Element) {
		panel.Style(s.Width(560))
		close := func() { a.CellView.Set(nil) }
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(req.Column).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.NoWrap(true))
				if req.Row > 0 {
					ui.Text(locales.WorkspaceCellRow(strconv.Itoa(req.Row))).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
				}
			})
			ui.ScrollView().Style(s.MaxHeight(320), s.MinHeight(48), s.Width(s.Fill)).Children(func() {
				ui.Text(req.Value).Style(widgets.Fs(12), s.Font("monospace"), s.LineHeight(1.5)).Selectable()
			})
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCopy()).OnClick(func() {
					ui.Current().Clipboard().SetText(req.Value)
					close()
				})
				ui.PrimaryButton(locales.CommonClose()).OnClick(close)
			})
		})
	})
}

// openCellEdit edits a TEXT/JSON value in a dialog rather than one line in
// the grid, which cannot hold its newlines.
func openCellEdit(a *core.App, t *wtab.TableState, cell *wtab.TableCell) {
	if t == nil || cell == nil || !cell.Editable {
		return
	}
	br := t.Browse.Peek()
	if br == nil || cell.Col-1 >= len(br.Columns) {
		return
	}
	a.CellEdit.Set(&core.CellEditRequest{
		Tab: t.Tab, Cell: cell, Column: br.Columns[cell.Col-1].Name, Row: cell.Row + 1,
	})
}

// cellEditDialogs edits long cell values: a multi-line sheet with Save,
// Cancel and Set NULL, as a one-line grid editor cannot type newlines.
func cellEditDialogs(a *core.App) {
	ui.DialogFor(a.CellEdit, func(req *core.CellEditRequest, panel ui.Element) {
		t := req.Tab.Table
		if t == nil {
			return
		}
		panel.Style(s.Width(560))
		initial := req.Cell.Text.Peek()
		if req.Cell.Orig == nil && !req.Cell.Null.Peek() {
			initial = ""
		}
		draft := ui.NewSignal(initial)
		close := func() { a.CellEdit.Set(nil) }
		save := func() {
			raw := draft.Peek()
			switch {
			case raw == "" && req.Cell.Orig == nil:
				req.Cell.Null.Set(false)
				req.Cell.Text.Set("NULL")
			default:
				req.Cell.Null.Set(false)
				req.Cell.Text.Set(raw)
			}
			t.EditKey.Set("")
			t.PendingRev.Update(func(v int) int { return v + 1 })
			close()
		}
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(req.Column).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.NoWrap(true))
				ui.Text(locales.WorkspaceCellRow(strconv.Itoa(req.Row))).Style(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary))
			})
			area := ui.TextArea(draft).Lines(8, 16).Label(locales.TableEditValue())
			area.Style(s.Width(s.Fill), s.MinHeight(180), s.Font("monospace"), widgets.Fs(12))
			area.Focus()
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.TableSetNull()).OnClick(func() {
					setCellNull(a, t, req.Cell)
					close()
				})
				ui.PrimaryButton(locales.CommonSave()).OnClick(save)
			})
		})
	})
}
