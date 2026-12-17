package structureview

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/locales"
)

// StructureEditor is the editable structure tab: its sections fill the page
// above a live SQL preview, as the Wails version did. Edits are staged in the
// draft and only run after the SQL panel's Apply is confirmed.
func StructureEditor(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.DynamicOn(func() int { return t.EditTab.Get() }, func(tab int) {
			if tab == 4 {
				structureDdlTab(a, t)
				return
			}
			ui.SplitVerticalPercent(t.StructureSQLSplit,
				func() { structureTabBody(a, t, tab) },
				func() { structureSQLPanel(a, t, tab) },
			).Reset(76).Limits(ui.SplitLimits{FirstMin: 160, SecondMin: 82}).
				Style(s.Grow(1), s.MinHeight(0))
		})
	})
	structurePlanWatches(a, t)
}

// StructureTabs shows the editor's sections in the table toolbar. Only the
// structure view calls it, so its tabs sit beside the toolbar's Refresh.
func StructureTabs(t *wtab.TableState) {
	labels := []string{
		locales.StructureColumns(), locales.StructureIndexes(),
		locales.StructureForeignKeys(), locales.StructureOptions(),
	}
	if !t.Creating {
		labels = append(labels, locales.StructureDdl())
	}
	ui.Tabs(t.EditTab, labels...).Style(widgets.TabRow, s.NoShrink(true))
}

// StructureColumnAction is the Columns section's Add column action, shown in
// the toolbar while that section is open.
func StructureColumnAction(a *core.App, t *wtab.TableState) {
	ui.Show(func() bool { return t.EditTab.Get() == 0 }, func() {
		ui.Box().Style(widgets.StatusSep)
		ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
			Label(locales.StructureAddColumn()).Tooltip(locales.StructureAddColumn()).
			Disabled(func() bool { return t.Altering.Get() }).
			OnClick(func() { tbl.AddDraftColumn(a, t) }).Children(func() {
			ui.Icon(widgets.Icons.Plus).Style(s.Width(14), s.Height(14),
				s.TextColor(widgets.ColorTextPrimary))
		})
	}, func() {})
}

// structureTabBody shows one section's editor. DynamicOn rebuilds it when the
// tab changes, so the SQL panel beside it always describes the same section.
func structureTabBody(a *core.App, t *wtab.TableState, tab int) {
	switch tab {
	case 0:
		structureColumnsTab(a, t)
	case 1:
		structureIndexesTab(a, t)
	case 2:
		structureFKsTab(a, t)
	case 3:
		structureOptionsTab(a, t)
	}
}

// structurePlanWatches keeps the live plan in step with every signal the
// editor writes, and stops its timer when the structure tab goes away.
func structurePlanWatches(a *core.App, t *wtab.TableState) {
	schedule := func() { tbl.ScheduleStructurePlan(a, t) }
	ui.Effect(func() {
		_ = t.DraftCols.Get()
		_ = t.DraftIdx.Get()
		_ = t.DraftFKs.Get()
		_ = t.OptEngine.Get()
		_ = t.OptCharset.Get()
		_ = t.OptCollate.Get()
		_ = t.OptComment.Get()
		if t.Creating {
			_ = t.Name.Get()
		}
		if t.EditingCols.Get() {
			schedule()
		}
	})
	ui.OnCleanup(func() { tbl.StopStructurePlan(t) })
}

// structureSQLPanel is the live ALTER / CREATE preview under the editor. Its
// statements follow the draft and the selected tab; applying uses the same
// section shown here.
func structureSQLPanel(a *core.App, t *wtab.TableState, tab int) {
	section := tbl.StructureSection(tab)
	sqlText := func() string {
		if t.Creating {
			return statementsText([]string{t.CreateSQL.Peek()})
		}
		plan := t.StructurePlan.Peek()
		if plan == nil {
			return ""
		}
		return statementsText(tbl.AlterSectionStatements(*plan, section))
	}
	sqlSig := ui.NewSignal(sqlText())
	ui.Watch(t.StructurePlan.Get, func(_, _ *services.AlterPlanResult) { sqlSig.Set(sqlText()) })
	ui.Watch(t.CreateSQL.Get, func(_, _ string) { sqlSig.Set(sqlText()) })
	status := func() string {
		if t.Planning.Get() {
			return locales.StructurePlanBuilding()
		}
		if t.Altering.Get() {
			return locales.CommonSaving()
		}
		if problem := t.PlanErr.Get(); problem != "" {
			return problem
		}
		n := 0
		if t.Creating {
			if strings.TrimSpace(t.CreateSQL.Get()) != "" {
				n = 1
			}
		} else if plan := t.StructurePlan.Get(); plan != nil {
			n = len(tbl.AlterSectionStatements(*plan, section))
		}
		if n > 0 {
			return locales.StructureChangeCount(strconv.Itoa(n))
		}
		return locales.StructureNoChanges()
	}
	noSQL := func() bool { return strings.TrimSpace(sqlSig.Get()) == "" }

	ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Background(widgets.ColorContent)).Children(func() {
		ui.Row().Style(structureSQLHeader).Children(func() {
			ui.Show(func() bool { return t.Planning.Get() || t.Altering.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.Text(func() string { return status() }).Style(widgets.ViewStatus, s.Grow(1), s.MinWidth(0))
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.StructureDiscardChanges()).Tooltip(locales.StructureDiscardChanges()).
				Disabled(func() bool { return t.Altering.Get() }).OnClick(func() {
				tbl.ResetStructureDraft(a, t)
			}).Children(func() {
				ui.Icon(widgets.Icons.Undo2).Style(s.Width(14), s.Height(14),
					s.TextColor(widgets.ColorTextPrimary))
			})
			ui.Box().Style(widgets.IconButton).Role(ui.RoleButton).Focusable().
				Label(locales.CommonCopySql()).Tooltip(locales.CommonCopySql()).
				Disabled(func() bool { return noSQL() }).
				OnClick(func() {
					ui.Current().Clipboard().SetText(sqlSig.Peek())
					core.Toast(a, locales.StructureCopied())
				}).Children(func() {
				ui.Icon(widgets.Icons.Copy).Style(s.Width(14), s.Height(14),
					s.TextColor(widgets.ColorTextPrimary))
			})
			ui.Box().Style(structureApplyButton).Role(ui.RoleButton).Focusable().
				Label(locales.StructureApply()).Tooltip(locales.StructureApply()).
				Disabled(func() bool {
					return t.Planning.Get() || t.Altering.Get() || noSQL()
				}).OnClick(func() { tbl.ConfirmStructureApply(a, t) }).Children(func() {
				ui.Icon(widgets.Icons.Check).Style(s.Width(14), s.Height(14),
					s.TextColor(widgets.ColorTextOnAccent))
			})
		})
		ui.Box().Style(s.Grow(1), s.MinHeight(0), widgets.Pad(0, 10, 8, 8)).Children(func() {
			ui.Show(func() bool { return !noSQL() }, func() {
				widgets.DDLCode(sqlSig, locales.StructureSqlPanelTitle()).
					Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Radius(6),
						s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator), s.Overflow(s.Clip))
			}, func() {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(locales.StructureSqlEmpty()).Style(widgets.StructEmpty)
				})
			})
		})
	})
}

