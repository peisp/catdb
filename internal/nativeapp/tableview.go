package nativeapp

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
)

var (
	filterBar = s.Of(s.Height(34), s.NoShrink(true), pad(0, 8), gap(6), s.Align(s.Center),
		s.Background(colorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	filterLabel    = s.Of(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true))
	filterErrorBar = s.Of(pad(4, 8), gap(6), s.NoShrink(true), s.Align(s.Center),
		s.Background(colorDanger.Alpha(0.10)))
	filterErrorText = s.Of(fs(11), s.TextColor(colorDanger))
	sortBar         = s.Of(s.Height(28), s.NoShrink(true), pad(0, 8), gap(6), s.Align(s.Center),
		s.Background(colorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	filterChip  = s.Of(fs(11), s.TextColor(colorTextPrimary), s.NoWrap(true))
	readOnlyBar = s.Of(s.Height(28), s.NoShrink(true), pad(0, 10), gap(6), s.Align(s.Center),
		s.Background(colorAccentSoft))
	readOnlyText  = s.Of(fs(11), s.TextColor(colorTextPrimary), s.NoWrap(true))
	gridEditInput = s.Of(fs(12), s.Font("monospace"), s.TextColor(colorTextPrimary),
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Padding(0), s.Radius(0), s.BorderWidth(0), s.Background(s.Transparent))
	sectionTitle = s.Of(fs(13), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
	sectionBox   = s.Of(pad(10), s.Radius(6), s.BorderWidth(1), s.BorderColor(colorSeparator), s.Background(colorChrome))
	ddlText      = s.Of(fs(12), s.Font("monospace"), s.TextColor(colorTextPrimary))
	structEmpty  = s.Of(fs(12), s.TextColor(colorTextTertiary))
)

// tablePane is one table tab: its view bar, then the data or structure pane.
func (a *App) tablePane(tab *workspaceTab) {
	if tab == nil || tab.table == nil {
		return
	}
	t := tab.table
	if t.creating {
		a.tableViewBar(t)
		a.tableStructurePane(t)
		return
	}
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		a.tableViewBar(t)
		ui.Show(func() bool { return t.mode.Get() == 0 }, func() {
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
				ui.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() { a.tableDataPane(t) })
				ui.Show(func() bool { return t.ddlOpen.Get() }, func() {
					a.tableDDLPanel(t)
				}, func() {})
			})
		}, func() {
			a.tableStructurePane(t)
		})
	})
}

func (a *App) tableViewBar(t *tableState) {
	if t.creating {
		a.createTableBar(t)
		return
	}
	ui.Row().Style(queryBar).Children(func() {
		// The Data and Structure tabs look as the connection editor's do:
		// muted labels, the chosen one underlined in the accent.
		tabs := ui.Tabs(t.mode, bridge.Tr("table.data"), bridge.Tr("table.structure")).
			Style(s.Height(s.Fill), s.Align(s.Stretch), gap(2))
		tabs.OnChange(func() {
			if t.mode.Peek() == 1 {
				a.ensureStructure(t)
			}
		})
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return t.mode.Get() == 0 }, func() {
			ui.Show(t.canEdit, func() {
				ui.Box().Style(viewBtn).Disabled(func() bool {
					return t.pendingCount() > 0 || t.applying.Get()
				}).OnClick(func() { a.beginAddRow(t.tab) }).Children(func() {
					ui.Text(bridge.Tr("table.addRow")).Style(s.NoWrap(true))
				})
			}, func() {})
			ui.Show(t.canEdit, func() {
				ui.Box().Style(viewBtn).Disabled(func() bool {
					return t.picked.Len() == 0 || t.applying.Get()
				}).OnClick(func() { a.tableDeleteSelectedRow(t) }).Children(func() {
					ui.Text(func() string { return a.deleteRowsLabel(t) }).Style(s.NoWrap(true))
				})
			}, func() {})
			ui.Show(func() bool { return t.copySelectionLabel() != "" }, func() {
				ui.Box().Style(viewBtn).Disabled(func() bool {
					return t.browse.Get() == nil || t.applying.Get()
				}).OnClick(func() { a.copyTableSelection(t) }).Children(func() {
					ui.Text(func() string { return t.copySelectionLabel() }).Style(s.NoWrap(true))
				})
			}, func() {})
			ui.Box().Style(viewBtn).Disabled(func() bool {
				return t.applying.Get() || t.inserting.Get()
			}).OnClick(func() { a.importReq.Set(t.tab) }).Children(func() {
				ui.Text(bridge.Tr("import.button")).Style(s.NoWrap(true))
			})
			ui.Box().Style(viewBtn).Disabled(func() bool {
				return t.applying.Get() || t.browse.Get() == nil
			}).OnClick(func() { a.openTableExport(t.tab) }).Children(func() {
				ui.Text(bridge.Tr("export.button")).Style(s.NoWrap(true))
			})
			ui.Show(func() bool { return t.applying.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.PrimaryButton(func() string {
				if n := t.pendingCount(); n > 0 {
					return tr("table.saveChangesN", "n", strconv.Itoa(n))
				}
				return bridge.Tr("table.saveChanges")
			}).Style(s.Height(24), fs(12), pad(0, 10)).Disabled(func() bool {
				return t.applying.Get() || t.pendingCount() == 0
			}).OnClick(func() { a.saveTableChanges(t) })
			ui.Show(func() bool { return t.pendingCount() > 0 }, func() {
				a.viewButton(bridge.Tr("table.discard"), func() { a.reloadTableData(t) })
			}, func() {})
			columns := ui.Box().Style(viewBtn).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("table.columns")).Tooltip(bridge.Tr("table.columns")).
				OnClick(func() {
					a.ensureStructure(t)
					t.columnsOpen.Set(!t.columnsOpen.Peek())
				}).Children(func() {
				ui.Text(bridge.Tr("table.columns")).Style(s.NoWrap(true))
				ui.Icon(icons.chevronDown).Style(s.Width(10), s.Height(10), s.TextColor(colorTextSecondary))
			})
			ui.Popover(columns, t.columnsOpen, func(panel ui.Element) {
				panel.Style(s.Width(340), s.MaxHeight(420))
				a.tableColumnsPanel(t, panel)
			}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
			ui.Box().Style(viewBtn).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("structure.ddl")).Tooltip(bridge.Tr("structure.ddl")).
				Style(s.Background(func() s.Color {
					if t.ddlOpen.Get() {
						return colorAccentSoft
					}
					return s.Transparent
				})).
				OnClick(func() {
					if !t.ddlOpen.Peek() {
						a.ensureStructure(t)
					}
					t.ddlOpen.Set(!t.ddlOpen.Peek())
				}).Children(func() {
				ui.Text("DDL").Style(s.NoWrap(true))
			})
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("objectTree.refreshTree")).Tooltip(bridge.Tr("objectTree.refreshTree")).
				Disabled(func() bool { return t.loading.Get() || t.pendingCount() > 0 }).
				OnClick(func() { a.reloadTableData(t) }).Children(func() {
				ui.Icon(icons.refresh).Style(s.Width(14), s.Height(14))
			})
		}, func() {
			ui.Show(func() bool { return t.editingCols.Get() }, func() {
				ui.Box().Style(viewBtn).Disabled(func() bool {
					return t.planning.Get() || t.altering.Get()
				}).OnClick(func() { a.previewStructureEdit(t) }).Children(func() {
					ui.Text(bridge.Tr("structure.applyPlan")).Style(s.NoWrap(true))
				})
				ui.Box().Style(viewBtn).Disabled(func() bool {
					return t.planning.Get() || t.altering.Get()
				}).OnClick(func() { a.cancelStructureEdit(t) }).Children(func() {
					ui.Text(bridge.Tr("common.cancel")).Style(s.NoWrap(true))
				})
			}, func() {
				ui.Box().Style(viewBtn).Disabled(func() bool {
					return t.structLoading.Get() || !t.structLoaded.Get()
				}).OnClick(func() { a.startStructureEdit(t) }).Children(func() {
					ui.Text(bridge.Tr("structure.editColumns")).Style(s.NoWrap(true))
				})
			})
			ui.Show(func() bool { return t.planning.Get() || t.altering.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("objectTree.refreshTree")).Tooltip(bridge.Tr("objectTree.refreshTree")).
				Disabled(func() bool { return t.structLoading.Get() || t.editingCols.Get() }).
				OnClick(func() { a.reloadStructure(t) }).Children(func() {
				ui.Icon(icons.refresh).Style(s.Width(14), s.Height(14))
			})
			ui.MenuButton("⋯", func(m *ui.Menu) {
				m.Item(bridge.Tr("table.renameTable")).OnClick(func() { a.askRenameTable(t) })
				m.Item(bridge.Tr("table.truncateTable")).OnClick(func() { a.askTruncateTable(t) })
				m.Separator()
				m.Item(bridge.Tr("table.dropTable")).Danger().OnClick(func() { a.askDropTable(t) })
			}).Style(s.Width(26), s.Height(24), fs(12))
		})
	})
}

