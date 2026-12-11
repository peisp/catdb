package nativeapp

import (
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/bridge"
	"catdb/internal/dbdriver"
)

var (
	tabText  = s.Of(fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true), s.MaxLines(1), s.MaxWidth(150))
	tabClose = s.Of(s.Width(16), s.Height(16), s.Radius(3), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(colorTextTertiary), s.Hover(s.Background(colorHoverFill)))
	dirtyDot = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(colorAccent))
	queryBar = s.Of(s.Height(36), s.NoShrink(true), pad(0, 8), gap(2), s.Align(s.Center),
		s.Background(colorChrome), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	viewBtn = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(24), pad(0, 8), s.Radius(4), gap(5),
		s.Background(s.Transparent), s.Hover(s.Background(colorHoverFill)), s.Pressed(s.Background(colorPressedFill)),
		s.Disabled(s.Opacity(0.4)), fs(12), s.TextColor(colorTextPrimary))
	viewStatus   = s.Of(fs(11), s.TextColor(colorTextSecondary), s.NoWrap(true))
	resultFooter = s.Of(s.Height(28), s.NoShrink(true), pad(0, 10), gap(8), s.Align(s.Center),
		s.Background(colorChrome), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colorSeparator))
	resultHintBox = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), gap(8), pad(20))
	resultHint    = s.Of(fs(12), s.TextColor(colorTextSecondary), s.LineHeight(1.45), s.MaxWidth(420), s.TextAlign(s.Center))
	resultError   = s.Of(resultHint, s.TextColor(colorDanger))
	gridCell      = s.Of(fs(12), s.Font("monospace"), s.TextColor(colorTextPrimary), s.NoWrap(true))
	// NULLs are italic and faded rather than a color of their own, so a
	// chosen cell shows them in its text color too.
	gridNull   = s.Of(gridCell, s.Italic(true), s.Opacity(0.6))
	gridRowNum = s.Of(fs(11), s.Font("monospace"), s.TextColor(colorTextTertiary), s.NoWrap(true))
	emptyWork  = s.Of(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), gap(10), pad(24))
)

