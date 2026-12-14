package structureview

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/core/schemadiff"
	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// StructureEditor is the column draft: a table of columns with add/edit/delete,
// previewed as ALTER statements before anything runs.
func StructureEditor(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), widgets.Pad(16), widgets.Gap(10)).Children(func() {
		hint := locales.StructureEditHint()
		if t.Creating {
			hint = locales.StructureCreateHint()
		}
		ui.Text(hint).Style(widgets.WelcomeHint)
		ui.Tabs(t.EditTab,
			locales.StructureColumns(), locales.StructureIndexes(),
			locales.StructureForeignKeys(), locales.StructureOptions()).Style(widgets.TabRow)
		ui.Show(func() bool { return t.EditTab.Get() == 0 }, func() {
			structureColumnsTab(a, t)
		}, func() {})
		ui.Show(func() bool { return t.EditTab.Get() == 1 }, func() {
			structureIndexesTab(a, t)
		}, func() {})
		ui.Show(func() bool { return t.EditTab.Get() == 2 }, func() {
			structureFKsTab(a, t)
		}, func() {})
		ui.Show(func() bool { return t.EditTab.Get() == 3 }, func() {
			structureOptionsTab(a, t)
		}, func() {})
	})
}

func structureColumnsTab(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), widgets.Gap(8)).Children(func() {
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.StructureColumns()).Style(widgets.SectionTitle)
			ui.Box().Style(s.Grow(1))
			widgets.Button(locales.StructureAddColumn(), func() { tbl.OpenColumnEditor(a, t, 0) })
		})
		ui.Show(func() bool { return len(t.DraftCols.Get()) == 0 }, func() {
			ui.Text(locales.StructureEmpty()).Style(widgets.StructEmpty)
		}, func() {
			ui.Table(t.DraftCols, func(d wtab.DraftColumn) int { return d.Id }, []ui.TableColumn{
				{Title: locales.StructureName(), ID: "name", Width: 170, MinWidth: 80},
				{Title: locales.StructureType(), ID: "type", Width: 170, MinWidth: 90},
				{Title: locales.StructureNullable(), ID: "nullable", Width: 70},
				{Title: locales.StructureDefault(), ID: "default", Width: 130, MinWidth: 60},
				{Title: locales.StructurePrimaryKey(), ID: "pk", Width: 50},
				{Title: locales.StructureAuto(), ID: "auto", Width: 70},
				{Title: locales.StructureComment(), ID: "comment", Width: 200, MinWidth: 80},
				{Title: "", ID: "actions", Width: 106},
			}, func(d wtab.DraftColumn, col int) {
				switch col {
				case 0:
					ui.Text(d.Col.Name).Style(widgets.GridCell)
				case 1:
					ui.Text(d.Col.NativeType).Style(widgets.GridCell)
				case 2:
					ui.Text(widgets.YesNo(d.Col.Nullable)).Style(widgets.GridCell)
				case 3:
					if d.Col.Default == nil {
						ui.Text("—").Style(widgets.GridNull)
					} else {
						ui.Text(*d.Col.Default).Style(widgets.GridCell)
					}
				case 4:
					ui.Text(widgets.YesNo(d.Col.IsPrimaryKey)).Style(widgets.GridCell)
				case 5:
					ui.Text(widgets.YesNo(d.Col.IsAutoIncrement)).Style(widgets.GridCell)
				case 6:
					ui.Text(d.Col.Comment).Style(widgets.GridCell)
				case 7:
					ui.Row().Style(widgets.Gap(1), s.Align(s.Center)).Children(func() {
						iconAction(widgets.Icons.ChevronDown, locales.StructureMoveUp(), 180,
							func() { tbl.MoveDraftColumn(a, t, d.Id, -1) })
						iconAction(widgets.Icons.ChevronDown, locales.StructureMoveDown(), 0,
							func() { tbl.MoveDraftColumn(a, t, d.Id, 1) })
						iconAction(widgets.Icons.Pencil, locales.StructureEditColumn(), 0,
							func() { tbl.OpenColumnEditor(a, t, d.Id) })
						iconAction(widgets.Icons.Trash, locales.StructureDeleteColumn(), 0,
							func() { tbl.DeleteDraftColumn(a, t, d.Id) })
					})
				}
			}).RowHeight(24).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})
	})
}

