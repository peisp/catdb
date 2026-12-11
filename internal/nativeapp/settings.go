package nativeapp

import (
	"context"
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
)

var (
	settingsRoot  = s.Of(s.Width(s.Fill), pad(20), gap(18), s.Background(colorContent))
	settingsTitle = s.Of(fs(13), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
	settingsHint  = s.Of(fs(11), s.TextColor(colorTextSecondary), s.LineHeight(1.35))
	settingsCard  = s.Of(gap(10), pad(14), s.Radius(8), s.BorderWidth(1), s.BorderColor(colorSeparator),
		s.Background(colorChrome))
)

// settingsWindow is the native preferences window: appearance, language,
// updates and about.
type settingsWindow struct {
	app *App
	win *mygo.Window
	ctx *ui.Context

	themeIdx  *ui.Signal[int]
	localeIdx *ui.Signal[int]
	section   *ui.Signal[int]
	status    *ui.Signal[string]
	ai        *settingsAI
}

func newSettingsWindow(a *App) *settingsWindow {
	sw := &settingsWindow{
		app:       a,
		themeIdx:  ui.NewSignal(themeIndex(bridge.CurrentTheme())),
		localeIdx: ui.NewSignal(localeIndex(string(bridge.CurrentLocale()))),
		section:   ui.NewSignal(0),
		status:    ui.NewSignal(""),
	}
	sw.ai = newSettingsAI(a, sw)
	return sw
}

// post runs fn on the settings window's UI thread.
func (sw *settingsWindow) post(fn func()) {
	if sw.ctx != nil {
		sw.ctx.Post(fn)
	}
}

func themeIndex(pref string) int {
	switch pref {
	case bridge.ThemeLight:
		return 0
	case bridge.ThemeDark:
		return 1
	default:
		return 2
	}
}

func themePrefOf(idx int) string {
	switch idx {
	case 0:
		return bridge.ThemeLight
	case 1:
		return bridge.ThemeDark
	default:
		return bridge.ThemeSystem
	}
}

func localeIndex(locale string) int {
	if locale == "zh-CN" {
		return 1
	}
	return 0
}

// openSettingsAt opens the settings window on a section: 0 General,
// 1 AI, 2 Updates, 3 About.
func (a *App) openSettingsAt(section int) {
	a.openSettings()
	if a.settings != nil {
		a.settings.section.Set(section)
	}
}

func (a *App) openSettings() {
	if a.settings != nil {
		a.settings.win.Show()
		a.settings.win.Focus()
		return
	}
	sw := newSettingsWindow(a)
	a.settings = sw
	sw.open()
}

func (sw *settingsWindow) open() {
	sw.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     bridge.Tr("settings.title"),
		Width:     520,
		Height:    620,
		MinWidth:  460,
		MinHeight: 460,
		// Independent of the main window: as a MyGo child window it would
		// be ordered above the main window again whenever that one came in
		// front, so a click on the main window could not bring it forward.
		StateKey: "settings-window",
		Content:  ui.View(sw.view),
	})
	sw.win.OnClosed(func() {
		if sw.app.settings == sw {
			sw.app.settings = nil
		}
	})
}

func (sw *settingsWindow) view() {
	c := ui.Current()
	sw.ctx = c
	c.Root().Style(s.Background(colorContent))

	ui.Column().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(pad(16, 20, 8, 20), gap(12)).Children(func() {
			ui.Text(bridge.Tr("settings.title")).Style(fs(18), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			seg := ui.Segmented(sw.section,
				bridge.Tr("settings.tab.general"), "AI",
				bridge.Tr("settings.tab.updates"), bridge.Tr("settings.tab.about"))
			seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
			for i := 0; i < 4; i++ {
				seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
					s.BorderWidth(1), s.BorderColor(colorSeparator)))
			}
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(pad(0, 20, 20, 20), gap(14)).Children(func() {
				ui.Show(func() bool { return sw.section.Get() == 0 }, sw.generalCards, func() {})
				ui.Show(func() bool { return sw.section.Get() == 1 }, func() { sw.ai.section() }, func() {})
				ui.Show(func() bool { return sw.section.Get() == 2 }, sw.updatesCards, func() {})
				ui.Show(func() bool { return sw.section.Get() == 3 }, sw.aboutCards, func() {})
			})
		})
	})
	sw.loadAI()
}

// generalCards is appearance and language.
func (sw *settingsWindow) generalCards() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(bridge.Tr("settings.appearance")).Style(settingsTitle)
		seg := ui.Segmented(sw.themeIdx,
			bridge.Tr("settings.theme.light"), bridge.Tr("settings.theme.dark"), bridge.Tr("settings.theme.system"))
		seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
		for i := 0; i < 3; i++ {
			seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
				s.BorderWidth(1), s.BorderColor(colorSeparator)))
		}
		seg.OnChange(func() {
			pref := themePrefOf(sw.themeIdx.Peek())
			if err := sw.app.deps.Settings.SetTheme(context.Background(), pref); err != nil {
				log.Printf("settings: set theme: %v", err)
			}
		})
	})
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(bridge.Tr("settings.language")).Style(settingsTitle)
		seg := ui.Segmented(sw.localeIdx, "English", "中文（简体）")
		seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
		for i := 0; i < 2; i++ {
			seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
				s.BorderWidth(1), s.BorderColor(colorSeparator)))
		}
		seg.OnChange(func() {
			locale := "en-US"
			if sw.localeIdx.Peek() == 1 {
				locale = "zh-CN"
			}
			if err := sw.app.deps.Settings.SetLocale(context.Background(), locale); err != nil {
				log.Printf("settings: set locale: %v", err)
				return
			}
			sw.status.Set(bridge.Tr("settings.languageHint"))
		})
		ui.Text(func() string { return sw.status.Get() }).Style(settingsHint)
	})
}

// updatesCards checks for updates.
func (sw *settingsWindow) updatesCards() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(bridge.Tr("settings.updates")).Style(settingsTitle)
		ui.Text(bridge.Tr("settings.updatesHint")).Style(settingsHint)
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Button(bridge.Tr("settings.checkUpdates")).OnClick(func() {
				if sw.app.updatesReady {
					updater.CheckForUpdates()
				}
			})
			if sw.app.updatesReady {
				if v := updater.AvailableVersion(); v != "" {
					ui.Text(v).Style(settingsHint)
				}
			}
		})
		if sw.app.updatesReady {
			auto := ui.NewSignal(updater.AutomaticChecks())
			ui.Watch(auto.Get, func(on, _ bool) { updater.SetAutomaticChecks(on) })
			ui.Checkbox(auto, bridge.Tr("settings.automaticChecks")).Style(fs(12))
			ui.Text(bridge.Tr("settings.automaticChecksHint")).Style(settingsHint)
		}
	})
}

// aboutCards is the version and the repository link.
func (sw *settingsWindow) aboutCards() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(bridge.Tr("settings.about")).Style(settingsTitle)
		version := mygo.App.Version()
		if version == "" {
			version = "dev"
		}
		ui.Text("catdb " + version).Style(settingsHint)
		ui.Box().Style(s.Direction(s.Horizontal), s.Align(s.Center), gap(4)).
			Role(ui.RoleButton).Focusable().Label("GitHub").OnClick(func() {
			if err := bridge.OpenURL(repoURL); err != nil {
				log.Printf("settings: open repo: %v", err)
			}
		}).Children(func() {
			ui.Icon(icons.github).Style(s.Width(14), s.Height(14))
			ui.Text("GitHub").Style(fs(11), s.TextColor(colorAccent))
		})
	})
}
