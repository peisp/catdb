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
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

var (
	rootBox = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	rootRow = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))

	// Sidebar: 24px rows, 11px section labels. Over the window material it
	// draws no background; the divider beside it is its right edge.
	sidebarColumn   = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical))
	sidebarHeader   = s.Of(s.Height(28), s.NoShrink(true), widgets.Pad(0, 8, 0, 10), widgets.Gap(2), s.Align(s.Center))
	sidebarTitle    = s.Of(widgets.Fs(11), widgets.Tracking(0.5), s.TextColor(widgets.ColorTextSecondary), s.Opacity(0.75), s.NoWrap(true), s.Grow(1))
	groupHeader     = s.Of(widgets.Pad(6, 10, 2, 10), widgets.Gap(2))
	groupLabelStyle = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.Opacity(0.75), s.NoWrap(true))
	groupEmpty      = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.PaddingLeft(widgets.Space(12)), s.NoWrap(true))
	// No hover layer: a state style would replace the chosen row's accent fill
	// (Finder's source lists do not highlight rows on hover either).
	connRowStyle = s.Of(s.Height(24), widgets.Pad(0, 10, 0, 10), widgets.Gap(6), s.Radius(6), s.Align(s.Center))
	connName     = s.Of(widgets.Fs(13), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true), s.Grow(1))
	connDriver   = s.Of(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
	liveDot      = s.Of(s.Width(6), s.Height(6), s.Radius(3))

	// sidebarMotion closes and opens the sidebar, and turns the toggle's
	// icon: quick, as macOS's sidebar control, and in place where the
	// desktop asks for less motion.
	sidebarMotion     = ui.Animation{Duration: 250 * time.Millisecond, Ease: ui.EaseOut}
	sidebarIconMotion = &ui.Transition{Pose: true, Animation: sidebarMotion}

	iconButton = s.Of(s.Width(24), s.Height(24), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(widgets.ColorTextSecondary), s.Hover(s.Background(widgets.ColorHoverFill)),
		s.Pressed(s.Background(widgets.ColorPressedFill)), s.Disabled(s.Opacity(0.4)))

	// Main pane. It takes what the sidebar leaves, as a row's growing child.
	mainColumn = s.Of(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Direction(s.Vertical),
		s.Background(widgets.ColorContent))
	toolbarStyle = s.Of(s.Height(toolbarHeight), s.NoShrink(true), s.Align(s.Center), widgets.Gap(2), s.Background(widgets.ColorChrome),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	toolbarBtn = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(24), widgets.Pad(0, 10), s.Radius(6), widgets.Gap(5),
		s.Background(s.Transparent), s.Hover(s.Background(widgets.ColorHoverFill)), s.Pressed(s.Background(widgets.ColorPressedFill)),
		s.Disabled(s.Opacity(0.4)), widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary))
	toolbarIcon  = s.Of(s.Width(14), s.Height(14))
	toolbarSpace = s.Grow(1)

	// Workspace tab strip: 36px, chrome, the active tab joins the content
	// surface (its bottom border covers the strip's hairline).
	tabStrip = s.Of(s.Height(workspaceTabHeight), s.NoShrink(true), s.Align(s.Center), s.Background(widgets.ColorChrome),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	tabBase = s.Of(s.Height(workspaceTabHeight), s.MinWidth(90), s.MaxWidth(220), widgets.Pad(0, 10), widgets.Gap(5), s.Align(s.Center))
	// Only what the chosen tab adds to tabBase: s.When takes constants alone.
	tabActive = s.Of(s.Background(widgets.ColorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorContent))
	tabIcon   = s.Of(s.Width(13), s.Height(13), s.TextColor(widgets.ColorTextSecondary))

	welcomeBox  = s.Of(s.Grow(1), widgets.Pad(16, 20), widgets.Gap(10), s.MaxWidth(520), s.Align(s.Start))
	welcomeHint = s.Of(widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.LineHeight(1.5))
	detailTitle = s.Of(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))

	statusBarStyle = s.Of(s.Height(statusHeight), s.NoShrink(true), widgets.Pad(0, 18), widgets.Gap(8), s.Align(s.Center),
		s.Background(widgets.ColorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator))
	statusText = s.Of(widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
	statusMono = s.Of(widgets.Fs(12), s.Font("monospace"), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
	statusSep  = s.Of(s.Width(1), s.Height(12), s.Background(widgets.ColorSeparator), s.NoShrink(true))
)

// view makes the window's interface once, as the window opens.
func view(a *core.App) {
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
	}, sidebarMotion)

	ui.Box().Style(rootBox).Children(func() {
		ui.Row().Style(rootRow).Children(func() {
			sidebarPane(a, vibrant, active, closed)
			mainPane(a, bar, closed)
		})
		sidebarToggle(a, bar, vibrant, c.NativeGlassSupported())
	})
	dialogs(a)

	// Unsaved SQL feeds the window's close guard.
	ui.Effect(func() { bridge.SetDirtyTabs(dirtyTabCount(a)) })
	ui.Shortcut(ui.Cmd, ui.KeyS, func() { saveActiveQuery(a) })
	ui.Shortcut(ui.Cmd, ui.KeyC, func() { copyGridSelection(a) })
	ui.Shortcut(ui.Cmd, ui.KeyEnter, func() { runQuery(a, activeTab(a), true) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyEnter, func() { runQuery(a, activeTab(a), false) })
}

