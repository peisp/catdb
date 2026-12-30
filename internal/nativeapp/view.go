package nativeapp

import (
	"math"
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/nativeapp/agent"
	"catdb/internal/nativeapp/backup"
	"catdb/internal/nativeapp/conneditor"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/datatools"
	"catdb/internal/nativeapp/query"
	"catdb/internal/nativeapp/settings"
	sidepane "catdb/internal/nativeapp/sidebar"
	"catdb/internal/nativeapp/widgets"
	wspace "catdb/internal/nativeapp/workspace"
	"catdb/locales"
	"catdb/resources"
)

var (
	rootBox = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	rootRow = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))

	// Main pane. It takes what the sidebar leaves, as a row's growing child;
	// the view gives it the toolbar's content width as its minimum.
	mainColumn = s.Of(s.Grow(1), s.MinHeight(0), s.Height(s.Fill), s.Direction(s.Vertical),
		s.Background(widgets.ColorContent))
	toolbarStyle = s.Of(s.Height(core.ToolbarHeight), s.NoShrink(true), s.Align(s.Center), widgets.Gap(2), s.Background(widgets.ColorChrome),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	toolbarBtn   = s.Of(widgets.ButtonStyle, s.Height(28), widgets.Pad(0, 8))
	toolbarIcon  = s.Of(s.Width(14), s.Height(14))
	toolbarSpace = s.Grow(1)

	welcomeBox  = s.Of(s.Grow(1), s.MinWidth(0), widgets.Pad(20), widgets.Gap(12), s.Align(s.Center), s.Justify(s.Center))
	detailTitle = s.Of(widgets.Fs(22), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))

	statusBarStyle = s.Of(s.Height(core.StatusHeight), s.NoShrink(true), widgets.Pad(0, 10), widgets.Gap(8), s.Align(s.Center),
		s.Background(widgets.ColorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator))
	statusText = widgets.ViewStatus
	statusMono = s.Of(widgets.ViewStatus, s.Font("monospace"), s.SingleLine(true), s.MinWidth(0))
)

// view makes the window's interface once, as the window opens.
func view(a *core.App) { viewFor(a, runtime.GOOS == "darwin") }

