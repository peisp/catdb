package nativeapp

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/locales"
)

var (
	// The tab strip caps a tab's width; its lines end with an ellipsis
	// where they do not fit, and its tooltip names what it shows in full.
	tabText = s.Of(fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true), s.MaxLines(1),
		s.SingleLine(true), s.LineHeight(1.15))
	// A table tab names its database above the table, in a smaller, muted
	// line, as the sidebar tree nests them.
	tabScopeText = s.Of(fs(10), s.TextColor(colorTextTertiary), s.NoWrap(true), s.MaxLines(1),
		s.SingleLine(true), s.LineHeight(1.1))
	tabTitles = s.Of(s.Direction(s.Vertical), s.Align(s.Start), s.Justify(s.Center), s.MinWidth(0))
	tabClose  = s.Of(s.Width(16), s.Height(16), s.Radius(3), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(colorTextTertiary), s.Hover(s.Background(colorHoverFill)))
	dirtyDot = s.Of(s.Width(6), s.Height(6), s.Radius(3), s.Background(colorAccent))
	queryBar = s.Of(s.Height(36), s.NoShrink(true), pad(0, 8), gap(2), s.Align(s.Center),
		s.Background(colorChrome), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colorSeparator))
	viewBtn = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(24), pad(0, 8), s.Radius(4), gap(5),
		s.Background(s.Transparent), s.Hover(s.Background(colorHoverFill)), s.Pressed(s.Background(colorPressedFill)),
		s.Disabled(s.Opacity(0.4)), fs(12), s.TextColor(colorTextPrimary))
	viewStatus        = s.Of(fs(11), s.TextColor(colorTextSecondary), s.NoWrap(true))
	resultFooterStyle = s.Of(s.Height(28), s.NoShrink(true), pad(0, 10), gap(8), s.Align(s.Center),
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
func workspace(a *core.App) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(tabStrip).Children(func() {
			// The strip scrolls sideways when the tabs outgrow it, so later
			// tabs stay reachable. Its bar runs along the strip's bottom
			// edge, over the tabs: thin and flush, it keeps clear of their
			// text.
			ui.Row().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Grow(1),
				s.Height(s.Fill), s.MinWidth(0), s.Align(s.Stretch)).
				ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: 6, ThumbWidth: 4, Flush: true}).Children(func() {
				ui.For(func() []*wtab.WorkspaceTab { return visibleTabs(a) }, func(t *wtab.WorkspaceTab) string { return t.Id }, func(t *wtab.WorkspaceTab) { tabItem(a, t) })
			})
			ui.Box().Style(iconButton).Role(ui.RoleButton).Focusable().
				Label(locales.MenuNewQuery()).Tooltip(locales.MenuNewQuery()).
				OnClick(func() { newQueryForSelected(a) }).Children(func() {
				ui.Icon(icons.plus).Style(s.Width(14), s.Height(14))
			})
		})
		ui.Show(func() bool { return activeTab(a) != nil }, func() {
			ui.DynamicOn(func() string { return a.ActiveTabID.Get() }, func(id string) {
				tab := tabByID(a, id)
				switch {
				case tab == nil:
					return
				case tab.Kind == wtab.TabTable:
					tablePane(a, tab)
				case tab.Kind == wtab.TabTables:
					tablesPane(a, tab)
				default:
					queryPane(a, tab)
				}
			})
		}, func() {
			emptyWorkspace(a)
		})
	})
}

func emptyWorkspace(a *core.App) {
	ui.Column().Style(emptyWork).Children(func() {
		ui.Text(locales.WorkspaceRunHint()).Style(resultHint)
		ui.PrimaryButton(locales.MenuNewQuery()).OnClick(func() { newQueryForSelected(a) })
	})
}

