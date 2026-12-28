package settings

import (
	"context"
	"log"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
	"catdb/resources"
)

var (
	settingsPane  = s.LightDark(widgets.ColorChrome, widgets.ColorContent)
	settingsRoot  = s.Of(s.Width(s.Fill), widgets.Pad(0, 22, 22), widgets.Gap(16))
	SettingsTitle = s.Of(widgets.Fs(13), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
	settingsHint  = s.Of(widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.LineHeight(1.3))
	settingsCard  = s.Of(widgets.Gap(10), widgets.Pad(14), s.Radius(11), s.NoShrink(true),
		s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator.Alpha(.7)),
		s.Background(s.LightDark(widgets.ColorContent, widgets.ColorChrome)))
)

// A group has inset separators between rows, including rows shown conditionally.
func settingsGroup(content func()) {
	ui.Column().Style(settingsCard).Children(func() {
		ui.Column().Style(widgets.Gap(16)).Dividers(s.Rule{Width: 1, Color: widgets.ColorSeparator.Alpha(.65)}).Children(content)
	})
}

func settingRow(label, hint string, control func()) {
	ui.Row().Style(s.Align(s.Center), widgets.Gap(12), s.MinHeight(24)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), widgets.Gap(3)).Children(func() {
			ui.Text(label).Style(widgets.Fs(13), s.TextColor(widgets.ColorTextPrimary))
			if hint != "" {
				ui.Text(hint).Style(settingsHint)
			}
		})
		control()
	})
}

// SettingsWindow owns form state across navigation and locale changes.
type SettingsWindow struct {
	app *core.App
	win *mygo.Window
	ctx *ui.Context

	themeIdx   *ui.Signal[int]
	localeIdx  *ui.Signal[int]
	channelIdx *ui.Signal[int]
	section    *ui.Signal[string]
	status     *ui.Signal[string]
	Ai         *settingsAI
}

func NewSettingsWindow(a *core.App) *SettingsWindow {
	channelIdx := 0
	if channel, err := a.Deps.Settings.GetUpdateChannel(context.Background()); err == nil && channel == bridge.UpdateChannelBeta {
		channelIdx = 1
	}
	locale, _ := a.Deps.Settings.GetLocale(context.Background())
	sw := &SettingsWindow{
		app:        a,
		themeIdx:   ui.NewSignal(themeIndex(string(mygo.Theme.Source()))),
		localeIdx:  ui.NewSignal(localeIndex(locale)),
		channelIdx: ui.NewSignal(channelIdx),
		section:    ui.NewSignal("general"),
		status:     ui.NewSignal(""),
	}
	sw.Ai = newSettingsAI(a, sw)
	return sw
}

// post runs fn on the settings window's UI thread.
func (sw *SettingsWindow) post(fn func()) {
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
	if locale == "" {
		return 2
	}
	if strings.HasPrefix(locale, "zh") {
		return 1
	}
	return 0
}

// OpenSettingsAt opens the settings window on a section: 0 General,
// 1 AI, 2 Updates, 3 About.
func OpenSettingsAt(a *core.App, section int) {
	OpenSettings(a)
	if a.Settings != nil {
		a.Settings.Reopen(section)
	}
}

func OpenSettings(a *core.App) {
	if a.Settings != nil {
		a.Settings.Focus()
		return
	}
	sw := NewSettingsWindow(a)
	a.Settings = sw
	sw.open()
}

// Focus brings the open window to the front.
func (sw *SettingsWindow) Focus() {
	sw.win.Show()
	sw.win.Focus()
}

// Reopen shows the window again, on a section.
func (sw *SettingsWindow) Reopen(section int) {
	if section >= 0 && section < 4 {
		sw.section.Set([]string{"general", "providers", "updates", "about"}[section])
	}
	sw.Focus()
}

func (sw *SettingsWindow) open() {
	vibrancy := mygo.VibrancyNone
	if runtime.GOOS == "darwin" {
		vibrancy = mygo.VibrancySidebar
	}
	sw.win = mygo.NewWindow(mygo.WindowOptions{
		Vibrancy:  vibrancy,
		Title:     locales.SettingsTitle(),
		Width:     780,
		Height:    640,
		MinWidth:  680,
		MinHeight: 460,
		// Independent of the main window: as a MyGo child window it would
		// be ordered above the main window again whenever that one came in
		// front, so a click on the main window could not bring it forward.
		StateKey: "settings-window",
		Content:  ui.View(sw.View),
	})
	// An empty WindowOptions.Title defaults to the app name.
	sw.win.SetTitle("")
	sw.win.OnClosed(func() {
		if sw.Ai.cancelAudit != nil {
			sw.Ai.cancelAudit()
		}
		if sw.Ai.cancelFetch != nil {
			sw.Ai.cancelFetch()
		}
		if sw.app.Settings == sw {
			sw.app.Settings = nil
		}
	})
}

