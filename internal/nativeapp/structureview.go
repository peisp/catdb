package nativeapp

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/core/schemadiff"
	"catdb/internal/dbdriver"
)

// structureEditor is the column draft: a table of columns with add/edit/delete,
// previewed as ALTER statements before anything runs.
func (a *App) structureEditor(t *tableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), pad(16), gap(10)).Children(func() {
		hint := bridge.Tr("structure.editHint")
		if t.creating {
			hint = bridge.Tr("structure.createHint")
		}
		ui.Text(hint).Style(welcomeHint)
		seg := ui.Segmented(t.editTab,
			bridge.Tr("structure.columns"), bridge.Tr("structure.indexes"),
			bridge.Tr("structure.foreignKeys"), bridge.Tr("structure.options"))
		seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
		for i := 0; i < 4; i++ {
			seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
				s.BorderWidth(1), s.BorderColor(colorSeparator)))
		}
		ui.Show(func() bool { return t.editTab.Get() == 0 }, func() {
			a.structureColumnsTab(t)
		}, func() {})
		ui.Show(func() bool { return t.editTab.Get() == 1 }, func() {
			a.structureIndexesTab(t)
		}, func() {})
		ui.Show(func() bool { return t.editTab.Get() == 2 }, func() {
			a.structureFKsTab(t)
		}, func() {})
		ui.Show(func() bool { return t.editTab.Get() == 3 }, func() {
			a.structureOptionsTab(t)
		}, func() {})
	})
}

func (a *App) structureColumnsTab(t *tableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), gap(8)).Children(func() {
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(bridge.Tr("structure.columns")).Style(sectionTitle)
			ui.Box().Style(s.Grow(1))
			a.viewButton(bridge.Tr("structure.addColumn"), func() { a.openColumnEditor(t, 0) })
		})
		ui.Show(func() bool { return len(t.draftCols.Get()) == 0 }, func() {
			ui.Text(bridge.Tr("structure.empty")).Style(structEmpty)
		}, func() {
			ui.Table(t.draftCols, func(d draftColumn) int { return d.id }, []ui.TableColumn{
				{Title: bridge.Tr("structure.name"), ID: "name", Width: 170, MinWidth: 80},
				{Title: bridge.Tr("structure.type"), ID: "type", Width: 170, MinWidth: 90},
				{Title: bridge.Tr("structure.nullable"), ID: "nullable", Width: 70},
				{Title: bridge.Tr("structure.default"), ID: "default", Width: 130, MinWidth: 60},
				{Title: bridge.Tr("structure.primaryKey"), ID: "pk", Width: 50},
				{Title: bridge.Tr("structure.auto"), ID: "auto", Width: 70},
				{Title: bridge.Tr("structure.comment"), ID: "comment", Width: 200, MinWidth: 80},
				{Title: "", ID: "actions", Width: 106},
			}, func(d draftColumn, col int) {
				switch col {
				case 0:
					ui.Text(d.col.Name).Style(gridCell)
				case 1:
					ui.Text(d.col.NativeType).Style(gridCell)
				case 2:
					ui.Text(yesNo(d.col.Nullable)).Style(gridCell)
				case 3:
					if d.col.Default == nil {
						ui.Text("—").Style(gridNull)
					} else {
						ui.Text(*d.col.Default).Style(gridCell)
					}
				case 4:
					ui.Text(yesNo(d.col.IsPrimaryKey)).Style(gridCell)
				case 5:
					ui.Text(yesNo(d.col.IsAutoIncrement)).Style(gridCell)
				case 6:
					ui.Text(d.col.Comment).Style(gridCell)
				case 7:
					ui.Row().Style(gap(1), s.Align(s.Center)).Children(func() {
						iconAction(icons.chevronDown, bridge.Tr("structure.moveUp"), 180,
							func() { a.moveDraftColumn(t, d.id, -1) })
						iconAction(icons.chevronDown, bridge.Tr("structure.moveDown"), 0,
							func() { a.moveDraftColumn(t, d.id, 1) })
						iconAction(icons.pencil, bridge.Tr("structure.editColumn"), 0,
							func() { a.openColumnEditor(t, d.id) })
						iconAction(icons.trash, bridge.Tr("structure.deleteColumn"), 0,
							func() { a.deleteDraftColumn(t, d.id) })
					})
				}
			}).RowHeight(24).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})
	})
}