func tabItem(a *core.App, t *wtab.WorkspaceTab) {
	active := func() bool { return a.ActiveTabID.Get() == t.Id }
	row := ui.Row().Style(tabBase, s.When(active, tabActive)).
		Role(ui.RoleTab).Focusable().Label(func() string { return t.Title.Get() }).
		Tooltip(func() string { return tabTooltip(a, t) }).
		ContextMenu(func(m *ui.Menu) {
			m.Item(locales.TabClose()).OnClick(func() { requestCloseTab(a, t) })
			m.Separator()
			m.Item(locales.TabMoveLeft()).Disabled(!canMoveTab(a, t, -1)).
				OnClick(func() { moveTab(a, t, -1) })
			m.Item(locales.TabMoveRight()).Disabled(!canMoveTab(a, t, 1)).
				OnClick(func() { moveTab(a, t, 1) })
			m.Separator()
			m.Item(locales.TabCloseOthers()).OnClick(func() { closeOtherTabs(a, t) })
			m.Item(locales.TabCloseLeft()).OnClick(func() { closeTabsLeft(a, t) })
			m.Item(locales.TabCloseRight()).OnClick(func() { closeTabsRight(a, t) })
			m.Item(locales.TabCloseAll()).OnClick(func() { closeAllTabs(a) })
		}).
		OnPointer(func(e ui.PointerEvent) {
			// Middle-click closes, as a browser's tabs do.
			if e.Kind == ui.PointerPress && e.Button == 1 {
				requestCloseTab(a, t)
			}
		}).
		OnClick(func() { activateTab(a, t.Id) })
	row.Children(func() {
		icon := icons.newQuery
		switch t.Kind {
		case wtab.TabTable:
			icon = icons.structureSync
		case wtab.TabTables:
			icon = icons.database
		}
		ui.Icon(icon).Style(tabIcon)
		if t.Kind == wtab.TabTable && t.Table != nil {
			ui.Column().Style(tabTitles).Children(func() {
				ui.Show(func() bool { scope, _ := tabLines(a, t); return scope != "" }, func() {
					ui.Text(func() string { scope, _ := tabLines(a, t); return scope }).
						Style(tabScopeText, s.When(active, s.TextColor(colorTextSecondary)))
				}, func() {})
				ui.Text(func() string { _, name := tabLines(a, t); return name }).Style(tabText, s.When(active,
					s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary)))
			})
		} else {
			ui.Text(func() string { return t.Title.Get() }).Style(tabText, s.When(active,
				s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary)))
		}
		ui.Show(func() bool { return t.Dirty() }, func() {
			ui.Box().Style(dirtyDot)
		}, func() {})
		ui.Box().Style(tabClose).Role(ui.RoleButton).Focusable().
			Label(locales.CommonClose()).Tooltip(locales.CommonClose()).
			OnClick(func() { requestCloseTab(a, t) }).Children(func() {
			ui.Icon(icons.close).Style(s.Width(11), s.Height(11))
		})
	})
	// A tab that becomes active scrolls into view: a new tab opens at the
	// end of the strip, which may show only the tabs before it.
	ui.Effect(func() {
		if a.ActiveTabID.Get() == t.Id {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
}

// tabLines is what a table tab shows: the database (or schema) the table
// lives in and the connection it comes from, above the table's name. A new
// table's draft names its scope in the first line and the draft in the
// second.
func tabLines(a *core.App, t *wtab.WorkspaceTab) (scope, name string) {
	ts := t.Table
	if ts == nil {
		return "", t.Title.Get()
	}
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
		name = t.Title.Get()
	}
	return scope, name
}

// tabTooltip is what a tab names in full, which the strip may cut short:
// its title, and the connection it belongs to.
func tabTooltip(a *core.App, t *wtab.WorkspaceTab) string {
	full := t.Title.Get()
	if c, ok := a.M.Lookup(t.ConnID); ok && c.Name != "" {
		return full + "\n" + c.Name
	}
	return full
}

func queryPane(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil {
		return
	}
	ui.SplitVertical(a.EditorSplit,
		func() { editorPane(a, t) },
		func() { resultPane(a, t) },
	).Reset(300).
		Limits(ui.SplitLimits{FirstMin: 120, SecondMin: 120}).
		Style(s.Grow(1), s.MinHeight(0))
}

func editorPane(a *core.App, t *wtab.WorkspaceTab) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical)).Children(func() {
		queryToolbar(a, t)
		editor.View(t.State).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Focus()
	})
}

