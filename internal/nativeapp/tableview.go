package nativeapp

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/locales"
)

var (
	filterBar = s.Of(s.Height(34), s.NoShrink(true), widgets.Pad(0, 8), widgets.Gap(6), s.Align(s.Center),
		s.Background(widgets.ColorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	filterLabel = s.Of(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
	// The WHERE / ORDER BY inputs are SQL, in the monospace the filter bar
	// used before the native UI, as the cells they filter.
	filterInput    = s.Of(s.Grow(1), s.Height(24), widgets.Fs(12), s.Font("monospace"))
	filterErrorBar = s.Of(widgets.Pad(4, 8), widgets.Gap(6), s.NoShrink(true), s.Align(s.Center),
		s.Background(widgets.ColorDanger.Alpha(0.10)))
	filterErrorText = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorDanger))
	sortBar         = s.Of(s.Height(28), s.NoShrink(true), widgets.Pad(0, 8), widgets.Gap(6), s.Align(s.Center),
		s.Background(widgets.ColorContent), s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	filterChip  = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true))
	readOnlyBar = s.Of(s.Height(28), s.NoShrink(true), widgets.Pad(0, 10), widgets.Gap(6), s.Align(s.Center),
		s.Background(widgets.ColorAccentSoft))
	readOnlyText  = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true))
	gridEditInput = s.Of(widgets.Fs(12), s.Font("monospace"), s.TextColor(widgets.ColorTextPrimary),
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Padding(0), s.Radius(0), s.BorderWidth(0), s.Background(s.Transparent))
	sectionTitle = s.Of(widgets.Fs(13), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
	sectionBox   = s.Of(widgets.Pad(10), s.Radius(6), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator), s.Background(widgets.ColorChrome))
	ddlText      = s.Of(widgets.Fs(12), s.Font("monospace"), s.TextColor(widgets.ColorTextPrimary))
	structEmpty  = s.Of(widgets.Fs(12), s.TextColor(widgets.ColorTextTertiary))
)

// tablePane is one table tab: its view bar, then the data or structure pane.
func tablePane(a *core.App, tab *wtab.WorkspaceTab) {
	if tab == nil || tab.Table == nil {
		return
	}
	t := tab.Table
	if t.Creating {
		tableViewBar(a, t)
		tableStructurePane(a, t)
		return
	}
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		tableViewBar(a, t)
		ui.Show(func() bool { return t.Mode.Get() == 0 }, func() {
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Stretch)).Children(func() {
				ui.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() { tableDataPane(a, t) })
				ui.Show(func() bool { return t.DDLOpen.Get() }, func() {
					tableDDLPanel(a, t)
				}, func() {})
			})
		}, func() {
			tableStructurePane(a, t)
		})
	})
}

func tableViewBar(a *core.App, t *wtab.TableState) {
	if t.Creating {
		createTableBar(a, t)
		return
	}
	ui.Row().Style(queryBar).Children(func() {
		// The Data and Structure tabs look as the connection editor's do:
		// muted labels, the chosen one underlined in the accent.
		tabs := ui.Tabs(t.Mode, locales.TableData(), locales.TableStructure()).
			Style(widgets.TabRow, s.Height(s.Fill))
		tabs.OnChange(func() {
			if t.Mode.Peek() == 1 {
				ensureStructure(a, t)
			}
		})
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return t.Mode.Get() == 0 }, func() {
			ui.Show(t.CanEdit, func() {
				ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
					return t.PendingCount() > 0 || t.Applying.Get()
				}).OnClick(func() { beginAddRow(a, t.Tab) }).Children(func() {
					ui.Text(locales.TableAddRow()).Style(s.NoWrap(true))
				})
			}, func() {})
			ui.Show(t.CanEdit, func() {
				ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
					return t.Picked.Len() == 0 || t.Applying.Get()
				}).OnClick(func() { tableDeleteSelectedRow(a, t) }).Children(func() {
					ui.Text(func() string { return deleteRowsLabel(a, t) }).Style(s.NoWrap(true))
				})
			}, func() {})
			ui.Show(func() bool { return t.CopySelectionLabel() != "" }, func() {
				ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
					return t.Browse.Get() == nil || t.Applying.Get()
				}).OnClick(func() { copyTableSelection(a, t) }).Children(func() {
					ui.Text(func() string { return t.CopySelectionLabel() }).Style(s.NoWrap(true))
				})
			}, func() {})
			ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
				return t.Applying.Get() || t.Inserting.Get()
			}).OnClick(func() { a.ImportReq.Set(t.Tab) }).Children(func() {
				ui.Text(locales.ImportButton()).Style(s.NoWrap(true))
			})
			ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
				return t.Applying.Get() || t.Browse.Get() == nil
			}).OnClick(func() { openTableExport(a, t.Tab) }).Children(func() {
				ui.Text(locales.ExportButton()).Style(s.NoWrap(true))
			})
			ui.Show(func() bool { return t.Applying.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.PrimaryButton(func() string {
				if n := t.PendingCount(); n > 0 {
					return locales.TableSaveChangesN(strconv.Itoa(n))
				}
				return locales.TableSaveChanges()
			}).Style(s.Height(24), widgets.Fs(12), widgets.Pad(0, 10)).Disabled(func() bool {
				return t.Applying.Get() || t.PendingCount() == 0
			}).OnClick(func() { saveTableChanges(a, t) })
			ui.Show(func() bool { return t.PendingCount() > 0 }, func() {
				widgets.Button(locales.TableDiscard(), func() { reloadTableData(a, t) })
			}, func() {})
			columns := ui.Box().Style(widgets.ButtonStyle).Role(ui.RoleButton).Focusable().
				Label(locales.TableColumns()).Tooltip(locales.TableColumns()).
				OnClick(func() {
					ensureStructure(a, t)
					t.ColumnsOpen.Set(!t.ColumnsOpen.Peek())
				}).Children(func() {
				ui.Text(locales.TableColumns()).Style(s.NoWrap(true))
				ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.TextColor(widgets.ColorTextSecondary))
			})
			ui.Popover(columns, t.ColumnsOpen, func(panel ui.Element) {
				panel.Style(s.Width(340), s.MaxHeight(420))
				tableColumnsPanel(a, t, panel)
			}, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 4})
			ui.Box().Style(widgets.ButtonStyle).Role(ui.RoleButton).Focusable().
				Label(locales.StructureDdl()).Tooltip(locales.StructureDdl()).
				Style(s.Background(func() s.Color {
					if t.DDLOpen.Get() {
						return widgets.ColorAccentSoft
					}
					return s.Transparent
				})).
				OnClick(func() {
					if !t.DDLOpen.Peek() {
						ensureStructure(a, t)
					}
					t.DDLOpen.Set(!t.DDLOpen.Peek())
				}).Children(func() {
				ui.Text("DDL").Style(s.NoWrap(true))
			})
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.ObjectTreeRefreshTree()).Tooltip(locales.ObjectTreeRefreshTree()).
				Disabled(func() bool { return t.Loading.Get() || t.PendingCount() > 0 }).
				OnClick(func() { reloadTableData(a, t) }).Children(func() {
				ui.Icon(widgets.Icons.Refresh).Style(s.Width(14), s.Height(14))
			})
		}, func() {
			ui.Show(func() bool { return t.EditingCols.Get() }, func() {
				ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
					return t.Planning.Get() || t.Altering.Get()
				}).OnClick(func() { previewStructureEdit(a, t) }).Children(func() {
					ui.Text(locales.StructureApplyPlan()).Style(s.NoWrap(true))
				})
				ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
					return t.Planning.Get() || t.Altering.Get()
				}).OnClick(func() { cancelStructureEdit(a, t) }).Children(func() {
					ui.Text(locales.CommonCancel()).Style(s.NoWrap(true))
				})
			}, func() {
				ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
					return t.StructLoading.Get() || !t.StructLoaded.Get()
				}).OnClick(func() { startStructureEdit(a, t) }).Children(func() {
					ui.Text(locales.StructureEditColumns()).Style(s.NoWrap(true))
				})
			})
			ui.Show(func() bool { return t.Planning.Get() || t.Altering.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.ObjectTreeRefreshTree()).Tooltip(locales.ObjectTreeRefreshTree()).
				Disabled(func() bool { return t.StructLoading.Get() || t.EditingCols.Get() }).
				OnClick(func() { reloadStructure(a, t) }).Children(func() {
				ui.Icon(widgets.Icons.Refresh).Style(s.Width(14), s.Height(14))
			})
			ui.MenuButton("⋯", func(m *ui.Menu) {
				m.Item(locales.TableRenameTable()).OnClick(func() { askRenameTable(a, t) })
				m.Item(locales.TableTruncateTable()).OnClick(func() { askTruncateTable(a, t) })
				m.Separator()
				m.Item(locales.TableDropTable()).Danger().OnClick(func() { askDropTable(a, t) })
			}).Style(s.Width(26), s.Height(24), widgets.Fs(12))
		})
	})
}

