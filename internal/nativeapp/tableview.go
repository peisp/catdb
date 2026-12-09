package nativeapp

import (
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
)

var (
	filterBar = s.Of(s.Height(34), s.NoShrink(true), s.Padding(0, 8), s.Gap(6), s.Align(s.Center),
		s.Background(colorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	readOnlyBar = s.Of(s.Height(28), s.NoShrink(true), s.Padding(0, 10), s.Gap(6), s.Align(s.Center),
		s.Background(colorAccentSoft))
	readOnlyText  = s.Of(s.FontSize(11), s.TextColor(colorTextPrimary), s.NoWrap(true))
	gridEditInput = s.Of(s.FontSize(12), s.Font("monospace"), s.Width(s.Fill), s.Height(22),
		s.Padding(0, 2), s.MinHeight(22))
	sectionTitle = s.Of(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
	sectionBox   = s.Of(s.Padding(10), s.Radius(6), s.BorderWidth(1), s.BorderColor(colorSeparator), s.Background(colorChrome))
	ddlText      = s.Of(s.FontSize(12), s.Font("monospace"), s.TextColor(colorTextPrimary))
	structEmpty  = s.Of(s.FontSize(12), s.TextColor(colorTextTertiary))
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
			a.tableDataPane(t)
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
		seg := ui.Segmented(t.mode, bridge.Tr("table.data"), bridge.Tr("table.structure"))
		seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
		for i := 0; i < 2; i++ {
			seg.Choice(i).Style(s.Checked(
				s.Background(colorContent),
				s.TextColor(colorTextPrimary),
				s.BorderWidth(1),
				s.BorderColor(colorSeparator),
			))
		}
		seg.OnChange(func() {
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
			ui.Show(func() bool { return t.picked.Len() > 0 }, func() {
				ui.Box().Style(viewBtn).Disabled(func() bool {
					return t.browse.Get() == nil || t.applying.Get()
				}).OnClick(func() { a.copyTableRows(t, -1, false) }).Children(func() {
					ui.Text(func() string {
						return tr("table.copyRowsN", "n", strconv.Itoa(t.picked.Len()))
					}).Style(s.NoWrap(true))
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
			}).Style(s.Height(24), s.FontSize(12), s.Padding(0, 10)).Disabled(func() bool {
				return t.applying.Get() || t.pendingCount() == 0
			}).OnClick(func() { a.saveTableChanges(t) })
			ui.Show(func() bool { return t.pendingCount() > 0 }, func() {
				a.viewButton(bridge.Tr("table.discard"), func() { a.reloadTableData(t) })
			}, func() {})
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
			}).Style(s.Width(26), s.Height(24), s.FontSize(12))
		})
	})
}

func (a *App) createTableBar(t *tableState) {
	ui.Row().Style(queryBar).Children(func() {
		ui.Text(bridge.Tr("structure.newTable")).Style(sectionTitle)
		ui.TextInput(t.name).Placeholder(bridge.Tr("structure.tableName")).
			Label(bridge.Tr("structure.tableName")).
			Style(s.Width(240), s.Height(24), s.FontSize(12))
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
			ui.TextInput(t.where).Placeholder(bridge.Tr("table.filterWhere")).
				OnSubmit(func() { a.tableApplyFilter(t) }).
				Style(s.Grow(1), s.Height(24), s.FontSize(12))
			ui.TextInput(t.orderBy).Placeholder(bridge.Tr("table.filterOrder")).
				OnSubmit(func() { a.tableApplyFilter(t) }).
				Style(s.Grow(1), s.Height(24), s.FontSize(12))
			ui.Box().Style(viewBtn).Disabled(func() bool { return t.pendingCount() > 0 }).
				OnClick(func() { a.tableApplyFilter(t) }).Children(func() {
				ui.Text(bridge.Tr("table.filterApply")).Style(s.NoWrap(true))
			})
			ui.Box().Style(viewBtn).Disabled(func() bool { return t.pendingCount() > 0 }).
				OnClick(func() { a.tableClearFilter(t) }).Children(func() {
				ui.Text(bridge.Tr("table.filterClear")).Style(s.NoWrap(true))
			})
		})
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
		})
		a.tableFooter(t)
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
	cols := make([]ui.TableColumn, 0, len(br.Columns)+1)
	cols = append(cols, ui.TableColumn{Title: "#", Width: 48, Align: s.End, RowHeader: true})
	for i, c := range br.Columns {
		cols = append(cols, ui.TableColumn{Title: c.Name, ID: "c" + strconv.Itoa(i), Width: 160, MinWidth: 80})
	}
	ui.Table(rows, func(r browseRow) int { return r.index }, cols, func(r browseRow, col int) {
		if col == 0 {
			ui.Text(strconv.Itoa(r.index+1)).Style(gridRowNum,
				s.Strikethrough(func() bool { return t.isDeleted(r.index) }),
				s.TextColor(func() s.Color {
					if t.isDeleted(r.index) {
						return colorDanger
					}
					return colorTextTertiary
				}),
			).OnPointer(func(e ui.PointerEvent) {
				if e.Kind == ui.PointerPress && e.Button == 0 {
					t.selected.Set(r.index)
				}
			})
			return
		}
		ci := col - 1
		if ci >= len(br.Columns) || ci >= len(r.cells) {
			return
		}
		v := r.cells[ci]
		cell := t.cellFor(r.index, col, v, br.Columns[ci])
		ui.Show(func() bool { return t.isDeleted(r.index) }, func() {
			ui.Text(displayCell(v)).Style(gridCell, s.Opacity(0.5), s.Strikethrough(true))
		}, func() {
			if cell.editable {
				key := cellKey(r.index, col)
				ui.Show(func() bool { return t.editKey.Get() == key }, func() {
					input := ui.TextInput(t.editDraft).
						OnSubmit(func() { a.commitTableCell(t, cell) })
					input.OnKey(func(e ui.KeyEvent) bool {
						if e.Key == ui.KeyEscape {
							a.cancelTableCell(t)
							return true
						}
						return false
					})
					input.Style(gridEditInput)
					input.Focus()
					input.SetTextSelection(0, len([]rune(t.editDraft.Peek())))
				}, func() {
					ui.Text(func() string { return cell.text.Get() }).Style(gridCell, s.Grow(1),
						s.Background(func() s.Color {
							if cell.dirty() {
								return colorAccentSoft
							}
							return s.Transparent
						}),
						s.Italic(func() bool { return cell.null.Get() || cell.orig == nil }),
					).OnPointer(func(e ui.PointerEvent) {
						if e.Kind == ui.PointerPress && e.Button == 0 && e.Clicks >= 2 {
							a.beginCellEdit(t, cell)
						}
					})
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
		SelectMany(t.picked).
		DragSelect().
		CellMenu(func(m *ui.Menu, r browseRow, col int) {
			if col == 0 || col-1 >= len(r.cells) {
				return
			}
			v := r.cells[col-1]
			cell := t.cellFor(r.index, col, v, br.Columns[col-1])
			m.Item(bridge.Tr("common.copy")).OnClick(func() {
				bridge.SetClipboardText(displayCell(cellValueOf(cell, v)))
			})
			m.Item(bridge.Tr("table.copyRow")).OnClick(func() { a.copyTableRows(t, r.index, false) })
			if t.picked.Len() > 1 {
				m.Item(tr("table.copyRowsN", "n", strconv.Itoa(t.picked.Len()))).
					OnClick(func() { a.copyTableRows(t, -1, false) })
				m.Item(bridge.Tr("table.copyRowsColumns")).
					OnClick(func() { a.copyTableRows(t, -1, true) })
			}
			if t.deleted[r.index] || !cell.editable {
				return
			}
			if t.canEdit() {
				m.Separator()
				m.Item(bridge.Tr("table.deleteRow")).OnClick(func() {
					t.selected.Set(r.index)
					a.toggleTableRowDelete(t, r.index)
				})
			}
			if !cell.null.Peek() && cell.orig != nil {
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
}

// cellValueOf shows the pending text when a cell was edited, so copying a
// dirty cell copies what the user sees.
func cellValueOf(cell *tableCell, v any) any {
	if cell.null.Peek() {
		return nil
	}
	if cell.editable && cell.text.Peek() != cell.origText {
		return cell.text.Peek()
	}
	if v == nil {
		return nil
	}
	return displayCell(v)
}

func (a *App) tableFooter(t *tableState) {
	sizes := []string{"200", "500", "1000"}
	ui.Row().Style(resultFooter).Children(func() {
		ui.Select(t.sizeName, sizes).Style(s.Width(84), s.Height(22), s.FontSize(11)).
			Disabled(func() bool { return t.pendingCount() > 0 }).
			OnChange(func() { a.tableSizeChanged(t) })
		ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(bridge.Tr("resultFooter.prevPage")).Tooltip(bridge.Tr("resultFooter.prevPage")).
			Disabled(func() bool { return t.page.Get() <= 1 || t.pageSize.Get() == tableAllRows || t.pendingCount() > 0 }).
			OnClick(func() { a.tablePrevPage(t) }).Children(func() {
			ui.Icon(icons.chevronDown).Style(s.Width(12), s.Height(12), s.Rotate(90))
		})
		ui.Text(func() string { return tr("table.page", "n", strconv.Itoa(t.page.Get())) }).Style(viewStatus)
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
					ui.Column().Style(s.Padding(16), s.Gap(16)).Children(func() {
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
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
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
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(bridge.Tr("structure.options")).Style(sectionTitle)
		col := func(label, value string) {
			if value == "" {
				return
			}
			ui.Row().Style(s.Gap(10)).Children(func() {
				ui.Text(label).Style(s.Width(90), s.FontSize(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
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
	ui.Column().Style(s.Gap(6)).Children(func() {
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
	ui.Column().Style(s.Gap(6)).Children(func() {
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
	ui.Column().Style(s.Gap(6)).Children(func() {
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