// View builds the native navigation and a separate scroll area for each page.
func (sw *SettingsWindow) View() {
	c := ui.Current()
	if sw.ctx == nil {
		sw.ctx = c
	}
	vibrant := c.Vibrancy()
	c.Root().Style(s.Background(s.LightDark(widgets.ColorHoverFill, widgets.ColorSidebar)), s.When(vibrant.Get, s.Background(s.Transparent)))
	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		if sw.win != nil {
			sw.win.Close()
		}
	})
	type pageItem struct {
		id   string
		icon *ui.SVG
		name string
	}
	pages := []pageItem{
		{"general", widgets.Icons.Settings, locales.SettingsTabGeneral()},
		{"updates", widgets.Icons.Refresh, locales.SettingsTabUpdates()},
		{"about", widgets.Icons.Github, locales.SettingsTabAbout()},
		{"providers", widgets.Icons.Agent, locales.SettingsAiProviders()},
		{"limits", widgets.Icons.Lock, locales.SettingsAiLimits()},
		{"pricing", widgets.Icons.TableProperties, locales.AgentSettingsPricingTitle()},
		{"audit", widgets.Icons.History, locales.AgentSettingsAuditTitle()},
	}
	items := func(group []pageItem) {
		for _, p := range group {
			ui.SidebarItem(p.id, p.icon, p.name).Style(widgets.Pad(8, 9))
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Sidebar(sw.section, func() {
			items(pages[:3])
			ui.SidebarSection(locales.AgentTitle(), nil, func() { items(pages[3:]) })
		}).Style(s.Width(180), s.Height(s.Fill), widgets.Pad(14, 10), s.Background(s.Transparent),
			s.BorderWidth(0, 0, 0, 1), s.BorderColor(widgets.ColorSeparator.Alpha(.65)))
		ui.DynamicOn(sw.section.Get, func(page string) {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(settingsPane)).Children(func() {
				ui.Row().Style(s.Align(s.Center), widgets.Pad(14, 22), s.NoShrink(true)).Children(func() {
					for _, p := range pages {
						if p.id == page {
							ui.Text(p.name).Style(widgets.Fs(18), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary), s.Grow(1), s.LineHeight(1.55))
							break
						}
					}
					switch page {
					case "limits":
						sw.Ai.saveButton(sw.Ai.SaveLimits)
					case "pricing":
						sw.Ai.saveButton(sw.Ai.SavePricing)
					}
				})
				scroll := ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
				c.Post(func() { scroll.ScrollTo(0, 0) })
				scroll.Children(func() {
					ui.Column().Style(settingsRoot).Children(func() {
						switch page {
						case "general":
							sw.generalCards()
						case "updates":
							sw.updatesCards()
						case "about":
							sw.aboutCards()
						default:
							sw.Ai.section(page)
						}
					})
				})
				var status *ui.Signal[string]
				switch page {
				case "providers":
					status = sw.Ai.status
				case "pricing":
					status = sw.Ai.priceStatus
				case "limits":
					status = sw.Ai.runtimeStatus
				case "audit":
					status = sw.Ai.auditStatus
				default:
					status = sw.status
				}
				ui.Show(func() bool { return status.Get() != "" }, func() {
					ui.Text(status).Style(settingsHint, widgets.Pad(10, 20), s.NoShrink(true), s.MaxLines(3),
						s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator)).Selectable()
				}, func() {})
			})
		})
	})
}

func (sw *SettingsWindow) generalCards() {
	settingsGroup(func() {
		settingRow(locales.SettingsAppearance(), "", sw.appearance)
		settingRow(locales.SettingsLanguage(), "", func() {
			ui.Segmented(sw.localeIdx, locales.SettingsEnglish(), locales.SettingsChinese(), locales.SettingsLanguageSystem()).
				Label(locales.SettingsLanguage()).OnChange(func() {
				locale := []string{"en-US", "zh-CN", ""}[sw.localeIdx.Peek()]
				if err := sw.app.Deps.Settings.SetLocale(context.Background(), locale); err != nil {
					previous, _ := sw.app.Deps.Settings.GetLocale(context.Background())
					sw.localeIdx.Set(localeIndex(previous))
					sw.status.Set(locales.CommonSaveFailed(err.Error()))
					return
				}
				sw.status.Set("")
			})
		})
	})
}

