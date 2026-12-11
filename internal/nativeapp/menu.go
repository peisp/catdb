package nativeapp

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"catdb/bridge"
	"catdb/locales"
)

// repoURL is the project's home, opened from Help → Documentation.
const repoURL = "https://github.com/peisp/catdb"

// buildMenu builds the native application menu in the current locale. It runs
// on the UI thread and again whenever the language changes.
func (a *App) buildMenu() {
	click := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { fn() }
	}

	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			updater.MenuItem(),
			mygo.Separator(),
			{Label: locales.MenuSettings(), Accelerator: "CmdOrCtrl+,", Click: click(a.openSettings)},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: locales.MenuFile(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuNewConnection(), Accelerator: "CmdOrCtrl+N", Click: click(func() {
				a.openConnectionEditor("", "")
			})},
			{Label: locales.MenuNewQuery(), Accelerator: "CmdOrCtrl+T", Click: click(a.newQueryForSelected)},
			mygo.Separator(),
			{Label: locales.MenuSaveSql(), Accelerator: "CmdOrCtrl+S", Click: click(a.saveActiveQuery)},
			{Label: locales.MenuCloseTab(), Accelerator: "CmdOrCtrl+W", Click: click(func() {
				a.requestCloseTab(a.activeTab())
			})},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: locales.MenuQuery(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuRun(), Accelerator: "CmdOrCtrl+Enter", Click: click(func() {
				a.runActiveQuery(true)
			})},
			{Label: locales.MenuRunAll(), Accelerator: "CmdOrCtrl+Shift+Enter", Click: click(func() {
				a.runActiveQuery(false)
			})},
			mygo.Separator(),
			{Label: locales.MenuExplain(), Accelerator: "CmdOrCtrl+E", Click: click(func() { a.explainQuery(a.activeTab()) })},
			{Label: locales.WorkspaceFormat(), Click: click(func() { a.formatQuery(a.activeTab()) })},
			{Label: locales.MenuCancel(), Accelerator: "CmdOrCtrl+.", Click: click(a.cancelActiveQuery)},
		}},
		{Label: locales.MenuView(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuToggleSidebar(), Accelerator: "CmdOrCtrl+\\", Click: click(a.toggleSidebar)},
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
				if err := bridge.OpenURL(repoURL); err != nil {
					bridge.Logf("nativeapp: open documentation: %v", err)
				}
			})},
		}},
	})
	mygo.App.SetMenu(menu)
}