func (a *App) createTableBar(t *tableState) {
	ui.Row().Style(queryBar).Children(func() {
		ui.Text(bridge.Tr("structure.newTable")).Style(sectionTitle)
		ui.TextInput(t.name).Placeholder(bridge.Tr("structure.tableName")).
			Label(bridge.Tr("structure.tableName")).
			Style(s.Width(240), s.Height(24), fs(12))
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return t.planning.Get() || t.altering.Get() }, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		a.viewButton(bridge.Tr("structure.createTable"), func() { a.previewCreateTable(t) })
		a.viewButton(bridge.Tr("common.cancel"), func() { a.closeTabNow(t.tab) })
	})
}

func (a *App) tableDataPane(t *tableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(filterBar).Children(func() {
			ui.Text(bridge.Tr("table.filterWhereLabel")).Style(filterLabel)
			a.sqlFragmentInput(t, t.where, false, t.whereSuggest).
				Placeholder(bridge.Tr("table.filterWhereHint")).
				OnSubmit(func() { a.tableApplyFilter(t) }).
				Label(bridge.Tr("table.filterWhere")).
				Style(s.Grow(1), s.Height(24), fs(12))
			ui.Box().Style(iconButton, s.Width(18), s.Height(18), s.Radius(3)).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("table.clearWhere")).Tooltip(bridge.Tr("table.clearWhere")).
				Disabled(func() bool { return t.where.Get() == "" || t.pendingCount() > 0 || t.loading.Get() }).
				OnClick(func() {
					t.where.Set("")
					a.tableApplyFilter(t)
				}).Children(func() {
				ui.Icon(icons.close).Style(s.Width(9), s.Height(9))
			})
			ui.Text(bridge.Tr("table.filterOrderLabel")).Style(filterLabel)
			a.sqlFragmentInput(t, t.orderBy, true, t.orderSuggest).
				Placeholder(bridge.Tr("table.filterOrderHint")).
				OnSubmit(func() { a.tableApplyFilter(t) }).
				Label(bridge.Tr("table.filterOrder")).
				Style(s.Grow(1), s.Height(24), fs(12))
			ui.Box().Style(iconButton, s.Width(18), s.Height(18), s.Radius(3)).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("table.clearOrder")).Tooltip(bridge.Tr("table.clearOrder")).
				Disabled(func() bool { return t.orderBy.Get() == "" || t.pendingCount() > 0 || t.loading.Get() }).
				OnClick(func() {
					t.orderBy.Set("")
					a.tableApplyFilter(t)
				}).Children(func() {
				ui.Icon(icons.close).Style(s.Width(9), s.Height(9))
			})
			a.tableHistoryButton(t)
			ui.Box().Style(viewBtn).Disabled(func() bool {
				return t.pendingCount() > 0 || t.loading.Get()
			}).OnClick(func() { a.tableApplyFilter(t) }).Children(func() {
				ui.Text(bridge.Tr("table.filterApply")).Style(s.NoWrap(true))
			})
			ui.Box().Style(viewBtn).Disabled(func() bool {
				return t.pendingCount() > 0 || t.loading.Get()
			}).OnClick(func() { a.tableClearFilter(t) }).Children(func() {
				ui.Text(bridge.Tr("table.filterClear")).Style(s.NoWrap(true))
			})
		})
		ui.Show(func() bool { return t.filterErr.Get() != "" }, func() {
			ui.Row().Style(filterErrorBar).Children(func() {
				ui.Text(func() string {
					return tr("table.filterFailed", "error", t.filterErr.Get())
				}).Style(filterErrorText, s.Grow(1)).Selectable()
				ui.Box().Style(iconButton, s.Width(18), s.Height(18), s.Radius(4)).
					Role(ui.RoleButton).Focusable().
					Label(bridge.Tr("common.close")).Tooltip(bridge.Tr("common.close")).
					OnClick(func() { t.filterErr.Set("") }).Children(func() {
					ui.Icon(icons.close).Style(s.Width(9), s.Height(9), s.TextColor(colorTextTertiary))
				})
			})
		})
		ui.Show(func() bool { return len(t.sort.Get()) > 0 }, func() { a.tableSortBar(t) })
		ui.Show(func() bool {
			br := t.browse.Get()
			return br != nil && (!br.HasUniqueKey || len(br.PrimaryKey) == 0) && !t.loading.Get()
		}, func() {
			ui.Row().Style(readOnlyBar).Children(func() {
				ui.Icon(icons.lock).Style(s.Width(12), s.Height(12), s.TextColor(colorTextSecondary))
				ui.Text(bridge.Tr("table.readOnlyBanner")).Style(readOnlyText)
			})
		}, func() {})
		ui.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool { return t.loading.Get() }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Spinner().Style(s.Width(16), s.Height(16))
					ui.Text(bridge.Tr("objectTree.loading")).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool { return !t.loading.Get() && t.err.Get() != "" }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Text(func() string { return tr("table.browseFailed", "error", t.err.Get()) }).Style(resultError).Selectable()
					ui.Button(bridge.Tr("sidebar.retry")).OnClick(func() { a.loadTableData(t) })
				})
			}, func() {})
			ui.Show(func() bool {
				return !t.loading.Get() && t.err.Get() == "" && t.browse.Get() != nil
			}, func() {
				ui.DynamicOn(func() int { return t.gridRev.Get() }, func(int) { a.tableGrid(t) })
			}, func() {})
			ui.Show(func() bool {
				br := t.browse.Get()
				return !t.loading.Get() && t.err.Get() == "" && br != nil && len(br.Rows) == 0
			}, func() {
				ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
					s.Align(s.Center), s.Justify(s.Center), gap(8)).Children(func() {
					ui.Text(bridge.Tr("workspace.noRows")).Style(resultHint)
					ui.Text(bridge.Tr("table.emptyHint")).Style(viewStatus)
				})
			}, func() {})
		})
		a.tableFooter(t)
	})
}