func (a *App) structureIndexesTab(t *tableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), gap(8)).Children(func() {
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(bridge.Tr("structure.indexes")).Style(sectionTitle)
			ui.Box().Style(s.Grow(1))
			a.viewButton(bridge.Tr("structure.addIndex"), func() { a.openIndexEditor(t, 0) })
		})
		ui.Show(func() bool { return len(t.draftIdx.Get()) == 0 }, func() {
			ui.Text(bridge.Tr("structure.empty")).Style(structEmpty)
		}, func() {
			ui.Table(t.draftIdx, func(d draftIndex) int { return d.id }, []ui.TableColumn{
				{Title: bridge.Tr("structure.name"), ID: "name", Width: 200, MinWidth: 90},
				{Title: bridge.Tr("structure.unique"), ID: "unique", Width: 70},
				{Title: bridge.Tr("structure.type"), ID: "type", Width: 90},
				{Title: bridge.Tr("structure.columnsHeader"), ID: "columns", Width: 300, MinWidth: 100},
				{Title: "", ID: "actions", Width: 62},
			}, func(d draftIndex, col int) {
				switch col {
				case 0:
					ui.Text(d.idx.Name).Style(gridCell)
				case 1:
					ui.Text(yesNo(d.idx.Unique)).Style(gridCell)
				case 2:
					ui.Text(d.idx.Type).Style(gridCell)
				case 3:
					ui.Text(indexColumns(dbdriver.IndexInfo{Columns: d.idx.Columns})).Style(gridCell)
				case 4:
					rowActions(func() { a.openIndexEditor(t, d.id) }, func() { a.deleteDraftIndex(t, d.id) },
						bridge.Tr("structure.editIndex"), bridge.Tr("structure.deleteColumn"))
				}
			}).RowHeight(24).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})
	})
}

func (a *App) structureOptionsTab(t *tableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), gap(8)).Children(func() {
		ui.Text(bridge.Tr("structure.options")).Style(sectionTitle)
		ui.Text(bridge.Tr("structure.optionsHint")).Style(welcomeHint)
		ui.Column().Style(gap(8), s.MaxWidth(560)).Children(func() {
			columnText(bridge.Tr("structure.engine"), t.optEngine, "InnoDB")
			columnText(bridge.Tr("structure.charset"), t.optCharset, "utf8mb4")
			columnText(bridge.Tr("structure.collation"), t.optCollate, "utf8mb4_0900_ai_ci")
			columnText(bridge.Tr("structure.tableComment"), t.optComment, "")
		})
	})
}

func (a *App) structureFKsTab(t *tableState) {
	ui.Column().Style(s.Grow(1), s.MinHeight(0), gap(8)).Children(func() {
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(bridge.Tr("structure.foreignKeys")).Style(sectionTitle)
			ui.Box().Style(s.Grow(1))
			a.viewButton(bridge.Tr("structure.addFK"), func() { a.openFKEditor(t, 0) })
		})
		ui.Show(func() bool { return len(t.draftFKs.Get()) == 0 }, func() {
			ui.Text(bridge.Tr("structure.empty")).Style(structEmpty)
		}, func() {
			ui.Table(t.draftFKs, func(d draftFK) int { return d.id }, []ui.TableColumn{
				{Title: bridge.Tr("structure.name"), ID: "name", Width: 180, MinWidth: 80},
				{Title: bridge.Tr("structure.columnsHeader"), ID: "columns", Width: 180, MinWidth: 80},
				{Title: bridge.Tr("structure.references"), ID: "refs", Width: 220, MinWidth: 100},
				{Title: bridge.Tr("structure.onUpdate"), ID: "onupdate", Width: 100},
				{Title: bridge.Tr("structure.onDelete"), ID: "ondelete", Width: 100},
				{Title: "", ID: "actions", Width: 62},
			}, func(d draftFK, col int) {
				switch col {
				case 0:
					ui.Text(d.fk.Name).Style(gridCell)
				case 1:
					ui.Text(strings.Join(d.fk.Columns, ", ")).Style(gridCell)
				case 2:
					ui.Text(fkReference(dbdriver.ForeignKeyInfo{
						ReferencedSchema: d.fk.ReferencedSchema, ReferencedTable: d.fk.ReferencedTable,
						ReferencedColumns: d.fk.ReferencedColumns,
					})).Style(gridCell)
				case 3:
					ui.Text(d.fk.OnUpdate).Style(gridCell)
				case 4:
					ui.Text(d.fk.OnDelete).Style(gridCell)
				case 5:
					rowActions(func() { a.openFKEditor(t, d.id) }, func() { a.deleteDraftFK(t, d.id) },
						bridge.Tr("structure.editFK"), bridge.Tr("structure.deleteColumn"))
				}
			}).RowHeight(24).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
		})
	})
}

