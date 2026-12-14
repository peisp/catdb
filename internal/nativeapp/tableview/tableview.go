package tableview

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/datatools"
	"catdb/internal/nativeapp/query"
	"catdb/internal/nativeapp/structureview"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/locales"
)

var (
	// The WHERE / ORDER BY region lives in the view bar, between the row
	// actions and the panel buttons, as the legacy table view had it.
	FilterBar = s.Of(s.Grow(1), s.MinWidth(280), widgets.Gap(6), s.Align(s.Center))
	// The side panels' title bar matches the grid's 32px header and the line
	// under it, so their borders line up.
	drawerHeader = s.Of(s.Height(33), s.NoShrink(true), widgets.Pad(0, 10), widgets.Gap(6), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator))
	// Its footer matches the data grid's footer.
	drawerFooter = s.Of(s.Height(26), s.NoShrink(true), widgets.Pad(0, 10), widgets.Gap(6), s.Align(s.Center),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator))
	// The WHERE / ORDER BY fields are SQL, in the monospace the filter bar
	// used before the native UI, as the cells they filter.
	filterInput = s.Of(s.Grow(1), s.Height(24), s.MinWidth(0), widgets.Fs(12), s.Font("monospace"))
	// The two clauses live in the split's panes; their rows take its size,
	// with a little room on either side of the divider between them.
	filterRegion      = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), widgets.Gap(6), s.Align(s.Center))
	filterRegionLeft  = s.Of(filterRegion, s.PaddingRight(widgets.Space(6)))
	filterRegionRight = s.Of(filterRegion, s.PaddingLeft(widgets.Space(6)))
	filterErrorBar    = s.Of(widgets.Pad(4, 8), widgets.Gap(6), s.NoShrink(true), s.Align(s.Center),
		s.Background(widgets.ColorDanger.Alpha(0.10)))
	filterErrorText = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorDanger))
	// A rule between the filter's regions: each clause and the actions that
	// run them read as their own group.
	filterDivider = s.Of(s.Width(1), s.Height(18), s.Background(widgets.ColorSeparator), s.NoShrink(true))
	readOnlyBar   = s.Of(s.Height(28), s.NoShrink(true), widgets.Pad(0, 10), widgets.Gap(6), s.Align(s.Center),
		s.Background(widgets.ColorAccentSoft))
	readOnlyText = s.Of(widgets.Fs(11), s.TextColor(widgets.ColorTextPrimary), s.NoWrap(true))
	readOnlyTag  = s.Of(s.Height(20), s.NoShrink(true), widgets.Pad(0, 6), s.Radius(4), s.Align(s.Center),
		s.Background(widgets.ColorAccentSoft), widgets.Fs(10), s.TextColor(widgets.ColorAccent), s.NoWrap(true))
	// The footer shows the SQL the grid ran and the last DML saved, with the
	// page size at its end as the legacy result footer did.
	footerSQLBox   = s.Of(s.Grow(1), s.MinWidth(0), s.Align(s.Center), widgets.Gap(6))
	footerSQLLines = s.Of(s.Grow(1), s.MinWidth(0), s.Direction(s.Vertical), widgets.Gap(1))
	footerSQLLine  = s.Of(s.Align(s.Center), widgets.Gap(4), s.MinWidth(0))
	footerSQLTag   = s.Of(widgets.Fs(9), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true), s.NoShrink(true))
	footerSQLText  = s.Of(widgets.Fs(10.5), s.Font("monospace"), s.TextColor(widgets.ColorTextSecondary),
		s.LineHeight(1.1), s.SingleLine(true), s.MinWidth(0))
	footerSQLCopy  = s.Of(widgets.ButtonStyle, s.Height(18), widgets.Pad(0, 6), s.NoShrink(true), widgets.Fs(10))
	tableFooterBar = s.Of(widgets.ResultFooterStyle, s.Height(26), widgets.Pad(0, 6), widgets.Gap(4))
	sectionBox     = s.Of(widgets.Pad(10), s.Radius(6), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator), s.Background(widgets.ColorChrome))
)

// filterMinWidth is the narrowest either clause's area may be dragged to.
const filterMinWidth = 120

