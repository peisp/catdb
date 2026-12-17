package nativeapp

import (
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/nativeapp/agent"
	"catdb/internal/nativeapp/conneditor"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/datatools"
	"catdb/internal/nativeapp/query"
	"catdb/internal/nativeapp/settings"
	sidepane "catdb/internal/nativeapp/sidebar"
	"catdb/internal/nativeapp/widgets"
	wspace "catdb/internal/nativeapp/workspace"
	"catdb/locales"
)

var (
	rootBox    = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	rootColumn = s.Of(s.Direction(s.Vertical), s.Width(s.Fill), s.Height(s.Fill))
	rootRow    = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))

	// Main pane. It takes what the sidebar leaves, as a row's growing child.
	mainColumn = s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Direction(s.Vertical),
		s.Background(widgets.ColorContent))
	toolbarStyle = s.Of(s.NoShrink(true), s.Align(s.Center), widgets.Gap(2), s.Background(widgets.ColorChrome),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	toolbarBtn = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(24), widgets.Pad(0, 10), s.Radius(6), widgets.Gap(5),
		s.Background(s.Transparent), s.Hover(s.Background(widgets.ColorHoverFill)), s.Pressed(s.Background(widgets.ColorPressedFill)),
		s.Disabled(s.Opacity(0.4)), widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary))
	toolbarIcon  = s.Of(s.Width(14), s.Height(14))
	toolbarSpace = s.Grow(1)

	welcomeBox  = s.Of(s.Grow(1), widgets.Pad(16, 20), widgets.Gap(10), s.MaxWidth(520), s.Align(s.Start))
	detailTitle = s.Of(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))

	statusBarStyle = s.Of(s.Height(core.StatusHeight), s.NoShrink(true), widgets.Pad(0, 18), widgets.Gap(8), s.Align(s.Center),
		s.Background(widgets.ColorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator))
	statusText = s.Of(widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
	statusMono = s.Of(widgets.Fs(12), s.Font("monospace"), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
)

// toolbarHeight is the shell toolbar's height: macOS merges it with the title
// bar under the traffic lights, while Windows and Linux show a compact toolbar
// above the sidebar.
func toolbarHeight(mac bool) int {
	if mac {
		return core.ToolbarHeight
	}
	return core.ToolbarHeightCompact
}

// view makes the window's interface once, as the window opens.
func view(a *core.App) { viewFor(a, runtime.GOOS == "darwin") }

// viewFor makes the window's interface for a platform's shell layout: macOS
// runs the sidebar the full height beside the main pane's toolbar, while
// Windows and Linux put the toolbar across the window above the sidebar.
func viewFor(a *core.App, mac bool) {
	c := ui.Current()
	a.Ctx = c

	vibrant := c.Vibrancy()
	bar := c.TitleBar()
	active := c.WindowActive()

	// Over the material the root draws no background; elsewhere it is the
	// content surface.
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent)
		}
		return s.Background(widgets.ColorContent)
	}))

	// closed is how far the sidebar has closed, from 0 to its width: the
	// pane shrinks by it as the sidebar hides, and the toolbar follows the
	// pane's edge, so that both move as one.
	closed := ui.AnimateTo(func() float32 {
		if a.Collapsed.Get() {
			return a.SidebarWidth.Get()
		}
		return 0
	}, sidepane.SidebarMotion)

	ui.Box().Style(rootBox).Children(func() {
		if mac {
			ui.Row().Style(rootRow).Children(func() {
				sidepane.SidebarPane(a, vibrant, active, closed, true)
				ui.Column().Style(mainColumn).Children(func() {
					toolbar(a, bar, closed, true)
					mainContent(a)
				})
			})
		} else {
			ui.Column().Style(rootColumn).Children(func() {
				toolbar(a, bar, closed, false)
				ui.Row().Style(rootRow).Children(func() {
					sidepane.SidebarPane(a, vibrant, active, closed, false)
					ui.Column().Style(mainColumn).Children(func() {
						mainContent(a)
					})
				})
			})
		}
	})
	dialogs(a)

	// Tabs the workspace does not preserve (table edits) feed the window's
	// close guard; query tabs come back dirty from the workspace snapshot.
	ui.Effect(func() { bridge.SetDirtyTabs(query.UnsavedTabCount(a)) })
	ui.Shortcut(ui.Cmd, ui.KeyS, func() { query.SaveActiveQuery(a) })
	ui.Shortcut(ui.Cmd, ui.KeyC, func() { wspace.CopyGridSelection(a) })
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() { query.RunQuery(a, core.ActiveTab(a), true) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyEnter, func() { query.RunQuery(a, core.ActiveTab(a), false) })
}