// structureDdlTab shows the table's current CREATE TABLE without running
// anything, as the legacy structure tab's DDL pane did.
func structureDdlTab(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), widgets.Pad(0, 12, 10, 12), widgets.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.StructureDdl()).Style(widgets.SectionTitle)
			ui.Box().Style(s.Grow(1))
			widgets.ButtonWhen(locales.StructureCopyDdl(),
				func() bool { return t.DDLErr.Get() != "" }, func() {
					ui.Current().Clipboard().SetText(t.Ddl.Peek())
					core.Toast(a, locales.StructureCopied())
				})
		})
		ui.Show(func() bool { return t.DDLErr.Get() != "" }, func() {
			ui.Text(func() string { return locales.StructureDdlFailed(t.DDLErr.Get()) }).
				Style(widgets.ResultError).Selectable()
		}, func() {
			widgets.DDLCode(t.Ddl, locales.StructureDdl()).
				Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Radius(6),
					s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator), s.Overflow(s.Clip))
		})
	})
}

func structureColumnsTab(a *core.App, t *wtab.TableState) {
	dialect := core.UIDialect(a, t.ConnID)
	cols := []ui.TableColumn{
		{Title: "", ID: "drag", Width: 24, MinWidth: 24, Fixed: true},
		{Title: "#", ID: "pos", Width: 26, RowHeader: true, Align: s.End, Fixed: true},
		{Title: locales.StructureName(), ID: "name", Width: 148, MinWidth: 90},
		{Title: locales.StructureType(), ID: "type", Width: 116, MinWidth: 90},
		{Title: locales.StructureParamsShort(), ID: "params", Width: 124, MinWidth: 80},
	}
	helps := []string{"", "", "", "", locales.StructureParamsHint()}
	cells := []func(wtab.DraftColumn){
		columnDragCell,
		columnPositionCell(t),
		columnNameCell(a, t),
		columnTypeCell(a, t, dialect),
		columnParamsCell(a, t, dialect),
	}
	if dialect.HasUnsigned {
		cols = append(cols, ui.TableColumn{Title: locales.StructureUnsignedShort(), ID: "unsigned", Width: 62, Align: s.Center})
		helps = append(helps, locales.StructureUnsignedHint())
		cells = append(cells, columnUnsignedCell(a, t, dialect))
	}
	cols = append(cols,
		ui.TableColumn{Title: locales.StructurePrimaryKey(), ID: "pk", Width: 40, Align: s.Center},
		ui.TableColumn{Title: locales.StructureNotNullShort(), ID: "notnull", Width: 78, Align: s.Center},
	)
	helps = append(helps, locales.StructurePrimaryKeyHint(), locales.StructureNotNullHint())
	cells = append(cells, columnPKCell(a, t), columnNullableCell(a, t, dialect))
	cols = append(cols, ui.TableColumn{Title: locales.StructureAutoShort(), ID: "auto", Width: 60, Align: s.Center})
	helps = append(helps, locales.StructureAutoHint())
	cells = append(cells, columnAutoCell(a, t, dialect))
	cols = append(cols,
		ui.TableColumn{Title: locales.StructureDefault(), ID: "default", Width: 130, MinWidth: 80},
	)
	helps = append(helps, "")
	cells = append(cells, columnDefaultCell(a, t))
	if dialect.Comments {
		cols = append(cols, ui.TableColumn{Title: locales.StructureComment(), ID: "comment", Width: 138, MinWidth: 80})
		helps = append(helps, "")
		cells = append(cells, columnCommentCell(a, t))
	}
	cols = append(cols, ui.TableColumn{Title: "", ID: "actions", Width: 34, Fixed: true})
	helps = append(helps, "")
	cells = append(cells, columnDeleteCell(a, t))
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return len(t.DraftCols.Get()) == 0 }, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(locales.StructureEmptyColumns()).Style(widgets.StructEmpty)
			})
		}, func() {
			// The row numbers take a digit more as the list grows; the
			// column follows, remade only when their width changes.
			ui.DynamicOn(func() int {
				return structureRowNumberDigits(len(t.DraftCols.Get()))
			}, func(digits int) {
				numbered := slices.Clone(cols)
				for i := range numbered {
					if numbered[i].ID == "pos" {
						numbered[i].Width = structureRowNumberWidth(digits)
					}
				}
				table := widgets.GridView(t.DraftCols, widgets.GridSpec[wtab.DraftColumn, int]{
					Key:         func(d wtab.DraftColumn) int { return d.Id },
					Columns:     structureGridColumns(numbered, helps),
					NoRowHeader: true,
					RowHeight:   28,
					LockHeaders: true,
					Stripe: func(d wtab.DraftColumn) bool {
						for i, row := range t.DraftCols.Get() {
							if row.Id == d.Id {
								return i%2 == 1
							}
						}
						return false
					},
					Cell: func(d wtab.DraftColumn, col int, _ ui.Element) {
						if col >= 0 && col < len(cells) {
							cells[col](d)
						}
					},
					Layout: t.ColsLayout,
				})
				table.Reorder(func(rows []int, to int) {
					t.DraftCols.Set(ui.MoveItems(t.DraftCols.Peek(), rows, to))
				}).
					Label(locales.StructureColumns()).
					Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
			})
		})
	})
}

