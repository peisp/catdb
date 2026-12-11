package nativeapp

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"catdb/bridge"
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
			{Label: bridge.Tr("menu.settings"), Accelerator: "CmdOrCtrl+,", Click: click(a.openSettings)},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: bridge.Tr("menu.file"), Submenu: []*mygo.MenuItem{
			{Label: bridge.Tr("menu.newConnection"), Accelerator: "CmdOrCtrl+N", Click: click(func() {
				a.openConnectionEditor("", "")
			})},
			{Label: bridge.Tr("menu.newQuery"), Accelerator: "CmdOrCtrl+T", Click: click(a.newQueryForSelected)},
			mygo.Separator(),
			{Label: bridge.Tr("menu.saveSql"), Accelerator: "CmdOrCtrl+S", Click: click(a.saveActiveQuery)},
			{Label: bridge.Tr("menu.closeTab"), Accelerator: "CmdOrCtrl+W", Click: click(func() {
				a.requestCloseTab(a.activeTab())
			})},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: bridge.Tr("menu.query"), Submenu: []*mygo.MenuItem{
			{Label: bridge.Tr("menu.run"), Accelerator: "CmdOrCtrl+Enter", Click: click(func() {
				a.runActiveQuery(true)
			})},
			{Label: bridge.Tr("menu.runAll"), Accelerator: "CmdOrCtrl+Shift+Enter", Click: click(func() {
				a.runActiveQuery(false)
			})},
			mygo.Separator(),
			{Label: bridge.Tr("menu.explain"), Accelerator: "CmdOrCtrl+E", Click: click(func() { a.explainQuery(a.activeTab()) })},
			{Label: bridge.Tr("workspace.format"), Click: click(func() { a.formatQuery(a.activeTab()) })},
			{Label: bridge.Tr("menu.cancel"), Accelerator: "CmdOrCtrl+.", Click: click(a.cancelActiveQuery)},
		}},
		{Label: bridge.Tr("menu.view"), Submenu: []*mygo.MenuItem{
			{Label: bridge.Tr("menu.toggleSidebar"), Accelerator: "CmdOrCtrl+\\", Click: click(a.toggleSidebar)},
			mygo.Separator(),
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Label: bridge.Tr("menu.window"), Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleMinimize},
			{Role: mygo.RoleZoom},
			mygo.Separator(),
			{Role: mygo.RoleClose, Label: bridge.Tr("menu.closeWindow"), Accelerator: "CmdOrCtrl+Shift+W"},
		}},
		{Label: bridge.Tr("menu.help"), Submenu: []*mygo.MenuItem{
			{Label: bridge.Tr("menu.documentation"), Click: click(func() {
				if err := bridge.OpenURL(repoURL); err != nil {
					bridge.Logf("nativeapp: open documentation: %v", err)
				}
			})},
		}},
	})
	mygo.App.SetMenu(menu)
}