// workspace is the tab strip and the active query tab.
func (a *App) workspace() {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(tabStrip).Children(func() {
			// The strip scrolls sideways when the tabs outgrow it, so later
			// tabs stay reachable.
			ui.Row().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1),
				s.Height(s.Fill), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
				ui.For(a.visibleTabs, func(t *workspaceTab) string { return t.id }, a.tabItem)
			})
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
			m.Item(bridge.Tr("tab.moveLeft")).Disabled(!a.canMoveTab(t, -1)).
				OnClick(func() { a.moveTab(t, -1) })
			m.Item(bridge.Tr("tab.moveRight")).Disabled(!a.canMoveTab(t, 1)).
				OnClick(func() { a.moveTab(t, 1) })
			m.Separator()
			m.Item(bridge.Tr("tab.closeOthers")).OnClick(func() { a.closeOtherTabs(t) })
			m.Item(bridge.Tr("tab.closeLeft")).OnClick(func() { a.closeTabsLeft(t) })
			m.Item(bridge.Tr("tab.closeRight")).OnClick(func() { a.closeTabsRight(t) })
			m.Item(bridge.Tr("tab.closeAll")).OnClick(a.closeAllTabs)
		}).
		OnPointer(func(e ui.PointerEvent) {
			// Middle-click closes, as a browser's tabs do.
			if e.Kind == ui.PointerPress && e.Button == 1 {
				a.requestCloseTab(t)
			}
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
	caps := a.driverCaps(t.connID)
	ui.Row().Style(queryBar).Children(func() {
		a.viewButtonWhen(bridge.Tr("workspace.run"), running, func() { a.runQuery(t, false) })
		a.viewButtonWhen(bridge.Tr("workspace.runSelection"), func() bool {
			return running() || t.state.SelectedText() == ""
		}, func() { a.runQuery(t, true) })
		ui.Show(func() bool { return running() || t.fetching.Get() }, func() {
			ui.Box().Style(viewBtn).OnClick(func() { a.cancelQueryWork(t) }).Children(func() {
				ui.Text(bridge.Tr("workspace.cancel")).Style(s.NoWrap(true))
			})
		}, func() {})
		if caps.ExplainPlan {
			a.viewButtonWhen(bridge.Tr("menu.explain"), running, func() { a.explainQuery(t) })
		}
		a.viewButtonWhen(bridge.Tr("workspace.format"), running, func() { a.formatQuery(t) })
		ui.Select(t.nsPick, func() []string { return a.namespaceOptions(t) }).
			Style(s.Width(150), s.Height(22), fs(11)).
			Label(bridge.Tr("workspace.namespace")).
			Disabled(func() bool { return t.txOn.Get() || running() }).
			OnChange(func() { a.pickNamespace(t) })
		ui.Show(func() bool {
			return caps.Schemas && t.db != "" && len(t.nsSchemas.Get()) > 0
		}, func() {
			ui.Select(t.nsSchemaPick, func() []string { return a.schemaOptions(t) }).
				Style(s.Width(130), s.Height(22), fs(11)).
				Label(bridge.Tr("workspace.schema")).
				Disabled(func() bool { return t.txOn.Get() || running() }).
				OnChange(func() { a.pickNamespaceSchema(t) })
		}, func() {})
		a.viewButtonWhen(bridge.Tr("workspace.saveSql"), running, func() {
			if t.savedID != "" {
				a.saveQueryAs(t, t.savedName)
				return
			}
			a.saveSQL.Set(t)
		})
		a.viewButtonWhen(bridge.Tr("export.button"), running, func() { a.openQueryExport(t) })
		if caps.Transactions {
			ui.Show(func() bool { return t.txOn.Get() }, func() {
				ui.Text(bridge.Tr("workspace.txActive")).Style(viewStatus)
				a.viewButtonWhen(bridge.Tr("workspace.commit"), running, func() { a.commitTransaction(t) })
				a.viewButtonWhen(bridge.Tr("workspace.rollback"), running, func() { a.rollbackTransaction(t) })
			}, func() {
				a.viewButtonWhen(bridge.Tr("workspace.manualTx"), running, func() { a.beginTransaction(t) })
			})
		}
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

// driverCaps returns the capabilities of the connection's driver, or zero
// when the profile is gone.
func (a *App) driverCaps(connID string) dbdriver.Capabilities {
	conn, ok := a.m.lookup(connID)
	if !ok {
		return dbdriver.Capabilities{}
	}
	return a.drivers[conn.Driver].Capabilities
}

func (a *App) viewButton(label string, onClick func()) {
	ui.Box().Style(viewBtn).Role(ui.RoleButton).Focusable().Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
}

// viewButtonWhen is viewButton with a disabled binding.
func (a *App) viewButtonWhen(label string, disabled func() bool, onClick func()) {
	ui.Box().Style(viewBtn).Role(ui.RoleButton).Focusable().Label(label).
		Disabled(disabled).OnClick(onClick).Children(func() {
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
		} else if exact := t.exactTotal.Get(); exact >= 0 {
			text = tr("workspace.rowsOf", "n", fmt.Sprint(t.total.Get()), "total", fmt.Sprint(exact))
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
				ui.Column().Style(resultHintBox, gap(4)).Children(func() {
					ui.Text(func() string {
						return tr("workspace.affectedCount", "n", fmt.Sprint(t.affected.Get()))
					}).Style(resultHint)
					ui.Show(func() bool { return t.insertID.Get() > 0 }, func() {
						ui.Text(func() string {
							return tr("workspace.lastInsertID", "n", fmt.Sprint(t.insertID.Get()))
						}).Style(resultHint)
					}, func() {})
					ui.Show(func() bool { return t.stmtCount.Get() > 1 }, func() {
						ui.Text(func() string {
							return tr("workspace.statementCount", "n", fmt.Sprint(t.stmtCount.Get()))
						}).Style(resultHint)
					}, func() {})
					ui.Text(func() string {
						return tr("workspace.elapsed", "ms", fmt.Sprint(t.elapsed.Get()))
					}).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool {
				return status() == queryDone && t.isResult.Get()
			}, func() {
				ui.DynamicOn(func() int { return t.shape.Get() }, func(int) { a.resultGrid(t) })
			}, func() {})
			ui.Show(func() bool { return status() == queryIdle }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Text(bridge.Tr("workspace.runHint")).Style(resultHint)
				})
			}, func() {})
		})
		ui.Show(func() bool { return status() == queryDone && t.pendingResultCount() > 0 }, func() {
			ui.Row().Style(resultFooter, s.NoShrink(true), s.Background(colorAccentSoft)).Children(func() {
				ui.Text(func() string {
					return tr("common.cellsChanged", "n", fmt.Sprint(t.pendingResultCount()))
				}).Style(viewStatus)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return t.resultApplying.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Button(bridge.Tr("common.discard")).Style(s.Height(22), fs(11)).
					Disabled(func() bool { return t.resultApplying.Get() }).
					OnClick(func() { a.revertResultCells(t) })
				ui.PrimaryButton(bridge.Tr("common.save")).Style(s.Height(22), fs(11)).
					Disabled(func() bool { return t.resultApplying.Get() }).
					OnClick(func() { a.saveResultChanges(t) })
			})
		}, func() {})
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
	tableCols = append(tableCols, gridRowHeader())
	for i, c := range cols {
		tableCols = append(tableCols, gridColumn(c, "c"+fmt.Sprint(i), t.aligns.Peek()))
	}
	// The sort orders the rows fetched, as the header's arrow says; the
	// page shows only its slice of them.
	sorted := ui.NewMemoFunc(func() []queryRow { return t.pageRows() }, nil)
	table := ui.Table(sorted, func(r queryRow) int { return r.index }, tableCols, func(r queryRow, col int) {
		idx := col - 1
		align := s.End
		if idx >= 0 && idx < len(cols) {
			align = gridAlign(t.aligns.Peek(), "c"+fmt.Sprint(idx), cols[idx])
		}
		frame := ui.Row().Style(gridCellFrame(align))
		if idx >= 0 {
			id := "c" + fmt.Sprint(idx)
			frame.Style(s.Background(func() s.Color {
				if t.colPick.Get() == id {
					return colorSelectionSoft
				}
				return s.Transparent
			}))
		}
		frame.Children(func() {
			if col == 0 {
				ui.Text(fmt.Sprint(r.index + 1)).Style(gridRowNum)
				return
			}
			if idx >= len(r.cells) {
				return
			}
			v := r.cells[idx]
			if t.canEditResult() && cols[idx].LogicalType != dbdriver.TypeBytes {
				cell := t.resultCellFor(r.index, idx, v, cols[idx])
				key := resultCellKey(r.index, idx)
				ui.Show(func() bool { return t.editKey.Get() == key }, func() {
					input := ui.TextInput(t.editDraft)
					input.OnSubmit(func() { a.commitResultEdit(t, cell) })
					input.OnKey(func(e ui.KeyEvent) bool {
						if e.Key == ui.KeyEscape {
							t.editKey.Set("")
							return true
						}
						return false
					})
					input.OnFocusLeave(func() {
						if t.editKey.Peek() == key {
							a.commitResultEdit(t, cell)
						}
					})
					input.Style(gridEditInput, s.TextAlign(align))
					input.Focus()
					input.SetTextSelection(0, len([]rune(t.editDraft.Peek())))
				}, func() {
					ui.Text(func() string { return cell.text.Get() }).Style(gridCell, s.Grow(1), s.TextAlign(align),
						s.Background(func() s.Color {
							if cell.dirty() {
								return colorAccentSoft
							}
							return s.Transparent
						}),
						s.Italic(func() bool { return cell.null.Get() || cell.orig == nil }),
					)
				})
				return
			}
			if v == nil {
				ui.Text("NULL").Style(gridNull)
				return
			}
			ui.Text(displayCell(v)).Style(gridCell)
		})
	}).RowHeight(24).
		Columns(t.layout).
		SelectMany(t.picked).
		CellSelect(t.cells).
		MenuKeepsSelection().
		CellsStyle(ui.CellsStyle{
			Cell:     colorSelectionSoft,
			CellText: s.Transparent,
			Row:      colorSelectionRow,
			Stripe:   gridStripe,
		}).
		CellMenu(func(m *ui.Menu, r queryRow, col int) {
			a.resultMenuChoose(t, r.index, col)
			if col == 0 {
				a.resultRowMenu(t, m)
				return
			}
			if col-1 >= len(r.cells) || col-1 >= len(cols) {
				return
			}
			m.Item(bridge.Tr("common.copy")).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
				a.copyWithToast(t.resultSelectionText())
			})
			m.Item(bridge.Tr("table.copyRowsColumns")).OnClick(func() {
				a.copyWithToast(t.resultSelectionWithHeader(true))
			})
			m.Item(bridge.Tr("table.copyRow")).OnClick(func() { a.copyResultRows(t, r.index, false) })
			if t.picked.Len() > 1 {
				m.Item(tr("table.copyRowsN", "n", strconv.Itoa(t.picked.Len()))).
					OnClick(func() { a.copyResultRows(t, -1, false) })
			}
			m.Separator()
			m.Item(bridge.Tr("table.viewValue")).OnClick(func() {
				a.openCellView(cols[col-1].Name, r.index+1, r.cells[col-1])
			})
			if t.canEditResult() && cols[col-1].LogicalType != dbdriver.TypeBytes {
				cell := t.resultCellFor(r.index, col-1, r.cells[col-1], cols[col-1])
				if cell.orig != nil && !cell.null.Peek() && !cell.dirty() {
					m.Item(bridge.Tr("table.setNull")).OnClick(func() { a.setResultCellNull(t, cell) })
				}
				if cell.dirty() {
					m.Item(bridge.Tr("table.revertCell")).OnClick(func() {
						cell.null.Set(false)
						cell.text.Set(cell.origText)
						t.pendingRev.Update(func(v int) int { return v + 1 })
					})
				}
			}
			if t.canCopyResultInsert(r.index) {
				m.Item(bridge.Tr("table.copyInsert")).OnClick(func() {
					a.copyWithToast(t.resultInsertSQL(r.index))
				})
				if t.canCopyResultUpdate(r.index) {
					m.Item(bridge.Tr("table.copyUpdate")).OnClick(func() {
						a.copyWithToast(t.resultUpdateSQL(r.index))
					})
				}
			}
		}).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	table.OnActivate(func(r queryRow) {
		ci := gridColumnIndex(t.cells.Peek().Cursor)
		if ci < 0 || ci >= len(cols) || ci >= len(r.cells) {
			return
		}
		if t.canEditResult() && cols[ci].LogicalType != dbdriver.TypeBytes {
			cell := t.resultCellFor(r.index, ci, r.cells[ci], cols[ci])
			a.beginResultEdit(t, cell)
			return
		}
		a.openCellView(cols[ci].Name, r.index+1, r.cells[ci])
	})
	t.resultTable = table
	// The headers order the rows fetched, one column at a time.
	sortState := gridSort{
		order: func(id string) (int, bool) {
			so := t.sort.Get()
			if so.Column == id {
				return 1, so.Descending
			}
			return 0, false
		},
		total: func() int {
			if t.sort.Get().Column != "" {
				return 1
			}
			return 0
		},
		choose: func(id string, desc, add bool) {
			so := t.sort.Peek()
			if so.Column == id && so.Descending == desc {
				t.sort.Set(ui.SortOrder{})
				return
			}
			t.sort.Set(ui.SortOrder{Column: id, Descending: desc})
		},
		clear: func() { t.sort.Set(ui.SortOrder{}) },
	}
	// A chosen cell or row takes the highlight from a header's column.
	ui.Watch(func() ui.ColumnRange { return t.cells.Get() }, func(cr, _ ui.ColumnRange) {
		if cr.All || t.picked.Len() > 0 {
			t.colPick.Set("")
		}
	})
	var heads []gridHeaderCell
	table.HeaderCell(func(cell ui.Element, col int) {
		if col == 0 {
			gridHeader(cell, dbdriver.ColumnMeta{Name: "#"}, "row", s.End, gridSort{}, false, nil, nil)
			heads = append(heads, gridHeaderCell{el: cell})
			return
		}
		if col-1 >= len(cols) {
			return
		}
		id := "c" + fmt.Sprint(col-1)
		gridHeader(cell, cols[col-1], id, gridAlign(t.aligns.Peek(), id, cols[col-1]), sortState, true,
			func(id string) { a.pickResultColumn(t, id) },
			func() bool { return t.colPick.Get() == id })
		heads = append(heads, gridHeaderCell{el: cell, sortable: true})
	})
	ui.WatchFunc(func() ui.TableLayout { return t.layout.Get() }, func(_, _ ui.TableLayout) {
		for _, h := range heads {
			h.el.Style(gridHeaderStyle(h.sortable)...)
		}
	}, ui.TableLayout.Equal)
	table.HeaderMenu(func(m *ui.Menu, col int) {
		if col < 0 || col > len(cols) {
			return
		}
		if col == 0 {
			// The row numbers: a click chooses every row, so the menu does
			// too.
			all := t.rows.Peek()
			if len(all) == 0 {
				return
			}
			keys := make([]int, len(all))
			for i, r := range all {
				keys[i] = r.index
			}
			t.picked.Replace(keys...)
			t.cells.Set(ui.ColumnRange{All: true})
			t.colPick.Set("")
			a.resultRowMenu(t, m)
			return
		}
		id := "c" + fmt.Sprint(col-1)
		a.pickResultColumn(t, id)
		m.Item(bridge.Tr("table.copyColumnName")).OnClick(func() {
			bridge.SetClipboardText(cols[col-1].Name)
		})
		m.Item(bridge.Tr("table.copyColumnValues")).OnClick(func() {
			a.copyWithToast(t.resultColumnText(col-1, false))
		})
		m.Separator()
		gridHeaderAlignMenu(m, t.aligns.Peek(), id, cols[col-1], func(name string) {
			alignResultColumn(t, id, name)
		})
		m.Separator()
		p, desc := 0, false
		if so := t.sort.Peek(); so.Column == id {
			p, desc = 1, so.Descending
		}
		gridSortMenu(m, id, p, desc, sortState)
	})
}