// viewFor makes the window's interface for a platform, whose only difference
// in the shell is the room the sidebar leaves above its connections.
func viewFor(a *core.App, mac bool) {
	c := ui.Current()
	a.Ctx.Store(c)
	// A language change mounts the replacement before closing the old view.
	ui.OnCleanup(func() { a.Ctx.CompareAndSwap(c, nil) })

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
		ui.Row().Style(rootRow).Children(func() {
			sidepane.SidebarPane(a, vibrant, active, closed, mac)
			ui.Column().Style(mainColumn, s.MinWidth(func() float32 {
				return toolbarContentWidth(c, bar.Get(), a.SidebarWidth.Get(), closed.Get())
			})).Children(func() {
				toolbar(a, bar, closed)
				mainContent(a)
			})
		})
	})
	dialogs(a)
	// Keeping the main pane wide enough also clamps the sidebar, so it
	// runs in a Watch's apply, where a signal write belongs.
	ui.WatchFunc(func() struct{} {
		c.Size().Get()
		a.Collapsed.Get()
		a.SidebarWidth.Get()
		bar.Get()
		if a.Win != nil {
			c.Zoom()
		}
		return struct{}{}
	}, func(struct{}, struct{}) {
		keepMainPaneWidth(a, bar, closed)
	}, nil)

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
	ui.Show(a.AgentOpen.Get, func() {
		ui.Split(a.AgentWidth,
			func() {
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
					ui.Show(func() bool { _, ok := a.M.Selected(); return ok }, func() { wspace.Workspace(a) }, func() { welcome(a) })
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

func toolbar(a *core.App, bar ui.Reader[ui.TitleBar], closed *ui.Animated) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		left, right := toolbarInsets(bar.Get(), a.SidebarWidth.Get(), closed.Get())
		return s.Of(toolbarStyle, s.PaddingLeft(left), s.PaddingRight(right))
	})).Role(ui.RoleToolbar).FocusGroup(ui.Horizontal).DragWindow().Children(func() {
		sidepane.SidebarToggle(a)
		toolbarButton(a, widgets.Icons.Unplug, locales.ToolbarNewConnection(), func() {
			conneditor.Open(a, "", "")
		}).Tooltip(locales.ToolbarNewConnection() + "  " + ui.ShortcutText(ui.Cmd, ui.KeyN))
		toolbarButton(a, widgets.Icons.NewQuery, locales.ToolbarNewQuery(), func() { query.NewQueryForSelected(a) }).Disabled(func() bool {
			_, ok := a.M.Selected()
			return !ok
		}).Tooltip(locales.ToolbarNewQuery() + "  " + ui.ShortcutText(ui.Cmd, ui.KeyT))
		ui.Box().Style(widgets.StatusSep)
		// Collapse the three data tools together on narrow windows. Keep the
		// backup label visible and the native tooltips on every icon.
		c := ui.Current()
		dataTools := func(button func(*core.App, *ui.SVG, string, func()) ui.Element) {
			button(a, widgets.Icons.Transfer, locales.ToolbarDataTransfer(), func() { datatools.OpenDataTool(a, datatools.ToolTransfer) })
			button(a, widgets.Icons.StructureSync, locales.ToolbarStructureSync(), func() { datatools.OpenDataTool(a, datatools.ToolStructureSync) })
			button(a, widgets.Icons.DataSync, locales.ToolbarDataSync(), func() { datatools.OpenDataTool(a, datatools.ToolDataSync) })
		}
		ui.Show(func() bool {
			sidebar, offset := a.SidebarWidth.Get(), closed.Get()
			return c.Size().Get().Width-sidebar+offset >= toolbarWidth(c, bar.Get(), sidebar, offset, true)
		}, func() { dataTools(toolbarButton) }, func() { dataTools(toolbarIconButton) })
		toolbarButton(a, widgets.Icons.Backup, locales.BackupTitle(), func() { backup.Open(a) }).Disabled(func() bool { return a.Deps.Backups == nil })
		ui.Box().Style(toolbarSpace)
		toolbarIconButton(a, widgets.Icons.Agent, locales.ToolbarAgent(), func() { agent.ToggleAgent(a) }).Expanded(a.AgentOpen).Style(s.When(a.AgentOpen.Get, widgets.ActiveTool))
		toolbarIconButton(a, widgets.Icons.Settings, locales.ToolbarSettings(), func() { settings.OpenSettings(a) }).Tooltip(locales.ToolbarSettings() + "  " + ui.ShortcutText(ui.Cmd, ui.KeyComma))
	})
}

// toolbarInsets is how far the toolbar's content sits from its edges. The
// left inset clears the window controls only when the main pane reaches the
// window's edge (the sidebar closed), as macOS's traffic lights; the right
// inset always clears the controls there, as Windows's three window buttons
// (minimize, maximize and close, measured in TitleBar.Right).
func toolbarInsets(bar ui.TitleBar, sidebar, closed float32) (left, right float32) {
	left = 8
	if l := bar.Left; l > 0 {
		left = max(8, l+12-(sidebar-closed))
	}
	return left, bar.Right + 8
}

// toolbarContentWidth is the width the toolbar's controls need, with their
// gaps and the room for the window controls. The main pane never narrows
// below it, so the toolbar keeps its content.
func toolbarContentWidth(c toolbarMeasure, bar ui.TitleBar, sidebar, closed float32) float32 {
	return toolbarWidth(c, bar, sidebar, closed, false)
}