// mainContent is the workspace and the status bar, without the toolbar.
func mainContent(a *core.App) {
	ui.Show(func() bool { _, ok := a.M.Selected(); return ok && a.AgentOpen.Get() }, func() {
		ui.Split(a.AgentWidth,
			func() {
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
					wspace.Workspace(a)
				})
			},
			func() { agent.AgentPane(a) },
		).Second().Reset(380).
			Limits(ui.SplitLimits{SecondMin: 300, SecondMax: 620}).
			Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	}, func() {
		ui.Show(func() bool { _, ok := a.M.Selected(); return ok }, func() {
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
				wspace.Workspace(a)
			})
		}, func() {
			welcome(a)
		})
	})
	statusBar(a)
}

func toolbar(a *core.App, bar ui.Reader[ui.TitleBar], closed *ui.Animated, mac bool) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		left := float32(8)
		if mac {
			// With the sidebar closed the main pane reaches the window's
			// edge: clear the traffic lights as the sidebar moves away.
			left = max(8, bar.Get().Left+12-(a.SidebarWidth.Get()-closed.Get()))
		}
		// On Windows the window controls live in this band at the right edge.
		return s.Of(toolbarStyle, s.Height(toolbarHeight(mac)), s.PaddingLeft(left), s.PaddingRight(bar.Get().Right+8))
	})).DragWindow().Children(func() {
		sidepane.SidebarToggle(a)
		toolbarButton(a, widgets.Icons.Unplug, locales.ToolbarNewConnection(), func() {
			conneditor.Open(a, "", "")
		})
		toolbarButton(a, widgets.Icons.Transfer, locales.ToolbarDataTransfer(), func() { datatools.OpenDataTool(a, datatools.ToolTransfer) })
		toolbarButton(a, widgets.Icons.StructureSync, locales.ToolbarStructureSync(), func() { datatools.OpenDataTool(a, datatools.ToolStructureSync) })
		toolbarButton(a, widgets.Icons.DataSync, locales.ToolbarDataSync(), func() { datatools.OpenDataTool(a, datatools.ToolDataSync) })
		toolbarButton(a, widgets.Icons.NewQuery, locales.ToolbarNewQuery(), func() { query.NewQueryForSelected(a) }).Disabled(func() bool {
			_, ok := a.M.Selected()
			return !ok
		})
		ui.Box().Style(toolbarSpace)
		toolbarIconButton(a, widgets.Icons.Agent, locales.ToolbarAgent(), func() { agent.ToggleAgent(a) })
		toolbarIconButton(a, widgets.Icons.Settings, locales.ToolbarSettings(), func() { settings.OpenSettings(a) })
	})
}

func toolbarButton(a *core.App, icon *ui.SVG, label string, onClick func()) ui.Element {
	el := ui.Row().Style(toolbarBtn).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).OnClick(onClick)
	el.Children(func() {
		ui.Icon(icon).Style(toolbarIcon)
		ui.Text(label).Style(s.NoWrap(true))
	})
	return el
}

func toolbarIconButton(a *core.App, icon *ui.SVG, label string, onClick func()) {
	ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
		OnClick(onClick).Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16))
	})
}

func welcome(a *core.App) {
	hasConnections := func() bool { return len(a.M.Conns.Get()) > 0 }
	ui.Column().Style(welcomeBox).Children(func() {
		ui.Text("catdb").Style(detailTitle)
		ui.Text(func() string {
			if hasConnections() {
				return locales.WelcomeHintHasConnections()
			}
			return locales.WelcomeHintEmpty()
		}).Style(widgets.WelcomeHint)
		ui.PrimaryButton(locales.WelcomeNewConnection()).OnClick(func() {
			conneditor.Open(a, "", "")
		})
	})
}