func rowActions(edit, del func(), editLabel, delLabel string) {
	ui.Row().Style(gap(2), s.Align(s.Center)).Children(func() {
		ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(editLabel).Tooltip(editLabel).OnClick(edit).Children(func() {
			ui.Icon(icons.pencil).Style(s.Width(12), s.Height(12))
		})
		ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
			Label(delLabel).Tooltip(delLabel).OnClick(del).Children(func() {
			ui.Icon(icons.trash).Style(s.Width(12), s.Height(12))
		})
	})
}

// structureDialogs registers the column editor and the ALTER preview dialogs.
func (a *App) structureDialogs() {
	ui.DialogFor(a.colEdit, func(req *columnEditRequest, panel ui.Element) {
		t := req.tab.table
		if t == nil {
			return
		}
		panel.Style(s.Width(560))
		var cur *draftColumn
		for _, d := range t.draftCols.Peek() {
			if d.id == req.id {
				d := d
				cur = &d
				break
			}
		}
		title := bridge.Tr("structure.addColumnTitle")
		initName, initType, initDef, initComment := "", "", "", ""
		initNullable, initPK, initAuto, initHasDefault := true, false, false, false
		if cur != nil {
			title = bridge.Tr("structure.editColumnTitle")
			initName = cur.col.Name
			initType = cur.col.NativeType
			if cur.col.Default != nil {
				initDef = *cur.col.Default
				initHasDefault = true
			}
			initComment = cur.col.Comment
			initNullable = cur.col.Nullable
			initPK = cur.col.IsPrimaryKey
			initAuto = cur.col.IsAutoIncrement
		}
		initBase, initParams, initUnsigned := splitColumnType(initType)
		dialect := a.uiDialect(t.connID)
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
			close := func() { a.colEdit.Set(nil) }
			save := func() {
				a.saveDraftColumn(req, name.Peek(), typ.Peek(), def.Peek(), comment.Peek(),
					nullable.Peek(), pk.Peek(), auto.Peek(), hasDefault.Peek())
			}
			ui.Column().Style(gap(10)).Children(func() {
				ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
				columnText(bridge.Tr("structure.name"), name, "")
				columnText(bridge.Tr("structure.type"), typ, "varchar(64)")
				defaultField(def, hasDefault)
				columnFlags(nullable, pk, auto, dialect, initBase, nil)
				columnText(bridge.Tr("structure.comment"), comment, "")
				ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
					ui.Button(bridge.Tr("common.cancel")).OnClick(close)
					ui.PrimaryButton(bridge.Tr("common.save")).Disabled(func() bool {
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
		close := func() { a.colEdit.Set(nil) }
		chosenBase := func() string {
			if base := byLabel[typePick.Peek()]; base != "" {
				return base
			}
			return initBase
		}
		save := func() {
			base := chosenBase()
			format := columnTypeFormat(dialect, base)
			typ := composeColumnType(base, params.Peek(),
				dialect.HasUnsigned && format.SupportsUnsigned && unsigned.Peek())
			a.saveDraftColumn(req, name.Peek(), typ, def.Peek(), comment.Peek(),
				nullable.Peek(), pk.Peek(), auto.Peek(), hasDefault.Peek())
		}
		ui.Watch(pk.Get, func(v, _ bool) {
			if v && dialect.PrimaryKeyForcesNotNull {
				nullable.Set(false)
			}
		})
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			columnText(bridge.Tr("structure.name"), name, "")
			ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(bridge.Tr("structure.type")).Style(s.Width(118), fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
				ui.Select(typePick, labels).Style(s.Grow(1), s.Height(26)).OnChange(func() {
					format := columnTypeFormat(dialect, chosenBase())
					if format.Kind == "none" {
						params.Set("")
					}
					if !format.SupportsUnsigned {
						unsigned.Set(false)
					}
				})
			})
			ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
				ui.Text(bridge.Tr("structure.params")).Style(s.Width(118), fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
				ui.TextInput(params).Placeholder(func() string {
					return typeParamPlaceholder(columnTypeFormat(dialect, chosenBase()))
				}).Style(s.Grow(1))
			})
			ui.Show(func() bool {
				return dialect.HasUnsigned && columnTypeFormat(dialect, chosenBase()).SupportsUnsigned
			}, func() {
				ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
					ui.Text("").Style(s.Width(118))
					ui.Checkbox(unsigned, bridge.Tr("structure.unsigned"))
				})
			}, func() {})
			defaultField(def, hasDefault)
			columnFlags(nullable, pk, auto, dialect, initBase, typePick.Peek)
			columnText(bridge.Tr("structure.comment"), comment, "")
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("common.save")).Disabled(func() bool {
					if strings.TrimSpace(name.Get()) == "" {
						return true
					}
					format := columnTypeFormat(dialect, chosenBase())
					return format.ParamsRequired && strings.TrimSpace(params.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.indexEdit, func(req *indexEditRequest, panel ui.Element) {
		t := req.tab.table
		if t == nil {
			return
		}
		panel.Style(s.Width(520))
		var cur *draftIndex
		for _, d := range t.draftIdx.Peek() {
			if d.id == req.id {
				d := d
				cur = &d
				break
			}
		}
		title := bridge.Tr("structure.addIndex")
		initName, initType, initCols, initComment := "", "", "", ""
		initUnique := false
		if cur != nil {
			title = bridge.Tr("structure.editIndex")
			initName, initType, initUnique = cur.idx.Name, cur.idx.Type, cur.idx.Unique
			initComment = cur.idx.Comment
			parts := make([]string, 0, len(cur.idx.Columns))
			for _, c := range cur.idx.Columns {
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
		close := func() { a.indexEdit.Set(nil) }
		save := func() {
			a.saveDraftIndex(req, name.Peek(), typ.Peek(), cols.Peek(), comment.Peek(), unique.Peek())
		}
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			columnText(bridge.Tr("structure.name"), name, "")
			columnText(bridge.Tr("structure.columnsHeader"), cols, "col_a, col_b DESC")
			columnText(bridge.Tr("structure.type"), typ, "BTREE")
			columnText(bridge.Tr("structure.comment"), comment, "")
			ui.Checkbox(unique, bridge.Tr("structure.unique"))
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("common.save")).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == "" || strings.TrimSpace(cols.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.fkEdit, func(req *fkEditRequest, panel ui.Element) {
		t := req.tab.table
		if t == nil {
			return
		}
		panel.Style(s.Width(560))
		var cur *draftFK
		for _, d := range t.draftFKs.Peek() {
			if d.id == req.id {
				d := d
				cur = &d
				break
			}
		}
		title := bridge.Tr("structure.addFK")
		initName, initCols, initRefSchema, initRefTable, initRefCols := "", "", tableNamespace(t), "", ""
		initUpdate, initDelete := "", ""
		if cur != nil {
			title = bridge.Tr("structure.editFK")
			initName, initRefTable = cur.fk.Name, cur.fk.ReferencedTable
			initRefSchema = cur.fk.ReferencedSchema
			initCols = strings.Join(cur.fk.Columns, ", ")
			initRefCols = strings.Join(cur.fk.ReferencedColumns, ", ")
			initUpdate, initDelete = cur.fk.OnUpdate, cur.fk.OnDelete
		}
		actions := []string{bridge.Tr("structure.onActionNone"), "RESTRICT", "CASCADE", "SET NULL", "NO ACTION", "SET DEFAULT"}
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
		close := func() { a.fkEdit.Set(nil) }
		save := func() {
			a.saveDraftFK(req, name.Peek(), cols.Peek(), refSchema.Peek(), refTable.Peek(),
				refCols.Peek(), actionValue(onUpdate.Peek()), actionValue(onDelete.Peek()))
		}
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			columnText(bridge.Tr("structure.name"), name, "")
			columnText(bridge.Tr("structure.columnsHeader"), cols, "col_a, col_b")
			columnText(bridge.Tr("structure.referencedSchema"), refSchema, tableNamespace(t))
			columnText(bridge.Tr("structure.referencedTable"), refTable, "other_table")
			columnText(bridge.Tr("structure.referencedColumns"), refCols, "id")
			columnSelect(bridge.Tr("structure.onUpdate"), onUpdate, actions)
			columnSelect(bridge.Tr("structure.onDelete"), onDelete, actions)
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("common.save")).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == "" || strings.TrimSpace(cols.Get()) == "" ||
						strings.TrimSpace(refTable.Get()) == "" || strings.TrimSpace(refCols.Get()) == ""
				}).OnClick(save)
			})
		})
	})

	ui.DialogFor(a.alterPreview, func(st *alterPreviewState, panel ui.Element) {
		t := st.tab.table
		if t == nil {
			return
		}
		panel.Style(s.Width(660))
		close := func() { a.alterPreview.Set(nil) }
		title := bridge.Tr("structure.planTitle")
		if st.title != "" {
			title = st.title
		}
		section := ui.NewSignal(0)
		labels := []string{
			bridge.Tr("structure.all"),
			bridge.Tr("structure.columns"),
			bridge.Tr("structure.indexes"),
			bridge.Tr("structure.foreignKeys"),
			bridge.Tr("structure.options"),
		}
		sqlText := func() string {
			if st.create {
				return statementsText(st.statements)
			}
			return statementsText(alterSectionStatements(st.plan, alterSectionKeys[section.Get()]))
		}
		sqlSig := ui.NewSignal(sqlText())
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(bridge.Tr("structure.planHint")).Style(welcomeHint)
			if !st.create {
				seg := ui.Segmented(section, labels...)
				seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
				for i := range labels {
					seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
						s.BorderWidth(1), s.BorderColor(colorSeparator)))
				}
				seg.OnChange(func() { sqlSig.Set(sqlText()) })
			}
			ui.TextArea(sqlSig).ReadOnly(true).Lines(8, 20).
				Style(ddlText, s.Width(s.Fill), s.MinHeight(160), s.MaxHeight(340))
			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return t.altering.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Button(bridge.Tr("common.copy")).OnClick(func() {
					bridge.SetClipboardText(sqlSig.Peek())
					a.toast(bridge.Tr("structure.copied"))
				})
				ui.Box().Style(s.Grow(1))
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				applyLabel := bridge.Tr("structure.apply")
				if st.create {
					applyLabel = bridge.Tr("structure.create")
				} else if section.Peek() != 0 {
					applyLabel = tr("structure.applySection", "section", labels[section.Peek()])
				}
				ui.PrimaryButton(applyLabel).Disabled(func() bool {
					return t.altering.Get() || strings.TrimSpace(sqlSig.Get()) == ""
				}).OnClick(func() {
					a.applyAlterPreview(st, alterSectionKeys[section.Peek()])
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
	ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Width(118), fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
		ui.TextInput(value).Placeholder(placeholder).Style(s.Grow(1))
	})
}

