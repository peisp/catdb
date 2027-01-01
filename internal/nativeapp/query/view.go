package query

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
	"catdb/internal/nativeapp/datatools"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

func QueryPane(a *core.App, t *wtab.WorkspaceTab) {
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
		input := editor.View(t.State).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		input.Focus()
		ui.Watch(a.AgentOpen.Get, func(open, wasOpen bool) {
			if open {
				dismissCompletion(t)
			} else if wasOpen {
				input.Focus(ui.FocusOptions{PreventScroll: true})
			}
		})
		ui.Effect(func() {
			t.State.Version()
			t.State.Cursor()
			t.State.SetInlays(signatureInlays(a, t))
		})
	})
}

func queryToolbar(a *core.App, t *wtab.WorkspaceTab) {
	running := func() bool { return t.Status.Get() == int(queryRunning) }
	caps := core.DriverCaps(a, t.ConnID)
	widgets.WorkspaceToolbar(func() {
		queryToolButton(widgets.Icons.Play, locales.WorkspaceRun(), running,
			func() { RunQuery(a, t, false) }).Style(widgets.PrimaryIconButton).
			Tooltip(locales.WorkspaceRun() + "  " + ui.ShortcutText(ui.Cmd|ui.Shift, ui.KeyEnter))
		queryToolButton(widgets.Icons.TextSelect, locales.WorkspaceRunSelection(), func() bool {
			return running() || t.State.SelectedText() == ""
		}, func() { RunQuery(a, t, true) }).Tooltip(locales.WorkspaceRunSelection() + "  " + ui.ShortcutText(ui.Cmd, ui.KeyEnter))
		// Keep the cancel target in place while a run starts and ends.
		cancellable := func() bool { return running() || t.Fetching.Get() }
		queryToolButton(widgets.Icons.CircleStop, locales.WorkspaceCancel(), func() bool { return !cancellable() },
			func() { cancelQueryWork(a, t) }).Style(s.When(cancellable, widgets.DangerAction)).
			Tooltip(locales.WorkspaceCancel() + "  " + ui.ShortcutText(ui.Cmd, ui.KeyPeriod))
		ui.Box().Style(widgets.StatusSep)
		if caps.ExplainPlan {
			queryToolButton(widgets.Icons.ListTree, locales.MenuExplain(), running,
				func() { ExplainQuery(a, t) })
		}
		queryToolButton(widgets.Icons.WandSparkles, locales.WorkspaceFormat(), running,
			func() { FormatQuery(a, t) })
		locked := func() bool { return t.TxOn.Get() || t.TxBusy.Get() || running() }
		widgets.NamespaceSelect(widgets.NamespacePicker{
			Value: t.NsPick, Names: func() []string { return NamespaceOptions(a, t) }, Disabled: locked,
			Choose: func(name string) { t.NsPick.Set(name); PickNamespace(a, t) },
		})
		ui.Show(func() bool {
			return caps.Schemas && t.NsPick.Get() != "" && len(t.NsSchemas.Get()) > 0
		}, func() {
			widgets.NamespaceSelect(widgets.NamespacePicker{
				Schema: true, Value: t.NsSchemaPick, Names: func() []string { return SchemaOptions(a, t) }, Disabled: locked,
				Choose: func(name string) { t.NsSchemaPick.Set(name); PickNamespaceSchema(a, t) },
			})
		}, func() {})
		queryToolButton(widgets.Icons.Save, locales.WorkspaceSaveSql(), running,
			func() {
				if t.SavedID != "" {
					SaveQueryAs(a, t, t.SavedName)
					return
				}
				a.SaveSQL.Set(t)
			})
		if caps.Transactions {
			ui.Box().Style(widgets.StatusSep)
			txBusy := func() bool { return running() || t.TxBusy.Get() }
			ui.Show(func() bool { return t.TxOn.Get() }, func() {
				ui.Text(locales.WorkspaceTxActive()).Style(widgets.ViewStatus)
				queryToolButton(widgets.Icons.Check, locales.WorkspaceCommit(), txBusy,
					func() { CommitTransaction(a, t) })
				queryToolButton(widgets.Icons.Undo2, locales.WorkspaceRollback(), txBusy,
					func() { rollbackTransaction(a, t) })
			}, func() {
				queryToolButton(widgets.Icons.GitBranch, locales.WorkspaceManualTx(), txBusy,
					func() { BeginTransaction(a, t) })
			})
		}
		ui.Box().Style(s.Grow(1))
		ui.Show(func() bool { return running() || t.TxBusy.Get() || t.Fetching.Get() }, func() {
			ui.Spinner().Style(s.Width(12), s.Height(12))
		}, func() {})
		ui.Text(func() string { return QueryStatusText(t) }).Style(widgets.ViewStatus, s.MaxWidth(420), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
	})
}

// queryToolButton is a toolbar action drawn as an icon; its label stays the
// accessible name and tooltip, as the text button it replaced had it.
func queryToolButton(icon *ui.SVG, label string, disabled func() bool, onClick func()) ui.Element {
	el := widgets.ToolButton(icon, label, onClick)
	if disabled != nil {
		el = el.Disabled(disabled)
	}
	return el
}

// queryErrorCard draws a failed run's driver message: the driver's code
// beside the title and the message itself below, both selectable, with a
// button that copies the raw error.
func queryErrorCard(a *core.App, t *wtab.WorkspaceTab) {
	ui.Column().Style(widgets.ErrorCard).Children(func() {
		ui.Row().Style(s.Align(s.Center), widgets.Gap(8)).Children(func() {
			ui.Icon(widgets.Icons.Alert).Style(s.Width(14), s.Height(14), s.TextColor(widgets.ColorDanger))
			ui.Text(locales.WorkspaceQueryFailed()).Style(widgets.ErrorCardTitle)
			ui.Box().Style(s.Grow(1))
			ui.Show(func() bool { return queryErrorCode(t.Message.Get()) != "" }, func() {
				ui.Text(func() string { return queryErrorCode(t.Message.Get()) }).
					Style(widgets.ErrorCardCode).Selectable()
			}, func() {})
			ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).
				Role(ui.RoleButton).Focusable().Label(locales.CommonCopy()).
				Tooltip(locales.CommonCopy()).OnClick(func() {
				ui.Current().Clipboard().SetText(t.Message.Get())
				core.Toast(a, locales.CommonCopied())
			}).Children(func() {
				ui.Icon(widgets.Icons.Copy).Style(s.Width(12), s.Height(12), s.TextColor(widgets.ColorTextSecondary))
			})
		})
		ui.Text(func() string {
			text, _ := queryErrorParts(t.Message.Get())
			return text
		}).Style(widgets.ErrorCardText).Selectable()
	})
}