// alignResultColumn places a column of the result, here only: a new run
// starts its columns by their types again.
func alignResultColumn(t *workspaceTab, id, name string) {
	if t == nil {
		return
	}
	aligns := maps.Clone(t.aligns.Peek())
	if aligns == nil {
		aligns = map[string]s.Alignment{}
	}
	if name == "" {
		delete(aligns, id)
	} else {
		aligns[id] = gridAlignValue(name)
	}
	if equalAligns(aligns, t.aligns.Peek()) {
		return
	}
	t.aligns.Set(aligns)
	t.shape.Update(func(v int) int { return v + 1 })
}

func (a *App) resultFooter(t *workspaceTab) {
	sizes := []string{"200", "500", "1000", bridge.Tr("resultFooter.allRows")}
	commitPage := func() {
		n, err := strconv.Atoi(strings.TrimSpace(t.pageText.Peek()))
		if err != nil || n < 1 {
			t.pageText.Set(strconv.Itoa(t.page.Peek()))
			return
		}
		a.goResultPage(t, n)
	}
	ui.Row().Style(resultFooter).Children(func() {
		ui.Select(t.sizeName, sizes).Style(s.Width(80), s.Height(22), fs(11)).
			OnChange(func() { a.resultSizeChanged(t) })
		ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(bridge.Tr("resultFooter.prevPage")).Tooltip(bridge.Tr("resultFooter.prevPage")).
			Disabled(func() bool { return t.page.Get() <= 1 || t.pageSize.Get() == tableAllRows }).
			OnClick(func() { a.goResultPage(t, t.page.Peek()-1) }).Children(func() {
			ui.Icon(icons.chevronDown).Style(s.Width(12), s.Height(12), s.Rotate(90))
		})
		page := ui.TextInput(t.pageText)
		page.OnSubmit(commitPage)
		page.OnFocusLeave(commitPage)
		page.Label(bridge.Tr("table.pageLabel"))
		page.Style(s.Width(44), s.Height(22), fs(11), s.TextAlign(s.Center))
		page.Disabled(func() bool { return t.pageSize.Get() == tableAllRows })
		ui.Show(func() bool {
			return t.exactTotal.Get() > 0 && t.pageSize.Get() != tableAllRows && t.pageSize.Get() > 0
		}, func() {
			ui.Text(func() string {
				size := int64(t.pageSize.Get())
				last := (t.exactTotal.Get() + size - 1) / size
				return "/ " + strconv.FormatInt(last, 10)
			}).Style(viewStatus)
		}, func() {})
		ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(bridge.Tr("resultFooter.nextPage")).Tooltip(bridge.Tr("resultFooter.nextPage")).
			Disabled(func() bool { return t.pageSize.Get() == tableAllRows || !t.hasNextResultPage() }).
			OnClick(func() { a.goResultPage(t, t.page.Peek()+1) }).Children(func() {
			ui.Icon(icons.chevronDown).Style(s.Width(12), s.Height(12), s.Rotate(270))
		})
		ui.Box().Style(statusSep)
		ui.Text(func() string { return queryStatusText(t) }).Style(viewStatus)
		ui.Show(func() bool { return t.sort.Get().Column != "" }, func() {
			ui.Box().Style(statusSep)
			ui.Text(bridge.Tr("workspace.sortedLocally")).Style(viewStatus)
		}, func() {})
		ui.Show(func() bool { return t.fetching.Get() }, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return t.lastSQL.Get() != "" }, func() {
			a.lastSQLButton(t)
			ui.Box().Style(statusSep)
		}, func() {})
		ui.Show(func() bool { return t.exactTotal.Get() < 0 && t.lastSQL.Get() != "" }, func() {
			a.viewButton(bridge.Tr("workspace.countRows"), func() { a.countResultRows(t) })
		}, func() {})
		ui.Show(func() bool { return t.pageSize.Get() == tableAllRows && t.more.Get() }, func() {
			ui.Button(bridge.Tr("workspace.loadMore")).Style(s.Height(22), fs(11)).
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
	ui.DialogFor(a.bulkClose, func(r *bulkCloseRequest, panel ui.Element) {
		panel.Style(s.Width(400))
		close := func() { a.bulkClose.Set(nil) }
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(bridge.Tr("tab.bulkCloseTitle")).Style(fs(15), s.FontWeight(s.Semibold))
			ui.Text(tr("tab.bulkCloseBody", "n", strconv.Itoa(r.dirty))).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.Button(bridge.Tr("tab.discardAndClose")).Style(s.TextColor(colorDanger)).
					OnClick(func() { a.confirmBulkClose(r) })
			})
		})
	})

	ui.DialogFor(a.closeTab, func(t *workspaceTab, panel ui.Element) {
		panel.Style(s.Width(400))
		close := func() { a.closeTab.Set(nil) }
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(bridge.Tr("workspace.closeTitle")).Style(fs(15), s.FontWeight(s.Semibold))
			ui.Text(tr("workspace.closeMessage", "name", t.title.Peek())).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.Button(bridge.Tr("workspace.discard")).Style(s.TextColor(colorDanger)).OnClick(func() {
					close()
					a.closeTabNow(t)
				})
				ui.PrimaryButton(bridge.Tr("workspace.saveAndClose")).OnClick(func() {
					close()
					a.saveThenClose = t
					if t.savedID != "" {
						a.saveQueryAs(t, t.savedName)
						return
					}
					a.saveSQL.Set(t)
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
		close := func() {
			a.saveThenClose = nil
			a.saveSQL.Set(nil)
		}
		save := func() { a.saveQueryAs(t, name.Peek()) }
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(bridge.Tr("workspace.saveTitle")).Style(fs(15), s.FontWeight(s.Semibold))
			input := ui.TextInput(name).Placeholder(bridge.Tr("workspace.saveName")).OnSubmit(save).Label(bridge.Tr("workspace.saveName"))
			input.Focus()
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("common.save")).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == ""
				}).OnClick(save)
			})
		})
	})
}