// sidebarPane is the sidebar beside the main pane, and the divider the
// pointer drags to size it. The pane closes to nothing as the sidebar hides
// and opens back as it shows, its content laid out at its width and clipped
// by the edge as it goes, so that the list does not reflow on the way.
func sidebarPane(a *core.App, vibrant ui.Reader[bool], active ui.Reader[bool], closed *ui.Animated) {
	ui.Box().Style(
		s.Width(func() float32 { return max(float32(0), a.SidebarWidth.Get()-closed.Get()) }),
		s.Height(s.Fill), s.NoShrink(true), s.Overflow(s.Clip),
	).Children(func() {
		// The list goes once the pane has closed, as it comes back as the
		// pane opens, so that a closed sidebar holds no focus and no
		// assistive technology reads it.
		ui.Show(func() bool { return closed.Get() < a.SidebarWidth.Get()-0.5 }, func() {
			ui.Box().Style(s.Width(func() float32 { return a.SidebarWidth.Get() }),
				s.Height(s.Fill), s.NoShrink(true)).Children(func() {
				sidebar(a, vibrant, active)
			})
		}, func() {})
	})
	sidebarDivider(a, closed)
}

// sidebarDivider is the line between the sidebar and the main pane: the
// pointer drags it to size the sidebar within its limits, a double click
// puts it back at its default, and the arrows do the same once it has the
// focus. It goes with the sidebar's edge as the sidebar hides.
func sidebarDivider(a *core.App, closed *ui.Animated) {
	dragging := ui.NewSignal(false)
	var from, at float32
	el := ui.Box().Style(
		s.Width(func() float32 {
			if closed.Get() >= a.SidebarWidth.Get()-0.5 {
				return 0
			}
			return 1
		}),
		s.Height(s.Fill), s.NoShrink(true),
		s.Background(func() s.Color {
			if dragging.Get() {
				return widgets.ColorAccent
			}
			return widgets.ColorSeparator
		}),
		s.Hover(s.Background(widgets.ColorAccent)),
		s.Cursor(s.CursorResizeEW),
	).Focusable().Role(ui.RoleSplitter).Label(locales.SidebarTitle()).
		Disabled(func() bool { return a.Collapsed.Get() }).
		OnKey(func(k ui.KeyEvent) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyLeft:
				a.SidebarWidth.Set(max(sidebarMin, a.SidebarWidth.Peek()-sidebarStep))
			case ui.KeyRight:
				a.SidebarWidth.Set(min(sidebarMax, a.SidebarWidth.Peek()+sidebarStep))
			case ui.KeyHome:
				a.SidebarWidth.Set(sidebarMin)
			case ui.KeyEnd:
				a.SidebarWidth.Set(sidebarMax)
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
						a.SidebarWidth.Set(defaultSidebar)
						dragging.Set(false)
						return
					}
					from, at = a.SidebarWidth.Peek(), ev.Window.X
					dragging.Set(true)
				case ui.PointerMove:
					if dragging.Peek() {
						a.SidebarWidth.Set(min(max(from+ev.Window.X-at, sidebarMin), sidebarMax))
					}
				case ui.PointerRelease, ui.PointerCancel:
					dragging.Set(false)
				}
			})
	})
}