// tableHistoryButton opens the filters the table ran, newest first; a click
// puts one back in the inputs and runs it.
func (a *App) tableHistoryButton(t *tableState) {
	ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
		Label(bridge.Tr("table.filterHistory")).Tooltip(bridge.Tr("table.filterHistory")).
		Disabled(func() bool { return len(t.history.Get()) == 0 }).
		Menu(func(m *ui.Menu) {
			for _, e := range t.history.Peek() {
				entry := e
				m.Item(filterEntryLabel(entry)).OnClick(func() { a.applyTableFilterEntry(t, entry) })
			}
			if len(t.history.Peek()) > 0 {
				m.Separator()
				m.Item(bridge.Tr("table.clearFilterHistory")).OnClick(func() { a.clearTableFilterHistory(t) })
			}
		}).Children(func() {
		ui.Icon(icons.history).Style(s.Width(13), s.Height(13), s.TextColor(colorTextSecondary))
	})
}

// tableSortBar shows the headers' sort, each column a chip that flips its
// direction or goes.
func (a *App) tableSortBar(t *tableState) {
	ui.Row().Style(sortBar).Children(func() {
		ui.Text(bridge.Tr("table.sortBy")).Style(filterLabel)
		ui.For(t.sort, func(so ui.SortOrder) string { return so.Column }, func(so ui.SortOrder) {
			a.tableSortChip(t, so.Column)
		})
		ui.Box().Style(iconButton, s.Width(18), s.Height(18), s.Radius(4)).
			Role(ui.RoleButton).Focusable().
			Label(bridge.Tr("table.clearSort")).Tooltip(bridge.Tr("table.clearSort")).
			OnClick(func() { a.clearTableSort(t) }).Children(func() {
			ui.Icon(icons.close).Style(s.Width(9), s.Height(9), s.TextColor(colorTextTertiary))
		})
		ui.Box().Style(s.Grow(1))
		ui.Text(bridge.Tr("table.sortExtendHint")).Style(filterLabel)
	})
}

// tableSortChip shows one column of the sort: its name and direction, a
// click flipping the direction, and the cross beside it dropping it.
func (a *App) tableSortChip(t *tableState, id string) {
	name := t.tableColumnName(id)
	descending := func() bool {
		for _, so := range t.sort.Get() {
			if so.Column == id {
				return so.Descending
			}
		}
		return false
	}
	label := tr("table.sortToggle", "column", name)
	ui.Row().Style(s.Height(20), s.Radius(4), s.Background(colorSelectionRow),
		s.NoShrink(true), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Height(s.Fill), pad(0, 6), gap(4), s.Align(s.Center),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(colorSelectionSoft))).
			Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
			OnClick(func() { a.toggleTableSortDirection(t, id) }).Children(func() {
			ui.Text(name).Style(filterChip)
			ui.Icon(icons.chevronDown).Style(s.Width(9), s.Height(9), s.TextColor(colorTextSecondary),
				s.Rotate(func() float32 {
					if descending() {
						return 0
					}
					return 180
				}))
		})
		remove := tr("table.removeSort", "column", name)
		ui.Box().Style(s.Width(16), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(colorSelectionSoft))).
			Role(ui.RoleButton).Focusable().Label(remove).Tooltip(remove).
			OnClick(func() { a.removeTableSort(t, id) }).Children(func() {
			ui.Icon(icons.close).Style(s.Width(8), s.Height(8), s.TextColor(colorTextTertiary))
		})
	})
}

type browseRow struct {
	index int
	cells []any
}

