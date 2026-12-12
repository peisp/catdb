package nativeapp

import (
	"context"
	"log"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

var (
	settingsRoot  = s.Of(s.Width(s.Fill), widgets.Pad(20), widgets.Gap(18), s.Background(widgets.ColorContent))
	settingsTitle = s.Of(widgets.Fs(13), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
	settingsHint  = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.LineHeight(1.35))
	settingsCard  = s.Of(widgets.Gap(10), widgets.Pad(14), s.Radius(8), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator),
		s.Background(widgets.ColorChrome))
)

// settingsWindow is the native preferences window: appearance, language,
// updates and about.
type settingsWindow struct {
	app *core.App
	win *mygo.Window
	ctx *ui.Context

	themeIdx  *ui.Signal[int]
	localeIdx *ui.Signal[int]
	section   *ui.Signal[int]
	status    *ui.Signal[string]
	ai        *settingsAI
}

func newSettingsWindow(a *core.App) *settingsWindow {
	sw := &settingsWindow{
		app:       a,
		themeIdx:  ui.NewSignal(themeIndex(string(mygo.Theme.Source()))),
		localeIdx: ui.NewSignal(localeIndex(bridge.CurrentLocale())),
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
	if strings.HasPrefix(locale, "zh") {
		return 1
	}
	return 0
}

// openSettingsAt opens the settings window on a section: 0 General,
// 1 AI, 2 Updates, 3 About.
func openSettingsAt(a *core.App, section int) {
	openSettings(a)
	if a.Settings != nil {
		a.Settings.Reopen(section)
	}
}

func openSettings(a *core.App) {
	if a.Settings != nil {
		a.Settings.Focus()
		return
	}
	sw := newSettingsWindow(a)
	a.Settings = sw
	sw.open()
}

// Focus brings the open window to the front.
func (sw *settingsWindow) Focus() {
	sw.win.Show()
	sw.win.Focus()
}

// Reopen shows the window again, on a section.
func (sw *settingsWindow) Reopen(section int) {
	sw.section.Set(section)
	sw.Focus()
}

func (sw *settingsWindow) open() {
	sw.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     locales.SettingsTitle(),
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
		if sw.app.Settings == sw {
			sw.app.Settings = nil
		}
	})
}

func (sw *settingsWindow) view() {
	c := ui.Current()
	sw.ctx = c
	c.Root().Style(s.Background(widgets.ColorContent))

	ui.Column().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(widgets.Pad(16, 20, 8, 20), widgets.Gap(12)).Children(func() {
			ui.Text(locales.SettingsTitle()).Style(widgets.Fs(18), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Tabs(sw.section,
				locales.SettingsTabGeneral(), "AI",
				locales.SettingsTabUpdates(), locales.SettingsTabAbout()).Style(widgets.TabRow)
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(widgets.Pad(0, 20, 20, 20), widgets.Gap(14)).Children(func() {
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
		ui.Text(locales.SettingsAppearance()).Style(settingsTitle)
		ui.Tabs(sw.themeIdx,
			locales.SettingsThemeLight(), locales.SettingsThemeDark(), locales.SettingsThemeSystem()).
			Style(widgets.TabRow).
			OnChange(func() {
				pref := themePrefOf(sw.themeIdx.Peek())
				if err := sw.app.Deps.Settings.SetTheme(context.Background(), pref); err != nil {
					log.Printf("settings: set theme: %v", err)
				}
			})
	})
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.SettingsLanguage()).Style(settingsTitle)
		ui.Tabs(sw.localeIdx, "English", "中文（简体）").
			Style(widgets.TabRow).
			OnChange(func() {
				locale := "en-US"
				if sw.localeIdx.Peek() == 1 {
					locale = "zh-CN"
				}
				if err := sw.app.Deps.Settings.SetLocale(context.Background(), locale); err != nil {
					log.Printf("settings: set locale: %v", err)
					return
				}
				sw.status.Set(locales.SettingsLanguageHint())
			})
		ui.Text(func() string { return sw.status.Get() }).Style(settingsHint)
	})
}

// updatesCards checks for updates.
func (sw *settingsWindow) updatesCards() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.SettingsUpdates()).Style(settingsTitle)
		ui.Text(locales.SettingsUpdatesHint()).Style(settingsHint)
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button(locales.SettingsCheckUpdates()).OnClick(func() {
				if sw.app.UpdatesReady {
					updater.CheckForUpdates()
				}
			})
			if sw.app.UpdatesReady {
				if v := updater.AvailableVersion(); v != "" {
					ui.Text(v).Style(settingsHint)
				}
			}
		})
		if sw.app.UpdatesReady {
			auto := ui.NewSignal(updater.AutomaticChecks())
			ui.Watch(auto.Get, func(on, _ bool) { updater.SetAutomaticChecks(on) })
			ui.Checkbox(auto, locales.SettingsAutomaticChecks()).Style(widgets.Fs(12))
			ui.Text(locales.SettingsAutomaticChecksHint()).Style(settingsHint)
		}
	})
}

// aboutCards is the version and the repository link.
func (sw *settingsWindow) aboutCards() {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Text(locales.SettingsAbout()).Style(settingsTitle)
		version := mygo.App.Version()
		if version == "" {
			version = "dev"
		}
		ui.Text("catdb " + version).Style(settingsHint)
		ui.Box().Style(s.Direction(s.Horizontal), s.Align(s.Center), widgets.Gap(4)).
			Role(ui.RoleButton).Focusable().Label("GitHub").OnClick(func() {
			if err := bridge.OpenURL(repoURL); err != nil {
				log.Printf("settings: open repo: %v", err)
			}
		}).Children(func() {
			ui.Icon(widgets.Icons.Github).Style(s.Width(14), s.Height(14))
			ui.Text("GitHub").Style(widgets.Fs(11), s.TextColor(widgets.ColorAccent))
		})
	})
}