// sidebarToggle floats beside the window controls, over whichever pane shows.
// native says the window draws the system's glass (macOS 26 and later).
func sidebarToggle(a *core.App, bar ui.Reader[ui.TitleBar], vibrant ui.Reader[bool], native bool) {
	label := func() string {
		if a.Collapsed.Get() {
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
			s.TextColor(widgets.ColorTextPrimary),
		)
	})).Material(face).
		Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).OnClick(func() { toggleSidebar(a) }).Children(func() {
		// The icon turns over as the sidebar changes sides, as the control
		// says which way it goes.
		ui.Icon(widgets.Icons.Sidebar).Style(s.Dynamic(func() s.Attr {
			if a.Collapsed.Get() {
				return s.Of(s.Width(18), s.Height(18), s.Rotate(180), ui.Animate(sidebarIconMotion))
			}
			return s.Of(s.Width(18), s.Height(18), ui.Animate(sidebarIconMotion))
		}))
	})
}

// sidebar shows the connection list over the window material.
func sidebar(a *core.App, vibrant ui.Reader[bool], active ui.Reader[bool]) {
	ui.Column().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return sidebarColumn
		}
		return s.Of(sidebarColumn, s.Background(widgets.ColorSidebar))
	})).Children(func() {
		// Room for the traffic lights and the floating toggle: the sidebar
		// content starts below the title bar band, not below the whole
		// toolbar.
		ui.Box().Style(s.Height(36), s.NoShrink(true)).DragWindow()

		ui.Row().Style(sidebarHeader).DragWindow().Children(func() {
			ui.Text(locales.SidebarTitle()).Style(sidebarTitle)
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
				Label(locales.SidebarRefresh()).Tooltip(locales.SidebarRefresh()).
				Disabled(func() bool { return a.M.Loading.Get() }).
				OnClick(func() { refresh(a) }).Children(func() { ui.Icon(widgets.Icons.Refresh).Style(s.Width(14), s.Height(14)) })
		})

		ui.Show(func() bool {
			conn, ok := a.M.Selected()
			return ok && a.M.Live.Has(conn.ID)
		}, func() {
			ui.SplitVertical(a.TreeSplit,
				func() { connectionList(a, active) },
				func() { objectTree(a) },
			).Reset(260).
				Limits(ui.SplitLimits{FirstMin: 120, SecondMin: 140}).
				Style(s.Grow(1))
		}, func() {
			connectionList(a, active)
		})

		ui.Show(func() bool { return a.M.Connecting.Get() }, func() {
			ui.Row().Style(widgets.Pad(4, 10), widgets.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
				ui.Text(locales.DetailConnecting()).Style(viewStatus)
			})
		}, func() {})

		ui.Show(func() bool { return a.M.ConnErr.Get() != "" }, func() {
			ui.Column().Style(widgets.Pad(8, 10), widgets.Gap(6), s.NoShrink(true),
				s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
				ui.Text(func() string {
					return locales.DetailFailed(a.M.ConnErr.Get())
				}).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.LineHeight(1.35)).Selectable()
				ui.Row().Style(widgets.Gap(6)).Children(func() {
					label := locales.DetailConnect()
					action := func() { connectSelected(a) }
					if conn, ok := a.M.Selected(); ok && a.M.Live.PeekHas(conn.ID) {
						label = locales.DetailDisconnect()
						action = func() { disconnectSelected(a) }
					}
					ui.Button(label).Style(s.Height(22), widgets.Fs(11)).OnClick(action)
					ui.Button(locales.CommonClose()).Style(s.Height(22), widgets.Fs(11)).OnClick(func() {
						a.M.ConnErr.Set("")
					})
				})
			})
		}, func() {})

		ui.Show(func() bool { return a.M.LoadErr.Get() != "" }, func() {
			ui.Column().Style(widgets.Pad(8, 10), widgets.Gap(6)).Children(func() {
				ui.Text(func() string {
					return locales.SidebarLoadFailed(a.M.LoadErr.Get())
				}).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.LineHeight(1.35))
				ui.Button(locales.SidebarRetry()).Style(s.Height(22), widgets.Fs(11)).OnClick(func() { refresh(a) })
			})
		}, func() {})
	})
}

