package workspace

import (
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	dbtables "catdb/internal/nativeapp/tables"
	"catdb/internal/nativeapp/tableview"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

var (
	// The tab strip caps a tab's width; its lines end with an ellipsis
	// where they do not fit, and its tooltip names what it shows in full.
	tabText = s.Of(widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.MinWidth(0), s.SingleLine(true), s.LineHeight(1.15))
	// A table tab names its database above the table, in a smaller, muted
	// line, as the sidebar tree nests them.
	tabScopeText = s.Of(widgets.Fs(10.5), s.TextColor(widgets.ColorTextSecondary), s.SingleLine(true), s.LineHeight(1.1))
	tabTitles    = s.Of(s.Align(s.Stretch), s.Justify(s.Center), s.MinWidth(0))
	tabClose     = s.Of(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(5))
	dirtyDot     = s.Of(s.Width(6), s.Height(6), s.NoShrink(true), s.Radius(3))
	emptyWork    = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), widgets.Gap(10), widgets.Pad(24))
)

// Workspace is the tab strip and the active query tab.
func Workspace(a *core.App) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(tabStrip).Children(func() {
			workspaceTabs(a)
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.MenuNewQuery()).Tooltip(locales.MenuNewQuery() + "  " + ui.ShortcutText(ui.Cmd, ui.KeyT)).
				OnClick(func() { query.NewQueryForSelected(a) }).Children(func() {
				ui.Icon(widgets.Icons.Plus).Style(s.Width(14), s.Height(14))
			})
		})
		// While a connection opens, the page says so in the open: a slow
		// server otherwise leaves it looking as if nothing happened.
		ui.Show(func() bool {
			// Opening, not closing: a live connection being closed keeps
			// its Connected status.
			return a.M.Connecting.Get() && !a.M.Live.Has(a.M.Sel.Get()) &&
				a.M.ConnectingID.Get() == a.M.Sel.Get()
		}, func() {
			connectingWorkspace(a)
		}, func() {
			ui.Show(func() bool { return core.ActiveTab(a) != nil }, func() {
				ui.DynamicOn(func() string { return a.ActiveTabID.Get() }, func(id string) {
					tab := core.TabByID(a, id)
					switch {
					case tab == nil:
						return
					case tab.Kind == wtab.TabTable || tab.Kind == wtab.TabStructure:
						tableview.TablePane(a, tab)
					case tab.Kind == wtab.TabTables:
						dbtables.TablesPane(a, tab)
					default:
						query.QueryPane(a, tab)
					}
				})
			}, func() {
				emptyWorkspace(a)
			})
		})
	})
}

func workspaceTabs(a *core.App) {
	visible := func() []*wtab.WorkspaceTab { return query.VisibleTabs(a) }
	pinned := func(tabs []*wtab.WorkspaceTab) bool { return len(tabs) > 0 && tabs[0].Pinned }
	scroll := ui.NewScrollState()
	strip := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Stretch)).
		Role(ui.RoleTabList).FocusGroup(ui.Horizontal).
		OnScroll(func(e ui.ScrollEvent) bool {
			dx := e.DX
			if dx == 0 {
				dx = e.DY
			}
			x, _, pending := scroll.Target()
			if !pending {
				x = scroll.X()
			}
			next := min(max(x+dx, 0), scroll.MaxX())
			if next == x {
				return false
			}
			scroll.ScrollTo(next, 0)
			return true
		})
	size := strip.Size()
	width := func() float32 { return size.Get().Width }
	strip.Children(func() {
		// Both regions share a focus group so keyboard navigation crosses
		// between the pinned overview and the scrolling tabs.
		ui.DynamicOn(func() *wtab.WorkspaceTab {
			tabs := visible()
			if pinned(tabs) {
				return tabs[0]
			}
			return nil
		}, func(t *wtab.WorkspaceTab) {
			if t != nil {
				tabItem(a, t, width)
			}
		})
		ui.Row().Style(s.Overflow(s.ScrollX), s.Grow(1), s.MinWidth(0), s.Align(s.Stretch)).
			TrackScroll(scroll).ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 6, ThumbWidth: 4, Flush: true}).
			Children(func() {
				ui.For(func() []*wtab.WorkspaceTab {
					tabs := visible()
					if pinned(tabs) {
						return tabs[1:]
					}
					return tabs
				}, func(t *wtab.WorkspaceTab) string { return t.Id }, func(t *wtab.WorkspaceTab) { tabItem(a, t, width) })
			})
	})
}