func (a *App) tableGrid(t *tableState) {
	br := t.browse.Peek()
	if br == nil {
		return
	}
	rows := make([]browseRow, len(br.Rows))
	for i, cells := range br.Rows {
		rows[i] = browseRow{index: i, cells: cells}
	}
	// The columns the user hid are left out; dataOf maps a column of the
	// table to its column of the result, the row numbers to -1.
	hidden := t.hidden.Peek()
	visible := make([]int, 0, len(br.Columns))
	for i := range br.Columns {
		if !slices.Contains(hidden, "c"+strconv.Itoa(i)) {
			visible = append(visible, i)
		}
	}
	cols := make([]ui.TableColumn, 0, len(visible)+1)
	cols = append(cols, gridRowHeader())
	for _, di := range visible {
		cols = append(cols, gridColumn(br.Columns[di], "c"+strconv.Itoa(di), t.aligns.Peek()))
	}
	dataOf := make([]int, len(cols))
	dataOf[0] = -1
	for k, di := range visible {
		dataOf[k+1] = di
	}
	// The headers read and change the sort: Shift-click adds a column.
	sortState := gridSort{
		order: func(id string) (int, bool) {
			for i, so := range t.sort.Get() {
				if so.Column == id {
					return i + 1, so.Descending
				}
			}
			return 0, false
		},
		total:  func() int { return len(t.sort.Get()) },
		choose: func(id string, desc, add bool) { a.tableChooseSort(t, id, desc, add) },
		clear:  func() { a.clearTableSort(t) },
		extend: true,
	}
	table := ui.Table(rows, func(r browseRow) int { return r.index }, cols, func(r browseRow, col int) {
		di := dataOf[col]
		align := s.End
		if di >= 0 && di < len(br.Columns) {
			align = gridAlign(t.aligns.Peek(), "c"+strconv.Itoa(di), br.Columns[di])
		}
		frame := ui.Row().Style(gridCellFrame(align))
		if di >= 0 {
			id := "c" + strconv.Itoa(di)
			frame.Style(s.Background(func() s.Color {
				if t.colPick.Get() == id {
					return colorSelectionSoft
				}
				return s.Transparent
			}))
		}
		frame.Children(func() {
			if col == 0 {
				ui.Row().Style(gap(3), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return t.rowDirty(r.index) }, func() {
						ui.Box().Style(s.Width(4), s.Height(4), s.Radius(2), s.Background(colorAccent))
					}, func() {})
					ui.Text(strconv.Itoa(r.index+1)).Style(gridRowNum,
						s.Strikethrough(func() bool { return t.isDeleted(r.index) }),
						s.TextColor(func() s.Color {
							if t.isDeleted(r.index) {
								return colorDanger
							}
							return colorTextTertiary
						}),
					)
				})
				return
			}
			if di < 0 || di >= len(br.Columns) || di >= len(r.cells) {
				return
			}
			v := r.cells[di]
			cell := t.cellFor(r.index, di+1, v, br.Columns[di])
			ui.Show(func() bool { return t.isDeleted(r.index) }, func() {
				ui.Text(displayCell(v)).Style(gridCell, s.Opacity(0.5), s.Strikethrough(true))
			}, func() {
				if cell.editable {
					key := cellKey(r.index, di+1)
					ui.Show(func() bool { return t.editKey.Get() == key }, func() {
						input := ui.TextInput(t.editDraft).
							OnSubmit(func() { a.commitTableCell(t, cell) })
						input.OnKey(func(e ui.KeyEvent) bool {
							switch e.Key {
							case ui.KeyEscape:
								a.cancelTableCell(t)
								return true
							case ui.KeyTab:
								a.commitTableCell(t, cell)
								a.moveTableCell(t, cell, e.Mods&ui.Shift != 0)
								return true
							}
							return false
						})
						// Clicking another cell or a toolbar button commits
						// what was typed, as leaving the editor does in a
						// spreadsheet; Escape already closed it, so this sees
						// the key cleared and does nothing then.
						input.OnFocusLeave(func() {
							if t.editKey.Peek() == key {
								a.commitTableCell(t, cell)
							}
						})
						input.Style(gridEditInput, s.TextAlign(align))
						input.Focus()
						input.SetTextSelection(0, len([]rune(t.editDraft.Peek())))
					}, func() {
						ui.Text(func() string { return cell.text.Get() }).Style(gridCell, s.Grow(1),
							s.TextAlign(align),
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
		})
	}).RowHeight(24).
		Columns(t.layout).
		SelectMany(t.picked).
		CellSelect(t.block).
		MenuKeepsSelection().
		CellsStyle(ui.CellsStyle{
			Cell:     colorSelectionSoft,
			CellText: s.Transparent,
			Row:      colorSelectionRow,
			Stripe:   gridStripe,
		}).
		CellMenu(func(m *ui.Menu, r browseRow, col int) {
			di := -1
			if col >= 0 && col < len(dataOf) {
				di = dataOf[col]
			}
			a.tableMenuChoose(t, r.index, col, di)
			if di < 0 {
				a.tableRowMenu(t, m)
				return
			}
			if di >= len(r.cells) || di >= len(br.Columns) {
				return
			}
			v := r.cells[di]
			cell := t.cellFor(r.index, di+1, v, br.Columns[di])
			m.Item(bridge.Tr("common.copy")).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
				if text := t.selectionText(); text != "" {
					bridge.SetClipboardText(text)
					return
				}
				bridge.SetClipboardText(copyCell(cellValueOf(cell, v)))
			})
			m.Item(bridge.Tr("table.copyRowsColumns")).OnClick(func() {
				a.copyTableSelectionWithHeader(t)
			})
			if t.canCopyInsert(false) {
				m.Item(bridge.Tr("table.copyInsert")).OnClick(func() { a.copyWithToast(t.insertSQL(false)) })
				if t.canCopyUpdate(false) {
					m.Item(bridge.Tr("table.copyUpdate")).OnClick(func() { a.copyWithToast(t.updateSQL(false)) })
				}
			}
			m.Item(bridge.Tr("table.copyRow")).OnClick(func() { a.copyTableRows(t, r.index, false) })
			if t.picked.Len() > 1 {
				m.Item(tr("table.copyRowsN", "n", strconv.Itoa(t.picked.Len()))).
					OnClick(func() { a.copyTableRows(t, -1, false) })
			}
			m.Separator()
			m.Item(bridge.Tr("table.viewValue")).OnClick(func() {
				a.openCellView(br.Columns[di].Name, r.index+1, cellValueOf(cell, v))
			})
			if cell.editable && longTextType(br.Columns[di].LogicalType) {
				m.Item(bridge.Tr("table.editValue")).OnClick(func() { a.openCellEdit(t, cell) })
			}
			if t.deleted[r.index] || !cell.editable {
				return
			}
			if t.canEdit() {
				m.Separator()
				label := bridge.Tr("table.deleteRow")
				if t.picked.Len() > 1 {
					label = tr("table.deleteRowsN", "n", strconv.Itoa(t.picked.Len()))
				}
				m.Item(label).OnClick(func() { a.tableDeleteSelectedRow(t) })
			}
			if !cell.null.Peek() {
				m.Item(bridge.Tr("table.setNull")).OnClick(func() {
					a.setCellNull(t, cell)
				})
			}
			if cell.dirty() {
				m.Separator()
				m.Item(bridge.Tr("table.revertCell")).OnClick(func() {
					a.revertTableCell(t, cell)
				})
			}
		}).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	t.tableEl = table
	table.OnKey(func(e ui.KeyEvent) bool {
		if e.Key == ui.KeyV && e.Mods&ui.Cmd != 0 && t.editKey.Peek() == "" {
			a.pasteTableCells(t)
			return true
		}
		return false
	})
	// A chosen cell or row takes the highlight from a header's column.
	ui.Watch(func() ui.ColumnRange { return t.block.Get() }, func(cr, _ ui.ColumnRange) {
		if cr.All || t.picked.Len() > 0 {
			t.colPick.Set("")
		}
	})
	table.OnActivate(func(r browseRow) {
		ci := gridColumnIndex(t.block.Peek().Cursor)
		if ci < 0 || ci >= len(br.Columns) || ci >= len(r.cells) || t.isDeleted(r.index) {
			return
		}
		t.selected.Set(r.index)
		cell := t.cellFor(r.index, ci+1, r.cells[ci], br.Columns[ci])
		if cell.editable {
			if longTextType(br.Columns[ci].LogicalType) {
				a.openCellEdit(t, cell)
				return
			}
			a.beginCellEdit(t, cell)
			return
		}
		a.openCellView(br.Columns[ci].Name, r.index+1, cellValueOf(cell, r.cells[ci]))
	})
	var heads []gridHeaderCell
	table.HeaderCell(func(cell ui.Element, col int) {
		di := dataOf[col]
		if di < 0 {
			gridHeader(cell, dbdriver.ColumnMeta{Name: "#"}, "row", s.End, gridSort{}, false, nil, nil)
			heads = append(heads, gridHeaderCell{el: cell})
			return
		}
		if di >= len(br.Columns) {
			return
		}
		id := "c" + strconv.Itoa(di)
		meta := br.Columns[di]
		meta.IsPrimaryKey = slices.Contains(br.PrimaryKey, meta.Name)
		gridHeader(cell, meta, id, gridAlign(t.aligns.Peek(), id, meta), sortState, true,
			func(id string) { a.pickTableColumn(t, id) },
			func() bool { return t.colPick.Get() == id })
		heads = append(heads, gridHeaderCell{el: cell, sortable: true})
	})
	// The columns as the user arranges them, kept per table. A move resets
	// the headers' own style, so put it back with the arrangement.
	ui.WatchFunc(func() ui.TableLayout { return t.layout.Get() }, func(l, _ ui.TableLayout) {
		a.saveTableLayout(t, l)
		for _, h := range heads {
			h.el.Style(gridHeaderStyle(h.sortable)...)
		}
	}, ui.TableLayout.Equal)
	table.HeaderMenu(func(m *ui.Menu, col int) {
		if col < 0 || col >= len(dataOf) {
			a.tableHeaderBlankMenu(t, m)
			return
		}
		di := dataOf[col]
		if di < 0 {
			// The row numbers: a click chooses every row, so the menu does
			// too.
			br := t.browse.Peek()
			if br == nil || len(br.Rows) == 0 {
				return
			}
			rows := make([]int, len(br.Rows))
			for i := range rows {
				rows[i] = i
			}
			t.picked.Replace(rows...)
			t.block.Set(ui.ColumnRange{All: true})
			t.colPick.Set("")
			a.tableRowMenu(t, m)
			return
		}
		if di >= len(br.Columns) {
			return
		}
		id := "c" + strconv.Itoa(di)
		a.pickTableColumn(t, id)
		m.Item(bridge.Tr("table.copyColumnName")).OnClick(func() {
			bridge.SetClipboardText(br.Columns[di].Name)
		})
		m.Item(bridge.Tr("table.copyColumnValues")).OnClick(func() { a.copyTableColumn(t, di, false) })
		m.Separator()
		gridHeaderAlignMenu(m, t.aligns.Peek(), id, br.Columns[di], func(name string) {
			a.alignTableColumn(t, id, name)
		})
		m.Separator()
		p, desc := 0, false
		for i, so := range t.sort.Peek() {
			if so.Column == id {
				p, desc = i+1, so.Descending
				break
			}
		}
		gridSortMenu(m, id, p, desc, sortState)
		m.Separator()
		m.Item(bridge.Tr("table.hideColumn")).OnClick(func() { a.toggleTableColumn(t, id) })
		if hidden := t.hidden.Peek(); len(hidden) > 0 {
			m.Item(bridge.Tr("table.showAllColumns")).OnClick(func() { a.showAllTableColumns(t) })
		}
		lay := t.layout.Peek()
		if len(t.aligns.Peek()) > 0 || len(lay.Order) > 0 || len(lay.Widths) > 0 {
			m.Item(bridge.Tr("table.resetColumns")).OnClick(func() { a.resetTableLayout(t) })
		}
	})
}

// cellValueOf shows the pending text when a cell was edited, so copying a
// dirty cell copies what the user typed; the values the grid only shows cut
// short stay whole for the clipboard and the viewer.
func cellValueOf(cell *tableCell, v any) any {
	if cell == nil {
		return v
	}
	if cell.null.Peek() {
		return nil
	}
	if cell.editable && cell.text.Peek() != cell.origText {
		return cell.text.Peek()
	}
	return v
}

func (a *App) tableFooter(t *tableState) {
	sizes := []string{"200", "500", "1000", bridge.Tr("resultFooter.allRows")}
	ui.Watch(t.page.Get, func(v, _ int) { t.pageText.Set(strconv.Itoa(v)) })
	commitPage := func() {
		n, err := strconv.Atoi(strings.TrimSpace(t.pageText.Peek()))
		if err != nil || n < 1 {
			t.pageText.Set(strconv.Itoa(t.page.Peek()))
			return
		}
		if size := t.pageSize.Peek(); size != tableAllRows && size > 0 {
			if total := t.total.Peek(); total >= 0 {
				last := int((total + int64(size) - 1) / int64(size))
				if last < 1 {
					last = 1
				}
				if n > last {
					n = last
				}
			}
		}
		if n == t.page.Peek() {
			t.pageText.Set(strconv.Itoa(n))
			return
		}
		t.page.Set(n)
		a.loadTableData(t)
	}
	ui.Row().Style(resultFooter).Children(func() {
		ui.Select(t.sizeName, sizes).Style(s.Width(84), s.Height(22), fs(11)).
			Disabled(func() bool { return t.pendingCount() > 0 }).
			OnChange(func() { a.tableSizeChanged(t) })
		ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(bridge.Tr("resultFooter.prevPage")).Tooltip(bridge.Tr("resultFooter.prevPage")).
			Disabled(func() bool { return t.page.Get() <= 1 || t.pageSize.Get() == tableAllRows || t.pendingCount() > 0 }).
			OnClick(func() { a.tablePrevPage(t) }).Children(func() {
			ui.Icon(icons.chevronDown).Style(s.Width(12), s.Height(12), s.Rotate(90))
		})
		page := ui.TextInput(t.pageText)
		page.OnSubmit(commitPage)
		page.OnFocusLeave(commitPage)
		page.Label(bridge.Tr("table.pageLabel"))
		page.Style(s.Width(48), s.Height(22), fs(11), s.TextAlign(s.Center))
		page.Disabled(func() bool { return t.pageSize.Get() == tableAllRows })
		ui.Show(func() bool {
			return t.total.Get() >= 0 && t.pageSize.Get() != tableAllRows && t.pageSize.Get() > 0
		}, func() {
			ui.Text(func() string {
				size := int64(t.pageSize.Get())
				last := (t.total.Get() + size - 1) / size
				if last < 1 {
					last = 1
				}
				return "/ " + strconv.FormatInt(last, 10)
			}).Style(viewStatus)
		}, func() {})
		ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(bridge.Tr("resultFooter.nextPage")).Tooltip(bridge.Tr("resultFooter.nextPage")).
			Disabled(func() bool { return t.pendingCount() > 0 || !t.hasNextPage() }).
			OnClick(func() { a.tableNextPage(t) }).Children(func() {
			ui.Icon(icons.chevronDown).Style(s.Width(12), s.Height(12), s.Rotate(270))
		})
		ui.Box().Style(statusSep)
		ui.Text(func() string {
			if total := t.total.Get(); total >= 0 {
				return tr("workspace.rowsCount", "n", strconv.FormatInt(total, 10))
			}
			if br := t.browse.Get(); br != nil {
				return tr("workspace.rowsCount", "n", strconv.Itoa(len(br.Rows)))
			}
			return ""
		}).Style(viewStatus)
		ui.Show(func() bool { return t.total.Get() < 0 }, func() {
			a.viewButton(bridge.Tr("resultFooter.loadTotal"), func() { a.countTableRows(t) })
		}, func() {})
		ui.Show(func() bool { return t.counting.Get() }, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		ui.Box().Style(s.Grow(1))
	})
}

// tableDDLPanel shows the table's CREATE statement beside the data, with Copy
// and Refresh.
func (a *App) tableDDLPanel(t *tableState) {
	a.ddlSidePanel(t.ddl, t.structLoading, t.ddlErr, func() { a.reloadStructure(t) },
		func() { t.ddlOpen.Set(false) })
}

// ddlSidePanel is the DDL side panel shared by table data and the tables
// overview: header with Copy, Refresh and Close, then loading/error/SQL.
func (a *App) ddlSidePanel(ddl *ui.Signal[string], loading *ui.Signal[bool], errText *ui.Signal[string], refresh, close func()) {
	ui.Column().Style(s.Width(340), s.MinWidth(240), s.MaxWidth(560), s.Height(s.Fill),
		s.Background(colorContent), s.BorderWidth(0, 0, 0, 1), s.BorderColor(colorSeparator)).Children(func() {
		ui.Row().Style(pad(6, 10), gap(6), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(colorSeparator)).Children(func() {
			ui.Text(bridge.Tr("structure.ddl")).Style(sectionTitle)
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(iconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("structure.copyDdl")).Tooltip(bridge.Tr("structure.copyDdl")).
				Disabled(func() bool { return strings.TrimSpace(ddl.Get()) == "" }).
				OnClick(func() {
					bridge.SetClipboardText(ddl.Peek())
					a.toast(bridge.Tr("structure.copied"))
				}).Children(func() {
				ui.Icon(icons.copy).Style(s.Width(11), s.Height(11))
			})
			ui.Box().Style(iconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("objectTree.refreshTree")).Tooltip(bridge.Tr("objectTree.refreshTree")).
				Disabled(func() bool { return loading.Get() }).
				OnClick(refresh).Children(func() {
				ui.Icon(icons.refresh).Style(s.Width(12), s.Height(12))
			})
			ui.Box().Style(iconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(bridge.Tr("common.close")).Tooltip(bridge.Tr("common.close")).
				OnClick(close).Children(func() {
				ui.Icon(icons.close).Style(s.Width(10), s.Height(10))
			})
		})
		ui.Show(func() bool { return loading.Get() }, func() {
			ui.Column().Style(resultHintBox).Children(func() {
				ui.Spinner().Style(s.Width(14), s.Height(14))
			})
		}, func() {})
		ui.Show(func() bool {
			return !loading.Get() && errText.Get() != ""
		}, func() {
			ui.Column().Style(pad(10, 12)).Children(func() {
				ui.Text(func() string { return tr("structure.ddlFailed", "error", errText.Get()) }).
					Style(resultError).Selectable()
			})
		}, func() {})
		ui.Show(func() bool {
			return !loading.Get() && errText.Get() == "" && ddl.Get() != ""
		}, func() {
			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				ui.Text(func() string { return ddl.Get() }).Style(ddlText, pad(10, 12)).Selectable()
			})
		}, func() {})
	})
}

// --- structure ---------------------------------------------------------------

func (a *App) tableStructurePane(t *tableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return t.structLoading.Get() }, func() {
			ui.Column().Style(resultHintBox).Children(func() {
				ui.Spinner().Style(s.Width(16), s.Height(16))
				ui.Text(bridge.Tr("objectTree.loading")).Style(resultHint)
			})
		}, func() {})
		ui.Show(func() bool { return !t.structLoading.Get() && t.structErr.Get() != "" }, func() {
			ui.Column().Style(resultHintBox).Children(func() {
				ui.Text(func() string { return tr("structure.failed", "error", t.structErr.Get()) }).Style(resultError).Selectable()
				ui.Button(bridge.Tr("sidebar.retry")).OnClick(func() { a.reloadStructure(t) })
			})
		}, func() {})
		ui.Show(func() bool { return !t.structLoading.Get() && t.structErr.Get() == "" && t.structLoaded.Get() }, func() {
			ui.Show(func() bool { return t.editingCols.Get() }, func() {
				a.structureEditor(t)
			}, func() {
				ui.ScrollView().Style(s.Grow(1)).Children(func() {
					ui.Column().Style(pad(16), gap(16)).Children(func() {
						a.ddlSection(t)
						summary := t.structure.Peek()
						if summary != nil {
							a.optionsSection(*summary)
							a.columnsSection(*summary)
							a.indexesSection(*summary)
							a.foreignKeysSection(*summary)
						}
					})
				})
			})
		}, func() {})
	})
}