func structureIndexesTab(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), widgets.Gap(8)).Children(func() {
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.StructureIndexes()).Style(widgets.SectionTitle)
			ui.Box().Style(s.Grow(1))
			widgets.Button(locales.StructureAddIndex(), func() { tbl.OpenIndexEditor(a, t, 0) })
		})
		ui.Show(func() bool { return len(t.DraftIdx.Get()) == 0 }, func() {
			ui.Text(locales.StructureEmpty()).Style(widgets.StructEmpty)
		}, func() {
			ui.Table(t.DraftIdx, func(d wtab.DraftIndex) int { return d.Id }, []ui.TableColumn{
				{Title: locales.StructureName(), ID: "name", Width: 200, MinWidth: 90},
				{Title: locales.StructureUnique(), ID: "unique", Width: 70},
				{Title: locales.StructureType(), ID: "type", Width: 90},
				{Title: locales.StructureColumnsHeader(), ID: "columns", Width: 300, MinWidth: 100},
				{Title: "", ID: "actions", Width: 62},
			}, func(d wtab.DraftIndex, col int) {
				switch col {
				case 0:
					ui.Text(d.Idx.Name).Style(widgets.GridCell)
				case 1:
					ui.Text(widgets.YesNo(d.Idx.Unique)).Style(widgets.GridCell)
				case 2:
					ui.Text(d.Idx.Type).Style(widgets.GridCell)
				case 3:
					ui.Text(tbl.IndexColumns(dbdriver.IndexInfo{Columns: d.Idx.Columns})).Style(widgets.GridCell)
				case 4:
					rowActions(func() { tbl.OpenIndexEditor(a, t, d.Id) }, func() { tbl.DeleteDraftIndex(a, t, d.Id) },
						locales.StructureEditIndex(), locales.StructureDeleteColumn())
				}
			}).RowHeight(24).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})
	})
}

func structureOptionsTab(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), widgets.Gap(8)).Children(func() {
		ui.Text(locales.StructureOptions()).Style(widgets.SectionTitle)
		ui.Text(locales.StructureOptionsHint()).Style(widgets.WelcomeHint)
		ui.Column().Style(widgets.Gap(8), s.MaxWidth(560)).Children(func() {
			columnText(locales.StructureEngine(), t.OptEngine, "InnoDB")
			columnText(locales.StructureCharset(), t.OptCharset, "utf8mb4")
			columnText(locales.StructureCollation(), t.OptCollate, "utf8mb4_0900_ai_ci")
			columnText(locales.StructureTableComment(), t.OptComment, "")
		})
	})
}

func structureFKsTab(a *core.App, t *wtab.TableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), widgets.Gap(8)).Children(func() {
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(locales.StructureForeignKeys()).Style(widgets.SectionTitle)
			ui.Box().Style(s.Grow(1))
			widgets.Button(locales.StructureAddFK(), func() { tbl.OpenFKEditor(a, t, 0) })
		})
		ui.Show(func() bool { return len(t.DraftFKs.Get()) == 0 }, func() {
			ui.Text(locales.StructureEmpty()).Style(widgets.StructEmpty)
		}, func() {
			ui.Table(t.DraftFKs, func(d wtab.DraftFK) int { return d.Id }, []ui.TableColumn{
				{Title: locales.StructureName(), ID: "name", Width: 180, MinWidth: 80},
				{Title: locales.StructureColumnsHeader(), ID: "columns", Width: 180, MinWidth: 80},
				{Title: locales.StructureReferences(), ID: "refs", Width: 220, MinWidth: 100},
				{Title: locales.StructureOnUpdate(), ID: "onupdate", Width: 100},
				{Title: locales.StructureOnDelete(), ID: "ondelete", Width: 100},
				{Title: "", ID: "actions", Width: 62},
			}, func(d wtab.DraftFK, col int) {
				switch col {
				case 0:
					ui.Text(d.Fk.Name).Style(widgets.GridCell)
				case 1:
					ui.Text(strings.Join(d.Fk.Columns, ", ")).Style(widgets.GridCell)
				case 2:
					ui.Text(tbl.FKReference(dbdriver.ForeignKeyInfo{
						ReferencedSchema: d.Fk.ReferencedSchema, ReferencedTable: d.Fk.ReferencedTable,
						ReferencedColumns: d.Fk.ReferencedColumns,
					})).Style(widgets.GridCell)
				case 3:
					ui.Text(d.Fk.OnUpdate).Style(widgets.GridCell)
				case 4:
					ui.Text(d.Fk.OnDelete).Style(widgets.GridCell)
				case 5:
					rowActions(func() { tbl.OpenFKEditor(a, t, d.Id) }, func() { tbl.DeleteDraftFK(a, t, d.Id) },
						locales.StructureEditFK(), locales.StructureDeleteColumn())
				}
			}).RowHeight(24).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})
	})
}