// connectionList is the grouped connection rows, shared by the full-height
// and the split (connection list above the object tree) layouts.
// connDrag is a connection dragged from the sidebar onto a group.
type connDrag string

func connectionList(a *core.App, active ui.Reader[bool]) {
	ui.ScrollView().Style(s.Grow(1)).ContextMenu(func(m *ui.Menu) { blankMenu(a, m) }).
		OnDrop(func(id connDrag, _ ui.Point) { moveConnection(a, string(id), "") }).
		Children(func() {
			ui.Column().Style(widgets.Pad(2, 4, 8, 4)).Children(func() {
				ui.For(func() []core.SidebarRow { return a.M.Rows() },
					func(r core.SidebarRow) string { return r.Key },
					func(r core.SidebarRow) {
						if r.Kind == core.RowGroup {
							groupRow(a, r)
							return
						}
						connRow(a, r, active)
					})
			})
		})
}

func groupRow(a *core.App, r core.SidebarRow) {
	hot := ui.NewSignal(false)
	groupID := strings.TrimPrefix(r.Key, "g:")
	ui.Column().Style(groupHeader, s.Background(func() s.Color {
		if hot.Get() {
			return widgets.ColorAccentSoft
		}
		return s.Transparent
	}), s.Radius(4)).
		ContextMenu(groupMenu(a, r)).
		OnDragOver(func(_ connDrag, in bool) { hot.Set(in) }).
		OnDrop(func(id connDrag, _ ui.Point) {
			hot.Set(false)
			moveConnection(a, string(id), groupID)
		}).Children(func() {
		ui.Text(r.Label).Style(groupLabelStyle)
		if r.Count == 0 {
			ui.Text(locales.SidebarEmpty()).Style(groupEmpty)
		}
	})
}

func connRow(a *core.App, r core.SidebarRow, active ui.Reader[bool]) {
	id := r.Conn.ID
	dragging := ui.NewSignal(false)
	row := ui.Row().Style(connRowStyle).Focusable().Role(ui.RoleListItem).Label(r.Conn.Name).
		Drag(connDrag(id)).OnDragging(dragging.Set).
		ContextMenu(connMenu(a, r.Conn))

	// macOS source-list rules: the chosen row is solid accent while the list
	// keeps the focus and the window is active, neutral otherwise.
	selected := func() bool { return a.M.Sel.Get() == id }
	highlighted := func() bool { return selected() && row.Focused() && active.Get() }
	row.Style(
		s.When(highlighted, s.Background(widgets.ColorSelectionFocused)),
		s.When(func() bool { return selected() && !highlighted() }, s.Background(widgets.ColorSelectionUnfocused)),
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
		selectConn(a, id)
		// Double-click opens a connection, as the sidebar did in the Vue
		// build; on a live one it only selects.
		if e.Clicks >= 2 && !a.M.Live.PeekHas(id) {
			connectSelected(a)
		}
	}).OnKey(func(e ui.KeyEvent) bool {
		// Enter opens the focused connection, as double-clicking does.
		if e.Key == ui.KeyEnter && !a.M.Live.PeekHas(id) {
			connectSelected(a)
			return true
		}
		return false
	}).Children(func() {
		ui.Box().Style(liveDot, s.Background(func() s.Color {
			switch {
			case highlighted():
				if a.M.Live.Has(id) {
					return widgets.ColorTextOnAccent
				}
				return widgets.ColorTextOnAccentMuted
			case a.M.Live.Has(id):
				return widgets.ColorAccent
			default:
				return widgets.ColorTextTertiary
			}
		}))
		ui.Icon(widgets.Icons.Database).Style(s.Width(14), s.Height(14), s.TextColor(label(widgets.ColorTextSecondary, widgets.ColorTextOnAccentMuted)))
		ui.Text(r.Conn.Name).Style(connName, s.TextColor(label(widgets.ColorTextPrimary, widgets.ColorTextOnAccent)))
		ui.Text(r.Conn.Driver).Style(connDriver, s.TextColor(label(widgets.ColorTextTertiary, widgets.ColorTextOnAccentMuted)))
	})
}