var (
	draftCellInput = s.Of(widgets.Fs(12), s.Width(s.Fill), s.Height(s.Fill),
		s.MinWidth(0), s.MinHeight(0), s.Radius(0), s.BorderWidth(0),
		s.Background(s.Transparent), s.Padding(0))
	draftCellSelect = s.Of(widgets.Fs(12), s.Width(s.Fill), s.Height(widgets.Space(24)),
		s.MinWidth(0), s.MinHeight(0), widgets.Pad(0, 4))
	structureTypeTriggerStyle = s.Of(widgets.DropdownStyle, s.Justify(s.SpaceBetween),
		s.Gap(4), s.MinWidth(0), draftCellSelect)
	structureTypeMenuStyle = s.Of(s.Padding(4), s.MinWidth(180), s.Radius(8),
		s.Overflow(s.Scroll), s.Background(s.Palette.Background),
		s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator))
	structureTypeGroupStyle = s.Of(widgets.Pad(5, 8), widgets.Fs(10), s.FontWeight(s.Semibold),
		s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
	structureTypeOptionStyle = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
		s.Padding(4, 8), s.MinHeight(24), s.Radius(5), widgets.Fs(12),
		s.Hover(s.Background(widgets.ColorHoverFill)),
		s.Focused(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText)))
	structureSQLHeader = s.Of(s.Height(30), s.NoShrink(true), widgets.Pad(0, 10), widgets.Gap(8),
		s.Align(s.Center),
		s.Background(widgets.ColorChrome))
	// structureApplyButton is the SQL panel's primary action: the accent fill
	// keeps Apply standing out now that it is an icon.
	structureApplyButton = s.Of(widgets.IconButton,
		s.Background(widgets.ColorAccent),
		s.Hover(s.Background(s.Palette.AccentHover)),
		s.Pressed(s.Background(s.Palette.AccentPressed)),
		s.TextColor(widgets.ColorTextOnAccent))
	structureFooter = s.Of(s.Height(34), s.NoShrink(true), widgets.Pad(0, 10), widgets.Gap(8),
		s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(widgets.ColorSeparator),
		s.Background(widgets.ColorChrome))
	indexSideHead = s.Of(s.Height(34), s.NoShrink(true), widgets.Pad(0, 8), s.Gap(2), s.Align(s.Center),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(widgets.ColorSeparator), s.Background(widgets.ColorChrome))
	indexListRowStyle  = s.Of(s.Width(s.Fill), s.Padding(0, 8), s.Gap(6), s.Align(s.Center))
	indexDetailBody    = s.Of(widgets.Pad(10, 14), widgets.Gap(10))
	indexFieldRowStyle = s.Of(s.Gap(8), s.Align(s.Center), s.MinHeight(24))
	indexFieldLabel    = s.Of(s.Width(76), s.NoShrink(true), widgets.Fs(12),
		s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
	indexFormInput      = s.Of(s.Grow(1), s.MinWidth(0), s.Height(24), widgets.Fs(12))
	optionFieldRowStyle = s.Of(s.Gap(10), s.Align(s.Center), s.MinHeight(24))
	optionFieldLabel    = s.Of(s.Width(118), s.NoShrink(true), widgets.Fs(12),
		s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
	optionFieldInput = s.Of(s.Grow(1), s.MinWidth(0), s.Height(24), widgets.Fs(12))
)

// watchColumnField writes a cell's signal back into the draft definition, so
// the preview always sees what the inline cells show.
func watchColumnField[T comparable](a *core.App, t *wtab.TableState, id int, sig *ui.Signal[T]) {
	ui.Watch(sig.Get, func(_, _ T) {
		if tbl.ApplyDraftColumnEdit(a, t, id) {
			tbl.ScheduleStructurePlan(a, t)
		}
	})
}

func watchIndexField[T comparable](a *core.App, t *wtab.TableState, id int, sig *ui.Signal[T]) {
	ui.Watch(sig.Get, func(_, _ T) {
		if tbl.ApplyDraftIndexEdit(a, t, id) {
			tbl.ScheduleStructurePlan(a, t)
		}
	})
}

func watchFKField[T comparable](a *core.App, t *wtab.TableState, id int, sig *ui.Signal[T]) {
	ui.Watch(sig.Get, func(_, _ T) {
		if tbl.ApplyDraftFKEdit(a, t, id) {
			tbl.ScheduleStructurePlan(a, t)
		}
	})
}

// cellLabel names a field by its row, so assistive technology and
// tests can tell otherwise identical controls apart.
func cellLabel(name *ui.Signal[string], field string) func() string {
	return func() string {
		if n := strings.TrimSpace(name.Get()); n != "" {
			return n + " · " + field
		}
		return field
	}
}

func columnDragCell(wtab.DraftColumn) {
	dragHandle()
}

// columnPositionCell numbers the rows as the list currently shows them.
func columnPositionCell(t *wtab.TableState) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		ui.Text(func() string {
			for i, row := range t.DraftCols.Get() {
				if row.Id == d.Id {
					return strconv.Itoa(i + 1)
				}
			}
			return ""
		}).Style(widgets.GridRowNum, s.Width(s.Fill), s.TextAlign(s.End))
	}
}

func columnNameCell(a *core.App, t *wtab.TableState) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		watchColumnField(a, t, d.Id, f.Name)
		ui.TextInput(f.Name).
			Placeholder(locales.StructureColumnNamePlaceholder()).
			Label(cellLabel(f.Name, locales.StructureName())).
			Disabled(func() bool { return t.Altering.Get() }).
			Style(draftCellInput)
	}
}

func columnTypeCell(a *core.App, t *wtab.TableState, dialect dbdriver.UIDialect) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		watchColumnField(a, t, d.Id, f.Base)
		disabled := func() bool { return t.Altering.Get() }
		label := cellLabel(f.Name, locales.StructureType())
		if len(dialect.TypeGroups) == 0 {
			ui.TextInput(f.Base).Label(label).Disabled(disabled).Style(draftCellInput)
			return
		}
		structureTypeSelect(f.Base, dialect, label, disabled)
	}
}

func columnParamsCell(a *core.App, t *wtab.TableState, dialect dbdriver.UIDialect) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		watchColumnField(a, t, d.Id, f.Params)
		ui.Show(func() bool {
			return tbl.ColumnTypeFormat(dialect, f.Base.Get()).Kind != "none"
		}, func() {
			ui.TextInput(f.Params).
				Placeholder(func() string {
					return typeParamPlaceholder(tbl.ColumnTypeFormat(dialect, f.Base.Get()))
				}).
				Label(cellLabel(f.Name, locales.StructureParams())).
				Tooltip(locales.StructureParamsHint()).
				Disabled(func() bool { return t.Altering.Get() }).
				Style(draftCellInput)
		}, func() {
			ui.Text("—").Style(widgets.GridNull, s.Width(s.Fill), s.TextAlign(s.Center)).
				Tooltip(locales.StructureParamsUnsupported())
		})
	}
}

func columnUnsignedCell(a *core.App, t *wtab.TableState, dialect dbdriver.UIDialect) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		watchColumnField(a, t, d.Id, f.Unsigned)
		ui.Show(func() bool { return tbl.ColumnTypeFormat(dialect, f.Base.Get()).SupportsUnsigned }, func() {
			ui.Checkbox(f.Unsigned, "").
				Label(cellLabel(f.Name, locales.StructureUnsigned())).
				Tooltip(locales.StructureUnsignedHint()).
				Disabled(func() bool { return t.Altering.Get() })
		}, func() {
			ui.Text("—").Style(widgets.GridNull, s.Width(s.Fill), s.TextAlign(s.Center)).
				Tooltip(locales.StructureUnsignedUnsupported())
		})
	}
}