func createTableBar(a *core.App, t *wtab.TableState) {
	ui.Row().Style(queryBar).Children(func() {
		ui.Text(locales.StructureNewTable()).Style(sectionTitle)
		ui.TextInput(t.Name).Placeholder(locales.StructureTableName()).
			Label(locales.StructureTableName()).
			Style(s.Width(240), s.Height(24), widgets.Fs(12))
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return t.Planning.Get() || t.Altering.Get() }, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		widgets.Button(locales.StructureCreateTable(), func() { previewCreateTable(a, t) })
		widgets.Button(locales.CommonCancel(), func() { closeTabNow(a, t.Tab) })
	})
}

func tableDataPane(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(filterBar).Children(func() {
			ui.Text(locales.TableFilterWhereLabel()).Style(filterLabel)
			sqlFragmentInput(a, t, t.Where, false, t.WhereSuggest).
				Placeholder(locales.TableFilterWhereHint()).
				OnSubmit(func() { tableApplyFilter(a, t) }).
				Label(locales.TableFilterWhere()).
				Style(filterInput)
			ui.Box().Style(widgets.IconButton, s.Width(18), s.Height(18), s.Radius(3)).Role(ui.RoleButton).Focusable().
				Label(locales.TableClearWhere()).Tooltip(locales.TableClearWhere()).
				Disabled(func() bool { return t.Where.Get() == "" || t.PendingCount() > 0 || t.Loading.Get() }).
				OnClick(func() {
					t.Where.Set("")
					tableApplyFilter(a, t)
				}).Children(func() {
				ui.Icon(widgets.Icons.Close).Style(s.Width(9), s.Height(9))
			})
			ui.Text(locales.TableFilterOrderLabel()).Style(filterLabel)
			sqlFragmentInput(a, t, t.OrderBy, true, t.OrderSuggest).
				Placeholder(locales.TableFilterOrderHint()).
				OnSubmit(func() { tableApplyFilter(a, t) }).
				Label(locales.TableFilterOrder()).
				Style(filterInput)
			ui.Box().Style(widgets.IconButton, s.Width(18), s.Height(18), s.Radius(3)).Role(ui.RoleButton).Focusable().
				Label(locales.TableClearOrder()).Tooltip(locales.TableClearOrder()).
				Disabled(func() bool { return t.OrderBy.Get() == "" || t.PendingCount() > 0 || t.Loading.Get() }).
				OnClick(func() {
					t.OrderBy.Set("")
					tableApplyFilter(a, t)
				}).Children(func() {
				ui.Icon(widgets.Icons.Close).Style(s.Width(9), s.Height(9))
			})
			tableHistoryButton(a, t)
			ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
				return t.PendingCount() > 0 || t.Loading.Get()
			}).OnClick(func() { tableApplyFilter(a, t) }).Children(func() {
				ui.Text(locales.TableFilterApply()).Style(s.NoWrap(true))
			})
			ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
				return t.PendingCount() > 0 || t.Loading.Get()
			}).OnClick(func() { tableClearFilter(a, t) }).Children(func() {
				ui.Text(locales.TableFilterClear()).Style(s.NoWrap(true))
			})
		})
		ui.Show(func() bool { return t.FilterErr.Get() != "" }, func() {
			ui.Row().Style(filterErrorBar).Children(func() {
				ui.Text(func() string {
					return locales.TableFilterFailed(t.FilterErr.Get())
				}).Style(filterErrorText, s.Grow(1)).Selectable()
				ui.Box().Style(widgets.IconButton, s.Width(18), s.Height(18), s.Radius(4)).
					Role(ui.RoleButton).Focusable().
					Label(locales.CommonClose()).Tooltip(locales.CommonClose()).
					OnClick(func() { t.FilterErr.Set("") }).Children(func() {
					ui.Icon(widgets.Icons.Close).Style(s.Width(9), s.Height(9), s.TextColor(widgets.ColorTextTertiary))
				})
			})
		})
		ui.Show(func() bool { return len(t.Sort.Get()) > 0 }, func() { tableSortBar(a, t) })
		ui.Show(func() bool {
			br := t.Browse.Get()
			return br != nil && (!br.HasUniqueKey || len(br.PrimaryKey) == 0) && !t.Loading.Get()
		}, func() {
			ui.Row().Style(readOnlyBar).Children(func() {
				ui.Icon(widgets.Icons.Lock).Style(s.Width(12), s.Height(12), s.TextColor(widgets.ColorTextSecondary))
				ui.Text(locales.TableReadOnlyBanner()).Style(readOnlyText)
			})
		}, func() {})
		ui.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool { return t.Loading.Get() }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Spinner().Style(s.Width(16), s.Height(16))
					ui.Text(locales.ObjectTreeLoading()).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool { return !t.Loading.Get() && t.Err.Get() != "" }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Text(func() string { return locales.TableBrowseFailed(t.Err.Get()) }).Style(resultError).Selectable()
					ui.Button(locales.SidebarRetry()).OnClick(func() { loadTableData(a, t) })
				})
			}, func() {})
			ui.Show(func() bool {
				return !t.Loading.Get() && t.Err.Get() == "" && t.Browse.Get() != nil
			}, func() {
				ui.DynamicOn(func() int { return t.GridRev.Get() }, func(int) { tableGrid(a, t) })
			}, func() {})
			ui.Show(func() bool {
				br := t.Browse.Get()
				return !t.Loading.Get() && t.Err.Get() == "" && br != nil && len(br.Rows) == 0
			}, func() {
				ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
					s.Align(s.Center), s.Justify(s.Center), widgets.Gap(8)).Children(func() {
					ui.Text(locales.WorkspaceNoRows()).Style(resultHint)
					ui.Text(locales.TableEmptyHint()).Style(viewStatus)
				})
			}, func() {})
		})
		tableFooter(a, t)
	})
}

