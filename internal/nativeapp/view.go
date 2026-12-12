package nativeapp

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/locales"
)

var (
	rootBox = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	rootRow = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))

	// Sidebar: 24px rows, 11px section labels. Over the window material it
	// draws no background; the divider beside it is its right edge.
	sidebarColumn   = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical))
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

	// sidebarMotion closes and opens the sidebar, and turns the toggle's
	// icon: quick, as macOS's sidebar control, and in place where the
	// desktop asks for less motion.
	sidebarMotion     = ui.Animation{Duration: 250 * time.Millisecond, Ease: ui.EaseOut}
	sidebarIconMotion = &ui.Transition{Pose: true, Animation: sidebarMotion}

	iconButton = s.Of(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(colorTextSecondary), s.Hover(s.Background(colorHoverFill)),
		s.Pressed(s.Background(colorPressedFill)), s.Disabled(s.Opacity(0.4)))

	// Main pane. It takes what the sidebar leaves, as a row's growing child.
	mainColumn = s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Direction(s.Vertical),
		s.Background(colorContent))
	toolbar = s.Of(s.Height(toolbarHeight), s.NoShrink(true), s.Align(s.Center), gap(2), s.Background(colorChrome),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	toolbarBtn = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(24), pad(0, 10), s.Radius(6), gap(5),
		s.Background(s.Transparent), s.Hover(s.Background(colorHoverFill)), s.Pressed(s.Background(colorPressedFill)),
		s.Disabled(s.Opacity(0.4)), fs(12), s.TextColor(colorTextPrimary))
	toolbarIcon  = s.Of(s.Width(14), s.Height(14))
	toolbarSpace = s.Grow(1)

	// Workspace tab strip: 36px, chrome, the active tab joins the content
	// surface (its bottom border covers the strip's hairline).
	tabStrip = s.Of(s.Height(workspaceTabHeight), s.NoShrink(true), s.Align(s.Center), s.Background(colorChrome),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	tabBase = s.Of(s.Height(workspaceTabHeight), s.MinWidth(90), s.MaxWidth(220), pad(0, 10), gap(5), s.Align(s.Center))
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

	// closed is how far the sidebar has closed, from 0 to its width: the
	// pane shrinks by it as the sidebar hides, and the toolbar follows the
	// pane's edge, so that both move as one.
	closed := ui.AnimateTo(func() float32 {
		if a.collapsed.Get() {
			return a.sidebarWidth.Get()
		}
		return 0
	}, sidebarMotion)

	ui.Box().Style(rootBox).Children(func() {
		ui.Row().Style(rootRow).Children(func() {
			a.sidebarPane(vibrant, active, closed)
			a.mainPane(bar, closed)
		})
		a.sidebarToggle(bar, vibrant, c.NativeGlassSupported())
	})
	a.dialogs()

	// Unsaved SQL feeds the window's close guard.
	ui.Effect(func() { bridge.SetDirtyTabs(a.dirtyTabCount()) })
	ui.Shortcut(ui.Cmd, ui.KeyS, a.saveActiveQuery)
	ui.Shortcut(ui.Cmd, ui.KeyC, a.copyGridSelection)
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() { a.runQuery(a.activeTab(), true) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyEnter, func() { a.runQuery(a.activeTab(), false) })
}

// sidebarPane is the sidebar beside the main pane, and the divider the
// pointer drags to size it. The pane closes to nothing as the sidebar hides
// and opens back as it shows, its content laid out at its width and clipped
// by the edge as it goes, so that the list does not reflow on the way.
func (a *App) sidebarPane(vibrant ui.Reader[bool], active ui.Reader[bool], closed *ui.Animated) {
	ui.Box().Style(
		s.Width(func() float32 { return max(float32(0), a.sidebarWidth.Get()-closed.Get()) }),
		s.Height(s.Fill), s.NoShrink(true), s.Overflow(s.Clip),
	).Children(func() {
		// The list goes once the pane has closed, as it comes back as the
		// pane opens, so that a closed sidebar holds no focus and no
		// assistive technology reads it.
		ui.Show(func() bool { return closed.Get() < a.sidebarWidth.Get()-0.5 }, func() {
			ui.Box().Style(s.Width(func() float32 { return a.sidebarWidth.Get() }),
				s.Height(s.Fill), s.NoShrink(true)).Children(func() {
				a.sidebar(vibrant, active)
			})
		}, func() {})
	})
	a.sidebarDivider(closed)
}

