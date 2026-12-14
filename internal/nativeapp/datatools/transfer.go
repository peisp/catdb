package datatools

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/locales"
)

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

func OpenTableExport(a *core.App, tab *wtab.WorkspaceTab) {
	if tab == nil || tab.Kind != wtab.TabTable || tab.Table == nil || a.Deps.Transfer == nil {
		return
	}
	if tab.Table.Browse.Peek() == nil {
		return
	}
	a.ExportReq.Set(&core.ExportRequest{Tab: tab})
}

// ExportTableMenu fills the table view's Export menu: a format starts the
// file export directly with the legacy defaults.
func ExportTableMenu(a *core.App, tab *wtab.WorkspaceTab) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if tab == nil || tab.Table == nil || a.Deps.Transfer == nil {
			return
		}
		for _, f := range exportFormats {
			f := f
			m.Item(f.label).OnClick(func() {
				path, err := bridge.SaveFileSimple(locales.ExportTitle(),
					exportTableName(tab)+"."+f.ext,
					[]bridge.SimpleFilter{{DisplayName: f.label, Pattern: "*." + f.ext}})
				if err != nil || path == "" {
					return
				}
				RunExport(a, &core.ExportRequest{Tab: tab}, f.format, f.ext, path,
					f.format == services.FormatCSV || f.format == services.FormatXLSX,
					f.format == services.FormatSQL)
			})
		}
	}
}

func exportTableName(tab *wtab.WorkspaceTab) string {
	t := tab.Table
	if t.Db != "" {
		return t.Db + "." + t.Table
	}
	return t.Table
}

func OpenQueryExport(a *core.App, tab *wtab.WorkspaceTab) {
	if tab == nil || tab.Kind != wtab.TabQuery || a.Deps.Transfer == nil {
		return
	}
	sql := tab.Buffer.String()
	if strings.TrimSpace(sql) == "" {
		return
	}
	a.ExportReq.Set(&core.ExportRequest{Tab: tab, Sql: sql})
}

// ExportQueryMenu fills the query result footer's Export menu: a format starts
// the file export directly with the legacy defaults (header for CSV/Excel, DDL
// for SQL). The statement is the editor's current SQL, as the legacy footer
// exported it.
func ExportQueryMenu(a *core.App, tab *wtab.WorkspaceTab) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if tab == nil || tab.Kind != wtab.TabQuery || a.Deps.Transfer == nil {
			return
		}
		for _, f := range exportFormats {
			f := f
			m.Item(f.label).OnClick(func() {
				sql := tab.Buffer.String()
				if strings.TrimSpace(sql) == "" {
					core.Toast(a, locales.ExportNeedsSql())
					return
				}
				path, err := bridge.SaveFileSimple(locales.ExportTitle(),
					"query-"+tab.Id+"."+f.ext,
					[]bridge.SimpleFilter{{DisplayName: f.label, Pattern: "*." + f.ext}})
				if err != nil || path == "" {
					return
				}
				RunExport(a, &core.ExportRequest{Tab: tab, Sql: sql}, f.format, f.ext, path,
					f.format == services.FormatCSV || f.format == services.FormatXLSX,
					f.format == services.FormatSQL)
			})
		}
	}
}