func queryToolbar(a *core.App, t *wtab.WorkspaceTab) {
	running := func() bool { return t.Status.Get() == int(queryRunning) }
	caps := driverCaps(a, t.ConnID)
	ui.Row().Style(queryBar).Children(func() {
		viewButtonWhen(a, locales.WorkspaceRun(), running, func() { runQuery(a, t, false) })
		viewButtonWhen(a, locales.WorkspaceRunSelection(), func() bool {
			return running() || t.State.SelectedText() == ""
		}, func() { runQuery(a, t, true) })
		ui.Show(func() bool { return running() || t.Fetching.Get() }, func() {
			ui.Box().Style(viewBtn).OnClick(func() { cancelQueryWork(a, t) }).Children(func() {
				ui.Text(locales.WorkspaceCancel()).Style(s.NoWrap(true))
			})
		}, func() {})
		if caps.ExplainPlan {
			viewButtonWhen(a, locales.MenuExplain(), running, func() { explainQuery(a, t) })
		}
		viewButtonWhen(a, locales.WorkspaceFormat(), running, func() { formatQuery(a, t) })
		ui.Select(t.NsPick, func() []string { return namespaceOptions(a, t) }).
			Style(s.Width(150), s.Height(22), fs(11)).
			Label(locales.WorkspaceNamespace()).
			Disabled(func() bool { return t.TxOn.Get() || running() }).
			OnChange(func() { pickNamespace(a, t) })
		ui.Show(func() bool {
			return caps.Schemas && t.Db != "" && len(t.NsSchemas.Get()) > 0
		}, func() {
			ui.Select(t.NsSchemaPick, func() []string { return schemaOptions(a, t) }).
				Style(s.Width(130), s.Height(22), fs(11)).
				Label(locales.WorkspaceSchema()).
				Disabled(func() bool { return t.TxOn.Get() || running() }).
				OnChange(func() { pickNamespaceSchema(a, t) })
		}, func() {})
		viewButtonWhen(a, locales.WorkspaceSaveSql(), running, func() {
			if t.SavedID != "" {
				saveQueryAs(a, t, t.SavedName)
				return
			}
			a.SaveSQL.Set(t)
		})
		viewButtonWhen(a, locales.ExportButton(), running, func() { openQueryExport(a, t) })
		if caps.Transactions {
			ui.Show(func() bool { return t.TxOn.Get() }, func() {
				ui.Text(locales.WorkspaceTxActive()).Style(viewStatus)
				viewButtonWhen(a, locales.WorkspaceCommit(), running, func() { commitTransaction(a, t) })
				viewButtonWhen(a, locales.WorkspaceRollback(), running, func() { rollbackTransaction(a, t) })
			}, func() {
				viewButtonWhen(a, locales.WorkspaceManualTx(), running, func() { beginTransaction(a, t) })
			})
		}
		ui.Box().Style(s.Grow(1))
		ui.Show(running, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		ui.Text(func() string { return queryStatusText(t) }).Style(viewStatus, s.MaxWidth(420),
			s.TextColor(func() s.Color {
				if t.Status.Get() == int(queryError) {
					return colorDanger
				}
				return colorTextSecondary
			})).Tooltip(func() string {
			if t.Status.Get() == int(queryError) {
				return t.Message.Get()
			}
			return ""
		})
	})
}

// driverCaps returns the capabilities of the connection's driver, or zero
// when the profile is gone.
func driverCaps(a *core.App, connID string) dbdriver.Capabilities {
	conn, ok := a.M.Lookup(connID)
	if !ok {
		return dbdriver.Capabilities{}
	}
	return a.Drivers[conn.Driver].Capabilities
}

func viewButton(a *core.App, label string, onClick func()) {
	ui.Box().Style(viewBtn).Role(ui.RoleButton).Focusable().Label(label).OnClick(onClick).Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
}

// viewButtonWhen is viewButton with a disabled binding.
func viewButtonWhen(a *core.App, label string, disabled func() bool, onClick func()) {
	ui.Box().Style(viewBtn).Role(ui.RoleButton).Focusable().Label(label).
		Disabled(disabled).OnClick(onClick).Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
}

func queryStatusText(t *wtab.WorkspaceTab) string {
	if t == nil {
		return ""
	}
	switch queryStatus(t.Status.Get()) {
	case queryRunning:
		return locales.WorkspaceRunning()
	case queryCanceled:
		return locales.WorkspaceCanceled()
	case queryError:
		return t.Message.Get()
	case queryDone:
		if !t.IsResult.Get() {
			return locales.WorkspaceAffectedCount(fmt.Sprint(t.Affected.Get())) +
				" · " + locales.WorkspaceElapsed(fmt.Sprint(t.Elapsed.Get()))
		}
		text := locales.WorkspaceRowsCount(fmt.Sprint(t.Total.Get()))
		if t.Truncated.Get() {
			text = locales.WorkspaceRowsLimited(fmt.Sprint(t.Total.Get()))
		} else if exact := t.ExactTotal.Get(); exact >= 0 {
			text = locales.WorkspaceRowsOf(fmt.Sprint(t.Total.Get()), fmt.Sprint(exact))
		} else if t.More.Get() {
			text = locales.WorkspaceRowsPartial(fmt.Sprint(t.Total.Get()))
		}
		return text + " · " + locales.WorkspaceElapsed(fmt.Sprint(t.Elapsed.Get()))
	}
	return ""
}

// --- results -----------------------------------------------------------------

func resultPane(a *core.App, t *wtab.WorkspaceTab) {
	status := func() queryStatus { return queryStatus(t.Status.Get()) }
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical), s.Background(colorContent),
		s.MinHeight(0)).Children(func() {
		ui.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool { return status() == queryRunning }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Spinner().Style(s.Width(16), s.Height(16))
					ui.Text(locales.WorkspaceRunning()).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool { return status() == queryError }, func() {
				ui.ScrollView().Style(s.Grow(1)).Children(func() {
					ui.Text(func() string { return t.Message.Get() }).Style(resultError).Selectable()
				})
			}, func() {})
			ui.Show(func() bool { return status() == queryCanceled }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Text(locales.WorkspaceCanceled()).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool {
				return status() == queryDone && !t.IsResult.Get()
			}, func() {
				ui.Column().Style(resultHintBox, gap(4)).Children(func() {
					ui.Text(func() string {
						return locales.WorkspaceAffectedCount(fmt.Sprint(t.Affected.Get()))
					}).Style(resultHint)
					ui.Show(func() bool { return t.InsertID.Get() > 0 }, func() {
						ui.Text(func() string {
							return locales.WorkspaceLastInsertID(fmt.Sprint(t.InsertID.Get()))
						}).Style(resultHint)
					}, func() {})
					ui.Show(func() bool { return t.StmtCount.Get() > 1 }, func() {
						ui.Text(func() string {
							return locales.WorkspaceStatementCount(fmt.Sprint(t.StmtCount.Get()))
						}).Style(resultHint)
					}, func() {})
					ui.Text(func() string {
						return locales.WorkspaceElapsed(fmt.Sprint(t.Elapsed.Get()))
					}).Style(resultHint)
				})
			}, func() {})
			ui.Show(func() bool {
				return status() == queryDone && t.IsResult.Get()
			}, func() {
				ui.DynamicOn(func() int { return t.Shape.Get() }, func(int) { resultGrid(a, t) })
			}, func() {})
			ui.Show(func() bool { return status() == queryIdle }, func() {
				ui.Column().Style(resultHintBox).Children(func() {
					ui.Text(locales.WorkspaceRunHint()).Style(resultHint)
				})
			}, func() {})
		})
		ui.Show(func() bool { return status() == queryDone && t.PendingResultCount() > 0 }, func() {
			ui.Row().Style(resultFooterStyle, s.NoShrink(true), s.Background(colorAccentSoft)).Children(func() {
				ui.Text(func() string {
					return locales.CommonCellsChanged(fmt.Sprint(t.PendingResultCount()))
				}).Style(viewStatus)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return t.ResultApplying.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Button(locales.CommonDiscard()).Style(s.Height(22), fs(11)).
					Disabled(func() bool { return t.ResultApplying.Get() }).
					OnClick(func() { revertResultCells(a, t) })
				ui.PrimaryButton(locales.CommonSave()).Style(s.Height(22), fs(11)).
					Disabled(func() bool { return t.ResultApplying.Get() }).
					OnClick(func() { saveResultChanges(a, t) })
			})
		}, func() {})
		ui.Show(func() bool {
			return status() == queryDone && t.IsResult.Get()
		}, func() {
			resultFooter(a, t)
		}, func() {})
	})
}

