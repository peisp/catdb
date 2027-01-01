package bridge

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"catdb/locales"
)

// confirmMachineUpdate waits on the update goroutine while the user reads the
// notes. Only the Install and Restart button proceeds to Windows elevation.
func confirmMachineUpdate(parent *mygo.Window, release machineUpdateRelease) bool {
	var win *mygo.Window
	var install bool
	closed := make(chan struct{})
	mygo.RunOnMain(func() {
		if parent != nil && parent.IsDestroyed() {
			return
		}
		win = mygo.NewWindow(mygo.WindowOptions{
			Title: locales.SettingsTabUpdates(), Parent: parent, Modal: parent != nil,
			Width: 520, Height: 420, MinWidth: 380, MinHeight: 260,
			Content: ui.View(func() {
				machineUpdatePrompt(release, func(confirmed bool) {
					install = confirmed
					win.Close()
				})
			}),
		})
		win.OnClosed(func() { close(closed) })
	})
	if win == nil {
		return false
	}
	<-closed
	return install
}

func machineUpdatePrompt(release machineUpdateRelease, respond func(bool)) {
	ui.Shortcut(0, ui.KeyEscape, func() { respond(false) })
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Gap(10)).Children(func() {
		ui.Text(locales.SettingsUpdateAvailable(release.version)).Style(s.FontSize(17), s.FontWeight(s.Bold))
		ui.Text(locales.SettingsUpdateReleaseNotes()).Style(s.FontWeight(s.Bold))
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Padding(12), s.Radius(6),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			if release.notes == "" {
				ui.Text(locales.SettingsUpdateNoReleaseNotes()).Style(s.TextColor(s.Palette.TextMuted))
			} else {
				ui.Dynamic(func() {
					markdown.View(localizedNotes(release.notes, mygo.App.Locale()), nil)
				})
			}
		})
		ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Spacer()
			ui.Button(locales.CommonCancel()).OnClick(func() { respond(false) })
			ui.PrimaryButton(locales.SettingsUpdateInstallRestart()).OnClick(func() { respond(true) })
		})
	})
}