func rowActions(edit, del func(), editLabel, delLabel string) {
	ui.Row().Style(widgets.Gap(2), s.Align(s.Center)).Children(func() {
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(editLabel).Tooltip(editLabel).OnClick(edit).Children(func() {
			ui.Icon(widgets.Icons.Pencil).Style(s.Width(12), s.Height(12))
		})
		ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(delLabel).Tooltip(delLabel).OnClick(del).Children(func() {
			ui.Icon(widgets.Icons.Trash).Style(s.Width(12), s.Height(12))
		})
	})
}

// StructureDialogs registers the column editor and the ALTER preview dialogs.
func StructureDialogs(a *core.App) {
	ui.DialogFor(a.ColEdit, func(req *core.ColumnEditRequest, panel ui.Element) {
		t := req.Tab.Table
		if t == nil {
			return
		}
		panel.Style(s.Width(560))
		var cur *wtab.DraftColumn
		for _, d := range t.DraftCols.Peek() {
			if d.Id == req.Id {
				d := d
				cur = &d
				break
			}
		}
		title := locales.StructureAddColumnTitle()
		initName, initType, initDef, initComment := "", "", "", ""
		initNullable, initPK, initAuto, initHasDefault := true, false, false, false
		if cur != nil {
			title = locales.StructureEditColumnTitle()
			initName = cur.Col.Name
			initType = cur.Col.NativeType
			if cur.Col.Default != nil {
				initDef = *cur.Col.Default
				initHasDefault = true
			}
			initComment = cur.Col.Comment
			initNullable = cur.Col.Nullable
			initPK = cur.Col.IsPrimaryKey
			initAuto = cur.Col.IsAutoIncrement
		}
		initBase, initParams, initUnsigned := tbl.SplitColumnType(initType)
		dialect := core.UIDialect(a, t.ConnID)
		labels, byLabel := columnTypeLabels(dialect)
		if len(labels) == 0 {
			// A driver without a type catalog keeps the free-text field.
			name := ui.NewSignal(initName)
			typ := ui.NewSignal(initType)
			def := ui.NewSignal(initDef)
			comment := ui.NewSignal(initComment)
			nullable := ui.NewSignal(initNullable)
			pk := ui.NewSignal(initPK)
			auto := ui.NewSignal(initAuto)
			hasDefault := ui.NewSignal(initHasDefault)
			close := func() { a.ColEdit.Set(nil) }
			save := func() {
				tbl.SaveDraftColumn(a, req, name.Peek(), typ.Peek(), def.Peek(), comment.Peek(),
					nullable.Peek(), pk.Peek(), auto.Peek(), hasDefault.Peek())
			}
			ui.Column().Style(widgets.Gap(10)).Children(func() {
				ui.Text(title).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
				columnText(locales.StructureName(), name, "")
				columnText(locales.StructureType(), typ, "varchar(64)")
				defaultField(def, hasDefault)
				columnFlags(nullable, pk, auto, dialect, initBase, nil)
				columnText(locales.StructureComment(), comment, "")
				ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
					ui.Button(locales.CommonCancel()).OnClick(close)
					ui.PrimaryButton(locales.CommonSave()).Disabled(func() bool {
						return strings.TrimSpace(name.Get()) == "" || strings.TrimSpace(typ.Get()) == ""
					}).OnClick(save)
				})
			})
			return
		}
		initLabel := labelForType(labels, byLabel, initBase)
		name := ui.NewSignal(initName)
		typePick := ui.NewSignal(initLabel)
		params := ui.NewSignal(initParams)
		def := ui.NewSignal(initDef)
		comment := ui.NewSignal(initComment)
		nullable := ui.NewSignal(initNullable)
		pk := ui.NewSignal(initPK)
		unsigned := ui.NewSignal(initUnsigned)
		auto := ui.NewSignal(initAuto)
		hasDefault := ui.NewSignal(initHasDefault)
		close := func() { a.ColEdit.Set(nil) }
		chosenBase := func() string {
			if base := byLabel[typePick.Peek()]; base != "" {
				return base
			}
			return initBase
		}
		save := func() {
			base := chosenBase()
			format := tbl.ColumnTypeFormat(dialect, base)
			typ := tbl.ComposeColumnType(base, params.Peek(),
				dialect.HasUnsigned && format.SupportsUnsigned && unsigned.Peek())
			tbl.SaveDraftColumn(a, req, name.Peek(), typ, def.Peek(), comment.Peek(),
				nullable.Peek(), pk.Peek(), auto.Peek(), hasDefault.Peek())
		}
		ui.Watch(pk.Get, func(v, _ bool) {
			if v && dialect.PrimaryKeyForcesNotNull {
				nullable.Set(false)
			}
		})
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(title).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			columnText(locales.StructureName(), name, "")
			ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(locales.StructureType()).Style(s.Width(118), widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
				ui.Select(typePick, labels).Style(s.Grow(1), s.Height(26)).OnChange(func() {
					format := tbl.ColumnTypeFormat(dialect, chosenBase())
					if format.Kind == "none" {
						params.Set("")
					}
					if !format.SupportsUnsigned {
						unsigned.Set(false)
					}
				})
			})
			ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(locales.StructureParams()).Style(s.Width(118), widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
				ui.TextInput(params).Placeholder(func() string {
					return typeParamPlaceholder(tbl.ColumnTypeFormat(dialect, chosenBase()))
				}).Style(s.Grow(1))
			})
			ui.Show(func() bool {
				return dialect.HasUnsigned && tbl.ColumnTypeFormat(dialect, chosenBase()).SupportsUnsigned
			}, func() {
				ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Text("").Style(s.Width(118))
					ui.Checkbox(unsigned, locales.StructureUnsigned())
				})
			}, func() {})
			defaultField(def, hasDefault)
			columnFlags(nullable, pk, auto, dialect, initBase, typePick.Peek)
			columnText(locales.StructureComment(), comment, "")
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.CommonSave()).Disabled(func() bool {
					if strings.TrimSpace(name.Get()) == "" {
						return true
					}
					format := tbl.ColumnTypeFormat(dialect, chosenBase())
					return format.ParamsRequired && strings.TrimSpace(params.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.IndexEdit, func(req *core.IndexEditRequest, panel ui.Element) {
		t := req.Tab.Table
		if t == nil {
			return
		}
		panel.Style(s.Width(520))
		var cur *wtab.DraftIndex
		for _, d := range t.DraftIdx.Peek() {
			if d.Id == req.Id {
				d := d
				cur = &d
				break
			}
		}
		title := locales.StructureAddIndex()
		initName, initType, initCols, initComment := "", "", "", ""
		initUnique := false
		if cur != nil {
			title = locales.StructureEditIndex()
			initName, initType, initUnique = cur.Idx.Name, cur.Idx.Type, cur.Idx.Unique
			initComment = cur.Idx.Comment
			parts := make([]string, 0, len(cur.Idx.Columns))
			for _, c := range cur.Idx.Columns {
				part := c.Name
				if c.Order != "" {
					part += " " + c.Order
				}
				parts = append(parts, part)
			}
			initCols = strings.Join(parts, ", ")
		}
		name := ui.NewSignal(initName)
		typ := ui.NewSignal(initType)
		cols := ui.NewSignal(initCols)
		comment := ui.NewSignal(initComment)
		unique := ui.NewSignal(initUnique)
		close := func() { a.IndexEdit.Set(nil) }
		save := func() {
			tbl.SaveDraftIndex(a, req, name.Peek(), typ.Peek(), cols.Peek(), comment.Peek(), unique.Peek())
		}
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(title).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			columnText(locales.StructureName(), name, "")
			columnText(locales.StructureColumnsHeader(), cols, "col_a, col_b DESC")
			columnText(locales.StructureType(), typ, "BTREE")
			columnText(locales.StructureComment(), comment, "")
			ui.Checkbox(unique, locales.StructureUnique())
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.CommonSave()).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == "" || strings.TrimSpace(cols.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.FKEdit, func(req *core.FKEditRequest, panel ui.Element) {
		t := req.Tab.Table
		if t == nil {
			return
		}
		panel.Style(s.Width(560))
		var cur *wtab.DraftFK
		for _, d := range t.DraftFKs.Peek() {
			if d.Id == req.Id {
				d := d
				cur = &d
				break
			}
		}
		title := locales.StructureAddFK()
		initName, initCols, initRefSchema, initRefTable, initRefCols := "", "", tableNamespace(t), "", ""
		initUpdate, initDelete := "", ""
		if cur != nil {
			title = locales.StructureEditFK()
			initName, initRefTable = cur.Fk.Name, cur.Fk.ReferencedTable
			initRefSchema = cur.Fk.ReferencedSchema
			initCols = strings.Join(cur.Fk.Columns, ", ")
			initRefCols = strings.Join(cur.Fk.ReferencedColumns, ", ")
			initUpdate, initDelete = cur.Fk.OnUpdate, cur.Fk.OnDelete
		}
		actions := []string{locales.StructureOnActionNone(), "RESTRICT", "CASCADE", "SET NULL", "NO ACTION", "SET DEFAULT"}
		actionLabel := func(v string) string {
			if v == "" {
				return actions[0]
			}
			return v
		}
		actionValue := func(v string) string {
			if v == actions[0] {
				return ""
			}
			return v
		}
		name := ui.NewSignal(initName)
		cols := ui.NewSignal(initCols)
		refSchema := ui.NewSignal(initRefSchema)
		refTable := ui.NewSignal(initRefTable)
		refCols := ui.NewSignal(initRefCols)
		onUpdate := ui.NewSignal(actionLabel(initUpdate))
		onDelete := ui.NewSignal(actionLabel(initDelete))
		close := func() { a.FKEdit.Set(nil) }
		save := func() {
			tbl.SaveDraftFK(a, req, name.Peek(), cols.Peek(), refSchema.Peek(), refTable.Peek(),
				refCols.Peek(), actionValue(onUpdate.Peek()), actionValue(onDelete.Peek()))
		}
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(title).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			columnText(locales.StructureName(), name, "")
			columnText(locales.StructureColumnsHeader(), cols, "col_a, col_b")
			columnText(locales.StructureReferencedSchema(), refSchema, tableNamespace(t))
			columnText(locales.StructureReferencedTable(), refTable, "other_table")
			columnText(locales.StructureReferencedColumns(), refCols, "id")
			columnSelect(locales.StructureOnUpdate(), onUpdate, actions)
			columnSelect(locales.StructureOnDelete(), onDelete, actions)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.CommonSave()).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == "" || strings.TrimSpace(cols.Get()) == "" ||
						strings.TrimSpace(refTable.Get()) == "" || strings.TrimSpace(refCols.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.AlterPreview, func(st *core.AlterPreviewState, panel ui.Element) {
		t := st.Tab.Table
		if t == nil {
			return
		}
		panel.Style(s.Width(660))
		close := func() { a.AlterPreview.Set(nil) }
		title := locales.StructurePlanTitle()
		if st.Title != "" {
			title = st.Title
		}
		section := ui.NewSignal(0)
		labels := []string{
			locales.StructureAll(),
			locales.StructureColumns(),
			locales.StructureIndexes(),
			locales.StructureForeignKeys(),
			locales.StructureOptions(),
		}
		sqlText := func() string {
			if st.Create {
				return statementsText(st.Statements)
			}
			return statementsText(tbl.AlterSectionStatements(st.Plan, tbl.AlterSectionKeys[section.Get()]))
		}
		sqlSig := ui.NewSignal(sqlText())
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(title).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(locales.StructurePlanHint()).Style(widgets.WelcomeHint)
			if !st.Create {
				ui.Tabs(section, labels...).Style(widgets.TabRow).
					OnChange(func() { sqlSig.Set(sqlText()) })
			}
			widgets.DDLCode(sqlSig, locales.StructurePlanTitle()).
				Style(s.Width(s.Fill), s.Height(240), s.Radius(6), s.BorderWidth(1),
					s.BorderColor(widgets.ColorSeparator), s.Overflow(s.Clip))
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return t.Altering.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Button(locales.CommonCopy()).OnClick(func() {
					ui.Current().Clipboard().SetText(sqlSig.Peek())
					core.Toast(a, locales.StructureCopied())
				})
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.CommonCancel()).OnClick(close)
				applyLabel := locales.StructureApply()
				if st.Create {
					applyLabel = locales.StructureCreate()
				} else if section.Peek() != 0 {
					applyLabel = locales.StructureApplySection(labels[section.Peek()])
				}
				ui.PrimaryButton(applyLabel).Disabled(func() bool {
					return t.Altering.Get() || strings.TrimSpace(sqlSig.Get()) == ""
				}).OnClick(func() {
					tbl.ApplyAlterPreview(a, st, tbl.AlterSectionKeys[section.Peek()])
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

func columnText(label string, value *ui.Signal[string], placeholder string) {
	ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Width(118), widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
		ui.TextInput(value).Placeholder(placeholder).Style(s.Grow(1))
	})
}

// draftColumns converts the draft for tests and diagnostics.
func draftColumns(d []wtab.DraftColumn) []schemadiff.Column {
	out := make([]schemadiff.Column, 0, len(d))
	for _, c := range d {
		out = append(out, c.Col)
	}
	return out
}

// columnTypeLabels flattens the driver's type catalog into select labels,
// prefixed by its localized group, and the base type each label names.
func columnTypeLabels(ui dbdriver.UIDialect) ([]string, map[string]string) {
	labels := make([]string, 0)
	byLabel := map[string]string{}
	for _, g := range ui.TypeGroups {
		prefix := core.TrOr("structure.typeGroup."+g.Key, g.Key)
		for _, typ := range g.Types {
			label := prefix + " · " + typ
			labels = append(labels, label)
			byLabel[label] = typ
		}
	}
	return labels, byLabel
}

// labelForType finds the catalog label for base, or names base itself for a
// custom type.
func labelForType(labels []string, byLabel map[string]string, base string) string {
	for _, label := range labels {
		if strings.EqualFold(byLabel[label], base) {
			return label
		}
	}
	if base == "" {
		return labels[0]
	}
	return base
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

// defaultField edits whether a column has a DEFAULT at all: checked with an
// empty value means an empty-string default, unchecked means no DEFAULT clause.
func defaultField(def *ui.Signal[string], hasDefault *ui.Signal[bool]) {
	ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(locales.StructureDefault()).Style(s.Width(118), widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
		ui.Checkbox(hasDefault, locales.StructureHasDefault())
		ui.TextInput(def).Placeholder(locales.StructureDefaultValueHint()).
			Disabled(func() bool { return !hasDefault.Get() }).Style(s.Grow(1))
	})
}

// columnFlags is the nullable / PK / auto-increment row, following the
// driver's rules.
func columnFlags(nullable, pk, auto *ui.Signal[bool], dialect dbdriver.UIDialect, base string, pick func() string) {
	ui.Row().Style(widgets.Gap(14), s.Align(s.Center)).Children(func() {
		ui.Checkbox(nullable, locales.StructureNullable()).Disabled(func() bool {
			return pk.Get() && dialect.PrimaryKeyForcesNotNull
		})
		ui.Checkbox(pk, locales.StructurePrimaryKey())
		if dialect.AutoIncrement.Supported {
			ui.Show(func() bool {
				if pick != nil {
					return tbl.AutoTypeAllowed(dialect, pickBase(pick()))
				}
				return tbl.AutoTypeAllowed(dialect, base)
			}, func() {
				ui.Checkbox(auto, locales.StructureAuto())
			}, func() {})
		}
	})
}

// pickBase reads the selected catalog label's base type; columnFlags uses it
// so the auto-increment box follows the type.
func pickBase(label string) string {
	if i := strings.LastIndex(label, " · "); i >= 0 {
		return label[i+len(" · "):]
	}
	return label
}

// columnSelect is a labeled select, for enum-like column properties.
func columnSelect(label string, value *ui.Signal[string], options []string) {
	ui.Row().Style(widgets.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Width(118), widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))
		ui.Select(value, options).Style(s.Grow(1), s.Height(26))
	})
}

// tableNamespace is the schema/database a table lives in, for defaults.
func tableNamespace(t *wtab.TableState) string {
	if t == nil {
		return ""
	}
	if t.Schema != "" {
		return t.Schema
	}
	return t.Db
}

// iconAction is a small row action button with an icon.
func iconAction(icon *ui.SVG, label string, rotate float32, fn func()) {
	ui.Box().Style(widgets.IconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
		Label(label).Tooltip(label).OnClick(fn).Children(func() {
		ui.Icon(icon).Style(s.Width(12), s.Height(12), s.Rotate(rotate))
	})
}