// tableHistoryButton opens the filters the table ran, newest first; a click
// puts one back in the inputs and runs it.
func tableHistoryButton(a *core.App, t *wtab.TableState) {
	ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
		Label(locales.TableFilterHistory()).Tooltip(locales.TableFilterHistory()).
		Disabled(func() bool { return len(t.History.Get()) == 0 }).
		Menu(func(m *ui.Menu) {
			for _, e := range t.History.Peek() {
				entry := e
				m.Item(filterEntryLabel(entry)).OnClick(func() { applyTableFilterEntry(a, t, entry) })
			}
			if len(t.History.Peek()) > 0 {
				m.Separator()
				m.Item(locales.TableClearFilterHistory()).OnClick(func() { clearTableFilterHistory(a, t) })
			}
		}).Children(func() {
		ui.Icon(widgets.Icons.History).Style(s.Width(13), s.Height(13), s.TextColor(widgets.ColorTextSecondary))
	})
}

// tableSortBar shows the headers' sort, each column a chip that flips its
// direction or goes.
func tableSortBar(a *core.App, t *wtab.TableState) {
	ui.Row().Style(sortBar).Children(func() {
		ui.Text(locales.TableSortBy()).Style(filterLabel)
		ui.For(t.Sort, func(so ui.SortOrder) string { return so.Column }, func(so ui.SortOrder) {
			tableSortChip(a, t, so.Column)
		})
		ui.Box().Style(widgets.IconButton, s.Width(18), s.Height(18), s.Radius(4)).
			Role(ui.RoleButton).Focusable().
			Label(locales.TableClearSort()).Tooltip(locales.TableClearSort()).
			OnClick(func() { clearTableSort(a, t) }).Children(func() {
			ui.Icon(widgets.Icons.Close).Style(s.Width(9), s.Height(9), s.TextColor(widgets.ColorTextTertiary))
		})
		ui.Box().Style(s.Grow(1))
		ui.Text(locales.TableSortExtendHint()).Style(filterLabel)
	})
}

// tableSortChip shows one column of the sort: its name and direction, a
// click flipping the direction, and the cross beside it dropping it.
func tableSortChip(a *core.App, t *wtab.TableState, id string) {
	name := t.TableColumnName(id)
	descending := func() bool {
		for _, so := range t.Sort.Get() {
			if so.Column == id {
				return so.Descending
			}
		}
		return false
	}
	label := locales.TableSortToggle(name)
	ui.Row().Style(s.Height(20), s.Radius(4), s.Background(widgets.ColorSelectionRow),
		s.NoShrink(true), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Height(s.Fill), widgets.Pad(0, 6), widgets.Gap(4), s.Align(s.Center),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(widgets.ColorSelectionSoft))).
			Role(ui.RoleButton).Focusable().Label(label).Tooltip(label).
			OnClick(func() { toggleTableSortDirection(a, t, id) }).Children(func() {
			ui.Text(name).Style(filterChip)
			ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(9), s.Height(9), s.TextColor(widgets.ColorTextSecondary),
				s.Rotate(func() float32 {
					if descending() {
						return 0
					}
					return 180
				}))
		})
		remove := locales.TableRemoveSort(name)
		ui.Box().Style(s.Width(16), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(widgets.ColorSelectionSoft))).
			Role(ui.RoleButton).Focusable().Label(remove).Tooltip(remove).
			OnClick(func() { removeTableSort(a, t, id) }).Children(func() {
			ui.Icon(widgets.Icons.Close).Style(s.Width(8), s.Height(8), s.TextColor(widgets.ColorTextTertiary))
		})
	})
}