func toolbarWidth(c toolbarMeasure, bar ui.TitleBar, sidebar, closed float32, expanded bool) float32 {
	labels := []string{locales.ToolbarNewConnection(), locales.ToolbarNewQuery(), locales.BackupTitle()}
	icons := 6 // sidebar, three data tools, agent and settings
	if expanded {
		labels = append(labels, locales.ToolbarDataTransfer(), locales.ToolbarStructureSync(), locales.ToolbarDataSync())
		icons -= 3
	}
	return ui.Untrack(func() float32 {
		theme := c.Theme()
		font := s.Of(s.FontSize(theme.Rem(12.0 / 13.0)))
		pad := theme.Space(8.0 / 4)
		btnGap := theme.Space(5.0 / 4)
		rowGap := theme.Space(2.0 / 4)
		// The separator and spacer also contribute to the gap count.
		w := float32(icons*24+1) + float32(len(labels)+icons+1)*rowGap
		for _, label := range labels {
			// The icon, the gap to the label, the label and the button's
			// horizontal padding.
			w += 14 + btnGap + c.ShapeText(label, font, 0).Width + 2*pad
		}
		left, right := toolbarInsets(bar, sidebar, closed)
		return w + left + right
	})
}

// toolbarMeasure is what measuring the toolbar needs from the window's
// context: its theme and text shaping.
type toolbarMeasure interface {
	Theme() *ui.Theme
	ShapeText(string, s.Attr, float32) *ui.TextLayout
}

// keepMainPaneWidth holds the window's minimum width at the sidebar plus
// the main pane's minimum: the main pane never narrows below the toolbar's
// content. The sidebar cannot be dragged past that bound either, and a
// window that is somehow smaller grows back to it.
func keepMainPaneWidth(a *core.App, bar ui.Reader[ui.TitleBar], closed *ui.Animated) {
	c := ui.Current()
	size := c.Size().Get()
	collapsed := a.Collapsed.Get()
	sidebar := a.SidebarWidth.Get()
	closedAtRest := float32(0)
	if collapsed {
		closedAtRest = sidebar
		sidebar = 0
	}
	mainMin := toolbarContentWidth(c, bar.Get(), a.SidebarWidth.Get(), closedAtRest)
	if !collapsed {
		if max := size.Width - mainMin; max >= core.SidebarMin && a.SidebarWidth.Peek() > max {
			a.SidebarWidth.Set(max)
			return
		}
	}
	need := mainMin + sidebar
	if w := a.Win; w != nil {
		// The window's own sizes are in window DIPs, which the content's
		// zoom scales.
		z := c.Zoom()
		w.SetMinimumSize(int(math.Ceil(float64(need*z))), core.MinHeight)
		if size.Width < need-0.5 {
			w.SetContentSize(int(math.Ceil(float64(need*z))), int(math.Ceil(float64(size.Height*z))))
		}
	}
}

func toolbarButton(a *core.App, icon *ui.SVG, label string, onClick func()) ui.Element {
	el := ui.Row().Style(toolbarBtn).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).OnClick(onClick)
	el.Children(func() {
		ui.Icon(icon).Style(toolbarIcon)
		ui.Text(label).Style(s.NoWrap(true))
	})
	return el
}

func toolbarIconButton(a *core.App, icon *ui.SVG, label string, onClick func()) ui.Element {
	return ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
		OnClick(onClick).Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16))
	})
}

func welcome(a *core.App) {
	hasConnections := func() bool { return len(a.M.Conns.Get()) > 0 }
	ui.Column().Style(welcomeBox).Children(func() {
		ui.Image(resources.AppLogo()).Style(s.Width(76), s.Height(76))
		ui.Text("catdb").Style(detailTitle)
		ui.Text(func() string {
			if hasConnections() {
				return locales.WelcomeHintHasConnections()
			}
			return locales.WelcomeHintEmpty()
		}).Style(widgets.WelcomeHint, s.MaxWidth(360), s.TextAlign(s.Center))
		ui.Row().Style(widgets.Gap(8), s.Wrap(true), s.Justify(s.Center), widgets.Pad(6, 0)).Children(func() {
			ui.Show(func() bool { return hasConnections() && a.Collapsed.Get() }, func() {
				ui.Button(locales.SidebarExpand()).OnClick(a.Actions.ToggleSidebar)
			})
			ui.PrimaryButton(locales.WelcomeNewConnection()).OnClick(func() {
				conneditor.Open(a, "", "")
			}).Tooltip(ui.ShortcutText(ui.Cmd, ui.KeyN))
		})
	})
}

