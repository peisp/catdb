package nativeapp

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"catdb/bridge"
	"catdb/internal/nativeapp/core"
	"catdb/locales"
)

// repoURL is the project's home, opened from Help → Documentation.
const repoURL = "https://github.com/peisp/catdb"

// buildMenu builds the native application menu in the current locale. It runs
// on the UI thread and again whenever the language changes.
func buildMenu(a *core.App) {
	click := func(fn func()) func(*mygo.MenuItem, *mygo.Window) {
		return func(*mygo.MenuItem, *mygo.Window) { fn() }
	}

	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			updater.MenuItem(),
			mygo.Separator(),
			{Label: locales.MenuSettings(), Accelerator: "CmdOrCtrl+,", Click: click(func() { openSettings(a) })},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Label: locales.MenuFile(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuNewConnection(), Accelerator: "CmdOrCtrl+N", Click: click(func() {
				openConnectionEditor(a, "", "")
			})},
			{Label: locales.MenuNewQuery(), Accelerator: "CmdOrCtrl+T", Click: click(func() { newQueryForSelected(a) })},
			mygo.Separator(),
			{Label: locales.MenuSaveSql(), Accelerator: "CmdOrCtrl+S", Click: click(func() { saveActiveQuery(a) })},
			{Label: locales.MenuCloseTab(), Accelerator: "CmdOrCtrl+W", Click: click(func() {
				requestCloseTab(a, core.ActiveTab(a))
			})},
		}},
		{Role: mygo.RoleEditMenu},
		{Label: locales.MenuQuery(), Submenu: []*mygo.MenuItem{
			{Label: locales.MenuRun(), Accelerator: "CmdOrCtrl+Enter", Click: click(func() {
				runActiveQuery(a, true)
			})},
			{Label: locales.MenuRunAll(), Accelerator: "CmdOrCtrl+Shift+Enter", Click: click(func() {
				runActiveQuery(a, false)
			})},
			mygo.Separator(),
			{Label: locales.MenuExplain(), Accelerator: "CmdOrCtrl+E", Click: click(func() { explainQuery(a, core.ActiveTab(a)) })},
			{Label: locales.WorkspaceFormat(), Click: click(func() { formatQuery(a, core.ActiveTab(a)) })},
			{Label: locales.MenuCancel(), Accelerator: "CmdOrCtrl+.", Click: click(func() { cancelActiveQuery(a) })},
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
				if err := bridge.OpenURL(repoURL); err != nil {
					bridge.Logf("nativeapp: open documentation: %v", err)
				}
			})},
		}},
	})
	mygo.App.SetMenu(menu)
}