func QueryStatusText(t *wtab.WorkspaceTab) string {
	if t == nil {
		return ""
	}
	switch queryStatus(t.Status.Get()) {
	case queryRunning:
		return locales.WorkspaceRunning()
	case queryCanceled:
		return locales.WorkspaceCanceled()
	case queryError:
		// The result pane owns the error card and its message; the toolbar
		// stays quiet so the same error is not repeated there.
		return ""
	case QueryDone:
		if !t.IsResult.Get() {
			return locales.WorkspaceAffectedCount(fmt.Sprint(t.Affected.Get())) +
				" · " + locales.WorkspaceElapsed(fmt.Sprint(t.Elapsed.Get()))
		}
		text := locales.WorkspaceRowsCount(fmt.Sprint(t.Total.Get()))
		if t.Truncated.Get() {
			text = locales.WorkspaceRowsLimited(fmt.Sprint(t.Total.Get()))
		} else if t.More.Get() || t.Fetching.Get() {
			// While the rest of the result drains, show the exact total once
			// the background count has it, like the legacy status bar did.
			if exact := t.ExactTotal.Get(); exact > int64(t.Total.Get()) {
				text = locales.WorkspaceRowsOf(fmt.Sprint(t.Total.Get()), fmt.Sprint(exact))
			} else {
				text = locales.WorkspaceRowsPartial(fmt.Sprint(t.Total.Get()))
			}
		}
		return text + " · " + locales.WorkspaceElapsed(fmt.Sprint(t.Elapsed.Get()))
	}
	return ""
}

