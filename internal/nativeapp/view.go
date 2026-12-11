package nativeapp

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
)

var (
	rootBox = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	rootRow = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))

	// Sidebar: 24px rows, 11px section labels, a 1px separator on its right.
	// Over the window material it draws no background.
	sidebarColumn = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical),
		s.BorderWidth(0, 1, 0, 0), s.BorderColor(colorSeparator))
	sidebarHeader   = s.Of(s.Height(28), s.NoShrink(true), pad(0, 8, 0, 10), gap(2), s.Align(s.Center))
	sidebarTitle    = s.Of(fs(11), tracking(0.5), s.TextColor(colorTextSecondary), s.Opacity(0.75), s.NoWrap(true), s.Grow(1))
	groupHeader     = s.Of(pad(6, 10, 2, 10), gap(2))
	groupLabelStyle = s.Of(fs(11), s.TextColor(colorTextSecondary), s.Opacity(0.75), s.NoWrap(true))
	groupEmpty      = s.Of(fs(11), s.TextColor(colorTextTertiary), s.PaddingLeft(space(12)), s.NoWrap(true))
	// No hover layer: a state style would replace the chosen row's accent fill
	// (Finder's source lists do not highlight rows on hover either).
	connRow    = s.Of(s.Height(24), pad(0, 10, 0, 10), gap(6), s.Radius(6), s.Align(s.Center))
	connName   = s.Of(fs(13), s.TextColor(colorTextPrimary), s.NoWrap(true), s.Grow(1))
	connDriver = s.Of(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true))
	liveDot    = s.Of(s.Width(6), s.Height(6), s.Radius(3))

	iconButton = s.Of(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(colorTextSecondary), s.Hover(s.Background(colorHoverFill)),
		s.Pressed(s.Background(colorPressedFill)), s.Disabled(s.Opacity(0.4)))

	// Main pane.
	mainColumn = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical), s.Background(colorContent))
	toolbar    = s.Of(s.Height(toolbarHeight), s.NoShrink(true), s.Align(s.Center), gap(2), s.Background(colorChrome),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	toolbarBtn = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(24), pad(0, 10), s.Radius(6), gap(5),
		s.Background(s.Transparent), s.Hover(s.Background(colorHoverFill)), s.Pressed(s.Background(colorPressedFill)),
		s.Disabled(s.Opacity(0.4)), fs(12), s.TextColor(colorTextPrimary))
	toolbarIcon  = s.Of(s.Width(14), s.Height(14))
	toolbarSpace = s.Grow(1)

	// Workspace tab strip: 36px, chrome, the active tab joins the content
	// surface (its bottom border covers the strip's hairline).
	tabStrip = s.Of(s.Height(tabStripHeight), s.NoShrink(true), s.Align(s.Center), s.Background(colorChrome),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	tabBase = s.Of(s.Height(tabStripHeight), s.MinWidth(90), pad(0, 10), gap(5), s.Align(s.Center))
	// Only what the chosen tab adds to tabBase: s.When takes constants alone.
	tabActive = s.Of(s.Background(colorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorContent))
	tabIcon   = s.Of(s.Width(13), s.Height(13), s.TextColor(colorTextSecondary))

	welcomeBox  = s.Of(s.Grow(1), pad(16, 20), gap(10), s.MaxWidth(520), s.Align(s.Start))
	welcomeHint = s.Of(fs(12), s.TextColor(colorTextSecondary), s.LineHeight(1.5))
	detailTitle = s.Of(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))

	statusBar = s.Of(s.Height(statusHeight), s.NoShrink(true), pad(0, 18), gap(8), s.Align(s.Center),
		s.Background(colorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorSeparator))
	statusText = s.Of(fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
	statusMono = s.Of(fs(12), s.Font("monospace"), s.TextColor(colorTextSecondary), s.NoWrap(true))
	statusSep  = s.Of(s.Width(1), s.Height(12), s.Background(colorSeparator), s.NoShrink(true))
)