// TablePane is one table tab: its view bar, then the data or structure pane.
func TablePane(a *core.App, tab *wtab.WorkspaceTab) {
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
				ui.Show(func() bool { return t.ColumnsOpen.Get() }, func() {
					tableColumnsDrawer(a, t)
				}, func() {})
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
	ui.Row().Style(widgets.QueryBar).Children(func() {
		ui.Show(func() bool { return t.Mode.Get() == 0 }, func() {
			// Row edits lead the bar, then save/discard and refresh, then the
			// filters, then the panel and file actions, as the legacy table
			// view toolbar arranged them.
			tableRowButtons(a, t)
			ui.Show(func() bool { return t.PendingCount() > 0 || t.NewRow.Get() }, func() {
				ui.PrimaryButton(locales.CommonSave()).Style(s.Height(24), widgets.Fs(12), widgets.Pad(0, 10)).Disabled(func() bool {
					return t.Applying.Get() || (t.PendingCount() == 0 && !t.NewRowHasValues())
				}).OnClick(func() { tbl.SaveTableChanges(a, t) })
				widgets.ButtonWhen(locales.CommonCancel(), func() bool {
					return t.Applying.Get() || t.Loading.Get()
				}, func() {
					if t.NewRow.Peek() && t.PendingLoadedCount() == 0 {
						tbl.CancelNewRow(a, t)
						return
					}
					tbl.ReloadTableData(a, t)
				})
			}, func() {})
			ui.Show(func() bool { return t.Applying.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.ObjectTreeRefreshTree()).Tooltip(locales.ObjectTreeRefreshTree()).
				Disabled(func() bool { return t.Loading.Get() || t.Applying.Get() }).
				OnClick(func() {
					// Reloading the rows also lets go of unsaved edits.
					if n := t.PendingCount(); n > 0 {
						core.Toast(a, locales.TableDiscardedChanges(strconv.Itoa(n)))
					}
					tbl.ReloadTableData(a, t)
				}).Children(func() {
				ui.Icon(widgets.Icons.TableRefresh).Style(s.Width(14), s.Height(14),
					s.TextColor(widgets.ColorTextPrimary))
			})
			ui.Box().Style(filterDivider)
			tableFilterBar(a, t)
			ui.Box().Style(filterDivider)
			ui.Show(func() bool { return tableReadOnly(t) }, func() {
				ui.Box().Style(readOnlyTag).Children(func() {
					ui.Text(locales.TableReadOnlyTag()).Style(s.NoWrap(true))
				})
			}, func() {})
			tableColumnsButton(a, t)
			tableDDLButton(a, t)
			ui.Box().Style(widgets.DropdownStyle, widgets.Pad(0, 4)).
				Role(ui.RoleButton).Focusable().Label(locales.ExportButton()).
				Tooltip(locales.ExportButton()).
				Disabled(func() bool {
					return t.Applying.Get() || t.Browse.Get() == nil
				}).Menu(datatools.ExportTableMenu(a, t.Tab)).Children(func() {
				ui.Text(locales.ExportButton()).Style(s.NoWrap(true))
				ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(11), s.Height(11),
					s.TextColor(widgets.ColorTextSecondary))
			})
		}, func() {
			ui.Box().Style(s.Grow(1))
			ui.Show(func() bool { return t.EditingCols.Get() }, func() {
				ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
					return t.Planning.Get() || t.Altering.Get()
				}).OnClick(func() { tbl.PreviewStructureEdit(a, t) }).Children(func() {
					ui.Text(locales.StructureApplyPlan()).Style(s.NoWrap(true))
				})
				ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
					return t.Planning.Get() || t.Altering.Get()
				}).OnClick(func() { tbl.CancelStructureEdit(a, t) }).Children(func() {
					ui.Text(locales.CommonCancel()).Style(s.NoWrap(true))
				})
			}, func() {
				ui.Box().Style(widgets.ButtonStyle).Disabled(func() bool {
					return t.StructLoading.Get() || !t.StructLoaded.Get()
				}).OnClick(func() { tbl.StartStructureEdit(a, t) }).Children(func() {
					ui.Text(locales.StructureEditColumns()).Style(s.NoWrap(true))
				})
			})
			ui.Show(func() bool { return t.Planning.Get() || t.Altering.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.ObjectTreeRefreshTree()).Tooltip(locales.ObjectTreeRefreshTree()).
				Disabled(func() bool { return t.StructLoading.Get() || t.EditingCols.Get() }).
				OnClick(func() { tbl.ReloadStructure(a, t) }).Children(func() {
				ui.Icon(widgets.Icons.Refresh).Style(s.Width(14), s.Height(14))
			})
			ui.MenuButton("⋯", func(m *ui.Menu) {
				m.Item(locales.TableRenameTable()).OnClick(func() { tbl.AskRenameTable(a, t) })
				m.Item(locales.TableTruncateTable()).OnClick(func() { tbl.AskTruncateTable(a, t) })
				m.Separator()
				m.Item(locales.TableDropTable()).Danger().OnClick(func() { tbl.AskDropTable(a, t) })
			}).Style(s.Width(26), s.Height(24), widgets.Fs(12))
		})
	})
}

func createTableBar(a *core.App, t *wtab.TableState) {
	ui.Row().Style(widgets.QueryBar).Children(func() {
		ui.Text(locales.StructureNewTable()).Style(widgets.SectionTitle)
		ui.TextInput(t.Name).Placeholder(locales.StructureTableName()).
			Label(locales.StructureTableName()).
			Style(s.Width(240), s.Height(24), widgets.Fs(12))
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return t.Planning.Get() || t.Altering.Get() }, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		widgets.Button(locales.StructureCreateTable(), func() { tbl.PreviewCreateTable(a, t) })
		widgets.Button(locales.CommonCancel(), func() { query.CloseTabNow(a, t.Tab) })
	})
}

func tableDataPane(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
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
			ui.Show(func() bool { return t.Loading.Get() && t.Browse.Get() == nil }, func() {
				ui.Column().Style(widgets.ResultHintBox).Children(func() {
					ui.Spinner().Style(s.Width(16), s.Height(16))
					ui.Text(locales.ObjectTreeLoading()).Style(widgets.ResultHint)
				})
			}, func() {})
			ui.Show(func() bool { return !t.Loading.Get() && t.Err.Get() != "" }, func() {
				ui.Column().Style(widgets.ResultHintBox).Children(func() {
					ui.Text(func() string { return locales.TableBrowseFailed(t.Err.Get()) }).Style(widgets.ResultError).Selectable()
					ui.Button(locales.SidebarRetry()).OnClick(func() { tbl.LoadTableData(a, t) })
				})
			}, func() {})
			// The grid stays while a reload runs, so a sort keeps its place
			// instead of starting again from the first column; a load with no
			// rows yet shows the spinner instead.
			ui.Show(func() bool {
				return t.Err.Get() == "" && t.Browse.Get() != nil
			}, func() {
				ui.DynamicOn(func() int { return t.GridRev.Get() }, func(int) { tableGrid(a, t) })
			}, func() {})
			ui.Show(func() bool {
				br := t.Browse.Get()
				return !t.Loading.Get() && t.Err.Get() == "" && br != nil && len(br.Rows) == 0
			}, func() {
				ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
					s.Align(s.Center), s.Justify(s.Center), widgets.Gap(8)).Children(func() {
					ui.Text(locales.WorkspaceNoRows()).Style(widgets.ResultHint)
					ui.Text(locales.TableEmptyHint()).Style(widgets.ViewStatus)
				})
			}, func() {})
		})
		tableFooter(a, t)
	})
}

