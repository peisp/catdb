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

		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(bridge.Tr("table.addRowTitle")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(bridge.Tr("table.addRowHint")).Style(welcomeHint)

			ui.ScrollView().Style(s.MaxHeight(420)).Children(func() {
				ui.Column().Style(s.Gap(8), s.PaddingRight(8)).Children(func() {
					for i, c := range br.Columns {
						i, c := i, c
						ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
							ui.Column().Style(s.Width(160), s.Gap(1)).Children(func() {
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

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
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
}

var (
	fieldNameStyle = s.Of(s.FontSize(12), s.Font("monospace"), s.TextColor(colorTextPrimary), s.NoWrap(true), s.MaxLines(1))
	fieldTypeStyle = s.Of(s.FontSize(10), s.TextColor(colorTextTertiary), s.NoWrap(true), s.MaxLines(1))
)