// view makes the window's interface once, as the window opens.
func (a *App) view() {
	c := ui.Current()
	a.ctx = c

	vibrant := c.Vibrancy()
	bar := c.TitleBar()
	active := c.WindowActive()

	// Over the material the root draws no background; elsewhere it is the
	// content surface.
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent)
		}
		return s.Background(colorContent)
	}))

	ui.Box().Style(rootBox).Children(func() {
		ui.Row().Style(rootRow).Children(func() {
			ui.Show(func() bool { return !a.collapsed.Get() }, func() {
				ui.Split(a.sidebarWidth,
					func() { a.sidebar(vibrant, active) },
					func() { a.mainPane(bar) },
				).Reset(defaultSidebar).
					Limits(ui.SplitLimits{FirstMin: 180, FirstMax: 480}).
					Style(s.Width(s.Fill), s.Height(s.Fill))
			}, func() {
				a.mainPane(bar)
			})
		})
		a.sidebarToggle(bar)
	})
	a.dialogs()

	// Unsaved SQL feeds the window's close guard.
	ui.Effect(func() { bridge.SetDirtyTabs(a.dirtyTabCount()) })
	ui.Shortcut(ui.Cmd, ui.KeyS, a.saveActiveQuery)
	ui.Shortcut(ui.Cmd, ui.KeyC, a.copyGridSelection)
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() { a.runQuery(a.activeTab(), true) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyEnter, func() { a.runQuery(a.activeTab(), false) })
}

// sidebarToggle floats beside the window controls, over whichever pane shows.
func (a *App) sidebarToggle(bar ui.Reader[ui.TitleBar]) {
	label := func() string {
		if a.collapsed.Get() {
			return bridge.Tr("sidebar.expand")
		}
		return bridge.Tr("sidebar.collapse")
	}
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(
			s.Position(s.Absolute),
			s.Left(bar.Get().Left+12),
			s.Top(10),
			s.Width(35), s.Height(35), s.Radius(999),
			s.Align(s.Center), s.Justify(s.Center),
			// A control face of the theme, over the sidebar's material.
			s.Background(s.Palette.Surface),
			s.BorderWidth(1),
			s.BorderColor(colorSeparator),
			s.TextColor(colorTextSecondary),
			s.Hover(s.Background(s.Palette.SurfaceHover)),
		)
	})).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).OnClick(a.toggleSidebar).Children(func() {
		ui.Icon(icons.sidebar).Style(s.Dynamic(func() s.Attr {
			if a.collapsed.Get() {
				return s.Of(s.Width(16), s.Height(16), s.Rotate(180))
			}
			return s.Of(s.Width(16), s.Height(16))
		}))
	})
}

// sidebar shows the connection list over the window material.
func (a *App) sidebar(vibrant ui.Reader[bool], active ui.Reader[bool]) {
	ui.Column().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return sidebarColumn
		}
		return s.Of(sidebarColumn, s.Background(colorSidebar))
	})).Children(func() {
		// Room for the traffic lights and the floating toggle: the sidebar
		// content starts below the title bar band, not below the whole
		// toolbar.
		ui.Box().Style(s.Height(36), s.NoShrink(true)).DragWindow()

		ui.Row().Style(sidebarHeader).DragWindow().Children(func() {
			ui.Text(bridge.Tr("sidebar.title")).Style(sidebarTitle)
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("sidebar.refresh")).Tooltip(bridge.Tr("sidebar.refresh")).
				Disabled(func() bool { return a.m.loading.Get() }).
				OnClick(a.refresh).Children(func() { ui.Icon(icons.refresh).Style(s.Width(14), s.Height(14)) })
		})

		ui.Show(func() bool {
			conn, ok := a.m.selected()
			return ok && a.m.live.Has(conn.ID)
		}, func() {
			ui.SplitVertical(a.treeSplit,
				func() { a.connectionList(active) },
				a.objectTree,
			).Reset(260).
				Limits(ui.SplitLimits{FirstMin: 120, SecondMin: 140}).
				Style(s.Grow(1))
		}, func() {
			a.connectionList(active)
		})

		ui.Show(func() bool { return a.m.connecting.Get() }, func() {
			ui.Row().Style(pad(4, 10), gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
				ui.Text(bridge.Tr("detail.connecting")).Style(viewStatus)
			})
		}, func() {})

		ui.Show(func() bool { return a.m.connErr.Get() != "" }, func() {
			ui.Column().Style(pad(8, 10), gap(6), s.NoShrink(true),
				s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorSeparator)).Children(func() {
				ui.Text(func() string {
					return tr("detail.failed", "error", a.m.connErr.Get())
				}).Style(fs(11), s.TextColor(colorDanger), s.LineHeight(1.35)).Selectable()
				ui.Row().Style(gap(6)).Children(func() {
					label := bridge.Tr("detail.connect")
					action := a.connectSelected
					if conn, ok := a.m.selected(); ok && a.m.live.PeekHas(conn.ID) {
						label = bridge.Tr("detail.disconnect")
						action = a.disconnectSelected
					}
					ui.Button(label).Style(s.Height(22), fs(11)).OnClick(action)
					ui.Button(bridge.Tr("common.close")).Style(s.Height(22), fs(11)).OnClick(func() {
						a.m.connErr.Set("")
					})
				})
			})
		}, func() {})

		ui.Show(func() bool { return a.m.loadErr.Get() != "" }, func() {
			ui.Column().Style(pad(8, 10), gap(6)).Children(func() {
				ui.Text(func() string {
					return tr("sidebar.loadFailed", "error", a.m.loadErr.Get())
				}).Style(fs(11), s.TextColor(colorDanger), s.LineHeight(1.35))
				ui.Button(bridge.Tr("sidebar.retry")).Style(s.Height(22), fs(11)).OnClick(a.refresh)
			})
		}, func() {})
	})
}