func tableGrid(a *core.App, t *wtab.TableState) {
	br := t.Browse.Peek()
	if br == nil {
		return
	}
	rows := make([]wtab.BrowseRow, len(br.Rows))
	for i, cells := range br.Rows {
		rows[i] = wtab.BrowseRow{Index: i, Cells: cells}
	}
	// The columns the user hid are left out; dataOf maps a column of the
	// table to its column of the result, the row numbers to -1.
	hidden := t.Hidden.Peek()
	visible := make([]int, 0, len(br.Columns))
	for i := range br.Columns {
		if !slices.Contains(hidden, "c"+strconv.Itoa(i)) {
			visible = append(visible, i)
		}
	}
	cols := make([]widgets.GridColumn, 0, len(visible))
	for _, di := range visible {
		meta := br.Columns[di]
		meta.IsPrimaryKey = slices.Contains(br.PrimaryKey, meta.Name)
		cols = append(cols, widgets.GridColumnFor(meta, "c"+strconv.Itoa(di), t.Aligns.Peek()))
	}
	dataOf := make([]int, len(cols)+1)
	dataOf[0] = -1
	for k, di := range visible {
		dataOf[k+1] = di
	}
	// The headers read and change the sort: Shift-click adds a column.
	sortState := widgets.GridSort{
		Order: func(id string) (int, bool) {
			for i, so := range t.Sort.Get() {
				if so.Column == id {
					return i + 1, so.Descending
				}
			}
			return 0, false
		},
		Total:  func() int { return len(t.Sort.Get()) },
		Choose: func(id string, desc, add bool) { tableChooseSort(a, t, id, desc, add) },
		Clear:  func() { clearTableSort(a, t) },
		Extend: true,
	}
	table := widgets.GridView(rows, widgets.GridSpec[wtab.BrowseRow, int]{
		Key:     func(r wtab.BrowseRow) int { return r.Index },
		Columns: cols,
		Cell: func(r wtab.BrowseRow, col int, frame ui.Element) {
			di := dataOf[col]
			align := s.End
			if di >= 0 && di < len(br.Columns) {
				align = widgets.GridAlign(t.Aligns.Peek(), "c"+strconv.Itoa(di), br.Columns[di])
			}
			if di >= 0 {
				id := "c" + strconv.Itoa(di)
				frame.Style(s.Background(func() s.Color {
					if t.ColPick.Get() == id {
						return widgets.ColorSelectionSoft
					}
					return s.Transparent
				}))
			}
			if col == 0 {
				ui.Row().Style(widgets.Gap(3), s.Align(s.Center)).Children(func() {
					ui.Show(func() bool { return t.RowDirty(r.Index) }, func() {
						ui.Box().Style(s.Width(4), s.Height(4), s.Radius(2), s.Background(widgets.ColorAccent))
					}, func() {})
					ui.Text(strconv.Itoa(r.Index+1)).Style(widgets.GridRowNum,
						s.Strikethrough(func() bool { return t.IsDeleted(r.Index) }),
						s.TextColor(func() s.Color {
							if t.IsDeleted(r.Index) {
								return widgets.ColorDanger
							}
							return widgets.ColorTextTertiary
						}),
					)
				})
				return
			}
			if di < 0 || di >= len(br.Columns) || di >= len(r.Cells) {
				return
			}
			v := r.Cells[di]
			cell := t.CellFor(r.Index, di+1, v, br.Columns[di])
			ui.Show(func() bool { return t.IsDeleted(r.Index) }, func() {
				ui.Text(wtab.DisplayCell(v)).Style(widgets.GridCell, s.Opacity(0.5), s.Strikethrough(true))
			}, func() {
				if cell.Editable {
					key := cellKey(r.Index, di+1)
					ui.Show(func() bool { return t.EditKey.Get() == key }, func() {
						input := ui.TextInput(t.EditDraft).
							OnSubmit(func() { commitTableCell(a, t, cell) })
						input.OnKey(func(e ui.KeyEvent) bool {
							switch e.Key {
							case ui.KeyEscape:
								cancelTableCell(a, t)
								return true
							case ui.KeyTab:
								commitTableCell(a, t, cell)
								moveTableCell(a, t, cell, e.Mods&ui.Shift != 0)
								return true
							}
							return false
						})
						// Clicking another cell or a toolbar button commits
						// what was typed, as leaving the editor does in a
						// spreadsheet; Escape already closed it, so this sees
						// the key cleared and does nothing then.
						input.OnFocusLeave(func() {
							if t.EditKey.Peek() == key {
								commitTableCell(a, t, cell)
							}
						})
						input.Style(gridEditInput, s.TextAlign(align))
						input.Focus()
						input.SetTextSelection(0, len([]rune(t.EditDraft.Peek())))
					}, func() {
						ui.Text(func() string { return cell.Text.Get() }).Style(widgets.GridCell, s.Grow(1),
							s.TextAlign(align),
							s.Background(func() s.Color {
								if cell.Dirty() {
									return widgets.ColorAccentSoft
								}
								return s.Transparent
							}),
							s.Italic(func() bool { return cell.Null.Get() || cell.Orig == nil }),
						)
					})
					return
				}
				if v == nil {
					ui.Text("NULL").Style(gridNull)
					return
				}
				ui.Text(wtab.DisplayCell(v)).Style(widgets.GridCell)
			})
		},
		Picked:       t.Picked,
		Cells:        t.Block,
		Sort:         &sortState,
		Layout:       t.Layout,
		PickColumn:   func(id string) { pickTableColumn(a, t, id) },
		ColumnPicked: func(id string) bool { return t.ColPick.Get() == id },
	}).MenuKeepsSelection().
		CellMenu(func(m *ui.Menu, r wtab.BrowseRow, col int) {
			di := -1
			if col >= 0 && col < len(dataOf) {
				di = dataOf[col]
			}
			tableMenuChoose(a, t, r.Index, col, di)
			if di < 0 {
				tableRowMenu(a, t, m)
				return
			}
			if di >= len(r.Cells) || di >= len(br.Columns) {
				return
			}
			v := r.Cells[di]
			cell := t.CellFor(r.Index, di+1, v, br.Columns[di])
			m.Item(locales.CommonCopy()).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
				if text := t.SelectionText(); text != "" {
					ui.Current().Clipboard().SetText(text)
					return
				}
				ui.Current().Clipboard().SetText(wtab.CopyCell(wtab.CellValueOf(cell, v)))
			})
			m.Item(locales.TableCopyRowsColumns()).OnClick(func() {
				copyTableSelectionWithHeader(a, t)
			})
			if t.CanCopyInsert(false) {
				m.Item(locales.TableCopyInsert()).OnClick(func() { copyWithToast(a, t.InsertSQL(false)) })
				if t.CanCopyUpdate(false) {
					m.Item(locales.TableCopyUpdate()).OnClick(func() { copyWithToast(a, t.UpdateSQL(false)) })
				}
			}
			m.Item(locales.TableCopyRow()).OnClick(func() { copyTableRows(a, t, r.Index, false) })
			if t.Picked.Len() > 1 {
				m.Item(locales.TableCopyRowsN(strconv.Itoa(t.Picked.Len()))).
					OnClick(func() { copyTableRows(a, t, -1, false) })
			}
			m.Separator()
			m.Item(locales.TableViewValue()).OnClick(func() {
				openCellView(a, br.Columns[di].Name, r.Index+1, wtab.CellValueOf(cell, v))
			})
			if cell.Editable && longTextType(br.Columns[di].LogicalType) {
				m.Item(locales.TableEditValue()).OnClick(func() { openCellEdit(a, t, cell) })
			}
			if t.Deleted[r.Index] || !cell.Editable {
				return
			}
			if t.CanEdit() {
				m.Separator()
				label := locales.TableDeleteRow()
				if t.Picked.Len() > 1 {
					label = locales.TableDeleteRowsN(strconv.Itoa(t.Picked.Len()))
				}
				m.Item(label).OnClick(func() { tableDeleteSelectedRow(a, t) })
			}
			if !cell.Null.Peek() {
				m.Item(locales.TableSetNull()).OnClick(func() {
					setCellNull(a, t, cell)
				})
			}
			if cell.Dirty() {
				m.Separator()
				m.Item(locales.TableRevertCell()).OnClick(func() {
					revertTableCell(a, t, cell)
				})
			}
		}).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	t.TableEl = table
	table.OnKey(func(e ui.KeyEvent) bool {
		if e.Key == ui.KeyV && e.Mods&ui.Cmd != 0 && t.EditKey.Peek() == "" {
			pasteTableCells(a, t)
			return true
		}
		return false
	})
	// A chosen cell or row takes the highlight from a header's column.
	ui.Watch(func() ui.ColumnRange { return t.Block.Get() }, func(cr, _ ui.ColumnRange) {
		if cr.All || t.Picked.Len() > 0 {
			t.ColPick.Set("")
		}
	})
	table.OnActivate(func(r wtab.BrowseRow) {
		ci := wtab.GridColumnIndex(t.Block.Peek().Cursor)
		if ci < 0 || ci >= len(br.Columns) || ci >= len(r.Cells) || t.IsDeleted(r.Index) {
			return
		}
		t.Selected.Set(r.Index)
		cell := t.CellFor(r.Index, ci+1, r.Cells[ci], br.Columns[ci])
		if cell.Editable {
			if longTextType(br.Columns[ci].LogicalType) {
				openCellEdit(a, t, cell)
				return
			}
			beginCellEdit(a, t, cell)
			return
		}
		openCellView(a, br.Columns[ci].Name, r.Index+1, wtab.CellValueOf(cell, r.Cells[ci]))
	})
	// The columns as the user arranges them, kept per table.
	ui.WatchFunc(func() ui.TableLayout { return t.Layout.Get() }, func(l, _ ui.TableLayout) {
		saveTableLayout(a, t, l)
	}, ui.TableLayout.Equal)
	table.HeaderMenu(func(m *ui.Menu, col int) {
		if col < 0 || col >= len(dataOf) {
			tableHeaderBlankMenu(a, t, m)
			return
		}
		di := dataOf[col]
		if di < 0 {
			// The row numbers: a click chooses every row, so the menu does
			// too.
			br := t.Browse.Peek()
			if br == nil || len(br.Rows) == 0 {
				return
			}
			rows := make([]int, len(br.Rows))
			for i := range rows {
				rows[i] = i
			}
			t.Picked.Replace(rows...)
			t.Block.Set(ui.ColumnRange{All: true})
			t.ColPick.Set("")
			tableRowMenu(a, t, m)
			return
		}
		if di >= len(br.Columns) {
			return
		}
		id := "c" + strconv.Itoa(di)
		pickTableColumn(a, t, id)
		m.Item(locales.TableCopyColumnName()).OnClick(func() {
			ui.Current().Clipboard().SetText(br.Columns[di].Name)
		})
		m.Item(locales.TableCopyColumnValues()).OnClick(func() { copyTableColumn(a, t, di, false) })
		m.Separator()
		widgets.GridHeaderAlignMenu(m, t.Aligns.Peek(), id, br.Columns[di], func(name string) {
			alignTableColumn(a, t, id, name)
		})
		m.Separator()
		p, desc := 0, false
		for i, so := range t.Sort.Peek() {
			if so.Column == id {
				p, desc = i+1, so.Descending
				break
			}
		}
		widgets.GridSortMenu(m, id, p, desc, sortState)
		m.Separator()
		m.Item(locales.TableHideColumn()).OnClick(func() { toggleTableColumn(a, t, id) })
		if hidden := t.Hidden.Peek(); len(hidden) > 0 {
			m.Item(locales.TableShowAllColumns()).OnClick(func() { showAllTableColumns(a, t) })
		}
		lay := t.Layout.Peek()
		if len(t.Aligns.Peek()) > 0 || len(lay.Order) > 0 || len(lay.Widths) > 0 {
			m.Item(locales.TableResetColumns()).OnClick(func() { resetTableLayout(a, t) })
		}
	})
}