func resultGrid(a *core.App, t *wtab.WorkspaceTab) {
	cols := t.Columns.Peek()
	visible := make([]gridColumn, len(cols))
	for i, c := range cols {
		visible[i] = gridColumnFor(c, "c"+fmt.Sprint(i), t.Aligns.Peek())
	}
	paged := ui.NewMemoFunc(func() []wtab.QueryRow { return t.PageRows() }, nil)
	table := gridView(paged, gridSpec[wtab.QueryRow, int]{
		Key:     func(r wtab.QueryRow) int { return r.Index },
		Columns: visible,
		Cell: func(r wtab.QueryRow, col int, frame ui.Element) {
			idx := col - 1
			align := s.End
			if idx >= 0 && idx < len(cols) {
				align = gridAlign(t.Aligns.Peek(), "c"+fmt.Sprint(idx), cols[idx])
			}
			if idx >= 0 {
				id := "c" + fmt.Sprint(idx)
				frame.Style(s.Background(func() s.Color {
					if t.ColPick.Get() == id {
						return colorSelectionSoft
					}
					return s.Transparent
				}))
			}
			if col == 0 {
				ui.Text(fmt.Sprint(r.Index + 1)).Style(gridRowNum)
				return
			}
			if idx >= len(r.Cells) {
				return
			}
			v := r.Cells[idx]
			if t.CanEditResult() && cols[idx].LogicalType != dbdriver.TypeBytes {
				cell := t.ResultCellFor(r.Index, idx, v, cols[idx])
				key := wtab.ResultCellKey(r.Index, idx)
				ui.Show(func() bool { return t.EditKey.Get() == key }, func() {
					input := ui.TextInput(t.EditDraft)
					input.OnSubmit(func() { commitResultEdit(a, t, cell) })
					input.OnKey(func(e ui.KeyEvent) bool {
						if e.Key == ui.KeyEscape {
							t.EditKey.Set("")
							return true
						}
						return false
					})
					input.OnFocusLeave(func() {
						if t.EditKey.Peek() == key {
							commitResultEdit(a, t, cell)
						}
					})
					input.Style(gridEditInput, s.TextAlign(align))
					input.Focus()
					input.SetTextSelection(0, len([]rune(t.EditDraft.Peek())))
				}, func() {
					ui.Text(func() string { return cell.Text.Get() }).Style(gridCell, s.Grow(1), s.TextAlign(align),
						s.Background(func() s.Color {
							if cell.Dirty() {
								return colorAccentSoft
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
			ui.Text(wtab.DisplayCell(v)).Style(gridCell)
		},
		Picked:       t.Picked,
		Cells:        t.Cells,
		Layout:       t.Layout,
		PickColumn:   func(id string) { pickResultColumn(a, t, id) },
		ColumnPicked: func(id string) bool { return t.ColPick.Get() == id },
	}).MenuKeepsSelection().
		CellMenu(func(m *ui.Menu, r wtab.QueryRow, col int) {
			resultMenuChoose(a, t, r.Index, col)
			if col == 0 {
				resultRowMenu(a, t, m)
				return
			}
			if col-1 >= len(r.Cells) || col-1 >= len(cols) {
				return
			}
			m.Item(locales.CommonCopy()).Shortcut(ui.Cmd, ui.KeyC).OnClick(func() {
				copyWithToast(a, t.ResultSelectionText())
			})
			m.Item(locales.TableCopyRowsColumns()).OnClick(func() {
				copyWithToast(a, t.ResultSelectionWithHeader(true))
			})
			m.Item(locales.TableCopyRow()).OnClick(func() { copyResultRows(a, t, r.Index, false) })
			if t.Picked.Len() > 1 {
				m.Item(locales.TableCopyRowsN(strconv.Itoa(t.Picked.Len()))).
					OnClick(func() { copyResultRows(a, t, -1, false) })
			}
			m.Separator()
			m.Item(locales.TableViewValue()).OnClick(func() {
				openCellView(a, cols[col-1].Name, r.Index+1, r.Cells[col-1])
			})
			if t.CanEditResult() && cols[col-1].LogicalType != dbdriver.TypeBytes {
				cell := t.ResultCellFor(r.Index, col-1, r.Cells[col-1], cols[col-1])
				if cell.Orig != nil && !cell.Null.Peek() && !cell.Dirty() {
					m.Item(locales.TableSetNull()).OnClick(func() { setResultCellNull(a, t, cell) })
				}
				if cell.Dirty() {
					m.Item(locales.TableRevertCell()).OnClick(func() {
						cell.Null.Set(false)
						cell.Text.Set(cell.OrigText)
						t.PendingRev.Update(func(v int) int { return v + 1 })
					})
				}
			}
			if t.CanCopyResultInsert(r.Index) {
				m.Item(locales.TableCopyInsert()).OnClick(func() {
					copyWithToast(a, t.ResultInsertSQL(r.Index))
				})
				if t.CanCopyResultUpdate(r.Index) {
					m.Item(locales.TableCopyUpdate()).OnClick(func() {
						copyWithToast(a, t.ResultUpdateSQL(r.Index))
					})
				}
			}
		}).
		Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	table.OnActivate(func(r wtab.QueryRow) {
		ci := wtab.GridColumnIndex(t.Cells.Peek().Cursor)
		if ci < 0 || ci >= len(cols) || ci >= len(r.Cells) {
			return
		}
		if t.CanEditResult() && cols[ci].LogicalType != dbdriver.TypeBytes {
			cell := t.ResultCellFor(r.Index, ci, r.Cells[ci], cols[ci])
			beginResultEdit(a, t, cell)
			return
		}
		openCellView(a, cols[ci].Name, r.Index+1, r.Cells[ci])
	})
	t.ResultTable = table
	// A chosen cell or row takes the highlight from a header's column.
	ui.Watch(func() ui.ColumnRange { return t.Cells.Get() }, func(cr, _ ui.ColumnRange) {
		if cr.All || t.Picked.Len() > 0 {
			t.ColPick.Set("")
		}
	})
	table.HeaderMenu(func(m *ui.Menu, col int) {
		if col < 0 || col > len(cols) {
			return
		}
		if col == 0 {
			// The row numbers: a click chooses every row, so the menu does
			// too.
			all := t.Rows.Peek()
			if len(all) == 0 {
				return
			}
			keys := make([]int, len(all))
			for i, r := range all {
				keys[i] = r.Index
			}
			t.Picked.Replace(keys...)
			t.Cells.Set(ui.ColumnRange{All: true})
			t.ColPick.Set("")
			resultRowMenu(a, t, m)
			return
		}
		id := "c" + fmt.Sprint(col-1)
		pickResultColumn(a, t, id)
		m.Item(locales.TableCopyColumnName()).OnClick(func() {
			ui.Current().Clipboard().SetText(cols[col-1].Name)
		})
		m.Item(locales.TableCopyColumnValues()).OnClick(func() {
			copyWithToast(a, t.ResultColumnText(col-1, false))
		})
		m.Separator()
		gridHeaderAlignMenu(m, t.Aligns.Peek(), id, cols[col-1], func(name string) {
			alignResultColumn(t, id, name)
		})
	})
}

// alignResultColumn places a column of the result, here only: a new run
// starts its columns by their types again.
func alignResultColumn(t *wtab.WorkspaceTab, id, name string) {
	if t == nil {
		return
	}
	aligns := maps.Clone(t.Aligns.Peek())
	if aligns == nil {
		aligns = map[string]s.Alignment{}
	}
	if name == "" {
		delete(aligns, id)
	} else {
		aligns[id] = gridAlignValue(name)
	}
	if equalAligns(aligns, t.Aligns.Peek()) {
		return
	}
	t.Aligns.Set(aligns)
	t.Shape.Update(func(v int) int { return v + 1 })
}

func resultFooter(a *core.App, t *wtab.WorkspaceTab) {
	sizes := []string{"200", "500", "1000", locales.ResultFooterAllRows()}
	commitPage := func() {
		n, err := strconv.Atoi(strings.TrimSpace(t.PageText.Peek()))
		if err != nil || n < 1 {
			t.PageText.Set(strconv.Itoa(t.Page.Peek()))
			return
		}
		goResultPage(a, t, n)
	}
	ui.Row().Style(resultFooterStyle).Children(func() {
		ui.Select(t.SizeName, sizes).Style(s.Width(80), s.Height(22), fs(11)).
			OnChange(func() { resultSizeChanged(a, t) })
		ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(locales.ResultFooterPrevPage()).Tooltip(locales.ResultFooterPrevPage()).
			Disabled(func() bool { return t.Page.Get() <= 1 || t.PageSize.Get() == wtab.TableAllRows }).
			OnClick(func() { goResultPage(a, t, t.Page.Peek()-1) }).Children(func() {
			ui.Icon(icons.chevronDown).Style(s.Width(12), s.Height(12), s.Rotate(90))
		})
		page := ui.TextInput(t.PageText)
		page.OnSubmit(commitPage)
		page.OnFocusLeave(commitPage)
		page.Label(locales.TablePageLabel())
		page.Style(s.Width(44), s.Height(22), fs(11), s.TextAlign(s.Center))
		page.Disabled(func() bool { return t.PageSize.Get() == wtab.TableAllRows })
		ui.Show(func() bool {
			return t.ExactTotal.Get() > 0 && t.PageSize.Get() != wtab.TableAllRows && t.PageSize.Get() > 0
		}, func() {
			ui.Text(func() string {
				size := int64(t.PageSize.Get())
				last := (t.ExactTotal.Get() + size - 1) / size
				return "/ " + strconv.FormatInt(last, 10)
			}).Style(viewStatus)
		}, func() {})
		ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(locales.ResultFooterNextPage()).Tooltip(locales.ResultFooterNextPage()).
			Disabled(func() bool { return t.PageSize.Get() == wtab.TableAllRows || !t.HasNextResultPage() }).
			OnClick(func() { goResultPage(a, t, t.Page.Peek()+1) }).Children(func() {
			ui.Icon(icons.chevronDown).Style(s.Width(12), s.Height(12), s.Rotate(270))
		})
		ui.Box().Style(statusSep)
		ui.Text(func() string { return queryStatusText(t) }).Style(viewStatus)
		ui.Show(func() bool { return t.Fetching.Get() }, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return t.LastSQL.Get() != "" }, func() {
			lastSQLButton(a, t)
			ui.Box().Style(statusSep)
		}, func() {})
		ui.Show(func() bool { return t.ExactTotal.Get() < 0 && t.LastSQL.Get() != "" }, func() {
			viewButton(a, locales.WorkspaceCountRows(), func() { countResultRows(a, t) })
		}, func() {})
		ui.Show(func() bool { return t.PageSize.Get() == wtab.TableAllRows && t.More.Get() }, func() {
			ui.Button(locales.WorkspaceLoadMore()).Style(s.Height(22), fs(11)).
				Disabled(func() bool { return t.Fetching.Get() }).
				OnClick(func() { fetchMore(a, t) })
		}, func() {})
	})
}

// --- dialogs -----------------------------------------------------------------

func tabDialogs(a *core.App) {
	ui.DialogFor(a.BulkClose, func(r *core.BulkCloseRequest, panel ui.Element) {
		panel.Style(s.Width(400))
		close := func() { a.BulkClose.Set(nil) }
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(locales.TabBulkCloseTitle()).Style(fs(15), s.FontWeight(s.Semibold))
			ui.Text(locales.TabBulkCloseBody(strconv.Itoa(r.Dirty))).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.TabDiscardAndClose()).Style(s.TextColor(colorDanger)).
					OnClick(func() { confirmBulkClose(a, r) })
			})
		})
	})

	ui.DialogFor(a.CloseTab, func(t *wtab.WorkspaceTab, panel ui.Element) {
		panel.Style(s.Width(400))
		close := func() { a.CloseTab.Set(nil) }
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(locales.WorkspaceCloseTitle()).Style(fs(15), s.FontWeight(s.Semibold))
			ui.Text(locales.WorkspaceCloseMessage(t.Title.Peek())).Style(welcomeHint)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.Button(locales.WorkspaceDiscard()).Style(s.TextColor(colorDanger)).OnClick(func() {
					close()
					closeTabNow(a, t)
				})
				ui.PrimaryButton(locales.WorkspaceSaveAndClose()).OnClick(func() {
					close()
					a.SaveThenClose = t
					if t.SavedID != "" {
						saveQueryAs(a, t, t.SavedName)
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
		save := func() { saveQueryAs(a, t, name.Peek()) }
		ui.Column().Style(gap(12)).Children(func() {
			ui.Text(locales.WorkspaceSaveTitle()).Style(fs(15), s.FontWeight(s.Semibold))
			input := ui.TextInput(name).Placeholder(locales.WorkspaceSaveName()).OnSubmit(save).Label(locales.WorkspaceSaveName())
			input.Focus()
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.CommonSave()).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == ""
				}).OnClick(save)
			})
		})
	})
}

