package nativeapp

import (
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/bridge"
)

var (
	tabText  = s.Of(s.FontSize(12), s.TextColor(colorTextSecondary), s.NoWrap(true), s.MaxLines(1), s.MaxWidth(150))
	tabClose = s.Of(s.Width(16), s.Height(16), s.Radius(3), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(colorTextTertiary), s.Hover(s.Background(colorHoverFill)))
	dirtyDot = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(colorAccent))
	queryBar = s.Of(s.Height(36), s.NoShrink(true), s.Padding(0, 8), s.Gap(2), s.Align(s.Center),
		s.Background(colorChrome), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	viewBtn = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(24), s.Padding(0, 8), s.Radius(4), s.Gap(5),
		s.Background(s.Transparent), s.Hover(s.Background(colorHoverFill)), s.Pressed(s.Background(colorPressedFill)),
		s.Disabled(s.Opacity(0.4)), s.FontSize(12), s.TextColor(colorTextPrimary))
	viewStatus   = s.Of(s.FontSize(11), s.TextColor(colorTextSecondary), s.NoWrap(true))
	resultFooter = s.Of(s.Height(28), s.NoShrink(true), s.Padding(0, 10), s.Gap(8), s.Align(s.Center),
		s.Background(colorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorSeparator))
	resultHintBox = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(8), s.Padding(20))
	resultHint    = s.Of(s.FontSize(12), s.TextColor(colorTextSecondary), s.LineHeight(1.45), s.MaxWidth(420), s.TextAlign(s.Center))
	resultError   = s.Of(resultHint, s.TextColor(colorDanger))
	gridCell      = s.Of(s.FontSize(12), s.Font("monospace"), s.TextColor(colorTextPrimary), s.NoWrap(true))
	gridNull      = s.Of(gridCell, s.Italic(true), s.TextColor(colorTextTertiary))
	gridRowNum    = s.Of(s.FontSize(11), s.Font("monospace"), s.TextColor(colorTextTertiary), s.NoWrap(true))
	emptyWork     = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24))
)

// workspace is the tab strip and the active query tab.
func (a *App) workspace() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(tabStrip).Children(func() {
			ui.For(a.visibleTabs, func(t *workspaceTab) string { return t.id }, a.tabItem)
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("menu.newQuery")).Tooltip(bridge.Tr("menu.newQuery")).
				OnClick(a.newQueryForSelected).Children(func() {
				ui.Icon(icons.plus).Style(s.Width(14), s.Height(14))
			})
		})
		ui.Show(func() bool { return a.activeTab() != nil }, func() {
			ui.DynamicOn(func() string { return a.activeTabID.Get() }, func(id string) {
				tab := a.tabByID(id)
				switch {
				case tab == nil:
					return
				case tab.kind == tabTable:
					a.tablePane(tab)
				case tab.kind == tabTables:
					a.tablesPane(tab)
				default:
					a.queryPane(tab)
				}
			})
		}, func() {
			a.emptyWorkspace()
		})
	})
}

func (a *App) emptyWorkspace() {
	ui.Column().Style(emptyWork).Children(func() {
		ui.Text(bridge.Tr("workspace.runHint")).Style(resultHint)
		ui.PrimaryButton(bridge.Tr("menu.newQuery")).OnClick(a.newQueryForSelected)
	})
}

func (a *App) tabItem(t *workspaceTab) {
	active := func() bool { return a.activeTabID.Get() == t.id }
	row := ui.Row().Style(tabBase, s.When(active, tabActive)).
		Role(ui.RoleTab).Focusable().Label(func() string { return t.title.Get() }).
		ContextMenu(func(m *ui.Menu) {
			m.Item(bridge.Tr("tab.close")).OnClick(func() { a.requestCloseTab(t) })
			m.Separator()
			m.Item(bridge.Tr("tab.closeOthers")).OnClick(func() { a.closeOtherTabs(t) })
			m.Item(bridge.Tr("tab.closeLeft")).OnClick(func() { a.closeTabsLeft(t) })
			m.Item(bridge.Tr("tab.closeRight")).OnClick(func() { a.closeTabsRight(t) })
		}).
		OnClick(func() { a.activateTab(t.id) })
	row.Children(func() {
		icon := icons.newQuery
		switch t.kind {
		case tabTable:
			icon = icons.structureSync
		case tabTables:
			icon = icons.database
		}
		ui.Icon(icon).Style(tabIcon)
		ui.Text(func() string { return t.title.Get() }).Style(tabText, s.When(active,
			s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary)))
		ui.Show(func() bool { return t.dirty() }, func() {
			ui.Box().Style(dirtyDot)
		}, func() {})
		ui.Box().Style(tabClose).Role(ui.RoleButton).Focusable().
			Label(bridge.Tr("common.close")).Tooltip(bridge.Tr("common.close")).
			OnClick(func() { a.requestCloseTab(t) }).Children(func() {
			ui.Icon(icons.close).Style(s.Width(11), s.Height(11))
		})
	})
}