func columnPKCell(a *core.App, t *wtab.TableState) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		watchColumnField(a, t, d.Id, f.PrimaryKey)
		ui.Checkbox(f.PrimaryKey, "").
			Label(cellLabel(f.Name, locales.StructurePrimaryKey())).
			Tooltip(locales.StructurePrimaryKeyHint()).
			Disabled(func() bool { return t.Altering.Get() })
	}
}

func columnNullableCell(a *core.App, t *wtab.TableState, dialect dbdriver.UIDialect) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		watchColumnField(a, t, d.Id, f.NotNull)
		ui.Checkbox(f.NotNull, "").
			Label(cellLabel(f.Name, locales.StructureNotNull())).
			Tooltip(locales.StructureNotNullHint()).
			Disabled(func() bool {
				return t.Altering.Get() || (f.PrimaryKey.Get() && dialect.PrimaryKeyForcesNotNull)
			})
	}
}

func columnAutoCell(a *core.App, t *wtab.TableState, dialect dbdriver.UIDialect) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		watchColumnField(a, t, d.Id, f.AutoIncrement)
		ui.Show(func() bool { return tbl.AutoTypeAllowed(dialect, f.Base.Get()) }, func() {
			ui.Checkbox(f.AutoIncrement, "").
				Label(cellLabel(f.Name, locales.StructureAuto())).
				Tooltip(locales.StructureAutoHint()).
				Disabled(func() bool { return t.Altering.Get() })
		}, func() {
			ui.Text("—").Style(widgets.GridNull, s.Width(s.Fill), s.TextAlign(s.Center)).
				Tooltip(locales.StructureAutoIntOnly())
		})
	}
}

func columnDefaultCell(a *core.App, t *wtab.TableState) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		watchColumnField(a, t, d.Id, f.Default)
		ui.TextInput(f.Default).
			Placeholder(locales.StructureDefaultValuePlaceholder()).
			Tooltip(locales.StructureDefaultValueHint()).
			Label(cellLabel(f.Name, locales.StructureDefault())).
			Disabled(func() bool { return t.Altering.Get() }).
			Style(draftCellInput)
	}
}

func columnCommentCell(a *core.App, t *wtab.TableState) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		watchColumnField(a, t, d.Id, f.Comment)
		ui.TextInput(f.Comment).
			Label(cellLabel(f.Name, locales.StructureComment())).
			Disabled(func() bool { return t.Altering.Get() }).
			Style(draftCellInput)
	}
}

func columnDeleteCell(a *core.App, t *wtab.TableState) func(wtab.DraftColumn) {
	return func(d wtab.DraftColumn) {
		f := d.Edit
		if f == nil {
			return
		}
		ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(cellLabel(f.Name, locales.StructureDeleteColumn())).Tooltip(locales.StructureDeleteColumn()).
			Disabled(func() bool { return t.Altering.Get() }).
			OnClick(func() { tbl.DeleteDraftColumn(a, t, d.Id) }).Children(func() {
			ui.Icon(widgets.Icons.Trash).Style(s.Width(12), s.Height(12))
		})
	}
}

// structureTypeSelect is the column type menu, grouped and named by the
// dialect's catalog as the legacy editor's optgroups were.
func structureTypeSelect(base *ui.Signal[string], dialect dbdriver.UIDialect, label func() string, disabled func() bool) {
	sel := ui.SelectBase(base)
	sel.Trigger.Label(label).Disabled(disabled).Style(structureTypeTriggerStyle).Children(func() {
		ui.Text(base).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextAlign(s.Start))
		ui.Icon(widgets.Icons.ChevronDown).Style(s.Width(10), s.Height(10), s.NoShrink(true),
			s.TextColor(widgets.ColorTextSecondary))
	})
	sel.Popup(func(panel ui.Element) {
		panel.Style(structureTypeMenuStyle)
		for _, group := range columnTypeGroups(dialect, base.Peek()) {
			ui.Text(typeGroupLabel(group.Key)).Style(structureTypeGroupStyle)
			for _, typ := range group.Types {
				typ := typ
				sel.Item(typ).Label(typ).Style(structureTypeOptionStyle).Children(func() {
					ui.Text(func() string {
						if base.Get() == typ {
							return "✓"
						}
						return ""
					}).Style(s.Width(12), s.NoShrink(true))
					ui.Text(typ)
				})
			}
		}
	})
}

// columnTypeGroups keeps the current type selectable when a legacy or custom
// type is outside the driver's catalog, and preserves the current spelling.
func columnTypeGroups(dialect dbdriver.UIDialect, current string) []dbdriver.UITypeGroup {
	out := make([]dbdriver.UITypeGroup, 0, len(dialect.TypeGroups)+1)
	found := false
	for _, group := range dialect.TypeGroups {
		types := append([]string(nil), group.Types...)
		for i, typ := range types {
			if current != "" && strings.EqualFold(typ, current) {
				types[i] = current
				found = true
			}
		}
		out = append(out, dbdriver.UITypeGroup{Key: group.Key, Types: types})
	}
	if current == "" || found {
		return out
	}
	for i := range out {
		if strings.EqualFold(out[i].Key, "other") {
			out[i].Types = append(out[i].Types, current)
			return out
		}
	}
	return append(out, dbdriver.UITypeGroup{Key: "other", Types: []string{current}})
}

// typeGroupLabel names a type group in the app's language.
func typeGroupLabel(key string) string {
	switch strings.ToLower(key) {
	case "string":
		return locales.StructureTypeGroupString()
	case "integer":
		return locales.StructureTypeGroupInteger()
	case "decimal":
		return locales.StructureTypeGroupDecimal()
	case "datetime":
		return locales.StructureTypeGroupDatetime()
	case "binary":
		return locales.StructureTypeGroupBinary()
	case "boolean":
		return locales.StructureTypeGroupBoolean()
	case "other":
		return locales.StructureTypeGroupOther()
	}
	return key
}

// structureTableColumns starts each column at least as wide as its header and
// stops its resize edge there. The header's own drag guard keeps columns in
// place; only their edges resize them.
func structureTableColumns(cols []ui.TableColumn) []ui.TableColumn {
	for i := range cols {
		need := structureHeaderWidth(cols[i].Title)
		if need > cols[i].Width {
			cols[i].Width = need
		}
		if strings.TrimSpace(cols[i].Title) != "" {
			cols[i].MinWidth = need
		}
	}
	return cols
}

// structureHeaderWidth measures a column title with the table header's type
// and room for its 10-unit padding and its border.
func structureHeaderWidth(title string) float32 {
	if strings.TrimSpace(title) == "" {
		return 0
	}
	return ui.Untrack(func() float32 {
		ctx := ui.Current()
		theme := ctx.Theme()
		return ctx.ShapeText(title, s.Of(s.FontSize(theme.FontSize), s.FontWeight(s.Semibold)), 0).Width + 22
	})
}