// displayedRows returns the result rows as the grid shows them: sorted as
// the headers say.
func (t *workspaceTab) displayedRows() []queryRow {
	return sortQueryRows(t.rows.Peek(), t.columns.Peek(), t.sort.Peek())
}

// pickResultColumn highlights a column as a click on its header does, and
// takes the highlight from the rows and cells chosen.
func (a *App) pickResultColumn(t *workspaceTab, id string) {
	if t == nil {
		return
	}
	t.picked.Clear()
	t.cells.Set(ui.ColumnRange{})
	t.colPick.Set(id)
}

// resultMenuChoose chooses the cell or row a right-click opened the menu on,
// unless it is already in the block chosen.
func (a *App) resultMenuChoose(t *workspaceTab, row, col int) {
	if t == nil || t.resultTable == nil {
		return
	}
	if t.resultTable.CellSelected(row, col) {
		return
	}
	t.picked.Replace(row)
	if col == 0 {
		t.cells.Set(ui.ColumnRange{All: true})
		t.colPick.Set("")
		return
	}
	id := "c" + strconv.Itoa(col-1)
	t.cells.Set(ui.ColumnRange{Cursor: id, Anchor: id})
	t.colPick.Set("")
}

// resultRowMenu fills the menu of a right-click on the row numbers or the
// whole rows chosen.
func (a *App) resultRowMenu(t *workspaceTab, m *ui.Menu) {
	n := t.picked.Len()
	if n == 0 {
		return
	}
	label := bridge.Tr("table.copyRow")
	if n > 1 {
		label = tr("table.copyRowsN", "n", strconv.Itoa(n))
	}
	m.Item(label).OnClick(func() { a.copyResultRows(t, -1, false) })
	m.Item(bridge.Tr("table.copyRowsColumns")).OnClick(func() { a.copyResultRows(t, -1, true) })
	if t.canCopyResultInsert(-1) {
		m.Item(bridge.Tr("table.copyInsert")).OnClick(func() { a.copyWithToast(t.resultInsertSQL(-1)) })
		if t.canCopyResultUpdate(-1) {
			m.Item(bridge.Tr("table.copyUpdate")).OnClick(func() { a.copyWithToast(t.resultUpdateSQL(-1)) })
		}
	}
}