func (a *App) queryPane(t *workspaceTab) {
	if t == nil {
		return
	}
	ui.SplitVertical(a.editorSplit,
		func() { a.editorPane(t) },
		func() { a.resultPane(t) },
	).Reset(300).
		Limits(ui.SplitLimits{FirstMin: 120, SecondMin: 120}).
		Style(s.Grow(1), s.MinHeight(0))
}

func (a *App) editorPane(t *workspaceTab) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical)).Children(func() {
		a.queryToolbar(t)
		editor.View(t.state).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Focus()
	})
}

func (a *App) queryToolbar(t *workspaceTab) {
	running := func() bool { return t.status.Get() == int(queryRunning) }
	ui.Row().Style(queryBar).Children(func() {
		a.viewButton(bridge.Tr("workspace.run"), func() { a.runQuery(t, false) })
		ui.Box().Style(viewBtn).Disabled(func() bool {
			return t.state.SelectedText() == ""
		}).OnClick(func() { a.runQuery(t, true) }).Children(func() {
			ui.Text(func() string { return bridge.Tr("workspace.runSelection") }).Style(s.NoWrap(true))
		})
		ui.Show(running, func() {
			ui.Box().Style(viewBtn).OnClick(func() {
				if t.cancel != nil {
					t.cancel()
				}
			}).Children(func() {
				ui.Text(bridge.Tr("workspace.cancel")).Style(s.NoWrap(true))
			})
		}, func() {})
		a.viewButton(bridge.Tr("menu.explain"), func() { a.explainQuery(t) })
		a.viewButton(bridge.Tr("workspace.format"), func() { a.formatQuery(t) })
		ui.Select(t.nsPick, func() []string { return a.namespaceOptions(t) }).
			Style(s.Width(150), s.Height(22), s.FontSize(11)).
			Label(bridge.Tr("workspace.namespace")).
			Disabled(func() bool { return t.txOn.Get() }).
			OnChange(func() { a.pickNamespace(t) })
		a.viewButton(bridge.Tr("workspace.saveSql"), func() {
			if t.savedID != "" {
				a.saveQueryAs(t, t.savedName)
				return
			}
			a.saveSQL.Set(t)
		})
		a.viewButton(bridge.Tr("export.button"), func() { a.openQueryExport(t) })
		ui.Show(func() bool { return t.txOn.Get() }, func() {
			ui.Text(bridge.Tr("workspace.txActive")).Style(viewStatus)
			a.viewButton(bridge.Tr("workspace.commit"), func() { a.commitTransaction(t) })
			a.viewButton(bridge.Tr("workspace.rollback"), func() { a.rollbackTransaction(t) })
		}, func() {
			a.viewButton(bridge.Tr("workspace.manualTx"), func() { a.beginTransaction(t) })
		})
		ui.Box().Style(s.Grow(1))
		ui.Show(running, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		ui.Text(func() string { return queryStatusText(t) }).Style(viewStatus, s.MaxWidth(420),
			s.TextColor(func() s.Color {
				if t.status.Get() == int(queryError) {
					return colorDanger
				}
				return colorTextSecondary
			})).Tooltip(func() string {
			if t.status.Get() == int(queryError) {
				return t.message.Get()
			}
			return ""
		})
	})
}

func (a *App) viewButton(label string, onClick func()) {
	ui.Box().Style(viewBtn).Role(ui.RoleButton).Focusable().Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
}

func queryStatusText(t *workspaceTab) string {
	if t == nil {
		return ""
	}
	switch queryStatus(t.status.Get()) {
	case queryRunning:
		return bridge.Tr("workspace.running")
	case queryCanceled:
		return bridge.Tr("workspace.canceled")
	case queryError:
		return t.message.Get()
	case queryDone:
		if !t.isResult.Get() {
			return tr("workspace.affectedCount", "n", fmt.Sprint(t.affected.Get())) +
				" · " + tr("workspace.elapsed", "ms", fmt.Sprint(t.elapsed.Get()))
		}
		text := tr("workspace.rowsCount", "n", fmt.Sprint(t.total.Get()))
		if t.truncated.Get() {
			text = tr("workspace.rowsLimited", "n", fmt.Sprint(t.total.Get()))
		} else if t.more.Get() {
			text = tr("workspace.rowsPartial", "n", fmt.Sprint(t.total.Get()))
		}
		return text + " · " + tr("workspace.elapsed", "ms", fmt.Sprint(t.elapsed.Get()))
	}
	return ""
}

// --- results -----------------------------------------------------------------

func (a *App) resultPane(t *workspaceTab) {
	status := func() queryStatus { return queryStatus(t.status.Get()) }
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical), s.Background(colorContent),
		s.MinHeight(0)).Children(func() {
		ui.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool { return status() == queryRunning }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Spinner().Style(s.Width(16), s.Height(16))
					ui.Text(bridge.Tr("workspace.running")).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool { return status() == queryError }, func() {
				ui.ScrollView().Style(s.Grow(1)).Children(func() {
					ui.Text(func() string { return t.message.Get() }).Style(resultError).Selectable()
				})
			}, func() {})
			ui.Show(func() bool { return status() == queryCanceled }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Text(bridge.Tr("workspace.canceled")).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool {
				return status() == queryDone && !t.isResult.Get()
			}, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Text(func() string {
						return tr("workspace.affectedCount", "n", fmt.Sprint(t.affected.Get()))
					}).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool {
				return status() == queryDone && t.isResult.Get() && t.total.Get() == 0
			}, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Text(bridge.Tr("workspace.noRows")).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool {
				return status() == queryDone && t.isResult.Get() && t.total.Get() > 0
			}, func() {
				ui.DynamicOn(func() int { return t.shape.Get() }, func(int) { a.resultGrid(t) })
			}, func() {})
			ui.Show(func() bool { return status() == queryIdle }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Text(bridge.Tr("workspace.runHint")).Style(resultHint)
				})
			}, func() {})
		})
		ui.Show(func() bool {
			return status() == queryDone && t.isResult.Get()
		}, func() {
			a.resultFooter(t)
		}, func() {})
	})
}