// sidebarDivider is the line between the sidebar and the main pane: the
// pointer drags it to size the sidebar within its limits, a double click
// puts it back at its default, and the arrows do the same once it has the
// focus. It goes with the sidebar's edge as the sidebar hides.
func (a *App) sidebarDivider(closed *ui.Animated) {
	dragging := ui.NewSignal(false)
	var from, at float32
	el := ui.Box().Style(
		s.Width(func() float32 {
			if closed.Get() >= a.sidebarWidth.Get()-0.5 {
				return 0
			}
			return 1
		}),
		s.Height(s.Fill), s.NoShrink(true),
		s.Background(func() s.Color {
			if dragging.Get() {
				return colorAccent
			}
			return colorSeparator
		}),
		s.Hover(s.Background(colorAccent)),
		s.Cursor(s.CursorResizeEW),
	).Focusable().Role(ui.RoleSplitter).Label(locales.SidebarTitle()).
		Disabled(func() bool { return a.collapsed.Get() }).
		OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyLeft:
				a.sidebarWidth.Set(max(sidebarMin, a.sidebarWidth.Peek()-sidebarStep))
			case ui.KeyRight:
				a.sidebarWidth.Set(min(sidebarMax, a.sidebarWidth.Peek()+sidebarStep))
			case ui.KeyHome:
				a.sidebarWidth.Set(sidebarMin)
			case ui.KeyEnd:
				a.sidebarWidth.Set(sidebarMax)
			default:
				return false
			}
			return true
		})
	el.Children(func() {
		// The handle, a few DIPs over either pane, where the pointer drags.
		ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.X(-2.5), s.Width(6),
			s.Top(0), s.Bottom(0), s.Cursor(s.CursorResizeEW)).
			OnPointer(func(ev ui.PointerEvent) {
				if ev.Button != 0 {
					return
				}
				switch ev.Kind {
				case ui.PointerPress:
					el.Focus()
					if ev.Clicks >= 2 {
						a.sidebarWidth.Set(defaultSidebar)
						dragging.Set(false)
						return
					}
					from, at = a.sidebarWidth.Peek(), ev.Window.X
					dragging.Set(true)
				case ui.PointerMove:
					if dragging.Peek() {
						a.sidebarWidth.Set(min(max(from+ev.Window.X-at, sidebarMin), sidebarMax))
					}
				case ui.PointerRelease, ui.PointerCancel:
					dragging.Set(false)
				}
			})
	})
}

