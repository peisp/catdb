package table

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// TableDialogs are the table browser's rename, truncate and drop dialogs.
func TableDialogs(a *core.App) {
	ui.DialogFor(a.TableRename, func(req *core.TableRenameRequest, panel ui.Element) {
		panel.Style(s.Width(420))
		close := func() { a.TableRename.Set(nil) }
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.TableRenameTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.TableRenameHint(req.Table)).Style(widgets.WelcomeHint)
			ui.TextInput(req.Name).OnSubmit(func() { RenameTable(a, req) }).
				Label(locales.TableNewName()).
				Style(s.Width(s.Fill), s.Height(30), widgets.Fs(13))
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.TableRename()).OnClick(func() { RenameTable(a, req) })
			})
		})
	})

	ui.DialogFor(a.TableTrunc, func(req *core.TableTruncateRequest, panel ui.Element) {
		panel.Style(s.Width(460))
		close := func() { a.TableTrunc.Set(nil) }
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.TableTruncateTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.TableTruncateMessage(req.Table)).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.TableTruncate()).OnClick(func() { TruncateTable(a, req) })
			})
		})
	})

	ui.DialogFor(a.TableDrop, func(req *core.TableDropRequest, panel ui.Element) {
		panel.Style(s.Width(460))
		close := func() { a.TableDrop.Set(nil) }
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.TableDropTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.TableDropMessage(req.Table)).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.TableDrop()).Style(s.TextColor(widgets.ColorDanger)).OnClick(func() { DropTable(a, req) })
			})
		})
	})
}
