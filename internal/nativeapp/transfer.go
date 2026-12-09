package nativeapp

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/services"
)

// exportRequest is one export: a table tab, or a query tab's SQL.
type exportRequest struct {
	tab *workspaceTab
	sql string
}

var importFormats = []struct {
	label  string
	ext    string
	format services.ImportFormat
}{
	{"CSV", "csv", services.ImportCSV},
	{"SQL", "sql", services.ImportSQL},
	{"Excel", "xlsx", services.ImportXLSX},
	{"JSON", "json", services.ImportJSON},
}

var exportFormats = []struct {
	label  string
	format services.TransferFormat
	ext    string
}{
	{"CSV", services.FormatCSV, "csv"},
	{"Excel", services.FormatXLSX, "xlsx"},
	{"JSON", services.FormatJSON, "json"},
	{"SQL", services.FormatSQL, "sql"},
}

func (a *App) openTableExport(tab *workspaceTab) {
	if tab == nil || tab.kind != tabTable || tab.table == nil || a.deps.Transfer == nil {
		return
	}
	if tab.table.browse.Peek() == nil {
		return
	}
	a.exportReq.Set(&exportRequest{tab: tab})
}

func (a *App) openQueryExport(tab *workspaceTab) {
	if tab == nil || tab.kind != tabQuery || a.deps.Transfer == nil {
		return
	}
	sql := tab.buffer.String()
	if strings.TrimSpace(sql) == "" {
		return
	}
	a.exportReq.Set(&exportRequest{tab: tab, sql: sql})
}

// exportDialogs are the table / query export and table import dialogs.
func (a *App) exportDialogs() {
	ui.DialogFor(a.exportReq, func(req *exportRequest, panel ui.Element) {
		panel.Style(s.Width(440))
		format := ui.NewSignal(0)
		header := ui.NewSignal(true)
		ddl := ui.NewSignal(true)

		name := "query"
		if req.sql == "" && req.tab.table != nil {
			t := req.tab.table
			name = t.table
			if t.db != "" {
				name = t.db + "." + t.table
			}
		}
		close := func() { a.exportReq.Set(nil) }
		run := func() {
			idx := format.Peek()
			if idx < 0 || idx >= len(exportFormats) {
				return
			}
			f := exportFormats[idx]
			path, err := bridge.SaveFileSimple(bridge.Tr("export.title"), name+"."+f.ext,
				[]bridge.SimpleFilter{{DisplayName: f.label, Pattern: "*." + f.ext}})
			if err != nil || path == "" {
				return
			}
			a.exportReq.Set(nil)
			a.runExport(req, f.format, f.ext, path, header.Peek(), ddl.Peek())
		}

		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(bridge.Tr("export.title")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(func() string {
				if req.sql != "" {
					return bridge.Tr("export.queryHint")
				}
				return tr("export.tableHint", "name", name)
			}).Style(welcomeHint)

			ui.Text(bridge.Tr("export.format")).Style(fieldTypeStyle)
			seg := ui.Segmented(format, "CSV", "Excel", "JSON", "SQL")
			seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
			for i := 0; i < len(exportFormats); i++ {
				seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
					s.BorderWidth(1), s.BorderColor(colorSeparator)))
			}

			ui.Show(func() bool { return format.Get() == 0 || format.Get() == 1 }, func() {
				ui.Checkbox(header, bridge.Tr("export.includeHeader"))
			}, func() {})
			ui.Show(func() bool { return format.Get() == 3 }, func() {
				ui.Checkbox(ddl, bridge.Tr("export.includeDDL"))
			}, func() {})

			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("export.button")).OnClick(run)
			})
		})
	})

	ui.DialogFor(a.importReq, func(tab *workspaceTab, panel ui.Element) {
		t := tab.table
		if t == nil {
			return
		}
		panel.Style(s.Width(500))
		format := ui.NewSignal(0) // index into importFormats
		path := ui.NewSignal("")
		header := ui.NewSignal(true)
		busy := ui.NewSignal(false)
		close := func() { a.importReq.Set(nil) }

		pick := func() {
			idx := format.Peek()
			if idx < 0 || idx >= len(importFormats) {
				idx = 0
			}
			f := importFormats[idx]
			p, err := bridge.OpenFileSimple(bridge.Tr("import.choose"),
				[]bridge.SimpleFilter{{DisplayName: f.label, Pattern: "*." + f.ext}})
			if err == nil && p != "" {
				path.Set(p)
				lower := strings.ToLower(p)
				switch {
				case strings.HasSuffix(lower, ".sql"):
					format.Set(1)
				case strings.HasSuffix(lower, ".xlsx"), strings.HasSuffix(lower, ".xls"):
					format.Set(2)
				case strings.HasSuffix(lower, ".json"):
					format.Set(3)
				default:
					format.Set(0)
				}
			}
		}
		run := func() {
			if busy.Peek() || strings.TrimSpace(path.Peek()) == "" {
				return
			}
			busy.Set(true)
			idx := format.Peek()
			if idx < 0 || idx >= len(importFormats) {
				return
			}
			a.runImport(tab, importFormats[idx].format, path.Peek(), header.Peek(), func(err error) {
				busy.Set(false)
				if err != nil {
					return // the toast keeps the dialog open
				}
				close()
			})
		}

		ui.Column().Style(s.Gap(12)).Children(func() {
			ui.Text(bridge.Tr("import.title")).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(func() string {
				table := tableTitle(t.db, t.schema, t.table)
				switch format.Get() {
				case 1:
					return tr("import.sqlHint", "db", t.db)
				case 2:
					return tr("import.excelHint", "table", table)
				case 3:
					return tr("import.jsonHint", "table", table)
				default:
					return tr("import.csvHint", "table", table)
				}
			}).Style(welcomeHint)

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				seg := ui.Segmented(format, "CSV", "SQL", "Excel", "JSON")
				seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
				for i := 0; i < len(importFormats); i++ {
					seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
						s.BorderWidth(1), s.BorderColor(colorSeparator)))
				}
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return format.Get() == 0 || format.Get() == 2 }, func() {
					ui.Checkbox(header, bridge.Tr("import.hasHeader"))
				}, func() {})
			})

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if p := path.Get(); p != "" {
						return p
					}
					return bridge.Tr("import.noFile")
				}).Style(s.FontSize(12), s.TextColor(func() s.Color {
					if path.Get() == "" {
						return colorTextTertiary
					}
					return colorTextPrimary
				}), s.NoWrap(true), s.MaxLines(1), s.Grow(1))
				ui.Button(bridge.Tr("import.choose")).OnClick(pick)
			})

			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return busy.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Box().Style(s.Grow(1))
				ui.Button(bridge.Tr("common.cancel")).OnClick(close)
				ui.PrimaryButton(bridge.Tr("import.button")).Disabled(func() bool {
					return busy.Get() || strings.TrimSpace(path.Get()) == ""
				}).OnClick(run)
			})
		})
	})
}