// sidebarToggle floats beside the window controls, over whichever pane shows.
// native says the window draws the system's glass (macOS 26 and later).
func (a *App) sidebarToggle(bar ui.Reader[ui.TitleBar], vibrant ui.Reader[bool], native bool) {
	label := func() string {
		if a.collapsed.Get() {
			return locales.SidebarExpand()
		}
		return locales.SidebarCollapse()
	}
	// A control of the window's Liquid Glass, as macOS's toolbar controls
	// are: the system draws it where it can, sampling the window's material
	// under it. The shader samples what the frame painted, and the sidebar
	// paints nothing over the material, so where the system has no glass the
	// control takes a tint of the theme's surface, not a gray disc over
	// black.
	var face ui.Material = glass.Glass{Native: true}
	if !native && vibrant.Peek() {
		face = glass.Glass{Tint: s.Palette.Surface, Interactive: true}
	}
	ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(
			s.Position(s.Absolute),
			s.Left(bar.Get().Left+12),
			s.Top(10),
			s.Width(35), s.Height(35), s.Radius(17.5),
			s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(colorTextPrimary),
		)
	})).Material(face).
		Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).OnClick(a.toggleSidebar).Children(func() {
		// The icon turns over as the sidebar changes sides, as the control
		// says which way it goes.
		ui.Icon(icons.sidebar).Style(s.Dynamic(func() s.Attr {
			if a.collapsed.Get() {
				return s.Of(s.Width(18), s.Height(18), s.Rotate(180), ui.Animate(sidebarIconMotion))
			}
			return s.Of(s.Width(18), s.Height(18), ui.Animate(sidebarIconMotion))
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
			ui.Text(locales.SidebarTitle()).Style(sidebarTitle)
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
				Label(locales.SidebarRefresh()).Tooltip(locales.SidebarRefresh()).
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
				ui.Text(locales.DetailConnecting()).Style(viewStatus)
			})
		}, func() {})

		ui.Show(func() bool { return a.m.connErr.Get() != "" }, func() {
			ui.Column().Style(pad(8, 10), gap(6), s.NoShrink(true),
				s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorSeparator)).Children(func() {
				ui.Text(func() string {
					return locales.DetailFailed(a.m.connErr.Get())
				}).Style(fs(11), s.TextColor(colorDanger), s.LineHeight(1.35)).Selectable()
				ui.Row().Style(gap(6)).Children(func() {
					label := locales.DetailConnect()
					action := a.connectSelected
					if conn, ok := a.m.selected(); ok && a.m.live.PeekHas(conn.ID) {
						label = locales.DetailDisconnect()
						action = a.disconnectSelected
					}
					ui.Button(label).Style(s.Height(22), fs(11)).OnClick(action)
					ui.Button(locales.CommonClose()).Style(s.Height(22), fs(11)).OnClick(func() {
						a.m.connErr.Set("")
					})
				})
			})
		}, func() {})

		ui.Show(func() bool { return a.m.loadErr.Get() != "" }, func() {
			ui.Column().Style(pad(8, 10), gap(6)).Children(func() {
				ui.Text(func() string {
					return locales.SidebarLoadFailed(a.m.loadErr.Get())
				}).Style(fs(11), s.TextColor(colorDanger), s.LineHeight(1.35))
				ui.Button(locales.SidebarRetry()).Style(s.Height(22), fs(11)).OnClick(a.refresh)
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
			ui.Text(locales.SidebarEmpty()).Style(groupEmpty)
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

// mainPane is the toolbar, the workspace and the status bar. closed is how
// far the sidebar has closed, which the toolbar follows.
func (a *App) mainPane(bar ui.Reader[ui.TitleBar], closed *ui.Animated) {
	ui.Column().Style(mainColumn).Children(func() {
		a.toolbar(bar, closed)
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

func (a *App) toolbar(bar ui.Reader[ui.TitleBar], closed *ui.Animated) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		// The window controls and the floating toggle sit over the pane
		// while the sidebar closes: the toolbar's content clears them as
		// the pane's edge comes near, and stays put once it passes, rather
		// than jumping as the sidebar is toggled.
		clear := float32(58)
		if runtime.GOOS == "darwin" {
			clear = 150
		}
		left := max(float32(8), clear-(a.sidebarWidth.Get()-closed.Get()))
		// On Windows the window controls live in this band at the right edge.
		return s.Of(toolbar, s.PaddingLeft(left), s.PaddingRight(bar.Get().Right+8))
	})).DragWindow().Children(func() {
		a.toolbarButton(icons.unplug, locales.ToolbarNewConnection(), func() {
			a.openConnectionEditor("", "")
		})
		a.toolbarButton(icons.transfer, locales.ToolbarDataTransfer(), func() { a.openDataTool(toolTransfer) })
		a.toolbarButton(icons.structureSync, locales.ToolbarStructureSync(), func() { a.openDataTool(toolStructureSync) })
		a.toolbarButton(icons.dataSync, locales.ToolbarDataSync(), func() { a.openDataTool(toolDataSync) })
		a.toolbarButton(icons.newQuery, locales.ToolbarNewQuery(), a.newQueryForSelected).Disabled(func() bool {
			_, ok := a.m.selected()
			return !ok
		})
		ui.Box().Style(toolbarSpace)
		a.toolbarIconButton(icons.agent, locales.ToolbarAgent(), a.toggleAgent)
		a.toolbarIconButton(icons.settings, locales.ToolbarSettings(), a.openSettings)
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
				return locales.WelcomeHintHasConnections()
			}
			return locales.WelcomeHintEmpty()
		}).Style(welcomeHint)
		ui.PrimaryButton(locales.WelcomeNewConnection()).OnClick(func() {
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
			return locales.StatusNoConnection()
		}).Style(statusMono)
		ui.Box().Style(statusSep)
		ui.Text(func() string {
			if conn, ok := a.m.selected(); ok && a.m.live.Has(conn.ID) {
				return locales.StatusConnected()
			}
			if _, ok := a.m.selected(); ok {
				return locales.StatusDisconnected()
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
			Label(locales.StatusViewRepo()).Tooltip(locales.StatusViewRepo()).
			OnClick(func() {
				if err := bridge.OpenURL(repoURL); err != nil {
					bridge.Logf("nativeapp: open repository: %v", err)
				}
			}).Children(func() { ui.Icon(icons.github).Style(s.Width(13), s.Height(13)) })
		ui.Box().Style(statusSep)
		ui.Box().Role(ui.RoleButton).Focusable().
			Style(statusMono, s.Radius(4), pad(0, 6), s.Hover(s.Background(colorHoverFill))).
			Label(locales.StatusCheckUpdates()).Tooltip(func() string {
			if v := a.updateVersion.Get(); v != "" {
				return locales.StatusUpdateAvailable(v)
			}
			return locales.StatusCheckUpdates()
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
			return locales.StatusThemeLight()
		case bridge.ThemeDark:
			return locales.StatusThemeDark()
		default:
			mode := locales.StatusThemeLight()
			if a.ctx != nil && a.ctx.Theme().Dark {
				mode = locales.StatusThemeDark()
			}
			return locales.StatusThemeSystemWith(mode)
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