// tableFilterBar is the WHERE / ORDER BY region of the table's view bar.
func tableFilterBar(a *core.App, t *wtab.TableState) {
	ui.Row().Style(FilterBar).Children(func() {
		ui.SplitPercent(t.FilterSplit,
			func() {
				ui.Row().Style(filterRegionLeft).Children(func() {
					query.SQLFragmentInput(a, t, t.Where, false, t.WhereSuggest,
						func() { tbl.TableApplyFilter(a, t) },
						func() {
							t.Where.Set("")
							tbl.TableApplyFilter(a, t)
						},
					).Style(filterInput)
				})
			},
			func() {
				ui.Row().Style(filterRegionRight).Children(func() {
					query.SQLFragmentInput(a, t, t.OrderBy, true, t.OrderSuggest,
						func() { tbl.TableApplyFilter(a, t) },
						func() {
							t.OrderBy.Set("")
							tbl.TableApplyFilter(a, t)
						},
					).Style(filterInput)
				})
			},
		).Reset(50).
			Limits(ui.SplitLimits{FirstMin: filterMinWidth, SecondMin: filterMinWidth}).
			Style(s.Grow(1), s.Height(24), s.MinWidth(0))
		ui.Box().Style(filterDivider)
		tableHistoryButton(a, t)
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).
			Role(ui.RoleButton).Focusable().
			Label(locales.TableFilterApply()).Tooltip(locales.TableFilterApply()).
			Disabled(func() bool { return t.PendingCount() > 0 || t.Loading.Get() }).
			OnClick(func() { tbl.TableApplyFilter(a, t) }).Children(func() {
			ui.Icon(widgets.Icons.CornerDownLeft).Style(s.Width(14), s.Height(14), s.TextColor(widgets.ColorTextPrimary))
		})
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).
			Role(ui.RoleButton).Focusable().
			Label(locales.TableFilterClear()).Tooltip(locales.TableFilterClear()).
			Disabled(func() bool { return t.PendingCount() > 0 || t.Loading.Get() }).
			OnClick(func() { tbl.TableClearFilter(a, t) }).Children(func() {
			ui.Icon(widgets.Icons.CircleX).Style(s.Width(14), s.Height(14), s.TextColor(widgets.ColorTextPrimary))
		})
	})
}

// tableReadOnly reports whether the loaded table has no usable unique key, so
// its rows cannot be edited.
func tableReadOnly(t *wtab.TableState) bool {
	br := t.Browse.Get()
	return br != nil && (!br.HasUniqueKey || len(br.PrimaryKey) == 0)
}

// tableColumnsButton toggles the columns drawer from the view bar.
func tableColumnsButton(a *core.App, t *wtab.TableState) {
	ui.Box().Style(widgets.IconButton, s.Background(func() s.Color {
		if t.ColumnsOpen.Get() {
			return widgets.ColorAccentSoft
		}
		return s.Transparent
	})).Role(ui.RoleButton).Focusable().Expanded(t.ColumnsOpen).
		Label(locales.TableColumns()).Tooltip(locales.TableColumns()).
		Disabled(func() bool { return t.Browse.Get() == nil || t.Loading.Get() }).
		OnClick(func() {
			if !t.ColumnsOpen.Peek() {
				t.DDLOpen.Set(false)
				tbl.EnsureStructure(a, t)
			}
			t.ColumnsOpen.Set(!t.ColumnsOpen.Peek())
		}).Children(func() {
		ui.Icon(widgets.Icons.PanelRight).Style(s.Width(14), s.Height(14),
			s.TextColor(func() s.Color {
				if t.ColumnsOpen.Get() {
					return widgets.ColorAccent
				}
				return widgets.ColorTextPrimary
			}))
	})
}

// tableDDLButton toggles the DDL panel from the view bar.
func tableDDLButton(a *core.App, t *wtab.TableState) {
	ui.Box().Style(widgets.IconButton, s.Background(func() s.Color {
		if t.DDLOpen.Get() {
			return widgets.ColorAccentSoft
		}
		return s.Transparent
	})).Role(ui.RoleButton).Focusable().
		Label(locales.StructureDdl()).Tooltip(locales.StructureDdl()).
		OnClick(func() {
			if !t.DDLOpen.Peek() {
				t.ColumnsOpen.Set(false)
				tbl.EnsureStructure(a, t)
			}
			t.DDLOpen.Set(!t.DDLOpen.Peek())
		}).Children(func() {
		ui.Icon(widgets.Icons.Code).Style(s.Width(14), s.Height(14),
			s.TextColor(func() s.Color {
				if t.DDLOpen.Get() {
					return widgets.ColorAccent
				}
				return widgets.ColorTextPrimary
			}))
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
				m.Item(tbl.FilterEntryLabel(entry)).OnClick(func() { tbl.ApplyTableFilterEntry(a, t, entry) })
			}
			if len(t.History.Peek()) > 0 {
				m.Separator()
				m.Item(locales.TableClearFilterHistory()).OnClick(func() { tbl.ClearTableFilterHistory(a, t) })
			}
		}).Children(func() {
		ui.Icon(widgets.Icons.History).Style(s.Width(13), s.Height(13), s.TextColor(widgets.ColorTextPrimary))
	})
}