// ExportDialogs are the table / query export and table import dialogs.
func ExportDialogs(a *core.App) {
	ui.DialogFor(a.ExportReq, func(req *core.ExportRequest, panel ui.Element) {
		panel.Style(s.Width(440))
		format := ui.NewSignal(0)
		header := ui.NewSignal(true)
		ddl := ui.NewSignal(true)

		name := "query"
		if req.Sql == "" && req.Tab.Table != nil {
			t := req.Tab.Table
			name = t.Table
			if t.Db != "" {
				name = t.Db + "." + t.Table
			}
		}
		close := func() { a.ExportReq.Set(nil) }
		run := func() {
			idx := format.Peek()
			if idx < 0 || idx >= len(exportFormats) {
				return
			}
			f := exportFormats[idx]
			path, err := bridge.SaveFileSimple(locales.ExportTitle(), name+"."+f.ext,
				[]bridge.SimpleFilter{{DisplayName: f.label, Pattern: "*." + f.ext}})
			if err != nil || path == "" {
				return
			}
			a.ExportReq.Set(nil)
			RunExport(a, req, f.format, f.ext, path, header.Peek(), ddl.Peek())
		}

		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.ExportTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(func() string {
				if req.Sql != "" {
					return locales.ExportQueryHint()
				}
				return locales.ExportTableHint(name)
			}).Style(widgets.WelcomeHint)

			ui.Text(locales.ExportFormat()).Style(widgets.FieldTypeStyle)
			ui.Tabs(format, "CSV", "Excel", "JSON", "SQL").Style(widgets.TabRow)

			ui.Show(func() bool { return format.Get() == 0 || format.Get() == 1 }, func() {
				ui.Checkbox(header, locales.ExportIncludeHeader())
			}, func() {})
			ui.Show(func() bool { return format.Get() == 3 }, func() {
				ui.Checkbox(ddl, locales.ExportIncludeDDL())
			}, func() {})

			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.ExportButton()).OnClick(run)
			})
		})
	})

	ui.DialogFor(a.ImportReq, func(tab *wtab.WorkspaceTab, panel ui.Element) {
		t := tab.Table
		if t == nil {
			return
		}
		panel.Style(s.Width(500))
		format := ui.NewSignal(0) // index into importFormats
		path := ui.NewSignal("")
		header := ui.NewSignal(true)
		busy := ui.NewSignal(false)
		close := func() { a.ImportReq.Set(nil) }

		pick := func() {
			idx := format.Peek()
			if idx < 0 || idx >= len(importFormats) {
				idx = 0
			}
			f := importFormats[idx]
			p, err := bridge.OpenFileSimple(locales.ImportChoose(),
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
			RunImport(a, tab, importFormats[idx].format, path.Peek(), header.Peek(), func(err error) {
				busy.Set(false)
				if err != nil {
					return // the toast keeps the dialog open
				}
				close()
			})
		}

		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.ImportTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold), s.TextColor(widgets.ColorTextPrimary))
			ui.Text(func() string {
				table := core.TableTitle(t.Db, t.Schema, t.Table)
				switch format.Get() {
				case 1:
					return locales.ImportSqlHint(t.Db)
				case 2:
					return locales.ImportExcelHint(table)
				case 3:
					return locales.ImportJsonHint(table)
				default:
					return locales.ImportCsvHint(table)
				}
			}).Style(widgets.WelcomeHint)

			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Tabs(format, "CSV", "SQL", "Excel", "JSON").Style(widgets.TabRow)
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return format.Get() == 0 || format.Get() == 2 }, func() {
					ui.Checkbox(header, locales.ImportHasHeader())
				}, func() {})
			})

			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					if p := path.Get(); p != "" {
						return p
					}
					return locales.ImportNoFile()
				}).Style(widgets.Fs(12), s.TextColor(func() s.Color {
					if path.Get() == "" {
						return widgets.ColorTextTertiary
					}
					return widgets.ColorTextPrimary
				}), s.NoWrap(true), s.MaxLines(1), s.Grow(1))
				ui.Button(locales.ImportChoose()).OnClick(pick)
			})

			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return busy.Get() }, func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
				}, func() {})
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.ImportButton()).Disabled(func() bool {
					return busy.Get() || strings.TrimSpace(path.Get()) == ""
				}).OnClick(run)
			})
		})
	})
}

func RunExport(a *core.App, req *core.ExportRequest, format services.TransferFormat, ext, path string, header, ddl bool) {
	t := req.Tab.Table
	opts := services.ExportOptions{
		Format:        format,
		Path:          path,
		BatchSize:     1000,
		IncludeHeader: header,
		IncludeDDL:    ddl,
	}
	if req.Sql != "" {
		opts.DB = req.Tab.Db
	} else if t != nil {
		opts.DB, opts.TableName = t.Db, t.Table
	}
	connID := req.Tab.ConnID
	sqlText := req.Sql
	db, schema, table := "", "", ""
	if t != nil {
		db, schema, table = t.Db, t.Schema, t.Table
	}
	transfer := a.Deps.Transfer
	go func() {
		var res services.ExportResult
		var err error
		if sqlText != "" {
			res, err = transfer.ExportQuery(context.Background(), connID, sqlText, opts)
		} else {
			res, err = transfer.ExportTable(context.Background(), connID, db, schema, table, opts)
		}
		core.Post(a, func() {
			if err != nil {
				core.ToastError(a, locales.ExportFailed(err.Error()))
				return
			}
			core.Toast(a, locales.ExportDone(strconv.FormatInt(res.RowsTotal, 10), path))
		})
	}()
}

func RunImport(a *core.App, tab *wtab.WorkspaceTab, format services.ImportFormat, path string, hasHeader bool, done func(error)) {
	t := tab.Table
	opts := services.ImportOptions{
		Format:    format,
		Path:      path,
		DB:        t.Db,
		Schema:    t.Schema,
		Table:     t.Table,
		HasHeader: hasHeader,
		BatchSize: 500,
	}
	if format == services.ImportSQL {
		opts.Table = ""
		opts.HasHeader = false
	} else if !hasHeader && format != services.ImportJSON {
		if br := t.Browse.Peek(); br != nil {
			for _, c := range br.Columns {
				opts.Columns = append(opts.Columns, c.Name)
			}
		}
	}
	connID := t.ConnID
	transfer := a.Deps.Transfer
	go func() {
		res, err := transfer.ImportFile(context.Background(), connID, opts)
		core.Post(a, func() {
			if err != nil {
				core.ToastError(a, locales.ImportFailed(err.Error()))
				done(err)
				return
			}
			core.Toast(a, fmt.Sprintf("%s / %s", locales.ImportDone(strconv.FormatInt(res.RowsAffected, 10)),
				locales.ImportStatements(strconv.FormatInt(res.StatementsRun, 10))))
			a.Actions.LoadTableData(t)
			done(nil)
		})
	}()
}