// structureRowNumberDigits counts the digits the row number of n rows
// reaches, at least one, so the number column knows when it gains a digit.
func structureRowNumberDigits(n int) int {
	if n < 1 {
		n = 1
	}
	return len(strconv.Itoa(n))
}

// structureRowNumberWidth is how wide the columns table's row number column
// stays for numbers of digits digits: the widest of them, the cell's 10
// padding on both sides and the line at the column's end.
func structureRowNumberWidth(digits int) float32 {
	if digits < 1 {
		digits = 1
	}
	return ui.Untrack(func() float32 {
		ctx := ui.Current()
		theme := ctx.Theme()
		return ctx.ShapeText(strings.Repeat("9", digits),
			s.Of(s.FontSize(theme.Rem(11.0/13.0)), s.Font("monospace")), 0).Width + 21
	})
}

// structureGridColumns turns the editor's table columns into shared grid
// columns. The title moves into the metadata the grid's header draws, so the
// table itself keeps no title and draws no duplicate header text.
func structureGridColumns(cols []ui.TableColumn, helps []string) []widgets.GridColumn {
	cols = structureTableColumns(cols)
	out := make([]widgets.GridColumn, len(cols))
	for i := range cols {
		help := ""
		if i < len(helps) {
			help = helps[i]
		}
		out[i] = widgets.GridColumn{
			Table: cols[i],
			Meta:  dbdriver.ColumnMeta{Name: cols[i].Title},
			Hint:  help,
		}
		out[i].Table.Title = ""
	}
	return out
}

// columnTypeOptions keeps the current base type selectable, including a
// legacy or custom type the catalog does not name.
func typeOptions(names []string, current string) []string {
	if current == "" {
		return names
	}
	for i, n := range names {
		if strings.EqualFold(n, current) {
			if n == current {
				return names
			}
			out := append([]string(nil), names...)
			out[i] = current
			return out
		}
	}
	return append(append([]string(nil), names...), current)
}

func structureIndexesTab(a *core.App, t *wtab.TableState) {
	ui.SplitPercent(t.IndexSplit,
		func() { structureIndexList(a, t) },
		func() { structureIndexDetail(a, t) },
	).Reset(26).Limits(ui.SplitLimits{FirstMin: 150, SecondMin: 260}).
		Style(s.Grow(1), s.MinHeight(0))
}

func structureIndexList(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Row().Style(indexSideHead).Children(func() {
			ui.Text(locales.StructureIndexes()).Style(widgets.SidebarTitle)
			ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).
				Role(ui.RoleButton).Focusable().Label(locales.StructureAddIndex()).
				Tooltip(locales.StructureAddIndex()).
				Disabled(func() bool { return t.Altering.Get() }).
				OnClick(func() { tbl.AddDraftIndex(a, t) }).Children(func() {
				ui.Icon(widgets.Icons.Plus).Style(s.Width(11), s.Height(11))
			})
			ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).
				Role(ui.RoleButton).Focusable().Label(locales.StructureDeleteIndex()).
				Tooltip(locales.StructureDeleteIndex()).
				Disabled(func() bool {
					if t.Altering.Get() {
						return true
					}
					id := t.IndexSel.Get()
					for _, d := range t.DraftIdx.Get() {
						if d.Id == id {
							return d.Idx.Primary
						}
					}
					return true
				}).OnClick(func() {
				if id := t.IndexSel.Peek(); id != 0 {
					tbl.DeleteDraftIndex(a, t, id)
				}
			}).Children(func() {
				ui.Icon(widgets.Icons.Trash).Style(s.Width(12), s.Height(12))
			})
		})
		ui.Show(func() bool { return len(t.DraftIdx.Get()) == 0 }, func() {
			ui.Text(locales.StructureIndexEmptyList()).Style(widgets.StructEmpty, widgets.Pad(10, 10))
		}, func() {
			ui.List(t.DraftIdx, func(d wtab.DraftIndex) int { return d.Id }, func(d wtab.DraftIndex, _ ui.ListRow) {
				indexListRow(t, d)
			}).Select(t.IndexSel).RowHeight(30).
				RowLabel(func(d wtab.DraftIndex) string { return d.Idx.Name }).
				Label(locales.StructureIndexes()).
				Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})
	})
}

func indexListRow(t *wtab.TableState, d wtab.DraftIndex) {
	name := func() string {
		if f := d.Edit; f != nil {
			if n := strings.TrimSpace(f.Name.Get()); n != "" {
				return n
			}
			return locales.StructureIndexUnnamed()
		}
		return d.Idx.Name
	}
	ui.Row().Style(indexListRowStyle).Children(func() {
		if d.Idx.Primary {
			ui.Text("PK").Style(widgets.Fs(10), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true))
		}
		ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		ui.Text(func() string { return indexListSummary(d) }).
			Style(widgets.Fs(11), s.TextColor(widgets.ColorTextTertiary), s.NoWrap(true), s.MaxWidth(140))
	})
}

func indexListSummary(d wtab.DraftIndex) string {
	cols := d.Idx.Columns
	if f := d.Edit; f != nil {
		cols = nil
		for _, c := range f.Cols.Get() {
			if n := strings.TrimSpace(c.Name.Get()); n != "" {
				cols = append(cols, dbdriver.IndexColumn{Name: n, Order: strings.ToUpper(strings.TrimSpace(c.Order.Get()))})
			}
		}
	}
	if len(cols) == 0 {
		return ""
	}
	out := "(" + tbl.IndexColumns(dbdriver.IndexInfo{Columns: cols}) + ")"
	unique := d.Idx.Unique
	if f := d.Edit; f != nil {
		unique = f.Unique.Get()
	}
	if unique && !d.Idx.Primary {
		out += " UNIQUE"
	}
	return out
}

func structureIndexDetail(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.DynamicOn(func() int { return t.IndexSel.Get() }, func(id int) {
			d := indexByID(t, id)
			if d == nil {
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(locales.StructureIndexEmptyDetail()).Style(widgets.StructEmpty)
				})
				return
			}
			indexDetailForm(a, t, *d)
		})
	})
}

func indexByID(t *wtab.TableState, id int) *wtab.DraftIndex {
	list := t.DraftIdx.Peek()
	for i := range list {
		if list[i].Id == id {
			return &list[i]
		}
	}
	return nil
}