func tableGrid(a *core.App, t *wtab.TableState) {
	br := t.Browse.Peek()
	if br == nil {
		return
	}
	rows := ui.NewMemoFunc(func() []wtab.BrowseRow {
		br := t.Browse.Get()
		if br == nil {
			return nil
		}
		out := make([]wtab.BrowseRow, len(br.Rows))
		for i, cells := range br.Rows {
			out[i] = wtab.BrowseRow{Index: i, Cells: cells}
		}
		if t.NewRow.Get() {
			out = append(out, wtab.BrowseRow{Index: len(br.Rows)})
		}
		return out
	}, nil)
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
		Choose: func(id string, desc, add bool) { tbl.TableChooseSort(a, t, id, desc, add) },
		Clear:  func() { tbl.ClearTableSort(a, t) },
		Extend: true,
	}
	// The last cells built per column, for the drawer to scroll a field into
	// view; the rows that scroll away stop being valid by themselves.
	cellRefs := map[int][]wtab.GridCellRef{}
	table := widgets.GridView(rows, widgets.GridSpec[wtab.BrowseRow, int]{
		Key:     func(r wtab.BrowseRow) int { return r.Index },
		Columns: cols,
		Cell: func(r wtab.BrowseRow, col int, frame ui.Element) {
			di := dataOf[col]
			if di >= 0 {
				refs := append(cellRefs[di], wtab.GridCellRef{Row: r.Index, El: frame})
				if len(refs) > 64 {
					copy(refs, refs[len(refs)-64:])
					refs = refs[:64]
				}
				cellRefs[di] = refs
			}
			align := s.End
			if di >= 0 && di < len(br.Columns) {
				align = widgets.GridAlign(t.Aligns.Peek(), "c"+strconv.Itoa(di), br.Columns[di])
			}
			if di >= 0 {
				id := "c" + strconv.Itoa(di)
				frame.Style(s.Background(func() s.Color {
					if t.IsNewRow(r.Index) {
						return widgets.ColorAccent.Alpha(0.06)
					}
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
							if t.IsNewRow(r.Index) {
								return widgets.ColorAccent
							}
							return widgets.ColorTextTertiary
						}),
					)
				})
				return
			}
			if di < 0 || di >= len(br.Columns) {
				return
			}
			var v any
			if di < len(r.Cells) {
				v = r.Cells[di]
			}
			cell := t.CellFor(r.Index, di+1, v, br.Columns[di])
			// value reads the row as it is now: a reload replaces the rows
			// under the elements the grid keeps, so a cell reads the data at
			// paint time rather than the copy it was built with.
			value := func() any {
				cur := t.Browse.Get()
				if cur == nil || r.Index < 0 || r.Index >= len(cur.Rows) {
					return nil
				}
				cells := cur.Rows[r.Index]
				if di < 0 || di >= len(cells) {
					return nil
				}
				return cells[di]
			}
			ui.Show(func() bool { return t.IsDeleted(r.Index) }, func() {
				ui.Text(func() string { return wtab.GridText(value()) }).
					Style(widgets.GridCell, s.Opacity(0.5), s.Strikethrough(true))
			}, func() {
				if cell.Editable {
					key := tbl.CellKey(r.Index, di+1)
					ui.Show(func() bool { return t.EditKey.Get() == key }, func() {
						input := ui.TextInput(t.EditDraft).
							OnSubmit(func() { tbl.CommitTableCell(a, t, cell) })
						// An empty field over a NULL says NULL itself, so the
						// word does not look like a text value.
						input.Placeholder(func() string {
							if t.IsNewRow(r.Index) {
								return locales.TableInsertPlaceholder()
							}
							if cellNull(cell) {
								return "NULL"
							}
							return ""
						})
						input.OnKey(func(e ui.KeyEvent) bool {
							switch e.Key {
							case ui.KeyEscape:
								tbl.CancelTableCell(a, t)
								return true
							case ui.KeyTab:
								tbl.CommitTableCell(a, t, cell)
								tbl.MoveTableCell(a, t, cell, e.Mods&ui.Shift != 0)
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
								tbl.CommitTableCell(a, t, cell)
							}
						})
						input.Style(widgets.GridEditInput, s.TextAlign(align))
						input.Focus()
						input.SetTextSelection(0, len([]rune(t.EditDraft.Peek())))
					}, func() {
						if t.IsNewRow(r.Index) {
							ui.Text(func() string { return wtab.GridText(cell.Text.Get()) }).
								Style(widgets.GridCell, s.Grow(1), s.TextAlign(align))
							return
						}
						ui.Show(func() bool { return cellNull(cell) }, func() {
							ui.Row().Style(s.Grow(1), s.Justify(align),
								s.Background(func() s.Color {
									if cell.Dirty() {
										return widgets.ColorAccentSoft
									}
									return s.Transparent
								})).Children(func() {
								ui.Text("NULL").Style(widgets.GridNullBadge)
							})
						}, func() {
							ui.Text(func() string { return wtab.GridText(wtab.CellValueOf(cell, value())) }).
								Style(widgets.GridCell, s.Grow(1),
									s.TextAlign(align),
									s.Background(func() s.Color {
										if cell.Dirty() {
											return widgets.ColorAccentSoft
										}
										return s.Transparent
									}),
								)
						})
					})
					return
				}
				ui.Show(func() bool { return value() == nil }, func() {
					ui.Text("NULL").Style(widgets.GridNullBadge)
				}, func() {
					ui.Text(func() string { return wtab.GridText(value()) }).Style(widgets.GridCell)
				})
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
			if t.IsNewRow(r.Index) {
				m.Item(locales.TableDeleteRow()).OnClick(func() { tbl.CancelNewRow(a, t) })
				return
			}
			if di < 0 {
				tableRowMenu(a, t, m)
				return
			}
			cur := t.Browse.Peek()
			if cur == nil || r.Index < 0 || r.Index >= len(cur.Rows) ||
				di >= len(cur.Rows[r.Index]) || di >= len(br.Columns) {
				return
			}
			v := cur.Rows[r.Index][di]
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
				m.Item(locales.TableCopyInsert()).OnClick(func() { core.CopyWithToast(a, t.InsertSQL(false)) })
				if t.CanCopyUpdate(false) {
					m.Item(locales.TableCopyUpdate()).OnClick(func() { core.CopyWithToast(a, t.UpdateSQL(false)) })
				}
			}
			m.Item(locales.TableCopyRow()).OnClick(func() { tbl.CopyTableRows(a, t, r.Index, false) })
			if t.Picked.Len() > 1 {
				m.Item(locales.TableCopyRowsN(strconv.Itoa(t.Picked.Len()))).
					OnClick(func() { tbl.CopyTableRows(a, t, -1, false) })
			}
			m.Separator()
			m.Item(locales.TableViewValue()).OnClick(func() {
				core.OpenCellView(a, br.Columns[di].Name, r.Index+1, wtab.CellValueOf(cell, v))
			})
			if cell.Editable && tbl.NeedsValueEditor(wtab.CellValueOf(cell, v), br.Columns[di]) {
				m.Item(locales.TableEditValue()).OnClick(func() { core.OpenCellEdit(a, t, cell) })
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
				m.Item(label).OnClick(func() { tbl.TableDeleteSelectedRow(a, t) })
			}
			if !cell.Null.Peek() {
				m.Item(locales.TableSetNull()).OnClick(func() {
					tbl.SetCellNull(a, t, cell)
				})
			}
			if wtab.TextualType(br.Columns[di].LogicalType) {
				m.Item(locales.TableSetEmptyString()).OnClick(func() {
					tbl.SetCellEmptyString(a, t, cell)
				})
			}
			if cell.Dirty() {
				m.Separator()
				m.Item(locales.TableRevertCell()).OnClick(func() {
					tbl.RevertTableCell(a, t, cell)
				})
			}
		}).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	t.ColumnCells = cellRefs
	t.TableEl = table
	table.OnKey(func(e ui.KeyEvent) bool {
		if e.Key == ui.KeyV && e.Mods&ui.Cmd != 0 && t.EditKey.Peek() == "" {
			tbl.PasteTableCells(a, t)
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
		draft := t.IsNewRow(r.Index)
		if ci < 0 || ci >= len(br.Columns) || (!draft && ci >= len(r.Cells)) || t.IsDeleted(r.Index) {
			return
		}
		t.Selected.Set(r.Index)
		var v any
		if !draft && ci < len(r.Cells) {
			v = r.Cells[ci]
		}
		cell := t.CellFor(r.Index, ci+1, v, br.Columns[ci])
		if cell.Editable {
			tbl.BeginCellEdit(a, t, cell)
			return
		}
		core.OpenCellView(a, br.Columns[ci].Name, r.Index+1, wtab.CellValueOf(cell, v))
	})
	// The columns as the user arranges them, kept per table.
	ui.WatchFunc(func() ui.TableLayout { return t.Layout.Get() }, func(l, _ ui.TableLayout) {
		tbl.SaveTableLayout(a, t, l)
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
			tbl.AlignTableColumn(a, t, id, name)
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
		m.Item(locales.TableHideColumn()).OnClick(func() { tbl.ToggleTableColumn(a, t, id) })
		if hidden := t.Hidden.Peek(); len(hidden) > 0 {
			m.Item(locales.TableShowAllColumns()).OnClick(func() { tbl.ShowAllTableColumns(a, t) })
		}
		lay := t.Layout.Peek()
		if len(t.Aligns.Peek()) > 0 || len(lay.Order) > 0 || len(lay.Widths) > 0 {
			m.Item(locales.TableResetColumns()).OnClick(func() { tbl.ResetTableLayout(a, t) })
		}
	})
}

