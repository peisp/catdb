package nativeapp

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"catdb/bridge"
	"catdb/internal/nativeapp/conneditor"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	"catdb/internal/nativeapp/settings"
	"catdb/locales"
)

// buildMenu builds the native application menu in the current locale. It runs
// on the UI thread and again whenever the language changes.
func buildMenu(a *core.App) {
	click := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { fn() }
	}
	checkUpdateItem := updater.MenuItem()
	checkUpdateItem.Click = click(func() { checkUpdates(a) })

	workspaceClick := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(_ *mygo.MenuItem, win *mygo.Window) {
			if win == nil || win == a.Win {
				workspaceAction(a, fn)()
			}
		}
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			checkUpdateItem,
			mygo.Separator(),
			{Label: locales.MenuSettings(), Accelerator: "CmdOrCtrl+,", Click: click(func() { settings.OpenSettings(a) })},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: locales.MenuFile(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuNewConnection(), Accelerator: "CmdOrCtrl+N", Click: click(func() {
				conneditor.Open(a, "", "")
			})},
			{Label: locales.MenuNewQuery(), Accelerator: "CmdOrCtrl+T", Click: click(func() { query.NewQueryForSelected(a) })},
			mygo.Separator(),
			{Label: locales.MenuSaveSql(), Accelerator: "CmdOrCtrl+S", Click: workspaceClick(func() { query.SaveActiveQuery(a) })},
			{Label: locales.MenuCloseTab(), Accelerator: "CmdOrCtrl+W", Click: workspaceClick(func() {
				query.RequestCloseTab(a, core.ActiveTab(a))
			})},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: locales.MenuQuery(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuRun(), Accelerator: "CmdOrCtrl+Enter", Click: workspaceClick(func() {
				query.RunActiveQuery(a, true)
			})},
			{Label: locales.MenuRunAll(), Accelerator: "CmdOrCtrl+Shift+Enter", Click: workspaceClick(func() {
				query.RunActiveQuery(a, false)
			})},
			mygo.Separator(),
			{Label: locales.MenuExplain(), Accelerator: "CmdOrCtrl+E", Click: workspaceClick(func() { query.ExplainQuery(a, core.ActiveTab(a)) })},
			{Label: locales.WorkspaceFormat(), Click: workspaceClick(func() { query.FormatQuery(a, core.ActiveTab(a)) })},
			{Label: locales.MenuCancel(), Accelerator: "CmdOrCtrl+.", Click: workspaceClick(func() { query.CancelActiveQuery(a) })},
		}},
		{Label: locales.MenuView(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuToggleSidebar(), Accelerator: "CmdOrCtrl+\\", Click: click(func() { toggleSidebar(a) })},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Label: locales.MenuWindow(), Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleMinimize},
			{Role: mygo.RoleZoom},
			mygo.Separator(),
			{Role: mygo.RoleClose, Label: locales.MenuCloseWindow(), Accelerator: "CmdOrCtrl+Shift+W"},
		}},
		{Label: locales.MenuHelp(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuDocumentation(), Click: click(func() {
				if err := bridge.OpenURL(core.RepoURL); err != nil {
					bridge.Logf("nativeapp: open documentation: %v", err)
				}
			})},
		}},
	})
	mygo.App.SetMenu(menu)
}