func tableFooter(a *core.App, t *wtab.TableState) {
	sizes := []string{"200", "500", "1000", locales.ResultFooterAllRows()}
	ui.Watch(t.Page.Get, func(v, _ int) { t.PageText.Set(strconv.Itoa(v)) })
	commitPage := func() {
		n, err := strconv.Atoi(strings.TrimSpace(t.PageText.Peek()))
		if err != nil || n < 1 {
			t.PageText.Set(strconv.Itoa(t.Page.Peek()))
			return
		}
		if size := t.PageSize.Peek(); size != wtab.TableAllRows && size > 0 {
			if total := t.Total.Peek(); total >= 0 {
				last := int((total + int64(size) - 1) / int64(size))
				if last < 1 {
					last = 1
				}
				if n > last {
					n = last
				}
			}
		}
		if n == t.Page.Peek() {
			t.PageText.Set(strconv.Itoa(n))
			return
		}
		t.Page.Set(n)
		loadTableData(a, t)
	}
	ui.Row().Style(resultFooterStyle).Children(func() {
		ui.Select(t.SizeName, sizes).Style(s.Width(84), s.Height(22), widgets.Fs(11)).
			Disabled(func() bool { return t.PendingCount() > 0 }).
			OnChange(func() { tableSizeChanged(a, t) })
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(locales.ResultFooterPrevPage()).Tooltip(locales.ResultFooterPrevPage()).
			Disabled(func() bool { return t.Page.Get() <= 1 || t.PageSize.Get() == wtab.TableAllRows || t.PendingCount() > 0 }).
			OnClick(func() { tablePrevPage(a, t) }).Children(func() {
			ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(12), s.Height(12), s.Rotate(90))
		})
		page := ui.TextInput(t.PageText)
		page.OnSubmit(commitPage)
		page.OnFocusLeave(commitPage)
		page.Label(locales.TablePageLabel())
		page.Style(s.Width(48), s.Height(22), widgets.Fs(11), s.TextAlign(s.Center))
		page.Disabled(func() bool { return t.PageSize.Get() == wtab.TableAllRows })
		ui.Show(func() bool {
			return t.Total.Get() >= 0 && t.PageSize.Get() != wtab.TableAllRows && t.PageSize.Get() > 0
		}, func() {
			ui.Text(func() string {
				size := int64(t.PageSize.Get())
				last := (t.Total.Get() + size - 1) / size
				if last < 1 {
					last = 1
				}
				return "/ " + strconv.FormatInt(last, 10)
			}).Style(viewStatus)
		}, func() {})
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(locales.ResultFooterNextPage()).Tooltip(locales.ResultFooterNextPage()).
			Disabled(func() bool { return t.PendingCount() > 0 || !t.HasNextPage() }).
			OnClick(func() { tableNextPage(a, t) }).Children(func() {
			ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(12), s.Height(12), s.Rotate(270))
		})
		ui.Box().Style(statusSep)
		ui.Text(func() string {
			if total := t.Total.Get(); total >= 0 {
				return locales.WorkspaceRowsCount(strconv.FormatInt(total, 10))
			}
			if br := t.Browse.Get(); br != nil {
				return locales.WorkspaceRowsCount(strconv.Itoa(len(br.Rows)))
			}
			return ""
		}).Style(viewStatus)
		ui.Show(func() bool { return t.Total.Get() < 0 }, func() {
			widgets.Button(locales.ResultFooterLoadTotal(), func() { countTableRows(a, t) })
		}, func() {})
		ui.Show(func() bool { return t.Counting.Get() }, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		ui.Box().Style(s.Grow(1))
	})
}