// copyResultRows puts the chosen rows (or row) of the result on the
// clipboard, every column, with their names first when header is set.
func (a *App) copyResultRows(t *workspaceTab, row int, header bool) {
	if t == nil {
		return
	}
	a.copyWithToast(t.resultRowsText(row, header))
}

// resultRowsText renders the chosen rows (or row) of the result, every
// column, in the order the grid shows them.
func (t *workspaceTab) resultRowsText(row int, header bool) string {
	cols := t.columns.Peek()
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.Name
	}
	var picked []queryRow
	if row >= 0 {
		for _, r := range t.displayedRows() {
			if r.index == row {
				picked = append(picked, r)
				break
			}
		}
	} else {
		for _, r := range t.displayedRows() {
			if t.picked.PeekHas(r.index) {
				picked = append(picked, r)
			}
		}
	}
	rows := make([][]any, 0, len(picked))
	for _, r := range picked {
		rows = append(rows, r.cells)
	}
	return gridCopyText(names, rows, header)
}

// resultColumnText renders every row of one column of the result, in the
// order the grid shows them.
func (t *workspaceTab) resultColumnText(ci int, header bool) string {
	cols := t.columns.Peek()
	if ci < 0 || ci >= len(cols) {
		return ""
	}
	all := t.displayedRows()
	rows := make([][]any, len(all))
	for i, r := range all {
		var v any
		if ci < len(r.cells) {
			v = r.cells[ci]
		}
		rows[i] = []any{v}
	}
	return gridCopyText([]string{cols[ci].Name}, rows, header)
}