// cellNull reports whether a cell shows an actual NULL: a pending NULL, or
// the NULL it was loaded with and no text typed over it.
func cellNull(cell *wtab.TableCell) bool {
	if cell == nil {
		return false
	}
	if cell.Null.Get() {
		return true
	}
	return cell.Orig == nil && !cell.Dirty()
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
		tbl.LoadTableData(a, t)
	}
	ui.Row().Style(tableFooterBar).Children(func() {
		ui.Box().Style(widgets.IconButton, s.Width(18), s.Height(18), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(locales.ResultFooterPrevPage()).Tooltip(locales.ResultFooterPrevPage()).
			Disabled(func() bool { return t.Page.Get() <= 1 || t.PageSize.Get() == wtab.TableAllRows || t.PendingCount() > 0 }).
			OnClick(func() { tbl.TablePrevPage(a, t) }).Children(func() {
			ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.Rotate(90))
		})
		page := ui.TextInput(t.PageText)
		page.OnSubmit(commitPage)
		page.OnFocusLeave(commitPage)
		page.Label(locales.TablePageLabel())
		page.Style(s.Width(30), s.MinWidth(0), s.Height(18), s.MinHeight(0),
			widgets.Fs(10), s.Padding(0, 2), s.TextAlign(s.Center))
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
			}).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
		}, func() {})
		ui.Box().Style(widgets.IconButton, s.Width(18), s.Height(18), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(locales.ResultFooterNextPage()).Tooltip(locales.ResultFooterNextPage()).
			Disabled(func() bool { return t.PendingCount() > 0 || !t.HasNextPage() }).
			OnClick(func() { tbl.TableNextPage(a, t) }).Children(func() {
			ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.Rotate(270))
		})
		ui.Show(func() bool {
			_, known := tableFooterTotal(t)
			return known
		}, func() {
			ui.Text(func() string {
				total, _ := tableFooterTotal(t)
				return locales.WorkspaceRowsCount(strconv.FormatInt(total, 10))
			}).Style(widgets.ViewStatus)
		}, func() {
			ui.Show(func() bool { return t.PageSize.Get() != wtab.TableAllRows }, func() {
				ui.Box().Style(widgets.ButtonStyle, s.Height(18), widgets.Pad(0, 4), s.NoShrink(true), widgets.Fs(10)).
					Role(ui.RoleButton).Focusable().
					Label(func() string {
						if t.Counting.Get() {
							return locales.ResultFooterCounting()
						}
						return locales.ResultFooterLoadTotal()
					}).
					Disabled(func() bool { return t.Counting.Get() }).
					OnClick(func() { tbl.CountTableRows(a, t) }).Children(func() {
					ui.Text(func() string {
						if t.Counting.Get() {
							return locales.ResultFooterCounting()
						}
						return locales.ResultFooterLoadTotal()
					}).Style(s.NoWrap(true))
				})
			}, func() {})
		})
		ui.Show(func() bool { return t.Loading.Get() && t.Browse.Get() != nil }, func() {
			ui.Spinner().Style(s.Width(10), s.Height(10))
		}, func() {})
		tableFooterSQL(a, t)
		ui.Select(t.SizeName, sizes).Style(s.Width(80), s.MinWidth(80), s.Height(20), widgets.Fs(10)).
			Disabled(func() bool { return t.PendingCount() > 0 }).
			OnChange(func() { tbl.TableSizeChanged(a, t) })
	})
}

// tableFooterTotal is the row total the footer shows: the loaded rows for All,
// the counted total once Count rows ran.
func tableFooterTotal(t *wtab.TableState) (int64, bool) {
	if t.PageSize.Get() == wtab.TableAllRows {
		if br := t.Browse.Get(); br != nil {
			return int64(len(br.Rows)), true
		}
		return 0, false
	}
	if total := t.Total.Get(); total >= 0 {
		return total, true
	}
	return 0, false
}

// tableFooterSQL shows the SQL the grid ran and the last DML saved, with a
// Copy action, as the legacy result footer did.
func tableFooterSQL(a *core.App, t *wtab.TableState) {
	ui.Row().Style(footerSQLBox).Children(func() {
		ui.Show(func() bool { return footerSQLValue(t) != "" }, func() {
			ui.Column().Style(footerSQLLines).Children(func() {
				ui.Show(func() bool { return t.Dml.Get() != "" }, func() {
					ui.Row().Style(footerSQLLine).Children(func() {
						ui.Text(func() string { return sqlStatementTag(t.Dml.Get()) }).Style(footerSQLTag)
						ui.Text(func() string { return t.Dml.Get() }).Style(footerSQLText).
							Tooltip(func() string { return t.Dml.Get() }).Selectable()
					})
				}, func() {})
				ui.Show(func() bool { return tableQuerySQL(t) != "" }, func() {
					ui.Row().Style(footerSQLLine).Children(func() {
						ui.Text(func() string { return tableQuerySQL(t) }).Style(footerSQLText).
							Tooltip(func() string { return tableQuerySQL(t) }).Selectable()
					})
				}, func() {})
			})
		}, func() {})
		ui.Show(func() bool { return footerSQLValue(t) != "" }, func() {
			ui.Box().Style(footerSQLCopy).Role(ui.RoleButton).Focusable().
				Label(locales.CommonCopySql()).Tooltip(locales.CommonCopySql()).
				OnClick(func() { core.CopyWithToast(a, footerSQLValue(t)) }).Children(func() {
				ui.Text(locales.CommonCopy()).Style(s.NoWrap(true))
			})
		}, func() {})
	})
}

