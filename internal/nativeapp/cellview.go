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