// connectingWorkspace shows the connection being opened, in the room the
// tabs use, so a slow server does not leave the page blank.
func connectingWorkspace(a *core.App) {
	ui.Column().Style(emptyWork).Children(func() {
		ui.Spinner().Style(s.Width(16), s.Height(16))
		ui.Text(func() string {
			if conn, ok := a.M.Selected(); ok {
				return locales.DetailConnectingTo(conn.Name)
			}
			return locales.DetailConnecting()
		}).Style(widgets.ResultHint)
	})
}

func emptyWorkspace(a *core.App) {
	ui.Column().Style(emptyWork).Children(func() {
		widgets.PaneIcon(widgets.Icons.NewQuery)
		ui.Text(locales.WorkspaceRunHint()).Style(widgets.ResultHint)
		ui.PrimaryButton(locales.MenuNewQuery()).OnClick(func() { query.NewQueryForSelected(a) })
	})
}

func tabItem(a *core.App, t *wtab.WorkspaceTab, width func() float32) {
	active := func() bool { return a.ActiveTabID.Get() == t.Id }
	row := ui.Row().Style(tabBase, widgets.KeyboardFocus, s.MaxWidth(func() float32 {
		if width() == 0 {
			return 220
		}
		if t.Pinned {
			return min(220, max(100, width()*.37))
		}
		return min(220, max(100, width()*.63))
	}), s.When(active, tabActive),
		s.When(func() bool { return !active() }, s.Hover(s.Background(widgets.ColorHoverFill)))).Checked(active).
		Role(ui.RoleTab).Focusable().Label(func() string { return t.Title.Get() }).
		Tooltip(func() string { return tabTooltip(a, t) })
	if !t.Pinned {
		row = row.ContextMenu(func(m *ui.Menu) {
			m.Item(locales.TabClose()).OnClick(func() { query.RequestCloseTab(a, t) })
			m.Separator()
			m.Item(locales.TabMoveLeft()).Disabled(!CanMoveTab(a, t, -1)).
				OnClick(func() { MoveTab(a, t, -1) })
			m.Item(locales.TabMoveRight()).Disabled(!CanMoveTab(a, t, 1)).
				OnClick(func() { MoveTab(a, t, 1) })
			m.Separator()
			m.Item(locales.TabCloseOthers()).OnClick(func() { query.CloseOtherTabs(a, t) })
			m.Item(locales.TabCloseLeft()).OnClick(func() { query.CloseTabsLeft(a, t) })
			m.Item(locales.TabCloseRight()).OnClick(func() { query.CloseTabsRight(a, t) })
			m.Item(locales.TabCloseAll()).OnClick(func() { query.CloseAllTabs(a) })
		})
	}
	row = row.OnPointer(func(e ui.PointerEvent) {
		// Middle-click closes, as a browser's tabs do.
		if !t.Pinned && e.Kind == ui.PointerPress && e.Button == 1 {
			query.RequestCloseTab(a, t)
		}
	}).
		OnClick(func() { core.ActivateTab(a, t.Id) })
	row.Children(func() {
		icon := widgets.Icons.NewQuery
		switch t.Kind {
		case wtab.TabTable:
			icon = widgets.Icons.StructureSync
		case wtab.TabStructure:
			icon = widgets.Icons.TableOfContents
		case wtab.TabTables:
			icon = widgets.Icons.Database
		}
		ui.Icon(icon).Style(tabIcon, s.When(active, s.TextColor(widgets.ColorAccent)))
		twoLines := (t.Kind == wtab.TabTable || t.Kind == wtab.TabStructure) && t.Table != nil ||
			t.Kind == wtab.TabTables && t.Tables != nil
		if twoLines {
			ui.Column().Style(tabTitles).Children(func() {
				ui.Show(func() bool { scope, _ := tabLines(a, t); return scope != "" }, func() {
					ui.Text(func() string { scope, _ := tabLines(a, t); return scope }).
						Style(tabScopeText, s.When(active, s.TextColor(widgets.ColorTextSecondary)))
				}, func() {})
				ui.Text(func() string { _, name := tabLines(a, t); return name }).Style(tabText, s.When(active,
					s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary)))
			})
		} else {
			ui.Text(func() string { return t.Title.Get() }).Style(tabText, s.When(active,
				s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary)))
		}
		if !t.Pinned {
			// Editing should not move the close target or neighbouring tabs.
			ui.Box().Style(dirtyDot, s.When(t.Dirty, s.Background(widgets.ColorAccent)))
			ui.Box().Style(tabClose).Role(ui.RoleButton).Focusable().
				Label(locales.CommonClose()).Tooltip(func() string { return locales.CommonClose() + " · " + t.Title.Get() }).
				OnClick(func() { query.RequestCloseTab(a, t) }).Children(func() {
				ui.Icon(widgets.Icons.Close).Style(s.Width(11), s.Height(11))
			})
		}
		ui.Box().Style(tabDivider).PassThrough(true)
	})
	if !t.Pinned {
		// A new active tab can open beyond the visible part of the strip.
		ui.Effect(func() {
			if a.ActiveTabID.Get() == t.Id {
				width() // Also reveal the active tab after resize or opening the drawer.
				row.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
			}
		})
	}
}