func (a *App) runExport(req *exportRequest, format services.TransferFormat, ext, path string, header, ddl bool) {
	t := req.tab.table
	opts := services.ExportOptions{
		Format:        format,
		Path:          path,
		BatchSize:     1000,
		IncludeHeader: header,
		IncludeDDL:    ddl,
	}
	if req.sql != "" {
		opts.DB = req.tab.db
	} else if t != nil {
		opts.DB, opts.TableName = t.db, t.table
	}
	connID := req.tab.connID
	sqlText := req.sql
	db, schema, table := "", "", ""
	if t != nil {
		db, schema, table = t.db, t.schema, t.table
	}
	transfer := a.deps.Transfer
	go func() {
		var res services.ExportResult
		var err error
		if sqlText != "" {
			res, err = transfer.ExportQuery(context.Background(), connID, sqlText, opts)
		} else {
			res, err = transfer.ExportTable(context.Background(), connID, db, schema, table, opts)
		}
		a.post(func() {
			if err != nil {
				a.toast(tr("export.failed", "error", err.Error()))
				return
			}
			a.toast(tr("export.done", "n", strconv.FormatInt(res.RowsTotal, 10), "path", path))
		})
	}()
}

func (a *App) runImport(tab *workspaceTab, format services.ImportFormat, path string, hasHeader bool, done func(error)) {
	t := tab.table
	opts := services.ImportOptions{
		Format:    format,
		Path:      path,
		DB:        t.db,
		Schema:    t.schema,
		Table:     t.table,
		HasHeader: hasHeader,
		BatchSize: 500,
	}
	if format == services.ImportSQL {
		opts.Table = ""
		opts.HasHeader = false
	} else if !hasHeader && format != services.ImportJSON {
		if br := t.browse.Peek(); br != nil {
			for _, c := range br.Columns {
				opts.Columns = append(opts.Columns, c.Name)
			}
		}
	}
	connID := t.connID
	transfer := a.deps.Transfer
	go func() {
		res, err := transfer.ImportFile(context.Background(), connID, opts)
		a.post(func() {
			if err != nil {
				a.toast(tr("import.failed", "error", err.Error()))
				done(err)
				return
			}
			a.toast(fmt.Sprintf("%s / %s", tr("import.done", "n", strconv.FormatInt(res.RowsAffected, 10)),
				tr("import.statements", "s", strconv.FormatInt(res.StatementsRun, 10))))
			a.loadTableData(t)
			done(nil)
		})
	}()
}