// tableDDLPanel shows the table's CREATE statement beside the data, with Copy
// and Refresh.
func tableDDLPanel(a *core.App, t *wtab.TableState) {
	ddlSidePanel(a, t.Ddl, t.StructLoading, t.DDLErr, func() { reloadStructure(a, t) },
		func() { t.DDLOpen.Set(false) })
}

// ddlSidePanel is the DDL side panel shared by table data and the tables
// overview: header with Copy, Refresh and Close, then loading/error/SQL.
func ddlSidePanel(a *core.App, ddl *ui.Signal[string], loading *ui.Signal[bool], errText *ui.Signal[string], refresh, close func()) {
	ui.Column().Style(s.Width(340), s.MinWidth(240), s.MaxWidth(560), s.Height(s.Fill),
		s.Background(widgets.ColorContent), s.BorderWidth(0, 0, 0, 1), s.BorderColor(widgets.ColorSeparator)).Children(func() {
		ui.Row().Style(widgets.Pad(6, 10), widgets.Gap(6), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(widgets.ColorSeparator)).Children(func() {
			ui.Text(locales.StructureDdl()).Style(sectionTitle)
			ui.Box().Style(s.Grow(1))
			ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(locales.StructureCopyDdl()).Tooltip(locales.StructureCopyDdl()).
				Disabled(func() bool { return strings.TrimSpace(ddl.Get()) == "" }).
				OnClick(func() {
					ui.Current().Clipboard().SetText(ddl.Peek())
					core.Toast(a, locales.StructureCopied())
				}).Children(func() {
				ui.Icon(widgets.Icons.Copy).Style(s.Width(11), s.Height(11))
			})
			ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(locales.ObjectTreeRefreshTree()).Tooltip(locales.ObjectTreeRefreshTree()).
				Disabled(func() bool { return loading.Get() }).
				OnClick(refresh).Children(func() {
				ui.Icon(widgets.Icons.Refresh).Style(s.Width(12), s.Height(12))
			})
			ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
				Label(locales.CommonClose()).Tooltip(locales.CommonClose()).
				OnClick(close).Children(func() {
				ui.Icon(widgets.Icons.Close).Style(s.Width(10), s.Height(10))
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
			ui.Column().Style(widgets.Pad(10, 12)).Children(func() {
				ui.Text(func() string { return locales.StructureDdlFailed(errText.Get()) }).
					Style(resultError).Selectable()
			})
		}, func() {})
		ui.Show(func() bool {
			return !loading.Get() && errText.Get() == "" && ddl.Get() != ""
		}, func() {
			ui.ScrollView().Style(s.Grow(1)).Children(func() {
				ui.Text(func() string { return ddl.Get() }).Style(ddlText, widgets.Pad(10, 12)).Selectable()
			})
		}, func() {})
	})
}

// --- structure ---------------------------------------------------------------

func tableStructurePane(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return t.StructLoading.Get() }, func() {
			ui.Column().Style(resultHintBox).Children(func() {
				ui.Spinner().Style(s.Width(16), s.Height(16))
				ui.Text(locales.ObjectTreeLoading()).Style(resultHint)
			})
		}, func() {})
		ui.Show(func() bool { return !t.StructLoading.Get() && t.StructErr.Get() != "" }, func() {
			ui.Column().Style(resultHintBox).Children(func() {
				ui.Text(func() string { return locales.StructureFailed(t.StructErr.Get()) }).Style(resultError).Selectable()
				ui.Button(locales.SidebarRetry()).OnClick(func() { reloadStructure(a, t) })
			})
		}, func() {})
		ui.Show(func() bool { return !t.StructLoading.Get() && t.StructErr.Get() == "" && t.StructLoaded.Get() }, func() {
			ui.Show(func() bool { return t.EditingCols.Get() }, func() {
				structureEditor(a, t)
			}, func() {
				ui.ScrollView().Style(s.Grow(1)).Children(func() {
					ui.Column().Style(widgets.Pad(16), widgets.Gap(16)).Children(func() {
						ddlSection(a, t)
						summary := t.Structure.Peek()
						if summary != nil {
							optionsSection(a, *summary)
							columnsSection(a, *summary)
							indexesSection(a, *summary)
							foreignKeysSection(a, *summary)
						}
					})
				})
			})
		}, func() {})
	})
}

func ddlSection(a *core.App, t *wtab.TableState) {
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.StructureDdl()).Style(sectionTitle)
			ui.Box().Style(s.Grow(1))
			widgets.Button(locales.StructureCopyDdl(), func() {
				ui.Current().Clipboard().SetText(t.Ddl.Peek())
				core.Toast(a, locales.StructureCopied())
			})
		})
		if errText := t.DDLErr.Peek(); errText != "" {
			ui.Text(func() string { return locales.StructureDdlFailed(errText) }).Style(resultError).Selectable()
			return
		}
		ui.TextArea(t.Ddl).Lines(4, 16).ReadOnly(true).
			Style(ddlText, s.Width(s.Fill), s.MinHeight(120), s.MaxHeight(260))
	})
}