// tabLines is what a tab of two lines shows: the scope above the name. A
// table tab names the database (or schema) and connection above the table;
// a database tab names the connection above the database.
func tabLines(a *core.App, t *wtab.WorkspaceTab) (scope, name string) {
	title := t.Title.Get()
	switch {
	case (t.Kind == wtab.TabTable || t.Kind == wtab.TabStructure) && t.Table != nil:
		ts := t.Table
		scope = ts.Db
		if scope == "" {
			scope = ts.Schema
		}
		if c, ok := a.M.Lookup(t.ConnID); ok && c.Name != "" {
			if scope != "" {
				scope += " (" + c.Name + ")"
			} else {
				scope = c.Name
			}
		}
		switch {
		case ts.Creating:
			name = locales.StructureNewTable()
		case ts.Table != "":
			name = ts.Table
		default:
			name = title
		}
	case t.Kind == wtab.TabTables && t.Tables != nil:
		ts := t.Tables
		name = ts.Db
		if name == "" {
			name = ts.Schema
		}
		if name == "" {
			name = title
		}
		if c, ok := a.M.Lookup(t.ConnID); ok {
			scope = c.Name
		}
	}
	if name == "" {
		name = title
	}
	return scope, name
}

// tabTooltip is what a tab names in full, which the strip may cut short:
// its title, the connection it belongs to, and the account and host it
// reaches.
func tabTooltip(a *core.App, t *wtab.WorkspaceTab) string {
	full := t.Title.Get()
	c, ok := a.M.Lookup(t.ConnID)
	if !ok {
		return full
	}
	if c.Name != "" {
		full += "\n" + c.Name
	}
	if addr := connAddress(c.User, c.Host); addr != "" {
		full += "\n" + addr
	}
	return full
}

// connAddress names the account a connection uses on its host, as user@host,
// or whichever of the two it has: a file-backed database has a path, no
// account.
func connAddress(user, host string) string {
	switch {
	case user != "" && host != "":
		return user + "@" + host
	case host != "":
		return host
	}
	return user
}

// --- results -----------------------------------------------------------------

// --- dialogs -----------------------------------------------------------------