// connectionList is the grouped connection rows, shared by the full-height
// and the split (connection list above the object tree) layouts.
// connDrag is a connection dragged from the sidebar onto a group.
type connDrag string

func (a *App) connectionList(active ui.Reader[bool]) {
	ui.ScrollView().Style(s.Grow(1)).ContextMenu(a.blankMenu).
		OnDrop(func(id connDrag, _ ui.Point) { a.moveConnection(string(id), "") }).
		Children(func() {
			ui.Column().Style(pad(2, 4, 8, 4)).Children(func() {
				ui.For(func() []sidebarRow { return a.m.rows() },
					func(r sidebarRow) string { return r.key },
					func(r sidebarRow) {
						if r.kind == rowGroup {
							a.groupRow(r)
							return
						}
						a.connRow(r, active)
					})
			})
		})
}

func (a *App) groupRow(r sidebarRow) {
	hot := ui.NewSignal(false)
	groupID := strings.TrimPrefix(r.key, "g:")
	ui.Column().Style(groupHeader, s.Background(func() s.Color {
		if hot.Get() {
			return colorAccentSoft
		}
		return s.Transparent
	}), s.Radius(4)).
		ContextMenu(a.groupMenu(r)).
		OnDragOver(func(_ connDrag, in bool) { hot.Set(in) }).
		OnDrop(func(id connDrag, _ ui.Point) {
			hot.Set(false)
			a.moveConnection(string(id), groupID)
		}).Children(func() {
		ui.Text(r.label).Style(groupLabelStyle)
		if r.count == 0 {
			ui.Text(bridge.Tr("sidebar.empty")).Style(groupEmpty)
		}
	})
}