func resultPane(a *core.App, t *wtab.WorkspaceTab) {
	status := func() queryStatus { return queryStatus(t.Status.Get()) }
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Direction(s.Vertical), s.Background(widgets.ColorContent),
		s.MinHeight(0)).Children(func() {
		ui.Box().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool { return status() == queryRunning }, func() {
				widgets.LoadingPane(locales.WorkspaceRunning())
			}, func() {})
			ui.Show(func() bool { return status() == queryError }, func() {
				ui.ScrollView().Style(s.Grow(1)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), widgets.Pad(24)).Children(func() {
						queryErrorCard(a, t)
					})
				})
			}, func() {})
			ui.Show(func() bool { return status() == queryCanceled }, func() {
				ui.Column().Style(widgets.ResultHintBox).Children(func() {
					widgets.PaneIcon(widgets.Icons.CircleStop)
					ui.Text(locales.WorkspaceCanceled()).Style(widgets.ResultHint)
				})
			}, func() {})
			ui.Show(func() bool {
				return status() == QueryDone && !t.IsResult.Get()
			}, func() {
				ui.Column().Style(widgets.ResultHintBox, widgets.Gap(4)).Children(func() {
					ui.Text(func() string {
						return locales.WorkspaceAffectedCount(fmt.Sprint(t.Affected.Get()))
					}).Style(widgets.ResultHint)
					ui.Show(func() bool { return t.InsertID.Get() > 0 }, func() {
						ui.Text(func() string {
							return locales.WorkspaceLastInsertID(fmt.Sprint(t.InsertID.Get()))
						}).Style(widgets.ResultHint)
					}, func() {})
					ui.Show(func() bool { return t.StmtCount.Get() > 1 }, func() {
						ui.Text(func() string {
							return locales.WorkspaceStatementCount(fmt.Sprint(t.StmtCount.Get()))
						}).Style(widgets.ResultHint)
					}, func() {})
					ui.Text(func() string {
						return locales.WorkspaceElapsed(fmt.Sprint(t.Elapsed.Get()))
					}).Style(widgets.ResultHint)
				})
			}, func() {})
			ui.Show(func() bool {
				return status() == QueryDone && t.IsResult.Get()
			}, func() {
				ui.DynamicOn(func() int { return t.Shape.Get() }, func(int) { resultGrid(a, t) })
				ui.Show(func() bool { return t.Total.Get() == 0 && !t.Fetching.Get() && !t.More.Get() }, func() {
					widgets.EmptyGrid("")
				})
			}, func() {})
			ui.Show(func() bool { return status() == queryIdle }, func() {
				ui.Column().Style(widgets.ResultHintBox).Children(func() {
					widgets.PaneIcon(widgets.Icons.TableOfContents)
					ui.Text(locales.WorkspaceRunHint()).Style(widgets.ResultHint)
					ui.Text(ui.ShortcutText(ui.Cmd, ui.KeyEnter)).Style(widgets.ViewStatus, widgets.Pad(2, 6),
						s.Radius(5), s.Background(widgets.ColorChrome), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator))
				})
			}, func() {})
		})
		ui.Show(func() bool { return status() == QueryDone && t.PendingResultCount() > 0 }, func() {
			ui.Row().Style(widgets.ResultFooterStyle, s.NoShrink(true), s.Background(widgets.ColorAccentSoft)).Children(func() {
				ui.Text(func() string {
					return locales.CommonCellsChanged(fmt.Sprint(t.PendingResultCount()))
				}).Style(widgets.ViewStatus)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return t.ResultApplying.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Button(locales.CommonDiscard()).Style(s.Height(22), widgets.Fs(11)).
					Disabled(func() bool { return t.ResultApplying.Get() }).
					OnClick(func() { revertResultCells(a, t) })
				ui.PrimaryButton(locales.CommonSave()).Style(s.Height(22), widgets.Fs(11)).
					Disabled(func() bool { return t.ResultApplying.Get() }).
					OnClick(func() { SaveResultChanges(a, t) })
			})
		}, func() {})
		ui.Show(func() bool {
			return status() == QueryDone && t.IsResult.Get()
		}, func() {
			resultFooter(a, t)
		}, func() {})
	})
}