func indexDetailForm(a *core.App, t *wtab.TableState, d wtab.DraftIndex) {
	f := d.Edit
	if f == nil {
		return
	}
	readonly := d.Idx.Primary
	disabled := func() bool { return readonly || t.Altering.Get() }
	dialect := core.UIDialect(a, t.ConnID)
	watchIndexField(a, t, d.Id, f.Name)
	watchIndexField(a, t, d.Id, f.Type)
	watchIndexField(a, t, d.Id, f.Comment)
	watchIndexField(a, t, d.Id, f.Unique)

	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(indexDetailBody).Children(func() {
			if readonly {
				ui.Text(locales.StructureIndexPrimaryReadonly()).
					Style(widgets.WelcomeHint, s.MaxWidth(s.Fill))
			}
			indexFieldRow(locales.StructureName(), func() {
				ui.TextInput(f.Name).Label(cellLabel(f.Name, locales.StructureName())).Disabled(disabled).
					Style(indexFormInput)
			})
			if dialect.IndexComments {
				indexFieldRow(locales.StructureComment(), func() {
					ui.TextInput(f.Comment).Label(cellLabel(f.Name, locales.StructureComment())).Disabled(disabled).
						Style(indexFormInput)
				})
			}
			if len(dialect.IndexTypes) > 0 {
				ui.Row().Style(indexFieldRowStyle).Children(func() {
					ui.Text(locales.StructureType()).Style(indexFieldLabel)
					options := typeOptions(append([]string{""}, dialect.IndexTypes...), f.Type.Peek())
					ui.SelectNamed(f.Type, options, func(v string) string {
						if v == "" {
							return locales.StructureIndexTypeDefault()
						}
						return v
					}).Label(cellLabel(f.Name, locales.StructureType())).Disabled(disabled).
						Style(indexFormInput)
				})
			}
			indexFieldRow(locales.StructureUnique(), func() {
				ui.Checkbox(f.Unique, "").
					Label(cellLabel(f.Name, locales.StructureUnique())).
					Disabled(disabled)
			})

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(locales.StructureColumnsHeader()).Style(widgets.SectionTitle, s.Grow(1))
				widgets.ButtonWhen(locales.StructureIndexAddColumn(), disabled,
					func() { tbl.AddDraftIndexColumn(a, t, d.Id) })
			})
			ui.Show(func() bool { return len(f.Cols.Get()) == 0 }, func() {
				ui.Text(locales.StructureIndexEmptyColumns()).Style(widgets.StructEmpty)
			}, func() {
				indexColumnsGrid(a, t, d, readonly)
			})
		})
	})
}

func indexFieldRow(label string, field func()) {
	ui.Row().Style(indexFieldRowStyle).Children(func() {
		ui.Text(label).Style(indexFieldLabel)
		field()
	})
}

// indexColumnsGrid shows an index's key columns in the shared table style,
// with each row selecting its local column and order. Rows move with the
// table's own drag, which keeps the order of a composite key.
func indexColumnsGrid(a *core.App, t *wtab.TableState, d wtab.DraftIndex, readonly bool) {
	f := d.Edit
	if f == nil {
		return
	}
	disabled := func() bool { return readonly || t.Altering.Get() }
	var cols []ui.TableColumn
	var cells []func(wtab.IndexColumnDraft)
	addCell := func(col ui.TableColumn, cell func(wtab.IndexColumnDraft)) {
		cols = append(cols, col)
		cells = append(cells, cell)
	}
	if !readonly {
		addCell(ui.TableColumn{Title: "", ID: "drag", Width: 24, MinWidth: 24, Fixed: true}, indexColumnDragCell)
	}
	addCell(ui.TableColumn{Title: "#", ID: "pos", Width: 28, Align: s.End, Fixed: true}, indexColumnPositionCell(f))
	addCell(ui.TableColumn{Title: locales.StructureColumns(), ID: "column", Width: 150, MinWidth: 90},
		indexColumnNameCell(a, t, d, disabled))
	addCell(ui.TableColumn{Title: locales.StructureIndexOrder(), ID: "order", Width: 88, MinWidth: 70},
		indexColumnOrderCell(disabled))
	if !readonly {
		addCell(ui.TableColumn{Title: "", ID: "actions", Width: 34, Fixed: true}, indexColumnDeleteCell(a, t, d, disabled))
	}
	table := widgets.GridView(f.Cols, widgets.GridSpec[wtab.IndexColumnDraft, int]{
		Key:         func(c wtab.IndexColumnDraft) int { return c.Id },
		Columns:     structureGridColumns(cols, nil),
		NoRowHeader: true,
		RowHeight:   28,
		LockHeaders: true,
		Stripe: func(c wtab.IndexColumnDraft) bool {
			for i, row := range f.Cols.Get() {
				if row.Id == c.Id {
					return i%2 == 1
				}
			}
			return false
		},
		Cell: func(c wtab.IndexColumnDraft, col int, _ ui.Element) {
			if col >= 0 && col < len(cells) {
				cells[col](c)
			}
		},
	})
	if !readonly {
		table.Reorder(func(rows []int, to int) {
			tbl.ReorderDraftIndexColumns(a, t, d.Id, rows, to)
		})
	}
	table.Label(locales.StructureColumnsHeader()).Style(s.Width(s.Fill))
}

func indexColumnDragCell(wtab.IndexColumnDraft) {
	dragHandle()
}

// dragHandle is the grip that marks a row the user can drag to reorder.
func dragHandle() {
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
		s.TextColor(widgets.ColorTextTertiary)).
		Tooltip(locales.StructureReorderColumn()).Children(func() {
		ui.Icon(widgets.Icons.Grip).Style(s.Width(9), s.Height(14))
	})
}

func indexColumnPositionCell(f *wtab.IndexDraftFields) func(wtab.IndexColumnDraft) {
	return func(c wtab.IndexColumnDraft) {
		ui.Text(func() string {
			for i, row := range f.Cols.Get() {
				if row.Id == c.Id {
					return strconv.Itoa(i + 1)
				}
			}
			return ""
		}).Style(widgets.GridRowNum, s.Width(s.Fill), s.TextAlign(s.End))
	}
}

func indexColumnNameCell(a *core.App, t *wtab.TableState, d wtab.DraftIndex,
	disabled func() bool) func(wtab.IndexColumnDraft) {
	return func(c wtab.IndexColumnDraft) {
		watchIndexColumnRow(a, t, d.Id, c)
		ui.SelectNamed(c.Name, func() []string { return indexColumnOptions(t, c.Name.Get()) }, func(v string) string {
			if v == "" {
				return locales.StructureIndexSelectColumn()
			}
			return v
		}).Label(locales.StructureIndexColumnRow(strconv.Itoa(c.Id))).Disabled(disabled).
			Style(draftCellSelect)
	}
}