// mainPane is the toolbar, the workspace and the status bar. closed is how
// far the sidebar has closed, which the toolbar follows.
func mainPane(a *core.App, bar ui.Reader[ui.TitleBar], closed *ui.Animated) {
	ui.Column().Style(mainColumn).Children(func() {
		toolbar(a, bar, closed)
		ui.Show(func() bool { _, ok := a.M.Selected(); return ok && a.AgentOpen.Get() }, func() {
			ui.Split(a.AgentWidth,
				func() {
					ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
						workspace(a)
					})
				},
				func() { agentPane(a) },
			).Second().Reset(380).
				Limits(ui.SplitLimits{SecondMin: 300, SecondMax: 620}).
				Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
		}, func() {
			ui.Show(func() bool { _, ok := a.M.Selected(); return ok }, func() {
				ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
					workspace(a)
				})
			}, func() {
				welcome(a)
			})
		})
		statusBar(a)
	})
}

func toolbar(a *core.App, bar ui.Reader[ui.TitleBar], closed *ui.Animated) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		// The window controls and the floating toggle sit over the pane
		// while the sidebar closes: the toolbar's content clears them as
		// the pane's edge comes near, and stays put once it passes, rather
		// than jumping as the sidebar is toggled.
		clear := float32(58)
		if runtime.GOOS == "darwin" {
			clear = 150
		}
		left := max(float32(8), clear-(a.SidebarWidth.Get()-closed.Get()))
		// On Windows the window controls live in this band at the right edge.
		return s.Of(toolbarStyle, s.PaddingLeft(left), s.PaddingRight(bar.Get().Right+8))
	})).DragWindow().Children(func() {
		toolbarButton(a, widgets.Icons.Unplug, locales.ToolbarNewConnection(), func() {
			openConnectionEditor(a, "", "")
		})
		toolbarButton(a, widgets.Icons.Transfer, locales.ToolbarDataTransfer(), func() { openDataTool(a, toolTransfer) })
		toolbarButton(a, widgets.Icons.StructureSync, locales.ToolbarStructureSync(), func() { openDataTool(a, toolStructureSync) })
		toolbarButton(a, widgets.Icons.DataSync, locales.ToolbarDataSync(), func() { openDataTool(a, toolDataSync) })
		toolbarButton(a, widgets.Icons.NewQuery, locales.ToolbarNewQuery(), func() { newQueryForSelected(a) }).Disabled(func() bool {
			_, ok := a.M.Selected()
			return !ok
		})
		ui.Box().Style(toolbarSpace)
		toolbarIconButton(a, widgets.Icons.Agent, locales.ToolbarAgent(), func() { toggleAgent(a) })
		toolbarIconButton(a, widgets.Icons.Settings, locales.ToolbarSettings(), func() { openSettings(a) })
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
	ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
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
		}).Style(welcomeHint)
		ui.PrimaryButton(locales.WelcomeNewConnection()).OnClick(func() {
			openConnectionEditor(a, "", "")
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
		ui.Box().Style(statusSep)
		ui.Text(func() string {
			if conn, ok := a.M.Selected(); ok && a.M.Live.Has(conn.ID) {
				return locales.StatusConnected()
			}
			if _, ok := a.M.Selected(); ok {
				return locales.StatusDisconnected()
			}
			return "—"
		}).Style(statusText)

		ui.Show(func() bool {
			info := a.M.Server.Get()
			return info != nil && info.Version != ""
		}, func() {
			ui.Box().Style(statusSep)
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
				ui.Box().Style(statusSep)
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
		ui.Box().Style(statusSep)
		ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
			Label(locales.StatusViewRepo()).Tooltip(locales.StatusViewRepo()).
			OnClick(func() {
				if err := bridge.OpenURL(repoURL); err != nil {
					bridge.Logf("nativeapp: open repository: %v", err)
				}
			}).Children(func() { ui.Icon(widgets.Icons.Github).Style(s.Width(13), s.Height(13)) })
		ui.Box().Style(statusSep)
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
	ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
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