// Keep the segmented control's keyboard navigation and radio semantics.
func (sw *SettingsWindow) appearance() {
	parts := ui.SegmentedBase(sw.themeIdx)
	parts.Group.Label(locales.SettingsAppearance()).Style(s.Direction(s.Horizontal), widgets.Gap(10)).
		OnChange(func() {
			sw.status.Set("")
			pref := themePrefOf(sw.themeIdx.Peek())
			if err := sw.app.Deps.Settings.SetTheme(context.Background(), pref); err != nil {
				sw.themeIdx.Set(themeIndex(string(mygo.Theme.Source())))
				sw.status.Set(locales.CommonSaveFailed(err.Error()))
			}
		}).Children(func() {
		for i, label := range []string{locales.SettingsThemeLight(), locales.SettingsThemeDark(), locales.SettingsThemeSystem()} {
			parts.Segment().Label(label).Style(s.Direction(s.Vertical), s.Align(s.Center), widgets.Gap(4), s.Radius(8), s.Hover(s.Background(widgets.ColorHoverFill))).Children(func() {
				ui.Box().Style(widgets.Pad(2), s.BorderWidth(2), s.Radius(9), s.BorderColor(s.Transparent),
					s.When(func() bool { return sw.themeIdx.Get() == i }, s.BorderColor(widgets.ColorAccent))).Children(func() {
					themePreview(i)
				})
				ui.Text(label).Style(widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary))
			})
		}
	})
}

// Draw a miniature window using the two MyGo palettes. System shows both.
func themePreview(index int) {
	left, right := ui.LightTheme(), ui.DarkTheme()
	switch index {
	case 0:
		right = left
	case 1:
		left = right
	}
	ui.Row().Style(s.Width(74), s.Height(46), s.Radius(5), widgets.Pad(7, 8, 0),
		s.Background(widgets.ColorAccent.Alpha(.68))).Children(func() {
		ui.Column().Style(s.Width(20), widgets.Pad(6, 3), widgets.Gap(4), s.Background(left.SurfaceHover), s.Radius(4, 0, 0, 0)).Children(func() {
			for i := range 3 {
				color := left.TextMuted.Alpha(.4)
				if i == 0 {
					color = widgets.ColorAccent
				}
				ui.Box().Style(s.Height(4), s.Radius(2), s.Background(color))
			}
		})
		ui.Column().Style(s.Grow(1), widgets.Pad(7, 5), widgets.Gap(5), s.Background(right.Background), s.Radius(0, 4, 0, 0)).Children(func() {
			for _, width := range []float32{17, 28, 22} {
				ui.Box().Style(s.Width(width), s.Height(3), s.Radius(2), s.Background(right.TextMuted.Alpha(.52)))
			}
		})
	})
}

func (sw *SettingsWindow) updatesCards() {
	settingsGroup(func() {
		version := appVersion()
		if sw.app.UpdatesReady {
			if v := sw.app.UpdateVersion.Peek(); v != "" {
				version += " → " + v
			}
		}
		settingRow(version, locales.SettingsUpdatesHint(), func() {
			ui.Button(locales.SettingsCheckUpdates()).Disabled(!sw.app.UpdatesReady).OnClick(func() {
				if sw.app.UpdatesReady {
					bridge.CheckForUpdates(sw.win, sw.app.UpdateVersion.Set)
				}
			})
		})
		if !sw.app.UpdatesReady {
			return
		}
		auto := ui.NewSignal(updater.AutomaticChecks())
		ui.Watch(auto.Get, func(on, _ bool) { bridge.SetAutomaticUpdateChecks(on, sw.app.UpdateVersion.Set) })
		settingRow(locales.SettingsAutomaticChecks(), locales.SettingsAutomaticChecksHint(), func() {
			ui.Switch(auto, "").Label(locales.SettingsAutomaticChecks())
		})
		settingRow(locales.SettingsUpdateChannel(), locales.SettingsUpdateChannelHint(), func() {
			ui.Segmented(sw.channelIdx, locales.SettingsUpdateChannelStable(), locales.SettingsUpdateChannelBeta()).
				Label(locales.SettingsUpdateChannel()).OnChange(func() {
				sw.status.Set("")
				channel := bridge.UpdateChannelStable
				if sw.channelIdx.Peek() == 1 {
					channel = bridge.UpdateChannelBeta
				}
				if err := sw.app.Deps.Settings.SetUpdateChannel(context.Background(), channel); err != nil {
					sw.channelIdx.Set(1 - sw.channelIdx.Peek())
					sw.status.Set(locales.CommonSaveFailed(err.Error()))
					return
				}
				bridge.CheckForUpdates(sw.win, sw.app.UpdateVersion.Set)
			})
		})
	})
}

func appVersion() string {
	version := mygo.App.Version()
	if version == "" {
		version = "dev"
	}
	return "catdb " + version
}

func (sw *SettingsWindow) aboutCards() {
	ui.Row().Style(settingsCard, s.Align(s.Center)).Children(func() {
		ui.Image(resources.AppLogo()).Style(s.Width(48), s.Height(48))
		ui.Text(appVersion()).Style(SettingsTitle, s.Grow(1))
		ui.Button("GitHub").OnClick(func() {
			if err := bridge.OpenURL(core.RepoURL); err != nil {
				log.Printf("settings: open repo: %v", err)
			}
		})
	})
}