// tableQuerySQL is the statement the loaded browse result ran.
func tableQuerySQL(t *wtab.TableState) string {
	if br := t.Browse.Get(); br != nil {
		return br.SQL
	}
	return ""
}

// footerSQLValue is what Copy takes: the last DML when there is one, else the
// statement the grid ran.
func footerSQLValue(t *wtab.TableState) string {
	if dml := t.Dml.Get(); dml != "" {
		return dml
	}
	return tableQuerySQL(t)
}

func sqlStatementTag(sql string) string {
	fields := strings.Fields(sql)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToUpper(fields[0])
}

// tableRowButtons are the grid's add and delete controls at the head of the
// view bar, as the legacy table view had them.
func tableRowButtons(a *core.App, t *wtab.TableState) {
	ui.Row().Style(widgets.Gap(2)).Children(func() {
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).
			Role(ui.RoleButton).Focusable().
			Label(locales.TableAddRow()).Tooltip(locales.TableAddRow()).
			Disabled(func() bool {
				return !t.CanEdit() || t.Loading.Get() || t.PendingCount() > 0 || t.Applying.Get() || t.NewRow.Get()
			}).OnClick(func() { tbl.BeginAddRow(a, t.Tab) }).Children(func() {
			ui.Icon(widgets.Icons.RowAdd).Style(s.Width(15), s.Height(15), s.TextColor(widgets.ColorTextPrimary))
		})
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).
			Role(ui.RoleButton).Focusable().
			Label(func() string { return tbl.DeleteRowsLabel(a, t) }).
			Tooltip(func() string { return tbl.DeleteRowsLabel(a, t) }).
			Disabled(func() bool { return !t.CanEdit() || t.Loading.Get() || t.Picked.Len() == 0 || t.Applying.Get() }).
			OnClick(func() { tbl.TableDeleteSelectedRow(a, t) }).Children(func() {
			ui.Icon(widgets.Icons.RowDelete).Style(s.Width(15), s.Height(15), s.TextColor(widgets.ColorTextPrimary))
		})
	})
}

// tableDDLPanel shows the table's CREATE statement beside the data, with Copy
// and Refresh.
func tableDDLPanel(a *core.App, t *wtab.TableState) {
	DDLSidePanel(a, t.Ddl, t.StructLoading, t.DDLErr, func() { tbl.ReloadStructure(a, t) },
		func() { t.DDLOpen.Set(false) })
}

// DDLSidePanel is the DDL side panel shared by table data and the tables
// overview: header with Copy, Refresh and Close, then loading/error/SQL.
func DDLSidePanel(a *core.App, ddl *ui.Signal[string], loading *ui.Signal[bool], errText *ui.Signal[string], refresh, close func()) {
	ui.Column().Style(s.Width(340), s.MinWidth(240), s.MaxWidth(560), s.Height(s.Fill),
		s.Background(widgets.ColorContent), s.BorderWidth(0, 0, 0, 1), s.BorderColor(widgets.ColorSeparator)).Children(func() {
		ui.Row().Style(drawerHeader).Children(func() {
			ui.Text(locales.StructureDdl()).Style(widgets.SectionTitle)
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
			ui.Column().Style(widgets.ResultHintBox).Children(func() {
				ui.Spinner().Style(s.Width(14), s.Height(14))
			})
		}, func() {})
		ui.Show(func() bool {
			return !loading.Get() && errText.Get() != ""
		}, func() {
			ui.Column().Style(widgets.Pad(10, 12)).Children(func() {
				ui.Text(func() string { return locales.StructureDdlFailed(errText.Get()) }).
					Style(widgets.ResultError).Selectable()
			})
		}, func() {})
		ui.Show(func() bool {
			return !loading.Get() && errText.Get() == "" && ddl.Get() != ""
		}, func() {
			ui.Box().Style(s.Grow(1), s.MinHeight(0), widgets.Pad(10, 12)).Children(func() {
				widgets.DDLCode(ddl, locales.StructureDdl()).
					Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
			})
		}, func() {})
	})
}

// --- structure ---------------------------------------------------------------

func tableStructurePane(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return t.StructLoading.Get() }, func() {
			ui.Column().Style(widgets.ResultHintBox).Children(func() {
				ui.Spinner().Style(s.Width(16), s.Height(16))
				ui.Text(locales.ObjectTreeLoading()).Style(widgets.ResultHint)
			})
		}, func() {})
		ui.Show(func() bool { return !t.StructLoading.Get() && t.StructErr.Get() != "" }, func() {
			ui.Column().Style(widgets.ResultHintBox).Children(func() {
				ui.Text(func() string { return locales.StructureFailed(t.StructErr.Get()) }).Style(widgets.ResultError).Selectable()
				ui.Button(locales.SidebarRetry()).OnClick(func() { tbl.ReloadStructure(a, t) })
			})
		}, func() {})
		ui.Show(func() bool { return !t.StructLoading.Get() && t.StructErr.Get() == "" && t.StructLoaded.Get() }, func() {
			ui.Show(func() bool { return t.EditingCols.Get() }, func() {
				structureview.StructureEditor(a, t)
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
			ui.Text(locales.StructureDdl()).Style(widgets.SectionTitle)
			ui.Box().Style(s.Grow(1))
			widgets.Button(locales.StructureCopyDdl(), func() {
				ui.Current().Clipboard().SetText(t.Ddl.Peek())
				core.Toast(a, locales.StructureCopied())
			})
		})
		if errText := t.DDLErr.Peek(); errText != "" {
			ui.Text(func() string { return locales.StructureDdlFailed(errText) }).Style(widgets.ResultError).Selectable()
			return
		}
		widgets.DDLCode(t.Ddl, locales.StructureDdl()).
			Style(s.Width(s.Fill), s.Height(160), s.Radius(6), s.BorderWidth(1),
				s.BorderColor(widgets.ColorSeparator), s.Overflow(s.Clip))
	})
}