func indexColumnOrderCell(disabled func() bool) func(wtab.IndexColumnDraft) {
	return func(c wtab.IndexColumnDraft) {
		ui.SelectNamed(c.Order, func() []string { return typeOptions(indexOrderValues, c.Order.Get()) }, func(v string) string {
			if v == "" {
				return locales.StructureIndexOrderDefault()
			}
			return v
		}).Label(locales.StructureIndexColumnOrder(strconv.Itoa(c.Id))).Disabled(disabled).
			Style(draftCellSelect)
	}
}

func indexColumnDeleteCell(a *core.App, t *wtab.TableState, d wtab.DraftIndex,
	disabled func() bool) func(wtab.IndexColumnDraft) {
	return func(c wtab.IndexColumnDraft) {
		ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).
			Role(ui.RoleButton).Focusable().Label(cellLabel(c.Name, locales.StructureIndexRemoveColumn())).
			Tooltip(locales.StructureIndexRemoveColumn()).Disabled(disabled).
			OnClick(func() { tbl.DeleteDraftIndexColumn(a, t, d.Id, c.Id) }).Children(func() {
			ui.Icon(widgets.Icons.Trash).Style(s.Width(12), s.Height(12))
		})
	}
}

// watchIndexColumnRow copies a column row's name and direction into the index
// definition, which is what the live SQL and the sidebar summary show.
func watchIndexColumnRow(a *core.App, t *wtab.TableState, indexID int, c wtab.IndexColumnDraft) {
	ui.Watch(c.Name.Get, func(_, _ string) {
		if tbl.ApplyDraftIndexEdit(a, t, indexID) {
			tbl.ScheduleStructurePlan(a, t)
		}
	})
	ui.Watch(c.Order.Get, func(_, _ string) {
		if tbl.ApplyDraftIndexEdit(a, t, indexID) {
			tbl.ScheduleStructurePlan(a, t)
		}
	})
}

var indexOrderValues = []string{"", "ASC", "DESC"}

// indexColumnOptions names the table's current columns, keeping a legacy
// index column that the table no longer has selectable.
func indexColumnOptions(t *wtab.TableState, current string) []string {
	names := []string{""}
	seen := map[string]bool{"": true}
	for _, col := range t.DraftCols.Get() {
		if col.Edit == nil {
			continue
		}
		name := strings.TrimSpace(col.Edit.Name.Get())
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return typeOptions(names, current)
}

func structureOptionsTab(a *core.App, t *wtab.TableState) {
	dialect := core.UIDialect(a, t.ConnID)
	has := func(key string) bool {
		for _, option := range dialect.TableOptions {
			if option == key {
				return true
			}
		}
		return false
	}
	hint := func() string {
		switch {
		case len(dialect.TableOptions) > 0:
			return locales.StructureOptionsHint()
		case dialect.Comments:
			return locales.StructureOptionsCommentHint()
		default:
			return locales.StructureOptionsUnsupported()
		}
	}
	ui.Column().Style(s.Grow(1), s.MinHeight(0), widgets.Pad(10, 12), widgets.Gap(8)).Children(func() {
		ui.Text(hint).Style(widgets.WelcomeHint)
		var serverFields *ui.Async[[]dbdriver.DatabaseOptionField]
		if has("charset") || has("collation") {
			serverFields = tableOptionFields(a, t)
		}
		fields := func() []dbdriver.DatabaseOptionField {
			if serverFields == nil {
				return nil
			}
			return serverFields.Peek()
		}
		if serverFields != nil && has("collation") {
			ui.Watch(t.OptCharset.Get, func(_, _ string) {
				field := tableOptionField(fields(), "collation")
				if field == nil || field.DependsOn != "charset" {
					return
				}
				charset := t.OptCharset.Peek()
				options := field.OptionsBy[charset]
				current := t.OptCollate.Peek()
				if current == "" || slices.Contains(options, current) {
					return
				}
				t.OptCollate.Set(field.DefaultBy[charset])
			})
		}
		ui.Column().Style(widgets.Gap(8), s.MaxWidth(640)).Children(func() {
			disabled := func() bool { return t.Altering.Get() }
			for _, key := range dialect.TableOptions {
				switch key {
				case "engine":
					optionSelect(locales.StructureEngine(), t.OptEngine, func() []string {
						return choiceList(tableOptionValues(dialect, fields(), "engine", ""),
							t.OptEngine.Peek(), true)
					}, disabled)
				case "charset":
					optionSelect(locales.StructureCharset(), t.OptCharset, func() []string {
						return choiceList(tableOptionValues(dialect, fields(), "charset", ""),
							t.OptCharset.Peek(), true)
					}, disabled)
				case "collation":
					optionSelect(locales.StructureCollation(), t.OptCollate, func() []string {
						return choiceList(tableOptionValues(dialect, fields(), "collation", t.OptCharset.Peek()),
							t.OptCollate.Peek(), true)
					}, disabled)
				}
			}
			if dialect.Comments {
				ui.Column().Style(widgets.Gap(4)).Children(func() {
					ui.Text(locales.StructureTableComment()).Style(widgets.Fs(12),
						s.TextColor(widgets.ColorTextSecondary))
					ui.TextArea(t.OptComment).Lines(3, 6).Label(locales.StructureTableComment()).
						Disabled(disabled).
						Style(s.Width(s.Fill), s.MinHeight(60), widgets.Fs(12))
				})
			}
		})
	})
}

// optionSelect is one table option's dropdown. Its empty choice lets the
// server pick the default.
func optionSelect(label string, value *ui.Signal[string], options func() []string, disabled func() bool) {
	ui.Row().Style(optionFieldRowStyle).Children(func() {
		ui.Text(label).Style(optionFieldLabel)
		ui.SelectNamed(value, options, func(v string) string {
			if v == "" {
				return locales.StructureOptionDefault()
			}
			return v
		}).Label(label).Disabled(disabled).Style(optionFieldInput)
	})
}

func structureFKsTab(a *core.App, t *wtab.TableState) {
	cols := []ui.TableColumn{
		{Title: "#", ID: "pos", Width: 26, RowHeader: true, Align: s.End},
		{Title: locales.StructureName(), ID: "name", Width: 132, MinWidth: 80},
		{Title: locales.StructureFkColumnsShort(), ID: "columns", Width: 136, MinWidth: 80},
		{Title: locales.StructureFkRefSchemaShort(), ID: "refschema", Width: 112, MinWidth: 70},
		{Title: locales.StructureFkRefTableShort(), ID: "reftable", Width: 126, MinWidth: 80},
		{Title: locales.StructureFkRefColumnsShort(), ID: "refcolumns", Width: 132, MinWidth: 80},
		{Title: locales.StructureOnUpdate(), ID: "onupdate", Width: 118, MinWidth: 90},
		{Title: locales.StructureOnDelete(), ID: "ondelete", Width: 118, MinWidth: 90},
		{Title: "", ID: "actions", Width: 34},
	}
	helps := []string{
		"", "", locales.StructureFkColumnsHint(), locales.StructureReferencedSchema(),
		locales.StructureReferencedTable(), locales.StructureReferencedColumns(), "", "", "",
	}
	schemas := fkSchemaChoices(a, t)
	cells := []func(wtab.DraftFK){
		fkPositionCell(t),
		fkTextFieldCell(a, t, locales.StructureName(), func(f *wtab.FKDraftFields) *ui.Signal[string] { return f.Name }, ""),
		fkLocalColumnsCell(a, t),
		fkRefSchemaCell(a, t, schemas),
		fkRefTableCell(a, t),
		fkRefColumnsCell(a, t),
		fkActionCell(a, t, locales.StructureOnUpdate(), func(f *wtab.FKDraftFields) *ui.Signal[string] { return f.OnUpdate }),
		fkActionCell(a, t, locales.StructureOnDelete(), func(f *wtab.FKDraftFields) *ui.Signal[string] { return f.OnDelete }),
		fkDeleteCell(a, t),
	}
	gridCols := structureGridColumns(cols, helps)

	ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
		ui.Show(func() bool { return len(t.DraftFKs.Get()) == 0 }, func() {
			ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(locales.StructureEmptyForeignKeys()).Style(widgets.StructEmpty)
			})
		}, func() {
			table := widgets.GridView(t.DraftFKs, widgets.GridSpec[wtab.DraftFK, int]{
				Key:         func(d wtab.DraftFK) int { return d.Id },
				Columns:     gridCols,
				NoRowHeader: true,
				RowHeight:   28,
				LockHeaders: true,
				Stripe: func(d wtab.DraftFK) bool {
					for i, row := range t.DraftFKs.Get() {
						if row.Id == d.Id {
							return i%2 == 1
						}
					}
					return false
				},
				Cell: func(d wtab.DraftFK, col int, _ ui.Element) {
					if col >= 0 && col < len(cells) {
						cells[col](d)
					}
				},
				Layout: t.FKsLayout,
			})
			table.Label(locales.StructureForeignKeys()).
				Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})
		ui.Row().Style(structureFooter).Children(func() {
			widgets.ButtonWhen(locales.StructureAddFK(), func() bool { return t.Altering.Get() },
				func() { tbl.AddDraftFK(a, t) })
		})
	})
}