func (a *App) connRow(r sidebarRow, active ui.Reader[bool]) {
	id := r.conn.ID
	dragging := ui.NewSignal(false)
	row := ui.Row().Style(connRow).Focusable().Role(ui.RoleListItem).Label(r.conn.Name).
		Drag(connDrag(id)).OnDragging(dragging.Set).
		ContextMenu(a.connMenu(r.conn))

	// macOS source-list rules: the chosen row is solid accent while the list
	// keeps the focus and the window is active, neutral otherwise.
	selected := func() bool { return a.m.sel.Get() == id }
	highlighted := func() bool { return selected() && row.Focused() && active.Get() }
	row.Style(
		s.When(highlighted, s.Background(colorSelectionFocused)),
		s.When(func() bool { return selected() && !highlighted() }, s.Background(colorSelectionUnfocused)),
		s.When(func() bool { return dragging.Get() }, s.Opacity(0.5)),
	)

	label := func(plain, onAccent s.Color) func() s.Color {
		return func() s.Color {
			if highlighted() {
				return onAccent
			}
			return plain
		}
	}

	row.OnPointer(func(e ui.PointerEvent) {
		if e.Kind != ui.PointerPress || e.Button != 0 {
			return
		}
		a.selectConn(id)
		// Double-click opens a connection, as the sidebar did in the Vue
		// build; on a live one it only selects.
		if e.Clicks >= 2 && !a.m.live.PeekHas(id) {
			a.connectSelected()
		}
	}).OnKey(func(e ui.KeyEvent) bool {
		// Enter opens the focused connection, as double-clicking does.
		if e.Key == ui.KeyEnter && !a.m.live.PeekHas(id) {
			a.connectSelected()
			return true
		}
		return false
	}).Children(func() {
		ui.Box().Style(liveDot, s.Background(func() s.Color {
			switch {
			case highlighted():
				if a.m.live.Has(id) {
					return colorTextOnAccent
				}
				return colorTextOnAccentMuted
			case a.m.live.Has(id):
				return colorAccent
			default:
				return colorTextTertiary
			}
		}))
		ui.Icon(icons.database).Style(s.Width(14), s.Height(14), s.TextColor(label(colorTextSecondary, colorTextOnAccentMuted)))
		ui.Text(r.conn.Name).Style(connName, s.TextColor(label(colorTextPrimary, colorTextOnAccent)))
		ui.Text(r.conn.Driver).Style(connDriver, s.TextColor(label(colorTextTertiary, colorTextOnAccentMuted)))
	})
}

// mainPane is the toolbar, the workspace and the status bar.
func (a *App) mainPane(bar ui.Reader[ui.TitleBar]) {
	ui.Column().Style(mainColumn).Children(func() {
		a.toolbar(bar)
		ui.Show(func() bool { _, ok := a.m.selected(); return ok && a.agentOpen.Get() }, func() {
			ui.Split(a.agentWidth,
				func() {
					ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
						a.workspace()
					})
				},
				func() { a.agentPane() },
			).Second().Reset(380).
				Limits(ui.SplitLimits{SecondMin: 300, SecondMax: 620}).
				Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
		}, func() {
			ui.Show(func() bool { _, ok := a.m.selected(); return ok }, func() {
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
					a.workspace()
				})
			}, func() {
				a.welcome()
			})
		})
		a.statusBar()
	})
}

func (a *App) toolbar(bar ui.Reader[ui.TitleBar]) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		left := float32(8)
		if a.collapsed.Get() {
			// Clear of the window controls and the floating sidebar toggle.
			if runtime.GOOS == "darwin" {
				left = 150
			} else {
				left = 58
			}
		}
		// On Windows the window controls live in this band at the right edge.
		return s.Of(toolbar, s.PaddingLeft(left), s.PaddingRight(bar.Get().Right+8))
	})).DragWindow().Children(func() {
		a.toolbarButton(icons.unplug, bridge.Tr("toolbar.newConnection"), func() {
			a.openConnectionEditor("", "")
		})
		a.toolbarButton(icons.transfer, bridge.Tr("toolbar.dataTransfer"), func() { a.openDataTool(toolTransfer) })
		a.toolbarButton(icons.structureSync, bridge.Tr("toolbar.structureSync"), func() { a.openDataTool(toolStructureSync) })
		a.toolbarButton(icons.dataSync, bridge.Tr("toolbar.dataSync"), func() { a.openDataTool(toolDataSync) })
		a.toolbarButton(icons.newQuery, bridge.Tr("toolbar.newQuery"), a.newQueryForSelected).Disabled(func() bool {
			_, ok := a.m.selected()
			return !ok
		})
		ui.Box().Style(toolbarSpace)
		a.toolbarIconButton(icons.agent, bridge.Tr("toolbar.agent"), a.toggleAgent)
		a.toolbarIconButton(icons.settings, bridge.Tr("toolbar.settings"), a.openSettings)
	})
}

func (a *App) toolbarButton(icon *ui.SVG, label string, onClick func()) ui.Element {
	el := ui.Row().Style(toolbarBtn).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).OnClick(onClick)
	el.Children(func() {
		ui.Icon(icon).Style(toolbarIcon)
		ui.Text(label).Style(s.NoWrap(true))
	})
	return el
}