func optionsSection(a *core.App, summary services.TableSummary) {
	if len(summary.Options) == 0 && summary.Comment == "" {
		return
	}
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Text(locales.StructureOptions()).Style(widgets.SectionTitle)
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
		ui.Text(locales.StructureColumns()).Style(widgets.SectionTitle)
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
					ui.Text("—").Style(widgets.GridNull)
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
		ui.Text(locales.StructureIndexes()).Style(widgets.SectionTitle)
		if len(summary.Indexes) == 0 {
			ui.Text(locales.StructureEmpty()).Style(widgets.StructEmpty)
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
				ui.Text(tbl.IndexColumns(ix)).Style(widgets.GridCell)
			case 4:
				ui.Text(ix.Type).Style(widgets.GridCell)
			}
		}).RowHeight(24)
	})
}

func foreignKeysSection(a *core.App, summary services.TableSummary) {
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Text(locales.StructureForeignKeys()).Style(widgets.SectionTitle)
		if len(summary.ForeignKeys) == 0 {
			ui.Text(locales.StructureEmpty()).Style(widgets.StructEmpty)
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
				ui.Text(tbl.FKReference(fk)).Style(widgets.GridCell)
			case 3:
				ui.Text(fk.OnUpdate).Style(widgets.GridCell)
			case 4:
				ui.Text(fk.OnDelete).Style(widgets.GridCell)
			}
		}).RowHeight(24)
	})
}

// --- helpers -----------------------------------------------------------------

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
	core.CopyWithToast(a, t.SelectionText())
}

// copyTableSelectionWithHeader is copyTableSelection with the columns' names
// first.
func copyTableSelectionWithHeader(a *core.App, t *wtab.TableState) {
	if t == nil {
		return
	}
	core.CopyWithToast(a, t.SelectionTextWithHeader(true))
}

// copyTableColumn puts every row of a column on the clipboard, with its name
// first when header is set.
func copyTableColumn(a *core.App, t *wtab.TableState, di int, header bool) {
	if t == nil {
		return
	}
	core.CopyWithToast(a, t.ColumnText(di, header))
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
	m.Item(label).OnClick(func() { tbl.CopyTableRows(a, t, -1, false) })
	m.Item(locales.TableCopyRowsColumns()).OnClick(func() { tbl.CopyTableRows(a, t, -1, true) })
	if t.CanCopyInsert(true) {
		m.Item(locales.TableCopyInsert()).OnClick(func() { core.CopyWithToast(a, t.InsertSQL(true)) })
		if t.CanCopyUpdate(true) {
			m.Item(locales.TableCopyUpdate()).OnClick(func() { core.CopyWithToast(a, t.UpdateSQL(true)) })
		}
	}
	if !t.CanEdit() {
		return
	}
	m.Separator()
	m.Item(tbl.DeleteRowsLabel(a, t)).OnClick(func() { tbl.TableDeleteSelectedRow(a, t) })
}

// tableHeaderBlankMenu fills the menu of a right-click past the columns:
// the column layout commands the view bar's Columns menu holds too.
func tableHeaderBlankMenu(a *core.App, t *wtab.TableState, m *ui.Menu) {
	hidden := t.Hidden.Peek()
	lay := t.Layout.Peek()
	if len(hidden) > 0 {
		m.Item(locales.TableShowAllColumns()).OnClick(func() { tbl.ShowAllTableColumns(a, t) })
	}
	if len(hidden) > 0 || len(t.Aligns.Peek()) > 0 || len(lay.Order) > 0 || len(lay.Widths) > 0 {
		m.Item(locales.TableResetColumns()).OnClick(func() { tbl.ResetTableLayout(a, t) })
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

// tableColumnsDrawer lists the columns beside the data: a field's visibility,
// name, type and comment, a filter, and a click that locates its column in
// the grid. It docks on the right as the data pane's inspector.
func tableColumnsDrawer(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Width(300), s.MinWidth(240), s.MaxWidth(420), s.Height(s.Fill),
		s.Background(widgets.ColorContent), s.BorderWidth(0, 0, 0, 1), s.BorderColor(widgets.ColorSeparator)).Children(func() {
		tableColumnsHeader(a, t)
		ui.Show(func() bool {
			return !t.StructLoading.Get() && t.StructErr.Get() != ""
		}, func() {
			ui.Row().Style(widgets.Pad(4, 10), widgets.Gap(4), s.NoShrink(true), s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator)).Children(func() {
				ui.Text(func() string { return locales.StructureFailed(t.StructErr.Get()) }).
					Style(widgets.Fs(10), s.TextColor(widgets.ColorDanger), s.MaxLines(2), s.Grow(1))
				ui.Box().Style(widgets.IconButton, s.Width(18), s.Height(18), s.Radius(4)).
					Role(ui.RoleButton).Focusable().
					Label(locales.SidebarRetry()).Tooltip(locales.SidebarRetry()).
					OnClick(func() { tbl.ReloadStructure(a, t) }).Children(func() {
					ui.Icon(widgets.Icons.Refresh).Style(s.Width(11), s.Height(11))
				})
			})
		}, func() {})
		ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
			list := ui.List(func() []string { return t.FilteredColumnIDs() },
				func(id string) string { return id },
				func(id string, row ui.ListRow) { tableColumnRow(a, t, id, row, t.ColPick) }).
				Select(t.ColPick)
			list.RowLabel(func(id string) string { return t.TableColumnName(id) })
			list.Label(locales.TableColumns())
			list.SelectionColor(s.Transparent)
			list.SelectionTextColor(widgets.ColorTextPrimary)
			list.RowHeight(ui.Untrack(func() float32 { return ui.Current().Theme().Rem(30.0 / 13.0) }))
			list.Style(s.Grow(1), s.MinWidth(0))
			list.OnChange(func() {
				if id := t.ColPick.Peek(); id != "" {
					tbl.LocateTableColumn(a, t, id)
				}
			})
			list.OnActivate(func(id string) { tbl.LocateTableColumn(a, t, id) })
			ui.Show(func() bool { return len(t.FilteredColumnIDs()) == 0 }, func() {
				ui.Column().Style(s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
					s.Align(s.Center), s.Justify(s.Center), widgets.Pad(16)).Children(func() {
					ui.Text(locales.TableNoColumnsMatch()).Style(widgets.ResultHint)
				})
			}, func() {})
		})
		tableColumnsFooter(a, t)
	})
}