func fkTextFieldCell(a *core.App, t *wtab.TableState, label string,
	sig func(*wtab.FKDraftFields) *ui.Signal[string], tooltip string) func(wtab.DraftFK) {
	return func(d wtab.DraftFK) {
		f := d.Edit
		if f == nil {
			return
		}
		field := sig(f)
		watchFKField(a, t, d.Id, field)
		input := ui.TextInput(field).
			Label(cellLabel(f.Name, label)).
			Disabled(func() bool { return t.Altering.Get() })
		if tooltip != "" {
			input.Tooltip(tooltip)
		}
		input.Style(draftCellInput)
	}
}

func fkPositionCell(t *wtab.TableState) func(wtab.DraftFK) {
	return func(d wtab.DraftFK) {
		ui.Text(func() string {
			for i, row := range t.DraftFKs.Get() {
				if row.Id == d.Id {
					return strconv.Itoa(i + 1)
				}
			}
			return ""
		}).Style(widgets.GridRowNum, s.Width(s.Fill), s.TextAlign(s.End))
	}
}

func fkActionCell(a *core.App, t *wtab.TableState, label string,
	sig func(*wtab.FKDraftFields) *ui.Signal[string]) func(wtab.DraftFK) {
	return func(d wtab.DraftFK) {
		f := d.Edit
		if f == nil {
			return
		}
		field := sig(f)
		watchFKField(a, t, d.Id, field)
		ui.SelectNamed(field, fkActionOptions(field.Peek()), fkActionLabel).
			Label(cellLabel(f.Name, label)).
			Disabled(func() bool { return t.Altering.Get() }).
			Style(draftCellSelect)
	}
}

func fkDeleteCell(a *core.App, t *wtab.TableState) func(wtab.DraftFK) {
	return func(d wtab.DraftFK) {
		f := d.Edit
		if f == nil {
			return
		}
		ui.Box().Style(widgets.IconButton, s.Width(20), s.Height(20), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(cellLabel(f.Name, locales.StructureDeleteFK())).Tooltip(locales.StructureDeleteFK()).
			Disabled(func() bool { return t.Altering.Get() }).
			OnClick(func() { tbl.DeleteDraftFK(a, t, d.Id) }).Children(func() {
			ui.Icon(widgets.Icons.Trash).Style(s.Width(12), s.Height(12))
		})
	}
}

var fkActionValues = []string{"", "RESTRICT", "CASCADE", "SET NULL", "NO ACTION", "SET DEFAULT"}

func fkActionLabel(v string) string {
	if v == "" {
		return locales.StructureOnActionNone()
	}
	return v
}

func fkActionOptions(current string) []string {
	return typeOptions(fkActionValues, current)
}

// StructureDialogs registers the confirmation that runs the staged DDL. The
// SQL itself stays visible in the structure tab's live panel, as the legacy
// editor's did.
func StructureDialogs(a *core.App) {
	ui.DialogFor(a.AlterPreview, func(st *core.AlterPreviewState, panel ui.Element) {
		t := st.Tab.Table
		if t == nil {
			return
		}
		panel.Style(s.Width(460))
		close := func() { a.AlterPreview.Set(nil) }
		title := locales.StructureApply()
		if st.Title != "" {
			title = st.Title
		}
		applyLabel := locales.StructureApply()
		if st.Create {
			applyLabel = locales.StructureCreate()
		}
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(title).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.StructureApplyConfirm(strconv.Itoa(len(st.Statements)))).
				Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return t.Altering.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(applyLabel).Disabled(func() bool {
					return t.Altering.Get()
				}).OnClick(func() {
					section := st.Section
					if section == "" {
						section = "all"
					}
					tbl.ApplyAlterPreview(a, st, section)
				})
			})
		})
	})
}

// statementsText renders statements one per paragraph with a final semicolon.
func statementsText(stmts []string) string {
	parts := make([]string, 0, len(stmts))
	for _, stmt := range stmts {
		stmt = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(stmt), ";"))
		if stmt != "" {
			parts = append(parts, stmt)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ";\n\n") + ";"
}

// typeParamPlaceholder is the example the params field shows for a type.
func typeParamPlaceholder(f dbdriver.UITypeFormat) string {
	switch f.Kind {
	case "length":
		return "64"
	case "displayWidth":
		return "11"
	case "precisionScale":
		return "10,2"
	case "fractionalSeconds":
		return "3"
	case "enumValues":
		return "'a', 'b'"
	}
	return ""
}
