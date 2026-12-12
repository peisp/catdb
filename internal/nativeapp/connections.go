package nativeapp

import (
	"context"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/conneditor"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/datatools"
	"catdb/internal/nativeapp/query"
	"catdb/internal/nativeapp/structureview"
	tbl "catdb/internal/nativeapp/table"
	objtree "catdb/internal/nativeapp/tree"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/storage"
	"catdb/locales"
)

// --- context menus ---------------------------------------------------------

// connMenu is the connection row's menu.
func connMenu(a *core.App, conn storage.ConnectionProfile) func(*ui.Menu) {
	return func(m *ui.Menu) {
		live := a.M.Live.PeekHas(conn.ID)
		m.Item(locales.CtxConnConnect()).Disabled(live).OnClick(func() {
			selectConn(a, conn.ID)
			connectSelected(a)
		})
		m.Item(locales.CtxConnDisconnect()).Disabled(!live).OnClick(func() {
			selectConn(a, conn.ID)
			disconnectSelected(a)
		})
		m.Separator()
		m.Item(locales.CtxConnEdit()).OnClick(func() {
			conneditor.Open(a, conn.Driver, conn.ID)
		})
		m.Submenu(locales.CtxConnMoveToGroup(), func(sm *ui.Menu) {
			sm.Item(locales.ConnectionFormUngrouped()).Radio(conn.GroupID == "").
				OnClick(func() { moveConnection(a, conn.ID, "") })
			for _, g := range a.M.Groups.Peek() {
				g := g
				sm.Item(g.Name).Radio(conn.GroupID == g.ID).
					OnClick(func() { moveConnection(a, conn.ID, g.ID) })
			}
		})
		m.Separator()
		m.Item(locales.CtxConnDelete()).Danger().OnClick(func() {
			c := conn
			a.ConnDelete.Set(&c)
		})
	}
}

// groupMenu is a group header's menu. The synthetic "Ungrouped" bucket only
// offers a new group.
func groupMenu(a *core.App, r core.SidebarRow) func(*ui.Menu) {
	return func(m *ui.Menu) {
		m.Item(locales.CtxSidebarNewGroup()).OnClick(func() {
			a.GroupEdit.Set(&core.GroupEdit{})
		})
		id := strings.TrimPrefix(r.Key, "g:")
		if id == "" {
			return
		}
		group, ok := groupByID(a, id)
		if !ok {
			return
		}
		m.Separator()
		m.Item(locales.CtxSidebarRenameGroup()).OnClick(func() {
			a.GroupEdit.Set(&core.GroupEdit{ID: group.ID, Name: group.Name})
		})
		m.Item(locales.CtxSidebarDeleteGroup()).OnClick(func() {
			g := group
			a.GroupDelete.Set(&g)
		})
	}
}

// blankMenu is the empty part of the connection list.
func blankMenu(a *core.App, m *ui.Menu) {
	m.Item(locales.CtxSidebarNewGroup()).OnClick(func() {
		a.GroupEdit.Set(&core.GroupEdit{})
	})
}

// --- group and delete dialogs ---------------------------------------------

func groupByID(a *core.App, id string) (storage.Group, bool) {
	for _, g := range a.M.Groups.Peek() {
		if g.ID == id {
			return g, true
		}
	}
	return storage.Group{}, false
}

func nextGroupOrder(a *core.App) int {
	order := 0
	for _, g := range a.M.Groups.Peek() {
		if g.SortOrder >= order {
			order = g.SortOrder + 1
		}
	}
	return order
}

func dialogs(a *core.App) {
	tabDialogs(a)
	launchAuthDialogs(a)
	tbl.TableDialogs(a)
	conneditor.DBDialogs(a)
	datatools.ExportDialogs(a)
	structureview.StructureDialogs(a)
	datatools.DataToolDialogs(a)
	cellViewDialogs(a)
	cellEditDialogs(a)
	query.SavedQueryDialogs(a)
	objtree.TreeDBFilterDialogs(a)

	ui.DialogFor(a.GroupEdit, func(g *core.GroupEdit, panel ui.Element) {
		panel.Style(s.Width(380))
		title := locales.GroupNewTitle()
		if g.ID != "" {
			title = locales.GroupRenameTitle()
		}
		name := ui.NewSignal(g.Name)
		close := func() { a.GroupEdit.Set(nil) }
		save := func() {
			value := strings.TrimSpace(name.Peek())
			if value == "" {
				return
			}
			group := storage.Group{Name: value, SortOrder: nextGroupOrder(a)}
			if g.ID != "" {
				existing, ok := groupByID(a, g.ID)
				if !ok {
					close()
					return
				}
				group = existing
				group.Name = value
			}
			if _, err := a.Deps.Connections.SaveGroup(context.Background(), group); err != nil {
				core.ToastError(a, locales.GroupSaveFailed(err.Error()))
				return
			}
			close()
			refresh(a)
		}
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(title).Style(widgets.Fs(15), s.FontWeight(s.Semibold))
			input := ui.TextInput(name).Placeholder(locales.GroupNamePlaceholder()).OnSubmit(save).Label(locales.GroupNameLabel())
			input.Focus()
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.CommonSave()).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.GroupDelete, func(g *storage.Group, panel ui.Element) {
		panel.Style(s.Width(380))
		close := func() { a.GroupDelete.Set(nil) }
		remove := func() {
			if err := a.Deps.Connections.DeleteGroup(context.Background(), g.ID); err != nil {
				core.ToastError(a, locales.GroupDeleteFailed(err.Error()))
				return
			}
			close()
			refresh(a)
		}
		count := 0
		for _, c := range a.M.Conns.Peek() {
			if c.GroupID == g.ID {
				count++
			}
		}
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.GroupDeleteTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold))
			if count > 0 {
				ui.Text(locales.GroupDeleteNotEmpty(strconv.Itoa(count))).Style(widgets.WelcomeHint)
				ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
					ui.PrimaryButton(locales.CommonClose()).OnClick(close)
				})
				return
			}
			ui.Text(locales.GroupDeleteConfirm(g.Name)).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.CommonDelete()).Style(s.TextColor(widgets.ColorDanger)).OnClick(remove)
			})
		})
	})

	ui.DialogFor(a.ConnDelete, func(c *storage.ConnectionProfile, panel ui.Element) {
		panel.Style(s.Width(400))
		close := func() { a.ConnDelete.Set(nil) }
		remove := func() {
			if err := a.Deps.Connections.DeleteConnection(context.Background(), c.ID); err != nil {
				core.ToastError(a, err.Error())
				return
			}
			if a.M.Sel.Peek() == c.ID {
				a.M.Sel.Set("")
				a.M.Server.Set(nil)
				a.M.ConnErr.Set("")
				objtree.ClearTree(a)
			}
			close()
			refresh(a)
		}
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.ConnectionMenuDeleteTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold))
			ui.Text(locales.ConnectionMenuDeleteConfirm(c.Name)).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.CommonDelete()).Style(s.TextColor(widgets.ColorDanger)).OnClick(remove)
			})
		})
	})
}

// moveConnection puts a connection in another group, or ungroups it.
func moveConnection(a *core.App, id, groupID string) {
	go func() {
		if err := a.Deps.Connections.MoveConnection(context.Background(), id, groupID); err != nil {
			core.Post(a, func() { core.ToastError(a, err.Error()) })
			return
		}
		core.Post(a, func() { refresh(a) })
	}()
}