func (a *App) ddlSection(t *tableState) {
	ui.Column().Style(gap(6)).Children(func() {
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(bridge.Tr("structure.ddl")).Style(sectionTitle)
			ui.Box().Style(s.Grow(1))
			a.viewButton(bridge.Tr("structure.copyDdl"), func() {
				bridge.SetClipboardText(t.ddl.Peek())
				a.toast(bridge.Tr("structure.copied"))
			})
		})
		if errText := t.ddlErr.Peek(); errText != "" {
			ui.Text(func() string { return tr("structure.ddlFailed", "error", errText) }).Style(resultError).Selectable()
			return
		}
		ui.TextArea(t.ddl).ReadOnly(true).Lines(4, 16).
			Style(ddlText, s.Width(s.Fill), s.MinHeight(120), s.MaxHeight(260))
	})
}

func (a *App) optionsSection(summary services.TableSummary) {
	if len(summary.Options) == 0 && summary.Comment == "" {
		return
	}
	ui.Column().Style(gap(6)).Children(func() {
		ui.Text(bridge.Tr("structure.options")).Style(sectionTitle)
		col := func(label, value string) {
			if value == "" {
				return
			}
			ui.Row().Style(gap(10)).Children(func() {
				ui.Text(label).Style(s.Width(90), fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
				ui.Text(value).Style(gridCell).Selectable()
			})
		}
		col(bridge.Tr("structure.engine"), summary.Options["engine"])
		col(bridge.Tr("structure.charset"), summary.Options["charset"])
		col(bridge.Tr("structure.collation"), summary.Options["collation"])
		col(bridge.Tr("structure.tableComment"), summary.Comment)
	})
}

func (a *App) columnsSection(summary services.TableSummary) {
	ui.Column().Style(gap(6)).Children(func() {
		ui.Text(bridge.Tr("structure.columns")).Style(sectionTitle)
		cols := []ui.TableColumn{
			{Title: bridge.Tr("structure.name"), ID: "name", Width: 180, MinWidth: 80},
			{Title: bridge.Tr("structure.type"), ID: "type", Width: 160, MinWidth: 80},
			{Title: bridge.Tr("structure.nullable"), ID: "nullable", Width: 70},
			{Title: bridge.Tr("structure.default"), ID: "default", Width: 120, MinWidth: 60},
			{Title: bridge.Tr("structure.primaryKey"), ID: "pk", Width: 50},
			{Title: bridge.Tr("structure.comment"), ID: "comment", Width: 200, MinWidth: 80},
		}
		rows := summary.Columns
		ui.Table(rows, func(c dbdriver.ColumnMeta) string { return c.Name }, cols, func(c dbdriver.ColumnMeta, col int) {
			switch col {
			case 0:
				ui.Text(c.Name).Style(gridCell)
			case 1:
				ui.Text(c.NativeType).Style(gridCell)
			case 2:
				ui.Text(yesNo(c.Nullable)).Style(gridCell)
			case 3:
				if c.Default == nil {
					ui.Text("—").Style(gridNull)
				} else {
					ui.Text(*c.Default).Style(gridCell)
				}
			case 4:
				if c.IsPrimaryKey {
					ui.Text(bridge.Tr("common.yes")).Style(gridCell)
				}
			case 5:
				ui.Text(c.Comment).Style(gridCell)
			}
		}).RowHeight(24)
	})
}

func (a *App) indexesSection(summary services.TableSummary) {
	ui.Column().Style(gap(6)).Children(func() {
		ui.Text(bridge.Tr("structure.indexes")).Style(sectionTitle)
		if len(summary.Indexes) == 0 {
			ui.Text(bridge.Tr("structure.empty")).Style(structEmpty)
			return
		}
		cols := []ui.TableColumn{
			{Title: bridge.Tr("structure.name"), ID: "name", Width: 200, MinWidth: 80},
			{Title: bridge.Tr("structure.unique"), ID: "unique", Width: 70},
			{Title: bridge.Tr("structure.primary"), ID: "primary", Width: 70},
			{Title: bridge.Tr("structure.columnsHeader"), ID: "columns", Width: 300, MinWidth: 100},
			{Title: bridge.Tr("structure.type"), ID: "type", Width: 100},
		}
		rows := summary.Indexes
		ui.Table(rows, func(ix dbdriver.IndexInfo) string { return ix.Name }, cols, func(ix dbdriver.IndexInfo, col int) {
			switch col {
			case 0:
				ui.Text(ix.Name).Style(gridCell)
			case 1:
				ui.Text(yesNo(ix.Unique)).Style(gridCell)
			case 2:
				ui.Text(yesNo(ix.Primary)).Style(gridCell)
			case 3:
				ui.Text(indexColumns(ix)).Style(gridCell)
			case 4:
				ui.Text(ix.Type).Style(gridCell)
			}
		}).RowHeight(24)
	})
}

func (a *App) foreignKeysSection(summary services.TableSummary) {
	ui.Column().Style(gap(6)).Children(func() {
		ui.Text(bridge.Tr("structure.foreignKeys")).Style(sectionTitle)
		if len(summary.ForeignKeys) == 0 {
			ui.Text(bridge.Tr("structure.empty")).Style(structEmpty)
			return
		}
		cols := []ui.TableColumn{
			{Title: bridge.Tr("structure.name"), ID: "name", Width: 200, MinWidth: 80},
			{Title: bridge.Tr("structure.columnsHeader"), ID: "columns", Width: 220, MinWidth: 80},
			{Title: bridge.Tr("structure.references"), ID: "refs", Width: 280, MinWidth: 100},
			{Title: bridge.Tr("structure.onUpdate"), ID: "onupdate", Width: 110},
			{Title: bridge.Tr("structure.onDelete"), ID: "ondelete", Width: 110},
		}
		rows := summary.ForeignKeys
		ui.Table(rows, func(fk dbdriver.ForeignKeyInfo) string { return fk.Name }, cols, func(fk dbdriver.ForeignKeyInfo, col int) {
			switch col {
			case 0:
				ui.Text(fk.Name).Style(gridCell)
			case 1:
				ui.Text(strings.Join(fk.Columns, ", ")).Style(gridCell)
			case 2:
				ui.Text(fkReference(fk)).Style(gridCell)
			case 3:
				ui.Text(fk.OnUpdate).Style(gridCell)
			case 4:
				ui.Text(fk.OnDelete).Style(gridCell)
			}
		}).RowHeight(24)
	})
}

// --- helpers -----------------------------------------------------------------

func yesNo(v bool) string {
	if v {
		return bridge.Tr("common.yes")
	}
	return bridge.Tr("common.no")
}

func indexColumns(ix dbdriver.IndexInfo) string {
	parts := make([]string, 0, len(ix.Columns))
	for _, c := range ix.Columns {
		if c.Order != "" {
			parts = append(parts, c.Name+" "+c.Order)
		} else {
			parts = append(parts, c.Name)
		}
	}
	return strings.Join(parts, ", ")
}

func fkReference(fk dbdriver.ForeignKeyInfo) string {
	table := fk.ReferencedTable
	if fk.ReferencedSchema != "" {
		table = fk.ReferencedSchema + "." + table
	}
	return fmt.Sprintf("%s(%s)", table, strings.Join(fk.ReferencedColumns, ", "))
}

// pickTableColumn highlights a column as a click on its header does, and
// takes the highlight from the rows and cells chosen.
func (a *App) pickTableColumn(t *tableState, id string) {
	if t == nil {
		return
	}
	t.picked.Clear()
	t.block.Set(ui.ColumnRange{})
	t.colPick.Set(id)
}

// copySelectionLabel names what the Data grid's Copy button takes, empty
// when nothing is chosen: the picked column, the rows chosen, or the block
// of cells.
func (t *tableState) copySelectionLabel() string {
	if t == nil {
		return ""
	}
	if t.colPick.Get() != "" {
		return bridge.Tr("table.copyColumn")
	}
	n := t.picked.Len()
	if n == 0 {
		return ""
	}
	if t.block.Get().All {
		return tr("table.copyRowsN", "n", strconv.Itoa(n))
	}
	return bridge.Tr("table.copySelection")
}

// copyTableSelection puts what the grid has chosen on the clipboard, as
// Copy (Cmd+C) does.
func (a *App) copyTableSelection(t *tableState) {
	if t == nil {
		return
	}
	a.copyWithToast(t.selectionText())
}

// copyTableSelectionWithHeader is copyTableSelection with the columns' names
// first.
func (a *App) copyTableSelectionWithHeader(t *tableState) {
	if t == nil {
		return
	}
	a.copyWithToast(t.selectionTextWithHeader(true))
}

// copyWithToast puts text on the clipboard and says it copied.
func (a *App) copyWithToast(text string) {
	if text == "" {
		return
	}
	bridge.SetClipboardText(text)
	a.toast(bridge.Tr("table.copied"))
}

// copyTableColumn puts every row of a column on the clipboard, with its name
// first when header is set.
func (a *App) copyTableColumn(t *tableState, di int, header bool) {
	if t == nil {
		return
	}
	a.copyWithToast(t.columnText(di, header))
}

// tableRowMenu fills the menu of a right-click on the row numbers or the
// whole rows chosen: the rows as TSV, with or without their names, and their
// deletion.
func (a *App) tableRowMenu(t *tableState, m *ui.Menu) {
	n := t.picked.Len()
	if n == 0 {
		return
	}
	label := bridge.Tr("table.copyRow")
	if n > 1 {
		label = tr("table.copyRowsN", "n", strconv.Itoa(n))
	}
	m.Item(label).OnClick(func() { a.copyTableRows(t, -1, false) })
	m.Item(bridge.Tr("table.copyRowsColumns")).OnClick(func() { a.copyTableRows(t, -1, true) })
	if t.canCopyInsert(true) {
		m.Item(bridge.Tr("table.copyInsert")).OnClick(func() { a.copyWithToast(t.insertSQL(true)) })
		if t.canCopyUpdate(true) {
			m.Item(bridge.Tr("table.copyUpdate")).OnClick(func() { a.copyWithToast(t.updateSQL(true)) })
		}
	}
	if !t.canEdit() {
		return
	}
	m.Separator()
	m.Item(a.deleteRowsLabel(t)).OnClick(func() { a.tableDeleteSelectedRow(t) })
}

// tableHeaderBlankMenu fills the menu of a right-click past the columns:
// the column layout commands the view bar's Columns menu holds too.
func (a *App) tableHeaderBlankMenu(t *tableState, m *ui.Menu) {
	hidden := t.hidden.Peek()
	lay := t.layout.Peek()
	if len(hidden) > 0 {
		m.Item(bridge.Tr("table.showAllColumns")).OnClick(func() { a.showAllTableColumns(t) })
	}
	if len(hidden) > 0 || len(t.aligns.Peek()) > 0 || len(lay.Order) > 0 || len(lay.Widths) > 0 {
		m.Item(bridge.Tr("table.resetColumns")).OnClick(func() { a.resetTableLayout(t) })
	}
}

// tableMenuChoose chooses the cell or row a right-click opened the menu on,
// unless it is already in the block chosen, as Finder leaves a selection.
func (a *App) tableMenuChoose(t *tableState, row, col, di int) {
	if t == nil || t.tableEl == nil {
		return
	}
	if t.tableEl.CellSelected(row, col) {
		return
	}
	t.picked.Replace(row)
	t.selected.Set(row)
	if di < 0 {
		t.block.Set(ui.ColumnRange{All: true})
		t.colPick.Set("")
		return
	}
	id := "c" + strconv.Itoa(di)
	t.block.Set(ui.ColumnRange{Cursor: id, Anchor: id})
	t.colPick.Set("")
}

// tableColumnsPanel lists the columns with visibility and comments, and a
// filter, in a popover under the toolbar's Columns button.
func (a *App) tableColumnsPanel(t *tableState, panel ui.Element) {
	br := t.browse.Peek()
	if br == nil {
		return
	}
	ui.Column().Style(gap(8), pad(4)).Children(func() {
		ui.Row().Style(gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(bridge.Tr("table.columns")).Style(sectionTitle)
			ui.Box().Style(s.Grow(1))
			ui.Button(bridge.Tr("table.showAllColumns")).Style(s.Height(20), fs(10)).
				OnClick(func() {
					a.showAllTableColumns(t)
					for _, sig := range t.colChecks {
						sig.Set(true)
					}
				})
		})
		ui.TextInput(t.colSearch).Placeholder(bridge.Tr("table.filterColumns")).
			Label(bridge.Tr("table.filterColumns")).Style(s.Width(s.Fill), s.Height(24), fs(11))
		ui.ScrollView().Style(s.MaxHeight(300)).Children(func() {
			ui.Column().Style(gap(1)).Children(func() {
				ui.For(func() []int { return t.filteredColumnOrder() }, func(ci int) string {
					return "c" + strconv.Itoa(ci)
				}, func(ci int) {
					a.tableColumnRow(t, ci)
				})
			})
		})
		if len(t.hidden.Peek()) > 0 || len(t.aligns.Peek()) > 0 {
			ui.Button(bridge.Tr("table.resetColumns")).Style(s.Height(20), fs(10)).
				OnClick(func() {
					a.resetTableLayout(t)
					for _, sig := range t.colChecks {
						sig.Set(true)
					}
				})
		}
	})
}

