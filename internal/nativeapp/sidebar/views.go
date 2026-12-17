package sidebar

import (
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	objtree "catdb/internal/nativeapp/tree"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

var // Sidebar: 24px rows, 11px section labels. Over the window material it
// draws no background; the divider beside it is its right edge.
sidebarColumn = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical))

var sidebarHeader = s.Of(s.Height(28), s.NoShrink(true), widgets.Pad(0, 8, 0, 10), widgets.Gap(2), s.Align(s.Center))

var groupHeader = s.Of(widgets.Pad(6, 10, 2, 10), widgets.Gap(2))

var groupLabelStyle = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextSecondary), s.Opacity(0.75), s.NoWrap(true))

var // No hover layer: a state style would replace the chosen row's accent fill
// (Finder's source lists do not highlight rows on hover either).
connRowStyle = s.Of(s.Height(24), widgets.Pad(0, 10, 0, 10), widgets.Gap(6), s.Radius(6), s.Align(s.Center))

var connName = s.Of(widgets.Fs(13), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true), s.Grow(1))

var connDriver = s.Of(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))

var liveDot = s.Of(s.Width(6), s.Height(6), s.Radius(3))

var // sidebarMotion closes and opens the sidebar, and turns the toggle's
// icon: quick, as macOS's sidebar control, and in place where the
// desktop asks for less motion.
SidebarMotion = ui.Animation{Duration: 250 * time.Millisecond, Ease: ui.EaseOut}

var sidebarIconMotion = &ui.Transition{Pose: true, Animation: SidebarMotion}

// SidebarPane is the sidebar beside the main pane, and the divider the
// pointer drags to size it. The pane closes to nothing as the sidebar hides
// and opens back as it shows, its content laid out at its width and clipped
// by the edge as it goes, so that the list does not reflow on the way.
func SidebarPane(a *core.App, vibrant ui.Reader[bool], active ui.Reader[bool], closed *ui.Animated) {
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
				a.SidebarWidth.Set(max(core.SidebarMin, a.SidebarWidth.Peek()-core.SidebarStep))
			case ui.KeyRight:
				a.SidebarWidth.Set(min(core.SidebarMax, a.SidebarWidth.Peek()+core.SidebarStep))
			case ui.KeyHome:
				a.SidebarWidth.Set(core.SidebarMin)
			case ui.KeyEnd:
				a.SidebarWidth.Set(core.SidebarMax)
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
						a.SidebarWidth.Set(core.DefaultSidebar)
						dragging.Set(false)
						return
					}
					from, at = a.SidebarWidth.Peek(), ev.Window.X
					dragging.Set(true)
				case ui.PointerMove:
					if dragging.Peek() {
						a.SidebarWidth.Set(min(max(from+ev.Window.X-at, core.SidebarMin), core.SidebarMax))
					}
				case ui.PointerRelease, ui.PointerCancel:
					dragging.Set(false)
				}
			})
	})
}

// Where the sidebar toggle sits. On macOS it is just beside the traffic
// lights; elsewhere the Wails app kept it 110 DIPs in while the sidebar was
// open and moved it to 10 as the sidebar closed, so the toggle also clears
// the toolbar's content once the pane is gone.
const (
	sidebarToggleOpen   = 110
	sidebarToggleClosed = 10
)

// sidebarToggleLeft is the toggle's left edge. closed is how far the sidebar
// has closed, from 0 to its width, so the toggle follows the pane's edge as
// it moves rather than jumping when the sidebar is toggled.
func sidebarToggleLeft(bar ui.TitleBar, closed, width float32, mac bool) float32 {
	if mac {
		return bar.Left + 12
	}
	progress := float32(1)
	if width > 0 {
		progress = min(max(closed/width, 0), 1)
	}
	return sidebarToggleOpen + (sidebarToggleClosed-sidebarToggleOpen)*progress
}