// connectionSwitcher changes the workspace just like a single sidebar click.
// Profiles are keyed by ID so similarly named connections stay distinct.
func connectionSwitcher(a *core.App) {
	open := ui.NewSignal(false)
	available := func() bool { return len(a.M.Conns.Get()) > 0 }
	ui.Shortcut(ui.Cmd, ui.KeyK, func() {
		if available() {
			open.Set(!open.Peek())
		}
	})
	anchor := ui.Row().Style(widgets.ButtonStyle, widgets.Pad(0, 4), s.MinWidth(0), s.MaxWidth(s.Percent(30)),
		s.When(open.Get, widgets.ActiveTool)).Role(ui.RoleButton).Focusable().Expanded(open).
		Label(locales.StatusSwitchConnection()).Tooltip(locales.StatusSwitchConnection() + "  " + ui.ShortcutText(ui.Cmd, ui.KeyK)).
		Disabled(func() bool { return !available() }).OnClick(func() { open.Set(!open.Peek()) }).
		Children(func() {
			ui.Show(func() bool { return a.M.Sel.Get() != "" }, func() {
				ui.Box().Style(widgets.StatusDot, s.Background(func() s.Color {
					if a.M.Live.Has(a.M.Sel.Get()) {
						return widgets.ColorSuccess
					}
					return widgets.ColorTextTertiary
				}))
			})
			ui.Text(func() string {
				a.M.Conns.Get()
				if conn, ok := a.M.Selected(); ok {
					return conn.Name
				}
				return locales.StatusNoConnection()
			}).Style(statusMono).TooltipTruncated()
			ui.Show(available, func() { ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(11), s.Height(11), s.NoShrink(true)) })
		})
	ui.Popover(anchor, open, func(panel ui.Element) {
		labels := map[string]string{}
		var ids []string
		group := ""
		for _, r := range ui.Untrack(a.M.Rows) {
			if r.Kind == core.RowGroup {
				group = r.Label
				continue
			}
			conn := r.Conn
			ids = append(ids, conn.ID)
			labels[conn.ID] = conn.Name + " · " + conn.Driver + " · " + group
		}
		widgets.SearchChoices(panel, widgets.ChoiceList{
			Search: locales.StatusSearchConnections(), Empty: locales.CommonNoMatches(), Selected: a.M.Sel,
			Names: func() []string { return ids }, Display: func(id string) string { return labels[id] },
			Choose: func(id string) {
				open.Set(false)
				if _, ok := a.M.Lookup(id); ok && id != a.M.Sel.Peek() {
					a.Actions.SelectConn(id)
				}
			},
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 4})
}

func statusBar(a *core.App) {
	ui.Row().Style(statusBarStyle).Children(func() {
		connectionSwitcher(a)
		ui.Show(func() bool { return a.M.Sel.Get() != "" }, func() {
			ui.Text(func() string {
				if conn, ok := a.M.Selected(); ok && a.M.Live.Has(conn.ID) {
					return locales.StatusConnected()
				}
				if a.M.Connecting.Get() && a.M.ConnectingID.Get() == a.M.Sel.Get() {
					return locales.DetailConnecting()
				}
				return locales.StatusDisconnected()
			}).Style(statusText, s.NoShrink(true))
		})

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
			}).Style(statusMono, s.MaxWidth(s.Percent(24))).TooltipTruncated()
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
				}).Style(statusMono, s.MaxWidth(s.Percent(24))).TooltipTruncated()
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
			Style(widgets.ButtonStyle, s.NoShrink(true), widgets.Pad(0, 6)).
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
			if c := a.Ctx.Load(); c != nil && c.Theme().Dark {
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