func resultGrid(a *core.App, t *wtab.WorkspaceTab) {
	cols := t.Columns.Peek()
	visible := make([]widgets.GridColumn, len(cols))
	for i, c := range cols {
		visible[i] = widgets.GridColumnFor(c, "c"+fmt.Sprint(i), t.Aligns.Peek())
	}
	paged := ui.NewMemoFunc(func() []wtab.QueryRow { return t.PageRows() }, nil)
	table := widgets.GridView(paged, widgets.GridSpec[wtab.QueryRow, int]{
		Key:     func(r wtab.QueryRow) int { return r.Index },
		Columns: visible,
		Cell: func(r wtab.QueryRow, col int, frame ui.Element) {
			idx := col - 1
			align := s.End
			if idx >= 0 && idx < len(cols) {
				align = widgets.GridAlign(t.Aligns.Peek(), "c"+fmt.Sprint(idx), cols[idx])
			}
			if idx >= 0 {
				id := "c" + fmt.Sprint(idx)
				frame.Style(s.Background(func() s.Color {
					if t.ColPick.Get() == id {
						return widgets.ColorSelectionSoft
					}
					return s.Transparent
				}))
			}
			if col == 0 {
				ui.Text(fmt.Sprint(r.Index + 1)).Style(widgets.GridRowNum)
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
					input.Placeholder(func() string {
						if cell.IsNull() {
							return "NULL"
						}
						return ""
					})
					input.OnSubmit(func() { CommitResultEdit(a, t, cell) })
					input.OnKey(func(e ui.KeyEvent) bool {
						if e.Key == ui.KeyEscape {
							t.EditKey.Set("")
							return true
						}
						return false
					})
					input.OnFocusLeave(func() {
						if t.EditKey.Peek() == key {
							CommitResultEdit(a, t, cell)
						}
					})
					input.Style(widgets.GridEditInput, s.TextAlign(align))
					input.Focus()
					input.SetTextSelection(0, len([]rune(t.EditDraft.Peek())))
				}, func() {
					widgets.GridCellDisplay(
						func() bool { return cell.IsNull() },
						cell.Dirty,
						func() string { return cell.DisplayText() },
						align,
					)
				})
				return
			}
			widgets.GridCellDisplay(
				func() bool { return v == nil },
				func() bool { return false },
				func() string { return wtab.GridText(v) },
				align,
			)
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
				core.CopyWithToast(a, t.ResultSelectionText())
			})
			m.Item(locales.TableCopyRowsColumns()).OnClick(func() {
				core.CopyWithToast(a, t.ResultSelectionWithHeader(true))
			})
			m.Item(locales.TableCopyRow()).OnClick(func() { copyResultRows(a, t, r.Index, false) })
			if t.Picked.Len() > 1 {
				m.Item(locales.TableCopyRowsN(strconv.Itoa(t.Picked.Len()))).
					OnClick(func() { copyResultRows(a, t, -1, false) })
			}
			m.Separator()
			m.Item(locales.TableViewValue()).OnClick(func() {
				core.OpenCellView(a, cols[col-1].Name, r.Index+1, r.Cells[col-1])
			})
			if t.CanEditResult() && cols[col-1].LogicalType != dbdriver.TypeBytes {
				cell := t.ResultCellFor(r.Index, col-1, r.Cells[col-1], cols[col-1])
				if cell.Orig != nil && !cell.Null.Peek() && !cell.Dirty() {
					m.Item(locales.TableSetNull()).OnClick(func() { setResultCellNull(a, t, cell) })
				}
				if cell.Dirty() {
					m.Item(locales.TableRevertCell()).OnClick(func() {
						cell.Null.Set(false)
						cell.EmptyString.Set(false)
						cell.Text.Set(cell.OrigText)
						t.PendingRev.Update(func(v int) int { return v + 1 })
					})
				}
			}
			if t.CanCopyResultInsert(r.Index) {
				m.Item(locales.TableCopyInsert()).OnClick(func() {
					core.CopyWithToast(a, t.ResultInsertSQL(r.Index))
				})
				if t.CanCopyResultUpdate(r.Index) {
					m.Item(locales.TableCopyUpdate()).OnClick(func() {
						core.CopyWithToast(a, t.ResultUpdateSQL(r.Index))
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
			BeginResultEdit(a, t, cell)
			return
		}
		core.OpenCellView(a, cols[ci].Name, r.Index+1, r.Cells[ci])
	})
	t.ResultTable = table
	table.OnKey(func(e ui.KeyEvent) bool {
		if e.Key == ui.KeyV && e.Mods&ui.Cmd != 0 && t.EditKey.Peek() == "" {
			PasteResultCells(a, t)
			return true
		}
		return false
	})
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
			core.CopyWithToast(a, t.ResultColumnText(col-1, false))
		})
		m.Separator()
		widgets.GridHeaderAlignMenu(m, t.Aligns.Peek(), id, cols[col-1], func(name string) {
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
		aligns[id] = widgets.GridAlignValue(name)
	}
	if widgets.EqualAligns(aligns, t.Aligns.Peek()) {
		return
	}
	t.Aligns.Set(aligns)
	t.Shape.Update(func(v int) int { return v + 1 })
}