// pickResultColumn highlights a column as a click on its header does, and
// takes the highlight from the rows and cells chosen.
func pickResultColumn(a *core.App, t *wtab.WorkspaceTab, id string) {
	if t == nil {
		return
	}
	t.Picked.Clear()
	t.Cells.Set(ui.ColumnRange{})
	t.ColPick.Set(id)
}

// resultMenuChoose chooses the cell or row a right-click opened the menu on,
// unless it is already in the block chosen.
func resultMenuChoose(a *core.App, t *wtab.WorkspaceTab, row, col int) {
	if t == nil || t.ResultTable == nil {
		return
	}
	if t.ResultTable.CellSelected(row, col) {
		return
	}
	t.Picked.Replace(row)
	if col == 0 {
		t.Cells.Set(ui.ColumnRange{All: true})
		t.ColPick.Set("")
		return
	}
	id := "c" + strconv.Itoa(col-1)
	t.Cells.Set(ui.ColumnRange{Cursor: id, Anchor: id})
	t.ColPick.Set("")
}

// resultRowMenu fills the menu of a right-click on the row numbers or the
// whole rows chosen.
func resultRowMenu(a *core.App, t *wtab.WorkspaceTab, m *ui.Menu) {
	n := t.Picked.Len()
	if n == 0 {
		return
	}
	label := locales.TableCopyRow()
	if n > 1 {
		label = locales.TableCopyRowsN(strconv.Itoa(n))
	}
	m.Item(label).OnClick(func() { copyResultRows(a, t, -1, false) })
	m.Item(locales.TableCopyRowsColumns()).OnClick(func() { copyResultRows(a, t, -1, true) })
	if t.CanCopyResultInsert(-1) {
		m.Item(locales.TableCopyInsert()).OnClick(func() { copyWithToast(a, t.ResultInsertSQL(-1)) })
		if t.CanCopyResultUpdate(-1) {
			m.Item(locales.TableCopyUpdate()).OnClick(func() { copyWithToast(a, t.ResultUpdateSQL(-1)) })
		}
	}
}