// SidebarToggle floats beside the window controls, over whichever pane shows.
// native says the window draws the system's glass (macOS 26 and later).
func SidebarToggle(a *core.App, bar ui.Reader[ui.TitleBar], vibrant ui.Reader[bool], native bool, closed *ui.Animated) {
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
			s.Left(sidebarToggleLeft(bar.Get(), closed.Get(), a.SidebarWidth.Get(), runtime.GOOS == "darwin")),
			s.Top(10),
			s.Width(35), s.Height(35), s.Radius(17.5),
			s.Align(s.Center), s.Justify(s.Center),
			s.TextColor(widgets.ColorTextPrimary),
		)
	})).Material(face).
		Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).OnClick(func() { a.Actions.ToggleSidebar() }).Children(func() {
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
			ui.Text(locales.SidebarTitle()).Style(widgets.SidebarTitle)
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.SidebarRefresh()).Tooltip(locales.SidebarRefresh()).
				Disabled(func() bool { return a.M.Loading.Get() }).
				OnClick(func() { a.Actions.Refresh() }).Children(func() { ui.Icon(widgets.Icons.Refresh).Style(s.Width(14), s.Height(14)) })
		})

		ui.Show(func() bool {
			conn, ok := a.M.Selected()
			return ok && a.M.Live.Has(conn.ID)
		}, func() {
			ui.SplitVertical(a.TreeSplit,
				func() { connectionList(a, active) },
				func() { objtree.ObjectTree(a) },
			).Reset(260).
				Limits(ui.SplitLimits{FirstMin: 120, SecondMin: 140}).
				Style(s.Grow(1))
		}, func() {
			connectionList(a, active)
		})

		ui.Show(func() bool { return a.M.Connecting.Get() }, func() {
			ui.Row().Style(widgets.Pad(4, 10), widgets.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
				ui.Text(locales.DetailConnecting()).Style(widgets.ViewStatus)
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
					action := func() { a.Actions.ConnectSelected() }
					if conn, ok := a.M.Selected(); ok && a.M.Live.PeekHas(conn.ID) {
						label = locales.DetailDisconnect()
						action = func() { a.Actions.DisconnectSelected() }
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
				ui.Button(locales.SidebarRetry()).Style(s.Height(22), widgets.Fs(11)).OnClick(func() { a.Actions.Refresh() })
			})
		}, func() {})
	})
}

func connectionList(a *core.App, active ui.Reader[bool]) {
	ui.ScrollView().Style(s.Grow(1)).ContextMenu(func(m *ui.Menu) { blankMenu(a, m) }).
		OnDrop(func(id connDrag, _ ui.Point) { MoveConnection(a, string(id), "") }).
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
			MoveConnection(a, string(id), groupID)
		}).Children(func() {
		ui.Text(r.Label).Style(groupLabelStyle)
		if r.Count == 0 {
			ui.Text(locales.SidebarEmpty()).Style(widgets.GroupEmpty)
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
		a.Actions.SelectConn(id)
		// Double-click opens a connection; on a live one it only selects.
		if e.Clicks >= 2 && !a.M.Live.PeekHas(id) {
			a.Actions.ConnectSelected()
		}
	}).OnKey(func(e ui.KeyEvent) bool {
		// Enter opens the focused connection, as double-clicking does.
		if e.Key == ui.KeyEnter && !a.M.Live.PeekHas(id) {
			a.Actions.ConnectSelected()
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
		ui.Icon(widgets.DriverIcon(r.Conn.Driver)).Style(s.Width(14), s.Height(14),
			s.TextColor(label(widgets.ColorTextSecondary, widgets.ColorTextOnAccentMuted)))
		ui.Text(r.Conn.Name).Style(connName, s.TextColor(label(widgets.ColorTextPrimary, widgets.ColorTextOnAccent)))
		ui.Text(r.Conn.Driver).Style(connDriver, s.TextColor(label(widgets.ColorTextTertiary, widgets.ColorTextOnAccentMuted)))
		ui.Show(func() bool { return a.M.ConnectingID.Get() == id }, func() {
			ui.Spinner().Style(s.Width(13), s.Height(13),
				s.TextColor(label(widgets.ColorTextSecondary, widgets.ColorTextOnAccent)))
		}, func() {})
	})
}

// connectionList is the grouped connection rows, shared by the full-height
// and the split (connection list above the object tree) layouts.
// connDrag is a connection dragged from the sidebar onto a group.
type connDrag string