func resultFooter(a *core.App, t *wtab.WorkspaceTab) {
	sizes := []string{"200", "500", "1000", locales.ResultFooterAllRows()}
	paged := func() bool {
		size := t.PageSize.Get()
		return size != wtab.TableAllRows && size > 0
	}
	commitPage := func() {
		n, err := strconv.Atoi(strings.TrimSpace(t.PageText.Peek()))
		if err != nil || n < 1 {
			t.PageText.Set(strconv.Itoa(t.Page.Peek()))
			return
		}
		GoResultPage(a, t, n)
	}
	widgets.ResultFooter(func() {
		ui.Box().Style(widgets.ResultFooterPagerButton).Role(ui.RoleButton).Focusable().
			Label(locales.ResultFooterPrevPage()).Tooltip(locales.ResultFooterPrevPage()).
			Disabled(func() bool { return t.Page.Get() <= 1 || !paged() }).
			OnClick(func() { GoResultPage(a, t, t.Page.Peek()-1) }).Children(func() {
			ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.Rotate(90))
		})
		page := ui.TextInput(t.PageText)
		page.OnSubmit(commitPage)
		page.OnFocusLeave(commitPage)
		page.Label(locales.TablePageLabel())
		page.Style(widgets.ResultFooterPageField)
		page.Disabled(func() bool { return !paged() })
		ui.Show(paged, func() {
			ui.Text(func() string {
				size := int64(t.PageSize.Get())
				last := (int64(t.Total.Get()) + size - 1) / size
				if last < 1 {
					last = 1
				}
				return "/ " + strconv.FormatInt(last, 10)
			}).Style(widgets.ResultFooterTotalText)
		}, func() {})
		ui.Box().Style(widgets.ResultFooterPagerButton).Role(ui.RoleButton).Focusable().
			Label(locales.ResultFooterNextPage()).Tooltip(locales.ResultFooterNextPage()).
			Disabled(func() bool { return !paged() || !t.HasNextResultPage() }).
			OnClick(func() { GoResultPage(a, t, t.Page.Peek()+1) }).Children(func() {
			ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.Rotate(270))
		})
		ui.Text(func() string { return resultFooterRowsLabel(t) }).Style(widgets.ViewStatus)
		ui.Show(func() bool { return t.Fetching.Get() }, func() {
			ui.Spinner().Style(s.Width(10), s.Height(10))
		}, func() {})
		resultFooterSQL(a, t)
		ui.Select(t.SizeName, sizes).Style(widgets.ResultFooterSizePick).
			OnChange(func() { resultSizeChanged(a, t) })
		ui.Box().Style(widgets.ResultFooterExport).Role(ui.RoleButton).Focusable().
			Label(locales.ExportButton()).Tooltip(locales.ExportButton()).
			Disabled(func() bool { return t.Fetching.Get() }).
			Menu(datatools.ExportQueryMenu(a, t)).Children(func() {
			ui.Text(locales.ExportButton()).Style(s.NoWrap(true))
			ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10),
				s.TextColor(widgets.ColorTextSecondary))
		})
	})
}

// resultFooterRowsLabel is the footer's row total: the loaded count with a
// trailing "+" while the rest of the result drains, then the final count.
func resultFooterRowsLabel(t *wtab.WorkspaceTab) string {
	n := fmt.Sprint(t.Total.Get())
	if t.More.Get() || t.Fetching.Get() {
		return locales.ResultFooterTotalRowsPartial(n)
	}
	return locales.ResultFooterTotalRows(n)
}

// resultFooterSQL shows the statement that produced the result, clipped to
// one line with the whole SQL on hover and a Copy action, as the legacy
// result footer did.
func resultFooterSQL(a *core.App, t *wtab.WorkspaceTab) {
	ui.Row().Style(widgets.FooterSQLBox).Children(func() {
		ui.Show(func() bool { return t.LastSQL.Get() != "" }, func() {
			ui.Column().Style(widgets.FooterSQLLines).Children(func() {
				ui.Row().Style(widgets.FooterSQLLine).Children(func() {
					ui.Text(func() string { return wtab.SQLPreview(t.LastSQL.Get()) }).Style(widgets.FooterSQLText).
						Tooltip(func() string { return t.LastSQL.Get() }).Selectable()
				})
			})
		}, func() {})
		ui.Show(func() bool { return t.LastSQL.Get() != "" }, func() {
			ui.Box().Style(widgets.FooterSQLCopy).Role(ui.RoleButton).Focusable().
				Label(locales.CommonCopySql()).Tooltip(locales.CommonCopySql()).
				OnClick(func() { core.CopyWithToast(a, t.LastSQL.Peek()) }).Children(func() {
				ui.Text(locales.CommonCopy()).Style(s.NoWrap(true))
			})
		}, func() {})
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
		m.Item(locales.TableCopyInsert()).OnClick(func() { core.CopyWithToast(a, t.ResultInsertSQL(-1)) })
		if t.CanCopyResultUpdate(-1) {
			m.Item(locales.TableCopyUpdate()).OnClick(func() { core.CopyWithToast(a, t.ResultUpdateSQL(-1)) })
		}
	}
}

// copyResultRows puts the chosen rows (or row) of the result on the
// clipboard, every column, with their names first when header is set.
func copyResultRows(a *core.App, t *wtab.WorkspaceTab, row int, header bool) {
	if t == nil {
		return
	}
	core.CopyWithToast(a, t.ResultRowsText(row, header))
}
