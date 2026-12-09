package nativeapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
)

// tableDialogs are the table browser's dialogs: insert row.
func (a *App) tableDialogs() {
	ui.DialogFor(a.addRow, func(tab *workspaceTab, panel ui.Element) {
		t := tab.table
		br := t.browse.Peek()
		if br == nil {
			return
		}
		panel.Style(s.Width(560))
		close := func() { a.addRow.Set(nil) }
		drafts := make([]*ui.Signal[string], len(br.Columns))
		for i := range drafts {
			drafts[i] = ui.NewSignal("")
		}

		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(bridge.Tr("table.addRowTitle")).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(bridge.Tr("table.addRowHint")).Style(welcomeHint)

			ui.ScrollView().Style(s.MaxHeight(420)).Children(func() {
				ui.Column().Style(gap(8), s.PaddingRight(space(8))).Children(func() {
					for i, c := range br.Columns {
						i, c := i, c
						ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
							ui.Column().Style(s.Width(160), gap(1)).Children(func() {
								ui.Text(c.Name).Style(fieldNameStyle)
								ui.Text(c.NativeType).Style(fieldTypeStyle)
							})
							ui.TextInput(drafts[i]).
								Placeholder(bridge.Tr("table.insertPlaceholder")).
								Style(s.Grow(1))
						})
					}
				})
			})

			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return t.inserting.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Box().Style(s.Grow(1))
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("table.insert")).Disabled(func() bool {
					return t.inserting.Get()
				}).OnClick(func() { a.insertTableRow(tab, drafts) })
			})
		})
	})

	ui.DialogFor(a.tableRename, func(req *tableRenameRequest, panel ui.Element) {
		panel.Style(s.Width(420))
		close := func() { a.tableRename.Set(nil) }
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(bridge.Tr("table.renameTitle")).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(tr("table.renameHint", "name", req.table)).Style(welcomeHint)
			ui.TextInput(req.name).OnSubmit(func() { a.renameTable(req) }).
				Label(bridge.Tr("table.newName")).
				Style(s.Width(s.Fill), s.Height(30), fs(13))
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("table.rename")).OnClick(func() { a.renameTable(req) })
			})
		})
	})

	ui.DialogFor(a.tableTrunc, func(req *tableTruncateRequest, panel ui.Element) {
		panel.Style(s.Width(460))
		close := func() { a.tableTrunc.Set(nil) }
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(bridge.Tr("table.truncateTitle")).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(tr("table.truncateMessage", "name", req.table)).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("table.truncate")).OnClick(func() { a.truncateTable(req) })
			})
		})
	})

	ui.DialogFor(a.tableDrop, func(req *tableDropRequest, panel ui.Element) {
		panel.Style(s.Width(460))
		close := func() { a.tableDrop.Set(nil) }
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(bridge.Tr("table.dropTitle")).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(tr("table.dropMessage", "name", req.table)).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.Button(bridge.Tr("table.drop")).Style(s.TextColor(colorDanger)).OnClick(func() { a.dropTable(req) })
			})
		})
	})
}

var (
	fieldNameStyle = s.Of(fs(12), s.Font("monospace"), s.TextColor(colorTextPrimary), s.NoWrap(true), s.MaxLines(1))
	fieldTypeStyle = s.Of(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true), s.MaxLines(1))
)