func statusBar(a *core.App) {
	ui.Row().Style(statusBarStyle).Children(func() {
		ui.Text(func() string {
			if conn, ok := a.M.Selected(); ok {
				return conn.Name
			}
			return locales.StatusNoConnection()
		}).Style(statusMono)
		ui.Box().Style(widgets.StatusSep)
		ui.Text(func() string {
			if conn, ok := a.M.Selected(); ok && a.M.Live.Has(conn.ID) {
				return locales.StatusConnected()
			}
			if _, ok := a.M.Selected(); ok {
				if a.M.Connecting.Get() {
					return locales.DetailConnecting()
				}
				return locales.StatusDisconnected()
			}
			return "—"
		}).Style(statusText)

		ui.Show(func() bool {
			info := a.M.Server.Get()
			return info != nil && info.Version != ""
		}, func() {
			ui.Box().Style(widgets.StatusSep)
			ui.Text(func() string {
				if info := a.M.Server.Get(); info != nil {
					return info.Version
				}
				return ""
			}).Style(statusMono)
			ui.Show(func() bool {
				info := a.M.Server.Get()
				return info != nil && info.User != ""
			}, func() {
				ui.Box().Style(widgets.StatusSep)
				ui.Text(func() string {
					if info := a.M.Server.Get(); info != nil {
						return info.User
					}
					return ""
				}).Style(statusMono)
			}, func() {})
		}, func() {})

		ui.Box().Style(s.Grow(1))
		themeButton(a)
		ui.Box().Style(widgets.StatusSep)
		ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
			Label(locales.StatusViewRepo()).Tooltip(locales.StatusViewRepo()).
			OnClick(func() {
				if err := bridge.OpenURL(core.RepoURL); err != nil {
					bridge.Logf("nativeapp: open repository: %v", err)
				}
			}).Children(func() { ui.Icon(widgets.Icons.Github).Style(s.Width(13), s.Height(13)) })
		ui.Box().Style(widgets.StatusSep)
		ui.Box().Role(ui.RoleButton).Focusable().
			Style(statusMono, s.Radius(4), widgets.Pad(0, 6), s.Hover(s.Background(widgets.ColorHoverFill))).
			Label(locales.StatusCheckUpdates()).Tooltip(func() string {
			if v := a.UpdateVersion.Get(); v != "" {
				return locales.StatusUpdateAvailable(v)
			}
			return locales.StatusCheckUpdates()
		}).OnClick(func() { checkUpdates(a) }).Children(func() {
			ui.Show(func() bool { return a.UpdateVersion.Get() != "" }, func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(widgets.ColorAccent))
			}, func() {})
			ui.Text(versionLabel()).Style(statusMono)
		})
	})
}

// versionLabel is the build version MyGo packaged, without the "dev" suffix.
func versionLabel() string {
	v := mygo.App.Version()
	if v == "" {
		return "catdb"
	}
	return "catdb v" + v
}

func themeButton(a *core.App) {
	label := func() string {
		switch a.ThemePref.Get() {
		case bridge.ThemeLight:
			return locales.StatusThemeLight()
		case bridge.ThemeDark:
			return locales.StatusThemeDark()
		default:
			mode := locales.StatusThemeLight()
			if a.Ctx != nil && a.Ctx.Theme().Dark {
				mode = locales.StatusThemeDark()
			}
			return locales.StatusThemeSystemWith(mode)
		}
	}
	ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
		OnClick(func() { cycleTheme(a) }).Children(func() {
		ui.Icon(func() *ui.SVG {
			switch a.ThemePref.Get() {
			case bridge.ThemeLight:
				return widgets.Icons.Sun
			case bridge.ThemeDark:
				return widgets.Icons.Moon
			default:
				return widgets.Icons.Monitor
			}
		}).Style(s.Width(13), s.Height(13))
	})
}