func optionsSection(a *core.App, summary services.TableSummary) {
	if len(summary.Options) == 0 && summary.Comment == "" {
		return
	}
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Text(locales.StructureOptions()).Style(sectionTitle)
		col := func(label, value string) {
			if value == "" {
				return
			}
			ui.Row().Style(widgets.Gap(10)).Children(func() {
				ui.Text(label).Style(s.Width(90), widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
				ui.Text(value).Style(widgets.GridCell).Selectable()
			})
		}
		col(locales.StructureEngine(), summary.Options["engine"])
		col(locales.StructureCharset(), summary.Options["charset"])
		col(locales.StructureCollation(), summary.Options["collation"])
		col(locales.StructureTableComment(), summary.Comment)
	})
}

func columnsSection(a *core.App, summary services.TableSummary) {
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Text(locales.StructureColumns()).Style(sectionTitle)
		cols := []ui.TableColumn{
			{Title: locales.StructureName(), ID: "name", Width: 180, MinWidth: 80},
			{Title: locales.StructureType(), ID: "type", Width: 160, MinWidth: 80},
			{Title: locales.StructureNullable(), ID: "nullable", Width: 70},
			{Title: locales.StructureDefault(), ID: "default", Width: 120, MinWidth: 60},
			{Title: locales.StructurePrimaryKey(), ID: "pk", Width: 50},
			{Title: locales.StructureComment(), ID: "comment", Width: 200, MinWidth: 80},
		}
		rows := summary.Columns
		ui.Table(rows, func(c dbdriver.ColumnMeta) string { return c.Name }, cols, func(c dbdriver.ColumnMeta, col int) {
			switch col {
			case 0:
				ui.Text(c.Name).Style(widgets.GridCell)
			case 1:
				ui.Text(c.NativeType).Style(widgets.GridCell)
			case 2:
				ui.Text(widgets.YesNo(c.Nullable)).Style(widgets.GridCell)
			case 3:
				if c.Default == nil {
					ui.Text("—").Style(gridNull)
				} else {
					ui.Text(*c.Default).Style(widgets.GridCell)
				}
			case 4:
				if c.IsPrimaryKey {
					ui.Text(locales.CommonYes()).Style(widgets.GridCell)
				}
			case 5:
				ui.Text(c.Comment).Style(widgets.GridCell)
			}
		}).RowHeight(24)
	})
}

func indexesSection(a *core.App, summary services.TableSummary) {
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Text(locales.StructureIndexes()).Style(sectionTitle)
		if len(summary.Indexes) == 0 {
			ui.Text(locales.StructureEmpty()).Style(structEmpty)
			return
		}
		cols := []ui.TableColumn{
			{Title: locales.StructureName(), ID: "name", Width: 200, MinWidth: 80},
			{Title: locales.StructureUnique(), ID: "unique", Width: 70},
			{Title: locales.StructurePrimary(), ID: "primary", Width: 70},
			{Title: locales.StructureColumnsHeader(), ID: "columns", Width: 300, MinWidth: 100},
			{Title: locales.StructureType(), ID: "type", Width: 100},
		}
		rows := summary.Indexes
		ui.Table(rows, func(ix dbdriver.IndexInfo) string { return ix.Name }, cols, func(ix dbdriver.IndexInfo, col int) {
			switch col {
			case 0:
				ui.Text(ix.Name).Style(widgets.GridCell)
			case 1:
				ui.Text(widgets.YesNo(ix.Unique)).Style(widgets.GridCell)
			case 2:
				ui.Text(widgets.YesNo(ix.Primary)).Style(widgets.GridCell)
			case 3:
				ui.Text(indexColumns(ix)).Style(widgets.GridCell)
			case 4:
				ui.Text(ix.Type).Style(widgets.GridCell)
			}
		}).RowHeight(24)
	})
}

func foreignKeysSection(a *core.App, summary services.TableSummary) {
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Text(locales.StructureForeignKeys()).Style(sectionTitle)
		if len(summary.ForeignKeys) == 0 {
			ui.Text(locales.StructureEmpty()).Style(structEmpty)
			return
		}
		cols := []ui.TableColumn{
			{Title: locales.StructureName(), ID: "name", Width: 200, MinWidth: 80},
			{Title: locales.StructureColumnsHeader(), ID: "columns", Width: 220, MinWidth: 80},
			{Title: locales.StructureReferences(), ID: "refs", Width: 280, MinWidth: 100},
			{Title: locales.StructureOnUpdate(), ID: "onupdate", Width: 110},
			{Title: locales.StructureOnDelete(), ID: "ondelete", Width: 110},
		}
		rows := summary.ForeignKeys
		ui.Table(rows, func(fk dbdriver.ForeignKeyInfo) string { return fk.Name }, cols, func(fk dbdriver.ForeignKeyInfo, col int) {
			switch col {
			case 0:
				ui.Text(fk.Name).Style(widgets.GridCell)
			case 1:
				ui.Text(strings.Join(fk.Columns, ", ")).Style(widgets.GridCell)
			case 2:
				ui.Text(fkReference(fk)).Style(widgets.GridCell)
			case 3:
				ui.Text(fk.OnUpdate).Style(widgets.GridCell)
			case 4:
				ui.Text(fk.OnDelete).Style(widgets.GridCell)
			}
		}).RowHeight(24)
	})
}

// --- helpers -----------------------------------------------------------------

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
func pickTableColumn(a *core.App, t *wtab.TableState, id string) {
	if t == nil {
		return
	}
	t.Picked.Clear()
	t.Block.Set(ui.ColumnRange{})
	t.ColPick.Set(id)
}

// copyTableSelection puts what the grid has chosen on the clipboard, as
// Copy (Cmd+C) does.
func copyTableSelection(a *core.App, t *wtab.TableState) {
	if t == nil {
		return
	}
	copyWithToast(a, t.SelectionText())
}

// copyTableSelectionWithHeader is copyTableSelection with the columns' names
// first.
func copyTableSelectionWithHeader(a *core.App, t *wtab.TableState) {
	if t == nil {
		return
	}
	copyWithToast(a, t.SelectionTextWithHeader(true))
}

// copyWithToast puts text on the clipboard and says it copied.
func copyWithToast(a *core.App, text string) {
	if text == "" {
		return
	}
	ui.Current().Clipboard().SetText(text)
	core.Toast(a, locales.TableCopied())
}

// copyTableColumn puts every row of a column on the clipboard, with its name
// first when header is set.
func copyTableColumn(a *core.App, t *wtab.TableState, di int, header bool) {
	if t == nil {
		return
	}
	copyWithToast(a, t.ColumnText(di, header))
}