func (a *App) resultGrid(t *workspaceTab) {
	cols := t.columns.Peek()
	tableCols := make([]ui.TableColumn, 0, len(cols)+1)
	tableCols = append(tableCols, ui.TableColumn{Title: "#", Width: 48, Align: s.End, RowHeader: true})
	for i, c := range cols {
		tableCols = append(tableCols, ui.TableColumn{
			Title: c.Name,
			ID:    "c" + fmt.Sprint(i),
			Width: 140, MinWidth: 70,
		})
	}
	ui.Table(t.rows, func(r queryRow) int { return r.index }, tableCols, func(r queryRow, col int) {
		if col == 0 {
			ui.Text(fmt.Sprint(r.index + 1)).Style(gridRowNum)
			return
		}
		idx := col - 1
		if idx >= len(r.cells) {
			return
		}
		v := r.cells[idx]
		if v == nil {
			ui.Text("NULL").Style(gridNull)
			return
		}
		ui.Text(displayCell(v)).Style(gridCell)
	}).RowHeight(24).
		Select(t.selected).
		CellMenu(func(m *ui.Menu, r queryRow, col int) {
			if col == 0 || col-1 >= len(r.cells) {
				return
			}
			value := displayCell(r.cells[col-1])
			m.Item(bridge.Tr("common.copy")).OnClick(func() {
				bridge.SetClipboardText(value)
			})
		}).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
}

func (a *App) resultFooter(t *workspaceTab) {
	ui.Row().Style(resultFooter).Children(func() {
		ui.Text(func() string { return queryStatusText(t) }).Style(viewStatus)
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return t.more.Get() }, func() {
			ui.Button(bridge.Tr("workspace.loadMore")).Style(s.Height(22), s.FontSize(11)).
				Disabled(func() bool { return t.fetching.Get() }).
				OnClick(func() { a.fetchMore(t) })
		}, func() {})
	})
}

// displayCell formats one value for the grid and the clipboard.
func displayCell(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case string:
		return firstLine(x)
	case []byte:
		return fmt.Sprintf("bytes(%d)", len(x))
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return firstLine(fmt.Sprint(x))
	}
}

func firstLine(sv string) string {
	if i := strings.IndexAny(sv, "\r\n"); i >= 0 {
		return sv[:i] + "…"
	}
	return sv
}

// --- dialogs -----------------------------------------------------------------

func (a *App) tabDialogs() {
	ui.DialogFor(a.closeTab, func(t *workspaceTab, panel ui.Element) {
		panel.Style(s.Width(400))
		close := func() { a.closeTab.Set(nil) }
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(bridge.Tr("workspace.closeTitle")).Style(s.FontSize(15), s.FontWeight(s.Semibold))
			ui.Text(tr("workspace.closeMessage", "name", t.title.Peek())).Style(welcomeHint)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.Button(bridge.Tr("workspace.discard")).Style(s.TextColor(colorDanger)).OnClick(func() {
					close()
					a.closeTabNow(t)
				})
			})
		})
	})

	ui.DialogFor(a.saveSQL, func(t *workspaceTab, panel ui.Element) {
		panel.Style(s.Width(420))
		initial := t.savedName
		if initial == "" {
			initial = t.title.Peek()
		}
		name := ui.NewSignal(initial)
		close := func() { a.saveSQL.Set(nil) }
		save := func() { a.saveQueryAs(t, name.Peek()) }
		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(bridge.Tr("workspace.saveTitle")).Style(s.FontSize(15), s.FontWeight(s.Semibold))
			input := ui.TextInput(name).Placeholder(bridge.Tr("workspace.saveName")).OnSubmit(save).Label(bridge.Tr("workspace.saveName"))
			input.Focus()
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("common.save")).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == ""
				}).OnClick(save)
			})
		})
	})
}
