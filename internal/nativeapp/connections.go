package nativeapp

import (
	"context"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/storage"
	"catdb/locales"
)

// --- context menus ---------------------------------------------------------

// connMenu is the connection row's menu.
func (a *App) connMenu(conn storage.ConnectionProfile) func(*ui.Menu) {
	return func(m *ui.Menu) {
		live := a.m.live.PeekHas(conn.ID)
		m.Item(locales.CtxConnConnect()).Disabled(live).OnClick(func() {
			a.selectConn(conn.ID)
			a.connectSelected()
		})
		m.Item(locales.CtxConnDisconnect()).Disabled(!live).OnClick(func() {
			a.selectConn(conn.ID)
			a.disconnectSelected()
		})
		m.Separator()
		m.Item(locales.CtxConnEdit()).OnClick(func() {
			a.openConnectionEditor(conn.Driver, conn.ID)
		})
		m.Submenu(locales.CtxConnMoveToGroup(), func(sm *ui.Menu) {
			sm.Item(locales.ConnectionFormUngrouped()).Radio(conn.GroupID == "").
				OnClick(func() { a.moveConnection(conn.ID, "") })
			for _, g := range a.m.groups.Peek() {
				g := g
				sm.Item(g.Name).Radio(conn.GroupID == g.ID).
					OnClick(func() { a.moveConnection(conn.ID, g.ID) })
			}
		})
		m.Separator()
		m.Item(locales.CtxConnDelete()).Danger().OnClick(func() {
			c := conn
			a.connDelete.Set(&c)
		})
	}
}

// groupMenu is a group header's menu. The synthetic "Ungrouped" bucket only
// offers a new group.
func (a *App) groupMenu(r sidebarRow) func(*ui.Menu) {
	return func(m *ui.Menu) {
		m.Item(locales.CtxSidebarNewGroup()).OnClick(func() {
			a.groupEdit.Set(&groupEdit{})
		})
		id := strings.TrimPrefix(r.key, "g:")
		if id == "" {
			return
		}
		group, ok := a.groupByID(id)
		if !ok {
			return
		}
		m.Separator()
		m.Item(locales.CtxSidebarRenameGroup()).OnClick(func() {
			a.groupEdit.Set(&groupEdit{ID: group.ID, Name: group.Name})
		})
		m.Item(locales.CtxSidebarDeleteGroup()).OnClick(func() {
			g := group
			a.groupDelete.Set(&g)
		})
	}
}

// blankMenu is the empty part of the connection list.
func (a *App) blankMenu(m *ui.Menu) {
	m.Item(locales.CtxSidebarNewGroup()).OnClick(func() {
		a.groupEdit.Set(&groupEdit{})
	})
}

// --- group and delete dialogs ---------------------------------------------

func (a *App) groupByID(id string) (storage.Group, bool) {
	for _, g := range a.m.groups.Peek() {
		if g.ID == id {
			return g, true
		}
	}
	return storage.Group{}, false
}

func (a *App) nextGroupOrder() int {
	order := 0
	for _, g := range a.m.groups.Peek() {
		if g.SortOrder >= order {
			order = g.SortOrder + 1
		}
	}
	return order
}

func (a *App) dialogs() {
	a.tabDialogs()
	a.launchAuthDialogs()
	a.tableDialogs()
	a.dbDialogs()
	a.exportDialogs()
	a.structureDialogs()
	a.dataToolDialogs()
	a.cellViewDialogs()
	a.cellEditDialogs()
	a.savedQueryDialogs()
	a.treeDBFilterDialogs()

	ui.DialogFor(a.groupEdit, func(g *groupEdit, panel ui.Element) {
		panel.Style(s.Width(380))
		title := locales.GroupNewTitle()
		if g.ID != "" {
			title = locales.GroupRenameTitle()
		}
		name := ui.NewSignal(g.Name)
		close := func() { a.groupEdit.Set(nil) }
		save := func() {
			value := strings.TrimSpace(name.Peek())
			if value == "" {
				return
			}
			group := storage.Group{Name: value, SortOrder: a.nextGroupOrder()}
			if g.ID != "" {
				existing, ok := a.groupByID(g.ID)
				if !ok {
					close()
					return
				}
				group = existing
				group.Name = value
			}
			if _, err := a.deps.Connections.SaveGroup(context.Background(), group); err != nil {
				a.toastError(locales.GroupSaveFailed(err.Error()))
				return
			}
			close()
			a.refresh()
		}
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold))
			input := ui.TextInput(name).Placeholder(locales.GroupNamePlaceholder()).OnSubmit(save).Label(locales.GroupNameLabel())
			input.Focus()
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.CommonSave()).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.groupDelete, func(g *storage.Group, panel ui.Element) {
		panel.Style(s.Width(380))
		close := func() { a.groupDelete.Set(nil) }
		remove := func() {
			if err := a.deps.Connections.DeleteGroup(context.Background(), g.ID); err != nil {
				a.toastError(locales.GroupDeleteFailed(err.Error()))
				return
			}
			close()
			a.refresh()
		}
		count := 0
		for _, c := range a.m.conns.Peek() {
			if c.GroupID == g.ID {
				count++
			}
		}
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(locales.GroupDeleteTitle()).Style(fs(15), s.FontWeight(s.Semibold))
			if count > 0 {
				ui.Text(locales.GroupDeleteNotEmpty(strconv.Itoa(count))).Style(welcomeHint)
				ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
					ui.PrimaryButton(locales.CommonClose()).OnClick(close)
				})
				return
			}
			ui.Text(locales.GroupDeleteConfirm(g.Name)).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.CommonDelete()).Style(s.TextColor(colorDanger)).OnClick(remove)
			})
		})
	})

	ui.DialogFor(a.connDelete, func(c *storage.ConnectionProfile, panel ui.Element) {
		panel.Style(s.Width(400))
		close := func() { a.connDelete.Set(nil) }
		remove := func() {
			if err := a.deps.Connections.DeleteConnection(context.Background(), c.ID); err != nil {
				a.toastError(err.Error())
				return
			}
			if a.m.sel.Peek() == c.ID {
				a.m.sel.Set("")
				a.m.server.Set(nil)
				a.m.connErr.Set("")
				a.clearTree()
			}
			close()
			a.refresh()
		}
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(locales.ConnectionMenuDeleteTitle()).Style(fs(15), s.FontWeight(s.Semibold))
			ui.Text(locales.ConnectionMenuDeleteConfirm(c.Name)).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.CommonDelete()).Style(s.TextColor(colorDanger)).OnClick(remove)
			})
		})
	})
}

// moveConnection puts a connection in another group, or ungroups it.
func (a *App) moveConnection(id, groupID string) {
	go func() {
		if err := a.deps.Connections.MoveConnection(context.Background(), id, groupID); err != nil {
			a.post(func() { a.toastError(err.Error()) })
			return
		}
		a.post(a.refresh)
	}()
}