// tableColumnRow is one column in the panel: visible, name, type and comment.
func (a *App) tableColumnRow(t *tableState, ci int) {
	br := t.browse.Peek()
	if br == nil || ci < 0 || ci >= len(br.Columns) {
		return
	}
	c := br.Columns[ci]
	id := "c" + strconv.Itoa(ci)
	hidden := slices.Contains(t.hidden.Peek(), id)
	sig := a.columnCheck(t, id, !hidden)
	ui.Watch(sig.Get, func(on, _ bool) {
		if on == slices.Contains(t.hidden.Peek(), id) {
			a.toggleTableColumn(t, id)
		}
	})
	ui.Row().Style(pad(2, 2), gap(6), s.Align(s.Center), s.Radius(4),
		s.Hover(s.Background(colorHoverFill))).Children(func() {
		ui.Checkbox(sig, "")
		ui.Column().Style(gap(0), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(c.Name).Style(fs(12), s.TextColor(colorTextPrimary), s.NoWrap(true))
				if c.IsPrimaryKey {
					ui.Text("PK").Style(treeBadge)
				}
			})
			ui.Show(func() bool { return a.columnComment(t, c.Name) != "" }, func() {
				ui.Text(func() string { return a.columnComment(t, c.Name) }).Style(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true))
			}, func() {})
		})
		ui.Text(c.NativeType).Style(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true))
	})
}

