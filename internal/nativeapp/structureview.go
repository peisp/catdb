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
				{Title: "", ID: "actions", Width: 62},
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
					rowActions(func() { a.openColumnEditor(t, d.id) }, func() { a.deleteDraftColumn(t, d.id) },
						bridge.Tr("structure.editColumn"), bridge.Tr("structure.deleteColumn"))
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
		panel.Style(s.Width(520))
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
		initNullable, initPK, initAuto := true, false, false
		if cur != nil {
			title = bridge.Tr("structure.editColumnTitle")
			initName = cur.col.Name
			initType = cur.col.NativeType
			if cur.col.Default != nil {
				initDef = *cur.col.Default
			}
			initComment = cur.col.Comment
			initNullable = cur.col.Nullable
			initPK = cur.col.IsPrimaryKey
			initAuto = cur.col.IsAutoIncrement
		}
		name := ui.NewSignal(initName)
		typ := ui.NewSignal(initType)
		def := ui.NewSignal(initDef)
		comment := ui.NewSignal(initComment)
		nullable := ui.NewSignal(initNullable)
		pk := ui.NewSignal(initPK)
		auto := ui.NewSignal(initAuto)
		close := func() { a.colEdit.Set(nil) }
		save := func() {
			a.saveDraftColumn(req, name.Peek(), typ.Peek(), def.Peek(), comment.Peek(),
				nullable.Peek(), pk.Peek(), auto.Peek())
		}
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			columnText(bridge.Tr("structure.name"), name, "")
			columnText(bridge.Tr("structure.type"), typ, "varchar(64)")
			columnText(bridge.Tr("structure.default"), def, bridge.Tr("structure.defaultNone"))
			ui.Row().Style(gap(14), s.Align(s.Center)).Children(func() {
				ui.Checkbox(nullable, bridge.Tr("structure.nullable"))
				ui.Checkbox(pk, bridge.Tr("structure.primaryKey"))
				ui.Checkbox(auto, bridge.Tr("structure.auto"))
			})
			columnText(bridge.Tr("structure.comment"), comment, "")
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("common.save")).Disabled(func() bool {
					return strings.TrimSpace(name.Get()) == "" || strings.TrimSpace(typ.Get()) == ""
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
		initName, initCols, initRefTable, initRefCols, initUpdate, initDelete := "", "", "", "", "", ""
		if cur != nil {
			title = bridge.Tr("structure.editFK")
			initName, initRefTable = cur.fk.Name, cur.fk.ReferencedTable
			initCols = strings.Join(cur.fk.Columns, ", ")
			initRefCols = strings.Join(cur.fk.ReferencedColumns, ", ")
			initUpdate, initDelete = cur.fk.OnUpdate, cur.fk.OnDelete
		}
		name := ui.NewSignal(initName)
		cols := ui.NewSignal(initCols)
		refTable := ui.NewSignal(initRefTable)
		refCols := ui.NewSignal(initRefCols)
		onUpdate := ui.NewSignal(initUpdate)
		onDelete := ui.NewSignal(initDelete)
		close := func() { a.fkEdit.Set(nil) }
		save := func() {
			a.saveDraftFK(req, name.Peek(), cols.Peek(), refTable.Peek(), refCols.Peek(), onUpdate.Peek(), onDelete.Peek())
		}
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			columnText(bridge.Tr("structure.name"), name, "")
			columnText(bridge.Tr("structure.columnsHeader"), cols, "col_a, col_b")
			columnText(bridge.Tr("structure.referencedTable"), refTable, "other_table")
			columnText(bridge.Tr("structure.referencedColumns"), refCols, "id")
			ui.Row().Style(gap(10), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Grow(1)).Children(func() {
					columnText(bridge.Tr("structure.onUpdate"), onUpdate, "CASCADE")
				})
				ui.Box().Style(s.Grow(1)).Children(func() {
					columnText(bridge.Tr("structure.onDelete"), onDelete, "SET NULL")
				})
			})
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
		panel.Style(s.Width(640))
		parts := make([]string, 0, len(st.statements))
		for _, stmt := range st.statements {
			parts = append(parts, strings.TrimSuffix(strings.TrimSpace(stmt), ";"))
		}
		sqlText := strings.Join(parts, ";\n\n") + ";"
		sig := ui.NewSignal(sqlText)
		close := func() { a.alterPreview.Set(nil) }
		ui.Column().Style(gap(10)).Children(func() {
			title := bridge.Tr("structure.planTitle")
			if st.title != "" {
				title = st.title
			}
			ui.Text(title).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(bridge.Tr("structure.planHint")).Style(welcomeHint)
			ui.TextArea(sig).ReadOnly(true).Lines(8, 20).
				Style(ddlText, s.Width(s.Fill), s.MinHeight(160), s.MaxHeight(340))
			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return t.altering.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Box().Style(s.Grow(1))
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				applyLabel := bridge.Tr("structure.apply")
				if st.create {
					applyLabel = bridge.Tr("structure.create")
				}
				ui.PrimaryButton(applyLabel).Disabled(func() bool {
					return t.altering.Get()
				}).OnClick(func() { a.applyAlterPreview(st) })
			})
		})
	})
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