// tableColumnsHeader names the drawer, filters and counts the columns, and
// closes it.
func tableColumnsHeader(a *core.App, t *wtab.TableState) {
	ui.Row().Style(drawerHeader).Children(func() {
		ui.Text(locales.TableColumns()).Style(widgets.SectionTitle, s.NoWrap(true), s.NoShrink(true))
		ui.Text(func() string {
			br := t.Browse.Get()
			if br == nil {
				return ""
			}
			hidden := t.Hidden.Get()
			shown := 0
			for i := range br.Columns {
				if !slices.Contains(hidden, "c"+strconv.Itoa(i)) {
					shown++
				}
			}
			return locales.TableColumnsShown(strconv.Itoa(shown), strconv.Itoa(len(br.Columns)))
		}).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true), s.NoShrink(true))
		search := widgets.SearchField(t.ColSearch, locales.TableFilterColumns(), locales.TableFilterColumns(),
			s.Grow(1), s.MinWidth(60))
		search.Style(widgets.Fs(11))
		search.OnSubmit(func() {
			if ids := t.FilteredColumnIDs(); len(ids) > 0 {
				tbl.LocateTableColumn(a, t, ids[0])
			}
		})
		search.OnKey(func(e ui.KeyEvent) bool {
			if e.Key == ui.KeyEscape && t.ColSearch.Peek() == "" {
				t.ColumnsOpen.Set(false)
				return true
			}
			return false
		})
		ui.Show(func() bool { return t.StructLoading.Get() }, func() {
			ui.Spinner().Style(s.Width(10), s.Height(10))
		}, func() {})
		ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(locales.TableCloseColumns()).Tooltip(locales.TableCloseColumns()).
			OnClick(func() { t.ColumnsOpen.Set(false) }).Children(func() {
			ui.Icon(widgets.Icons.Close).Style(s.Width(10), s.Height(10))
		})
	})
}

// tableColumnsFooter shows every hidden column again, or puts the columns
// back as they started.
func tableColumnsFooter(a *core.App, t *wtab.TableState) {
	ui.Row().Style(drawerFooter).Children(func() {
		widgets.ButtonWhen(locales.TableShowAllColumns(), func() bool {
			return len(t.Hidden.Get()) == 0
		}, func() { tbl.ShowAllTableColumns(a, t) })
		ui.Box().Style(s.Grow(1))
		widgets.ButtonWhen(locales.TableResetColumns(), func() bool {
			lay := t.Layout.Get()
			return len(t.Hidden.Get()) == 0 && len(t.Aligns.Get()) == 0 &&
				len(lay.Order) == 0 && len(lay.Widths) == 0
		}, func() { tbl.ResetTableLayout(a, t) })
	})
}

// tableColumnRow is one field of the drawer: shown, name, type and
// comment. Choosing it locates the column in the grid.
func tableColumnRow(a *core.App, t *wtab.TableState, id string, row ui.ListRow, chosen *ui.Signal[string]) {
	br := t.Browse.Peek()
	di := wtab.GridColumnIndex(id)
	if br == nil || di < 0 || di >= len(br.Columns) {
		return
	}
	c := br.Columns[di]
	hidden := func() bool { return slices.Contains(t.Hidden.Get(), id) }
	row.Element().ContextMenu(func(m *ui.Menu) {
		tbl.LocateTableColumn(a, t, id)
		m.Item(locales.TableCopyColumnName()).OnClick(func() {
			ui.Current().Clipboard().SetText(c.Name)
		})
		m.Item(locales.TableCopyColumnValues()).OnClick(func() { copyTableColumn(a, t, di, false) })
		m.Separator()
		widgets.GridHeaderAlignMenu(m, t.Aligns.Peek(), id, c, func(name string) {
			tbl.AlignTableColumn(a, t, id, name)
		})
		m.Separator()
		if hidden() {
			m.Item(locales.TableShowColumn()).OnClick(func() { tbl.ToggleTableColumn(a, t, id) })
		} else {
			m.Item(locales.TableHideColumn()).OnClick(func() { tbl.ToggleTableColumn(a, t, id) })
		}
	})
	visibility := func() string {
		if hidden() {
			return locales.TableColumnVisibility(c.Name)
		}
		return locales.TableHideColumnNamed(c.Name)
	}
	ui.Row().Style(widgets.Pad(1, 2), widgets.Gap(6), s.Align(s.Start), s.Height(s.Fill),
		s.BorderWidth(0, 0, 0, 2),
		s.BorderColor(func() s.Color {
			if chosen.Get() == id {
				return widgets.ColorAccent
			}
			return s.Transparent
		})).Children(func() {
		ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4), s.NoShrink(true)).
			Role(ui.RoleButton).Focusable().
			Label(visibility).Tooltip(visibility).
			OnClick(func() { tbl.ToggleTableColumn(a, t, id) }).Children(func() {
			ui.Show(func() bool { return !hidden() }, func() {
				ui.Icon(widgets.Icons.Eye).Style(s.Width(14), s.Height(14), s.TextColor(widgets.ColorTextSecondary))
			}, func() {
				ui.Icon(widgets.Icons.EyeOff).Style(s.Width(14), s.Height(14), s.TextColor(widgets.ColorTextTertiary))
			})
		})
		ui.Column().Style(widgets.Gap(1), s.Grow(1), s.MinWidth(0)).Children(func() {
			ui.Row().Style(widgets.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Row().Style(widgets.Gap(4), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
					ui.Text(c.Name).Style(widgets.Fs(12), s.Font("monospace"), s.SingleLine(true),
						s.Grow(1), s.MinWidth(0),
						s.TextColor(func() s.Color {
							if hidden() {
								return widgets.ColorTextSecondary
							}
							return widgets.ColorTextPrimary
						}))
					if c.IsPrimaryKey {
						ui.Text("PK").Style(widgets.TreeBadge)
					}
				})
				ui.Text(c.NativeType).Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary),
					s.SingleLine(true), s.MaxWidth(120), s.NoShrink(true)).Tooltip(c.NativeType)
			})
			ui.Show(func() bool { return columnComment(t, c.Name) != "" }, func() {
				ui.Text(func() string { return columnComment(t, c.Name) }).
					Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.SingleLine(true)).
					Tooltip(func() string { return columnComment(t, c.Name) })
			}, func() {})
		})
	})
}

// columnComment returns a column's comment when the structure summary is
// loaded.
func columnComment(t *wtab.TableState, name string) string {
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
