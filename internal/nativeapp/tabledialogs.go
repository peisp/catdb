package nativeapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/locales"
)

// tableDialogs are the table browser's dialogs: insert row.
func tableDialogs(a *core.App) {
	ui.DialogFor(a.AddRow, func(tab *wtab.WorkspaceTab, panel ui.Element) {
		t := tab.Table
		br := t.Browse.Peek()
		if br == nil {
			return
		}
		panel.Style(s.Width(560))
		close := func() { a.AddRow.Set(nil) }
		drafts := make([]*ui.Signal[string], len(br.Columns))
		for i := range drafts {
			drafts[i] = ui.NewSignal("")
		}

		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(locales.TableAddRowTitle()).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(locales.TableAddRowHint()).Style(welcomeHint)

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
								Placeholder(locales.TableInsertPlaceholder()).
								Style(s.Grow(1))
						})
					}
				})
			})

			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return t.Inserting.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.TableInsert()).Disabled(func() bool {
					return t.Inserting.Get()
				}).OnClick(func() { insertTableRow(a, tab, drafts) })
			})
		})
	})

	ui.DialogFor(a.TableRename, func(req *core.TableRenameRequest, panel ui.Element) {
		panel.Style(s.Width(420))
		close := func() { a.TableRename.Set(nil) }
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(locales.TableRenameTitle()).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(locales.TableRenameHint(req.Table)).Style(welcomeHint)
			ui.TextInput(req.Name).OnSubmit(func() { renameTable(a, req) }).
				Label(locales.TableNewName()).
				Style(s.Width(s.Fill), s.Height(30), fs(13))
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.TableRename()).OnClick(func() { renameTable(a, req) })
			})
		})
	})

	ui.DialogFor(a.TableTrunc, func(req *core.TableTruncateRequest, panel ui.Element) {
		panel.Style(s.Width(460))
		close := func() { a.TableTrunc.Set(nil) }
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(locales.TableTruncateTitle()).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(locales.TableTruncateMessage(req.Table)).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.TableTruncate()).OnClick(func() { truncateTable(a, req) })
			})
		})
	})

	ui.DialogFor(a.TableDrop, func(req *core.TableDropRequest, panel ui.Element) {
		panel.Style(s.Width(460))
		close := func() { a.TableDrop.Set(nil) }
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(locales.TableDropTitle()).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(locales.TableDropMessage(req.Table)).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.TableDrop()).Style(s.TextColor(colorDanger)).OnClick(func() { dropTable(a, req) })
			})
		})
	})
}

var (
	fieldNameStyle = s.Of(fs(12), s.Font("monospace"), s.TextColor(colorTextPrimary), s.NoWrap(true), s.MaxLines(1))
	fieldTypeStyle = s.Of(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true), s.MaxLines(1))
)