// resultSelectionText is what Copy puts on the clipboard for the result grid:
// the chosen cells, a column picked by its header, or one cell whole.
func (t *workspaceTab) resultSelectionText() string {
	return t.resultSelectionWithHeader(false)
}

// resultSelectionWithHeader is resultSelectionText with the columns' names
// first.
func (t *workspaceTab) resultSelectionWithHeader(header bool) string {
	if t == nil || t.resultTable == nil {
		return ""
	}
	if id := t.colPick.Peek(); id != "" {
		return t.resultColumnText(gridColumnIndex(id), header)
	}
	cols := t.columns.Peek()
	var indexes []int
	for _, id := range t.resultTable.SelectedColumns() {
		if ci := gridColumnIndex(id); ci >= 0 && ci < len(cols) {
			indexes = append(indexes, ci)
		}
	}
	if len(indexes) == 0 {
		return ""
	}
	var picked []queryRow
	for _, r := range t.displayedRows() {
		if t.picked.PeekHas(r.index) {
			picked = append(picked, r)
		}
	}
	names := make([]string, len(indexes))
	for i, ci := range indexes {
		names[i] = cols[ci].Name
	}
	rows := make([][]any, 0, len(picked))
	for _, r := range picked {
		cells := make([]any, len(indexes))
		for i, ci := range indexes {
			if ci < len(r.cells) {
				cells[i] = r.cells[ci]
			}
		}
		rows = append(rows, cells)
	}
	return gridCopyText(names, rows, header)
}