// columnCheck is a column's visibility flag, kept across renders.
func (a *App) columnCheck(t *tableState, id string, visible bool) *ui.Signal[bool] {
	if t.colChecks == nil {
		t.colChecks = map[string]*ui.Signal[bool]{}
	}
	if sig, ok := t.colChecks[id]; ok {
		return sig
	}
	sig := ui.NewSignal(visible)
	t.colChecks[id] = sig
	return sig
}

// filteredColumnOrder lists column data indexes in layout order, including
// hidden ones, narrowed by the panel's filter.
func (t *tableState) filteredColumnOrder() []int {
	br := t.browse.Peek()
	if br == nil {
		return nil
	}
	order := make([]int, 0, len(br.Columns))
	seen := make(map[int]bool, len(br.Columns))
	add := func(ci int) {
		if ci < 0 || ci >= len(br.Columns) || seen[ci] {
			return
		}
		seen[ci] = true
		order = append(order, ci)
	}
	for _, id := range t.layout.Peek().Order {
		add(gridColumnIndex(id))
	}
	for ci := range br.Columns {
		add(ci)
	}
	q := strings.ToLower(strings.TrimSpace(t.colSearch.Get()))
	if q == "" {
		return order
	}
	out := make([]int, 0, len(order))
	for _, ci := range order {
		c := br.Columns[ci]
		if strings.Contains(strings.ToLower(c.Name), q) ||
			strings.Contains(strings.ToLower(c.NativeType), q) {
			out = append(out, ci)
		}
	}
	return out
}

// columnComment returns a column's comment when the structure summary is
// loaded.
func (a *App) columnComment(t *tableState, name string) string {
	sum := t.structure.Get()
	if sum == nil {
		return ""
	}
	for _, c := range sum.Columns {
		if c.Name == name {
			return c.Comment
		}
	}
	return ""
}