func TabDialogs(a *core.App) {
	ui.DialogFor(a.BulkClose, func(r *core.BulkCloseRequest, panel ui.Element) {
		panel.Style(s.Width(400))
		close := func() { a.BulkClose.Set(nil) }
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.TabBulkCloseTitle()).Style(widgets.DialogTitle)
			ui.Text(locales.TabBulkCloseBody(strconv.Itoa(r.Dirty))).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.DialogActions).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close).Focus()
				ui.Button(locales.TabDiscardAndClose()).Style(widgets.DangerAction).
					OnClick(func() { query.ConfirmBulkClose(a, r) })
			})
		})
	})

	ui.DialogFor(a.CloseTab, func(t *wtab.WorkspaceTab, panel ui.Element) {
		panel.Style(s.Width(400))
		close := func() { a.CloseTab.Set(nil) }
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.WorkspaceCloseTitle()).Style(widgets.DialogTitle)
			ui.Text(locales.WorkspaceCloseMessage(t.Title.Peek())).Style(widgets.WelcomeHint, s.MaxLines(5)).TooltipTruncated()
			ui.Row().Style(widgets.DialogActions).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close).Focus()
				ui.Button(locales.WorkspaceDiscard()).Style(widgets.DangerAction).OnClick(func() {
					close()
					query.CloseTabNow(a, t)
				})
				ui.PrimaryButton(locales.WorkspaceSaveAndClose()).OnClick(func() {
					close()
					a.SaveThenClose = t
					if t.SavedID != "" {
						query.SaveQueryAs(a, t, t.SavedName)
						return
					}
					a.SaveSQL.Set(t)
				})
			})
		})
	})

	ui.DialogFor(a.SaveSQL, func(t *wtab.WorkspaceTab, panel ui.Element) {
		panel.Style(s.Width(420))
		initial := t.SavedName
		if initial == "" {
			initial = t.Title.Peek()
		}
		name := ui.NewSignal(initial)
		close := func() {
			a.SaveThenClose = nil
			a.SaveSQL.Set(nil)
		}
		save := func() { query.SaveQueryAs(a, t, name.Peek()) }
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.WorkspaceSaveTitle()).Style(widgets.DialogTitle)
			input := ui.TextInput(name).Placeholder(locales.WorkspaceSaveName()).OnSubmit(save)
			input.Label(locales.WorkspaceSaveName())
			input.Focus()
			input.SetTextSelection(0, len([]rune(initial)))
			ui.Row().Style(widgets.DialogActions).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.CommonSave()).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == ""
				}).OnClick(save)
			})
		})
	})
}

// CopyGridSelection copies what the active tab's grid has chosen (Cmd+C).
func CopyGridSelection(a *core.App) {
	t := core.ActiveTab(a)
	if t == nil {
		return
	}
	var text string
	switch t.Kind {
	case wtab.TabQuery:
		text = t.ResultSelectionText()
	case wtab.TabTable:
		if t.Table != nil {
			text = t.Table.SelectionText()
		}
	}
	if text != "" {
		ui.Current().Clipboard().SetText(text)
	}
}

// tabNeighbor returns the index of the same connection's tab delta places
// away from t, or -1.
func tabNeighbor(a *core.App, t *wtab.WorkspaceTab, delta int) (int, int) {
	if t == nil || t.Pinned || delta == 0 {
		return -1, -1
	}
	tabs := a.Tabs.Peek()
	idx := -1
	for i, tab := range tabs {
		if tab == t {
			idx = i
			break
		}
	}
	if idx < 0 {
		return -1, -1
	}
	for j := idx + delta; j >= 0 && j < len(tabs); j += delta {
		if tabs[j].ConnID == t.ConnID && !tabs[j].Pinned {
			return idx, j
		}
	}
	return -1, -1
}

// CanMoveTab reports whether a same-connection tab lies in that direction.
func CanMoveTab(a *core.App, t *wtab.WorkspaceTab, delta int) bool {
	idx, _ := tabNeighbor(a, t, delta)
	return idx >= 0
}

// MoveTab swaps a tab with the next tab of its connection, so the tab strip
// order follows.
func MoveTab(a *core.App, t *wtab.WorkspaceTab, delta int) {
	if t == nil || t.Pinned {
		return
	}
	idx, j := tabNeighbor(a, t, delta)
	if idx < 0 {
		return
	}
	tabs := append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...)
	tabs[idx], tabs[j] = tabs[j], tabs[idx]
	a.Tabs.Set(tabs)
}