// copyResultRows puts the chosen rows (or row) of the result on the
// clipboard, every column, with their names first when header is set.
func copyResultRows(a *core.App, t *wtab.WorkspaceTab, row int, header bool) {
	if t == nil {
		return
	}
	copyWithToast(a, t.ResultRowsText(row, header))
}

// copyGridSelection copies what the active tab's grid has chosen (Cmd+C).
func copyGridSelection(a *core.App) {
	t := activeTab(a)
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

// lastSQLButton shows the statement behind the result, truncated; a click
// opens it whole with a Copy button.
func lastSQLButton(a *core.App, t *wtab.WorkspaceTab) {
	ui.Box().Style(viewBtn, s.Height(22), s.MaxWidth(340)).Role(ui.RoleButton).Focusable().
		Label(locales.WorkspaceViewSql()).Tooltip(func() string { return t.LastSQL.Get() }).
		OnClick(func() { openCellView(a, locales.WorkspaceLastSql(), 0, t.LastSQL.Peek()) }).
		Children(func() {
			ui.Text(func() string { return wtab.FirstLine(t.LastSQL.Get()) }).Style(viewStatus, s.MaxWidth(320))
		})
}

// tabNeighbor returns the index of the same connection's tab delta places
// away from t, or -1.
func tabNeighbor(a *core.App, t *wtab.WorkspaceTab, delta int) (int, int) {
	if t == nil || delta == 0 {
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
		if tabs[j].ConnID == t.ConnID {
			return idx, j
		}
	}
	return -1, -1
}

// canMoveTab reports whether a same-connection tab lies in that direction.
func canMoveTab(a *core.App, t *wtab.WorkspaceTab, delta int) bool {
	idx, _ := tabNeighbor(a, t, delta)
	return idx >= 0
}

// moveTab swaps a tab with the next tab of its connection, so the tab strip
// order follows.
func moveTab(a *core.App, t *wtab.WorkspaceTab, delta int) {
	idx, j := tabNeighbor(a, t, delta)
	if idx < 0 {
		return
	}
	tabs := append([]*wtab.WorkspaceTab(nil), a.Tabs.Peek()...)
	tabs[idx], tabs[j] = tabs[j], tabs[idx]
	a.Tabs.Set(tabs)
}