// tableRowMenu fills the menu of a right-click on the row numbers or the
// whole rows chosen: the rows as TSV, with or without their names, and their
// deletion.
func tableRowMenu(a *core.App, t *wtab.TableState, m *ui.Menu) {
	n := t.Picked.Len()
	if n == 0 {
		return
	}
	label := locales.TableCopyRow()
	if n > 1 {
		label = locales.TableCopyRowsN(strconv.Itoa(n))
	}
	m.Item(label).OnClick(func() { copyTableRows(a, t, -1, false) })
	m.Item(locales.TableCopyRowsColumns()).OnClick(func() { copyTableRows(a, t, -1, true) })
	if t.CanCopyInsert(true) {
		m.Item(locales.TableCopyInsert()).OnClick(func() { copyWithToast(a, t.InsertSQL(true)) })
		if t.CanCopyUpdate(true) {
			m.Item(locales.TableCopyUpdate()).OnClick(func() { copyWithToast(a, t.UpdateSQL(true)) })
		}
	}
	if !t.CanEdit() {
		return
	}
	m.Separator()
	m.Item(deleteRowsLabel(a, t)).OnClick(func() { tableDeleteSelectedRow(a, t) })
}

// tableHeaderBlankMenu fills the menu of a right-click past the columns:
// the column layout commands the view bar's Columns menu holds too.
func tableHeaderBlankMenu(a *core.App, t *wtab.TableState, m *ui.Menu) {
	hidden := t.Hidden.Peek()
	lay := t.Layout.Peek()
	if len(hidden) > 0 {
		m.Item(locales.TableShowAllColumns()).OnClick(func() { showAllTableColumns(a, t) })
	}
	if len(hidden) > 0 || len(t.Aligns.Peek()) > 0 || len(lay.Order) > 0 || len(lay.Widths) > 0 {
		m.Item(locales.TableResetColumns()).OnClick(func() { resetTableLayout(a, t) })
	}
}

// tableMenuChoose chooses the cell or row a right-click opened the menu on,
// unless it is already in the block chosen, as Finder leaves a selection.
func tableMenuChoose(a *core.App, t *wtab.TableState, row, col, di int) {
	if t == nil || t.TableEl == nil {
		return
	}
	if t.TableEl.CellSelected(row, col) {
		return
	}
	t.Picked.Replace(row)
	t.Selected.Set(row)
	if di < 0 {
		t.Block.Set(ui.ColumnRange{All: true})
		t.ColPick.Set("")
		return
	}
	id := "c" + strconv.Itoa(di)
	t.Block.Set(ui.ColumnRange{Cursor: id, Anchor: id})
	t.ColPick.Set("")
}

// tableColumnsPanel lists the columns with visibility and comments, and a
// filter, in a popover under the toolbar's Columns button.
func tableColumnsPanel(a *core.App, t *wtab.TableState, panel ui.Element) {
	br := t.Browse.Peek()
	if br == nil {
		return
	}
	ui.Column().Style(widgets.Gap(8), widgets.Pad(4)).Children(func() {
		ui.Row().Style(widgets.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(locales.TableColumns()).Style(sectionTitle)
			ui.Box().Style(s.Grow(1))
			ui.Button(locales.TableShowAllColumns()).Style(s.Height(20), widgets.Fs(10)).
				OnClick(func() {
					showAllTableColumns(a, t)
					for _, sig := range t.ColChecks {
						sig.Set(true)
					}
				})
		})
		ui.TextInput(t.ColSearch).Placeholder(locales.TableFilterColumns()).
			Label(locales.TableFilterColumns()).Style(s.Width(s.Fill), s.Height(24), widgets.Fs(11))
		ui.ScrollView().Style(s.MaxHeight(300)).Children(func() {
			ui.Column().Style(widgets.Gap(1)).Children(func() {
				ui.For(func() []int { return t.FilteredColumnOrder() }, func(ci int) string {
					return "c" + strconv.Itoa(ci)
				}, func(ci int) {
					tableColumnRow(a, t, ci)
				})
			})
		})
		if len(t.Hidden.Peek()) > 0 || len(t.Aligns.Peek()) > 0 {
			ui.Button(locales.TableResetColumns()).Style(s.Height(20), widgets.Fs(10)).
				OnClick(func() {
					resetTableLayout(a, t)
					for _, sig := range t.ColChecks {
						sig.Set(true)
					}
				})
		}
	})
}

// tableColumnRow is one column in the panel: visible, name, type and comment.
func tableColumnRow(a *core.App, t *wtab.TableState, ci int) {
	br := t.Browse.Peek()
	if br == nil || ci < 0 || ci >= len(br.Columns) {
		return
	}
	c := br.Columns[ci]
	id := "c" + strconv.Itoa(ci)
	hidden := slices.Contains(t.Hidden.Peek(), id)
	sig := columnCheck(a, t, id, !hidden)
	ui.Watch(sig.Get, func(on, _ bool) {
		if on == slices.Contains(t.Hidden.Peek(), id) {
			toggleTableColumn(a, t, id)
		}
	})
	ui.Row().Style(widgets.Pad(2, 2), widgets.Gap(6), s.Align(s.Center), s.Radius(4),
		s.Hover(s.Background(widgets.ColorHoverFill))).Children(func() {
		ui.Checkbox(sig, "")
		ui.Column().Style(widgets.Gap(0), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(widgets.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(c.Name).Style(widgets.Fs(12), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true))
				if c.IsPrimaryKey {
					ui.Text("PK").Style(treeBadge)
				}
			})
			ui.Show(func() bool { return columnComment(a, t, c.Name) != "" }, func() {
				ui.Text(func() string { return columnComment(a, t, c.Name) }).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
			}, func() {})
		})
		ui.Text(c.NativeType).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
	})
}

// columnCheck is a column's visibility flag, kept across renders.
func columnCheck(a *core.App, t *wtab.TableState, id string, visible bool) *ui.Signal[bool] {
	if t.ColChecks == nil {
		t.ColChecks = map[string]*ui.Signal[bool]{}
	}
	if sig, ok := t.ColChecks[id]; ok {
		return sig
	}
	sig := ui.NewSignal(visible)
	t.ColChecks[id] = sig
	return sig
}

// columnComment returns a column's comment when the structure summary is
// loaded.
func columnComment(a *core.App, t *wtab.TableState, name string) string {
	sum := t.Structure.Get()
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
