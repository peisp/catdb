package nativeapp

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// cellViewDialogs shows the value the grids asked to see.
func cellViewDialogs(a *core.App) {
	ui.DialogFor(a.CellView, func(req *core.CellViewReq, panel ui.Element) {
		panel.Style(widgets.DialogSize(560, 520))
		close := func() { a.CellView.Set(nil) }
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(req.Column).Style(widgets.DialogTitle, s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
				if req.Row > 0 {
					ui.Text(locales.WorkspaceCellRow(strconv.Itoa(req.Row))).Style(widgets.ViewStatus, s.NoShrink(true))
				}
			})
			if req.Null {
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					ui.Text("NULL").Style(widgets.GridNullBadge, widgets.Fs(12), widgets.Pad(2, 8))
				})
			} else {
				ui.ScrollView().Style(s.MaxHeight(320), s.MinHeight(48), s.Width(s.Fill)).Children(func() {
					ui.Text(req.Value).Style(widgets.Fs(12), s.Font("monospace"), s.LineHeight(1.5)).Selectable()
				})
			}
			ui.Row().Style(widgets.DialogActions).Children(func() {
				ui.Button(locales.CommonCopy()).OnClick(func() {
					ui.Current().Clipboard().SetText(req.Value)
					close()
				})
				ui.PrimaryButton(locales.CommonClose()).OnClick(close)
			})
		})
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
		panel.Style(widgets.DialogSize(560, 520))
		// Seed from the whole value, not the grid's one-line preview: the
		// dialog exists for the text a cell cannot show.
		initial := wtab.CopyCell(req.Cell.Orig)
		switch {
		case req.Cell.Null.Peek():
			initial = ""
		case req.Cell.Dirty():
			initial = req.Cell.Text.Peek()
		case req.Cell.Orig == nil:
			initial = ""
		}
		draft := ui.NewSignal(initial)
		close := func() { a.CellEdit.Set(nil) }
		save := func() {
			raw := draft.Peek()
			switch {
			case raw == "" && req.Cell.Orig == nil:
				req.Cell.Null.Set(false)
				req.Cell.Text.Set(req.Cell.OrigText)
			default:
				req.Cell.Null.Set(false)
				req.Cell.EmptyString.Set(false)
				req.Cell.Text.Set(raw)
			}
			t.EditKey.Set("")
			t.PendingRev.Update(func(v int) int { return v + 1 })
			close()
		}
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(req.Column).Style(widgets.DialogTitle, s.SingleLine(true), s.MinWidth(0)).TooltipTruncated()
				ui.Text(locales.WorkspaceCellRow(strconv.Itoa(req.Row))).Style(widgets.ViewStatus, s.NoShrink(true))
			})
			area := ui.TextArea(draft).Lines(8, 16).Label(locales.TableEditValue())
			area.Style(s.Width(s.Fill), s.MinHeight(180), s.Font("monospace"), widgets.Fs(12))
			area.Focus()
			ui.Row().Style(widgets.DialogActions).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.TableSetNull()).OnClick(func() {
					tbl.SetCellNull(a, t, req.Cell)
					close()
				})
				ui.PrimaryButton(locales.CommonSave()).OnClick(save)
			})
		})
	})
}