func (a *App) toolbarIconButton(icon *ui.SVG, label string, onClick func()) {
	ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
		OnClick(onClick).Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16))
	})
}

func (a *App) welcome() {
	hasConnections := func() bool { return len(a.m.conns.Get()) > 0 }
	ui.Column().Style(welcomeBox).Children(func() {
		ui.Text("catdb").Style(detailTitle)
		ui.Text(func() string {
			if hasConnections() {
				return bridge.Tr("welcome.hintHasConnections")
			}
			return bridge.Tr("welcome.hintEmpty")
		}).Style(welcomeHint)
		ui.PrimaryButton(bridge.Tr("welcome.newConnection")).OnClick(func() {
			a.openConnectionEditor("", "")
		})
	})
}

func (a *App) statusBar() {
	ui.Row().Style(statusBar).Children(func() {
		ui.Text(func() string {
			if conn, ok := a.m.selected(); ok {
				return conn.Name
			}
			return bridge.Tr("status.noConnection")
		}).Style(statusMono)
		ui.Box().Style(statusSep)
		ui.Text(func() string {
			if conn, ok := a.m.selected(); ok && a.m.live.Has(conn.ID) {
				return bridge.Tr("status.connected")
			}
			if _, ok := a.m.selected(); ok {
				return bridge.Tr("status.disconnected")
			}
			return "—"
		}).Style(statusText)

		ui.Show(func() bool {
			info := a.m.server.Get()
			return info != nil && info.Version != ""
		}, func() {
			ui.Box().Style(statusSep)
			ui.Text(func() string {
				if info := a.m.server.Get(); info != nil {
					return info.Version
				}
				return ""
			}).Style(statusMono)
			ui.Show(func() bool {
				info := a.m.server.Get()
				return info != nil && info.User != ""
			}, func() {
				ui.Box().Style(statusSep)
				ui.Text(func() string {
					if info := a.m.server.Get(); info != nil {
						return info.User
					}
					return ""
				}).Style(statusMono)
			}, func() {})
		}, func() {})

		ui.Box().Style(s.Grow(1))
		a.themeButton()
		ui.Box().Style(statusSep)
		ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
			Label(bridge.Tr("status.viewRepo")).Tooltip(bridge.Tr("status.viewRepo")).
			OnClick(func() {
				if err := bridge.OpenURL(repoURL); err != nil {
					bridge.Logf("nativeapp: open repository: %v", err)
				}
			}).Children(func() { ui.Icon(icons.github).Style(s.Width(13), s.Height(13)) })
		ui.Box().Style(statusSep)
		ui.Box().Role(ui.RoleButton).Focusable().
			Style(statusMono, s.Radius(4), pad(0, 6), s.Hover(s.Background(colorHoverFill))).
			Label(bridge.Tr("status.checkUpdates")).Tooltip(func() string {
			if v := a.updateVersion.Get(); v != "" {
				return tr("status.updateAvailable", "version", v)
			}
			return bridge.Tr("status.checkUpdates")
		}).OnClick(a.checkUpdates).Children(func() {
			ui.Show(func() bool { return a.updateVersion.Get() != "" }, func() {
				ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(colorAccent))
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

func (a *App) themeButton() {
	label := func() string {
		switch a.themePref.Get() {
		case bridge.ThemeLight:
			return bridge.Tr("status.themeLight")
		case bridge.ThemeDark:
			return bridge.Tr("status.themeDark")
		default:
			mode := bridge.Tr("status.themeLight")
			if a.ctx != nil && a.ctx.Theme().Dark {
				mode = bridge.Tr("status.themeDark")
			}
			return tr("status.themeSystemWith", "mode", mode)
		}
	}
	ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
		OnClick(a.cycleTheme).Children(func() {
		ui.Icon(func() *ui.SVG {
			switch a.themePref.Get() {
			case bridge.ThemeLight:
				return icons.sun
			case bridge.ThemeDark:
				return icons.moon
			default:
				return icons.monitor
			}
		}).Style(s.Width(13), s.Height(13))
	})
}