// draftColumns converts the draft for tests and diagnostics.
func draftColumns(d []draftColumn) []schemadiff.Column {
	out := make([]schemadiff.Column, 0, len(d))
	for _, c := range d {
		out = append(out, c.col)
	}
	return out
}

// columnTypeLabels flattens the driver's type catalog into select labels,
// prefixed by its localized group, and the base type each label names.
func columnTypeLabels(ui dbdriver.UIDialect) ([]string, map[string]string) {
	labels := make([]string, 0)
	byLabel := map[string]string{}
	for _, g := range ui.TypeGroups {
		prefix := trOr("structure.typeGroup."+g.Key, g.Key)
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
// empty value means DEFAULT ”, unchecked means no DEFAULT clause.
func defaultField(def *ui.Signal[string], hasDefault *ui.Signal[bool]) {
	ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(bridge.Tr("structure.default")).Style(s.Width(118), fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
		ui.Checkbox(hasDefault, bridge.Tr("structure.hasDefault"))
		ui.TextInput(def).Placeholder(bridge.Tr("structure.defaultValueHint")).
			Disabled(func() bool { return !hasDefault.Get() }).Style(s.Grow(1))
	})
}

// columnFlags is the nullable / PK / auto-increment row, following the
// driver's rules.
func columnFlags(nullable, pk, auto *ui.Signal[bool], dialect dbdriver.UIDialect, base string, pick func() string) {
	ui.Row().Style(gap(14), s.Align(s.Center)).Children(func() {
		ui.Checkbox(nullable, bridge.Tr("structure.nullable")).Disabled(func() bool {
			return pk.Get() && dialect.PrimaryKeyForcesNotNull
		})
		ui.Checkbox(pk, bridge.Tr("structure.primaryKey"))
		if dialect.AutoIncrement.Supported {
			ui.Show(func() bool {
				if pick != nil {
					return autoTypeAllowed(dialect, pickBase(pick()))
				}
				return autoTypeAllowed(dialect, base)
			}, func() {
				ui.Checkbox(auto, bridge.Tr("structure.auto"))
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
	ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(label).Style(s.Width(118), fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true))
		ui.Select(value, options).Style(s.Grow(1), s.Height(26))
	})
}

// tableNamespace is the schema/database a table lives in, for defaults.
func tableNamespace(t *tableState) string {
	if t == nil {
		return ""
	}
	if t.schema != "" {
		return t.schema
	}
	return t.db
}

// iconAction is a small row action button with an icon.
func iconAction(icon *ui.SVG, label string, rotate float32, fn func()) {
	ui.Box().Style(iconButton, s.Width(22), s.Height(22), s.Radius(4)).Role(ui.RoleButton).Focusable().
		Label(label).Tooltip(label).OnClick(fn).Children(func() {
		ui.Icon(icon).Style(s.Width(12), s.Height(12), s.Rotate(rotate))
	})
}