// copyGridSelection copies what the active tab's grid has chosen (Cmd+C).
func (a *App) copyGridSelection() {
	t := a.activeTab()
	if t == nil {
		return
	}
	var text string
	switch t.kind {
	case tabQuery:
		text = t.resultSelectionText()
	case tabTable:
		if t.table != nil {
			text = t.table.selectionText()
		}
	}
	if text != "" {
		bridge.SetClipboardText(text)
	}
}

// lastSQLButton shows the statement behind the result, truncated; a click
// opens it whole with a Copy button.
func (a *App) lastSQLButton(t *workspaceTab) {
	ui.Box().Style(viewBtn, s.Height(22), s.MaxWidth(340)).Role(ui.RoleButton).Focusable().
		Label(bridge.Tr("workspace.viewSql")).Tooltip(func() string { return t.lastSQL.Get() }).
		OnClick(func() { a.openCellView(bridge.Tr("workspace.lastSql"), 0, t.lastSQL.Peek()) }).
		Children(func() {
			ui.Text(func() string { return firstLine(t.lastSQL.Get()) }).Style(viewStatus, s.MaxWidth(320))
		})
}

// tabNeighbor returns the index of the same connection's tab delta places
// away from t, or -1.
func (a *App) tabNeighbor(t *workspaceTab, delta int) (int, int) {
	if t == nil || delta == 0 {
		return -1, -1
	}
	tabs := a.tabs.Peek()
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
		if tabs[j].connID == t.connID {
			return idx, j
		}
	}
	return -1, -1
}

// canMoveTab reports whether a same-connection tab lies in that direction.
func (a *App) canMoveTab(t *workspaceTab, delta int) bool {
	idx, _ := a.tabNeighbor(t, delta)
	return idx >= 0
}

// moveTab swaps a tab with the next tab of its connection, so the tab strip
// order follows.
func (a *App) moveTab(t *workspaceTab, delta int) {
	idx, j := a.tabNeighbor(t, delta)
	if idx < 0 {
		return
	}
	tabs := append([]*workspaceTab(nil), a.tabs.Peek()...)
	tabs[idx], tabs[j] = tabs[j], tabs[idx]
	a.tabs.Set(tabs)
}
