package nativeapp

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/services"
	"catdb/internal/storage"
)

const (
	toolTransfer = iota
	toolStructureSync
	toolDataSync
)

// dataToolRequest opens the data tools dialog: transfer, structure sync or
// data sync, prefilled from the active table tab when there is one.
type dataToolRequest struct {
	mode         int
	sourceConnID string
	sourceDB     string
	sourceSchema string
	table        string
}

type transferRow struct {
	name string
	rows int64
	err  string
}

// dataToolState is the dialog's live state. It lives as long as the dialog.
type dataToolState struct {
	app   *App
	req   *dataToolRequest
	conns []storage.ConnectionProfile
	names []string

	mode int

	srcName, tgtName *ui.Signal[string]
	srcDB, tgtDB     *ui.Signal[string]
	srcDBs, tgtDBs   *ui.Signal[[]string]
	tables           *ui.Signal[string]
	tablePick        *ui.Signal[bool]
	tableOpts        *ui.Signal[[]string]
	tableChecks      map[string]*ui.Signal[bool]
	tableSearch      *ui.Signal[string]
	tableLoading     *ui.Signal[bool]
	tableErr         *ui.Signal[string]
	createTable      *ui.Signal[bool]
	overwrite        *ui.Signal[bool]
	allowDelete      *ui.Signal[bool]
	destructive      *ui.Signal[bool]

	busy   *ui.Signal[bool]
	status *ui.Signal[string]
	cancel context.CancelFunc
	unsubs []func()

	transferRows *ui.Signal[[]transferRow]
	objects      *ui.Signal[[]services.SchemaObjectDiff]
	diffs        *ui.Signal[[]services.DataTableDiff]
	objChecks    map[string]*ui.Signal[bool]
	diffChecks   map[string]*ui.Signal[bool]
	preview      *ui.Signal[string]
}

func (a *App) dataToolDialogs() {
	ui.DialogFor(a.dataTool, func(req *dataToolRequest, panel ui.Element) {
		st := newDataToolState(a, req)
		st.subscribe()
		ui.OnCleanup(st.unsubscribe)
		panel.Style(s.Width(780), s.MaxHeight(720))
		st.view(panel)
	})
}

func connNames(conns []storage.ConnectionProfile) []string {
	names := make([]string, 0, len(conns))
	for _, c := range conns {
		name := c.Name
		if name == "" {
			name = c.ID
		}
		label := name
		if c.Driver != "" {
			label += " · " + c.Driver
		}
		names = append(names, label)
	}
	return names
}

func newDataToolState(a *App, req *dataToolRequest) *dataToolState {
	conns := a.m.conns.Peek()
	names := connNames(conns)
	pick := func(id string) string {
		for i, c := range conns {
			if c.ID == id {
				return names[i]
			}
		}
		if len(names) > 0 {
			return names[0]
		}
		return ""
	}
	src := pick(req.sourceConnID)
	tgt := src
	tables := ""
	if req.mode == toolTransfer {
		tables = req.table
	}
	st := &dataToolState{
		app: a, req: req, conns: conns, names: names, mode: req.mode,
		srcName:      ui.NewSignal(src),
		tgtName:      ui.NewSignal(tgt),
		srcDB:        ui.NewSignal(req.sourceDB),
		tgtDB:        ui.NewSignal(req.sourceDB),
		tables:       ui.NewSignal(tables),
		srcDBs:       ui.NewSignalFunc[[]string](nil, equalSlices[string]),
		tgtDBs:       ui.NewSignalFunc[[]string](nil, equalSlices[string]),
		tablePick:    ui.NewSignal(false),
		tableOpts:    ui.NewSignalFunc[[]string](nil, equalSlices[string]),
		tableSearch:  ui.NewSignal(""),
		tableLoading: ui.NewSignal(false),
		tableErr:     ui.NewSignal(""),
		createTable:  ui.NewSignal(true),
		overwrite:    ui.NewSignal(false),
		allowDelete:  ui.NewSignal(false),
		destructive:  ui.NewSignal(false),
		busy:         ui.NewSignal(false),
		status:       ui.NewSignal(""),
		transferRows: ui.NewSignalFunc[[]transferRow](nil, func(a, b []transferRow) bool {
			return reflect.DeepEqual(a, b)
		}),
		objects: ui.NewSignalFunc[[]services.SchemaObjectDiff](nil, func(a, b []services.SchemaObjectDiff) bool {
			return reflect.DeepEqual(a, b)
		}),
		diffs: ui.NewSignalFunc[[]services.DataTableDiff](nil, func(a, b []services.DataTableDiff) bool {
			return reflect.DeepEqual(a, b)
		}),
		preview: ui.NewSignal(""),
	}
	return st
}

func (st *dataToolState) view(panel ui.Element) {
	ui.Column().Style(gap(12)).Children(func() {
		ui.Text(bridge.Tr("tools.title")).Style(fs(16), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
		if len(st.conns) == 0 {
			ui.Text(bridge.Tr("tools.noConn")).Style(welcomeHint)
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.close")).Disabled(func() bool { return st.busy.Get() }).
					OnClick(func() { st.app.dataTool.Set(nil) })
				ui.Show(func() bool { return st.busy.Get() }, func() {
					ui.Button(bridge.Tr("common.cancel")).OnClick(st.stop)
				}, func() {})
			})
			return
		}

		mode := ui.NewSignal(st.mode)
		seg := ui.Segmented(mode, bridge.Tr("tools.transfer"), bridge.Tr("tools.structSync"), bridge.Tr("tools.dataSync"))
		seg.Style(s.Background(colorHoverFill), s.BorderColor(colorSeparator))
		for i := 0; i < 3; i++ {
			seg.Choice(i).Style(s.Checked(s.Background(colorContent), s.TextColor(colorTextPrimary),
				s.BorderWidth(1), s.BorderColor(colorSeparator)))
		}
		seg.OnChange(func() {
			st.mode = mode.Peek()
			st.resetResults()
		})

		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(bridge.Tr("tools.source")).Style(toolLabel)
			ui.Select(st.srcName, st.names).Style(s.Width(230))
			ui.Text(bridge.Tr("tools.database")).Style(toolLabel)
			ui.Combobox(st.srcDB, func() []string { return st.srcDBs.Get() }).
				Placeholder(bridge.Tr("tools.database")).Style(s.Grow(1))
		})
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(bridge.Tr("tools.target")).Style(toolLabel)
			ui.Select(st.tgtName, st.names).Style(s.Width(230))
			ui.Text(bridge.Tr("tools.database")).Style(toolLabel)
			ui.Combobox(st.tgtDB, func() []string { return st.tgtDBs.Get() }).
				Placeholder(bridge.Tr("tools.database")).Style(s.Grow(1))
		})
		ui.Show(func() bool { return st.sameEndpoint() }, func() {
			ui.Text(bridge.Tr("tools.sameSourceTarget")).Style(fs(11), s.TextColor(colorDanger), s.LineHeight(1.35))
		}, func() {})
		ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(bridge.Tr("tools.tables")).Style(toolLabel)
			ui.TextInput(st.tables).Placeholder(func() string {
				if mode.Get() == toolTransfer {
					return bridge.Tr("tools.tablesHintTransfer")
				}
				return bridge.Tr("tools.tablesHint")
			}).Style(s.Grow(1))
			ui.Button(bridge.Tr("tools.chooseTables")).Style(s.Height(24), fs(11)).
				OnClick(st.openTablePicker)
		})

		ui.Show(func() bool { return mode.Get() == toolTransfer }, func() {
			ui.Row().Style(gap(14), s.Align(s.Center)).Children(func() {
				ui.Checkbox(st.createTable, bridge.Tr("tools.createTable"))
				ui.Checkbox(st.overwrite, bridge.Tr("tools.overwrite"))
			})
		}, func() {})
		ui.Show(func() bool { return mode.Get() == toolStructureSync }, func() {
			ui.Checkbox(st.destructive, bridge.Tr("tools.includeDestructive"))
		}, func() {})
		ui.Show(func() bool { return mode.Get() == toolDataSync }, func() {
			ui.Checkbox(st.allowDelete, bridge.Tr("tools.allowDelete"))
		}, func() {})

		ui.Row().Style(gap(8), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			ui.Show(func() bool { return st.busy.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
			}, func() {})
			ui.Button(bridge.Tr("common.close")).OnClick(func() { st.app.dataTool.Set(nil) })
			ui.Show(func() bool { return mode.Get() == toolTransfer }, func() {
				ui.PrimaryButton(bridge.Tr("tools.start")).Disabled(func() bool {
					return st.busy.Get() || st.sameEndpoint()
				}).OnClick(st.runTransfer)
			}, func() {})
			ui.Show(func() bool { return mode.Get() != toolTransfer }, func() {
				ui.Button(bridge.Tr("tools.compare")).Disabled(func() bool {
					return st.busy.Get() || st.sameEndpoint()
				}).OnClick(func() { st.compare(mode.Peek()) })
				ui.PrimaryButton(bridge.Tr("tools.apply")).Disabled(func() bool {
					return st.busy.Get() || st.sameEndpoint() || !st.hasResults(mode.Peek())
				}).OnClick(func() { st.apply(mode.Peek()) })
			}, func() {})
		})

		ui.Text(func() string { return st.status.Get() }).Style(welcomeHint)

		ui.Show(func() bool {
			return (mode.Get() == toolStructureSync && len(st.objects.Get()) > 0) ||
				(mode.Get() == toolDataSync && len(st.diffs.Get()) > 0)
		}, func() {
			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(func() string {
					selected, total := st.checkedCount(mode.Get())
					return tr("tools.selectedOf", "n", strconv.Itoa(selected), "total", strconv.Itoa(total))
				}).Style(toolLabel, s.Width(s.Auto))
				ui.Box().Style(s.Grow(1))
				ui.Button(bridge.Tr("objectTree.selectAll")).Style(s.Height(20), fs(10)).
					OnClick(func() {
						if mode.Get() == toolStructureSync {
							st.selectObjects(true)
						} else {
							st.selectDiffs(true)
						}
					})
				ui.Button(bridge.Tr("objectTree.selectNone")).Style(s.Height(20), fs(10)).
					OnClick(func() {
						if mode.Get() == toolStructureSync {
							st.selectObjects(false)
						} else {
							st.selectDiffs(false)
						}
					})
			})
		}, func() {})

		ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
			ui.Column().Style(gap(8)).Children(func() {
				ui.Show(func() bool {
					return mode.Get() == toolTransfer && len(st.transferRows.Get()) > 0
				}, func() {
					ui.Table(st.transferRows, func(r transferRow) string { return r.name }, []ui.TableColumn{
						{Title: bridge.Tr("tools.name"), ID: "name", Width: 220, MinWidth: 100},
						{Title: bridge.Tr("tools.rows"), ID: "rows", Width: 100, Align: s.End},
						{Title: bridge.Tr("tools.error"), ID: "error", Width: 300, MinWidth: 120},
					}, func(r transferRow, col int) {
						switch col {
						case 0:
							ui.Text(r.name).Style(gridCell)
						case 1:
							ui.Text(strconv.FormatInt(r.rows, 10)).Style(gridCell)
						case 2:
							ui.Text(r.err).Style(gridCell, s.TextColor(colorDanger))
						}
					}).RowHeight(22)
				}, func() {})
				ui.Show(func() bool {
					return mode.Get() == toolStructureSync && len(st.objects.Get()) > 0
				}, func() {
					ui.Table(st.objects, func(o services.SchemaObjectDiff) string { return o.Kind + ":" + o.Name },
						[]ui.TableColumn{
							{Title: "", ID: "sel", Width: 32},
							{Title: bridge.Tr("tools.name"), ID: "name", Width: 220, MinWidth: 100},
							{Title: bridge.Tr("tools.kind"), ID: "kind", Width: 80},
							{Title: bridge.Tr("tools.status"), ID: "status", Width: 80},
							{Title: bridge.Tr("tools.destructive"), ID: "destructive", Width: 100},
							{Title: bridge.Tr("tools.statements"), ID: "statements", Width: 80, Align: s.End},
							{Title: bridge.Tr("tools.error"), ID: "error", Width: 220, MinWidth: 80},
						}, func(o services.SchemaObjectDiff, col int) {
							switch col {
							case 0:
								if sig := st.objChecks[objectKey(o)]; sig != nil {
									ui.Checkbox(sig, "")
								}
							case 1:
								ui.Text(o.Name).Style(gridCell)
							case 2:
								ui.Text(o.Kind).Style(gridCell)
							case 3:
								ui.Text(o.Status).Style(gridCell)
							case 4:
								ui.Text(yesNo(o.Destructive)).Style(gridCell)
							case 5:
								ui.Text(strconv.Itoa(len(o.Statements))).Style(gridCell)
							case 6:
								ui.Text(o.Error).Style(gridCell, s.TextColor(colorDanger))
							}
						}).RowHeight(22)
					ui.Text(bridge.Tr("tools.sqlPreview")).Style(settingsTitle)
					ui.TextArea(st.preview).ReadOnly(true).Lines(4, 12).
						Style(ddlText, s.Width(s.Fill), s.MinHeight(100), s.MaxHeight(200))
				}, func() {})
				ui.Show(func() bool {
					return mode.Get() == toolDataSync && len(st.diffs.Get()) > 0
				}, func() {
					ui.Table(st.diffs, func(d services.DataTableDiff) string { return d.Table }, []ui.TableColumn{
						{Title: "", ID: "sel", Width: 32},
						{Title: bridge.Tr("tools.name"), ID: "name", Width: 200, MinWidth: 100},
						{Title: bridge.Tr("tools.inserts"), ID: "ins", Width: 70, Align: s.End},
						{Title: bridge.Tr("tools.updates"), ID: "upd", Width: 70, Align: s.End},
						{Title: bridge.Tr("tools.deletes"), ID: "del", Width: 70, Align: s.End},
						{Title: bridge.Tr("tools.skipped"), ID: "skipped", Width: 130},
						{Title: bridge.Tr("tools.error"), ID: "error", Width: 220, MinWidth: 80},
					}, func(d services.DataTableDiff, col int) {
						switch col {
						case 0:
							if sig := st.diffChecks[d.Table]; sig != nil {
								ui.Checkbox(sig, "")
							}
						case 1:
							ui.Text(d.Table).Style(gridCell)
						case 2:
							ui.Text(strconv.FormatInt(d.Inserts, 10)).Style(gridCell)
						case 3:
							ui.Text(strconv.FormatInt(d.Updates, 10)).Style(gridCell)
						case 4:
							ui.Text(strconv.FormatInt(d.Deletes, 10)).Style(gridCell)
						case 5:
							ui.Text(d.Skipped).Style(gridCell)
						case 6:
							ui.Text(d.Error).Style(gridCell, s.TextColor(colorDanger))
						}
					}).RowHeight(22)
				}, func() {})
			})
		})
	})
	ui.Watch(st.srcName.Get, func(_, _ string) { st.loadDatabases(st.srcDBs, st.srcName.Peek()) })
	ui.Watch(st.tgtName.Get, func(_, _ string) { st.loadDatabases(st.tgtDBs, st.tgtName.Peek()) })
	st.loadDatabases(st.srcDBs, st.srcName.Peek())
	st.loadDatabases(st.tgtDBs, st.tgtName.Peek())
	st.tableDialog()
}

// loadDatabases fills a database combo for the chosen connection.
func (st *dataToolState) loadDatabases(into *ui.Signal[[]string], connName string) {
	connID := st.connID(connName)
	if connID == "" || st.app.deps.Metadata == nil {
		into.Set(nil)
		return
	}
	meta := st.app.deps.Metadata
	go func() {
		dbs, err := meta.ListDatabases(context.Background(), connID)
		if err != nil {
			return
		}
		st.app.post(func() { into.Set(dbs) })
	}()
}

// openTablePicker shows the source database's tables so the user can tick the
// ones the tool works on.
func (st *dataToolState) openTablePicker() {
	if st.busy.Peek() {
		return
	}
	st.tableSearch.Set("")
	st.tablePick.Set(true)
	st.loadTableChoices()
}

func (st *dataToolState) loadTableChoices() {
	connID, db := st.connID(st.srcName.Peek()), strings.TrimSpace(st.srcDB.Peek())
	if connID == "" || db == "" || st.app.deps.Metadata == nil {
		st.tableErr.Set(bridge.Tr("tools.needDB"))
		return
	}
	chosen := map[string]bool{}
	for _, name := range st.tableNames("") {
		chosen[name] = true
	}
	st.tableLoading.Set(true)
	st.tableErr.Set("")
	meta := st.app.deps.Metadata
	go func() {
		tables, err := meta.ListTables(context.Background(), connID, db, "")
		st.app.post(func() {
			st.tableLoading.Set(false)
			if err != nil {
				st.tableErr.Set(err.Error())
				return
			}
			names := make([]string, 0, len(tables))
			st.tableChecks = map[string]*ui.Signal[bool]{}
			for _, t := range tables {
				names = append(names, t.Name)
				st.tableChecks[t.Name] = ui.NewSignal(chosen[t.Name])
			}
			st.tableOpts.Set(names)
		})
	}()
}

// tableDialog lets the user choose tables from the source database.
func (st *dataToolState) tableDialog() {
	ui.DialogFor(st.tablePick, func(_ bool, panel ui.Element) {
		panel.Style(s.Width(440))
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(bridge.Tr("tools.tablePicker")).Style(fs(15), s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.TextInput(st.tableSearch).Placeholder(bridge.Tr("tools.searchTables")).
				Label(bridge.Tr("tools.searchTables")).Style(s.Width(s.Fill), s.Height(26))
			ui.Show(func() bool { return st.tableLoading.Get() }, func() {
				ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
					ui.Text(bridge.Tr("objectTree.loading")).Style(welcomeHint)
				})
			}, func() {})
			ui.Show(func() bool { return st.tableErr.Get() != "" }, func() {
				ui.Text(func() string { return st.tableErr.Get() }).Style(fs(11), s.TextColor(colorDanger))
			}, func() {})
			ui.ScrollView().Style(s.MaxHeight(320)).Children(func() {
				ui.Column().Style(gap(1)).Children(func() {
					ui.For(func() []string { return st.filteredTableChoices() }, func(name string) string { return name },
						func(name string) {
							sig := st.tableChecks[name]
							if sig == nil {
								return
							}
							ui.Row().Style(pad(3, 4), gap(6), s.Align(s.Center), s.Radius(4),
								s.Hover(s.Background(colorHoverFill))).Children(func() {
								ui.Checkbox(sig, name)
							})
						})
				})
			})
			ui.Show(func() bool {
				return !st.tableLoading.Get() && st.tableErr.Get() == "" && len(st.tableOpts.Get()) == 0
			}, func() {
				ui.Text(bridge.Tr("tools.noTables")).Style(welcomeHint)
			}, func() {})
			ui.Row().Style(gap(8), s.Align(s.Center)).Children(func() {
				ui.Button(bridge.Tr("objectTree.selectAll")).Style(s.Height(20), fs(10)).
					OnClick(func() { st.checkAllTables(true) })
				ui.Button(bridge.Tr("objectTree.selectNone")).Style(s.Height(20), fs(10)).
					OnClick(func() { st.checkAllTables(false) })
				ui.Box().Style(s.Grow(1))
				ui.Button(bridge.Tr("common.cancel")).OnClick(func() { st.tablePick.Set(false) })
				ui.PrimaryButton(bridge.Tr("common.apply")).OnClick(st.applyTableChoices)
			})
		})
	})
}

// filteredTableChoices lists the loaded tables matching the search.
func (st *dataToolState) filteredTableChoices() []string {
	q := strings.ToLower(strings.TrimSpace(st.tableSearch.Get()))
	names := st.tableOpts.Get()
	if q == "" {
		return names
	}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if strings.Contains(strings.ToLower(name), q) {
			out = append(out, name)
		}
	}
	return out
}

func (st *dataToolState) checkAllTables(on bool) {
	for _, name := range st.tableOpts.Peek() {
		if sig := st.tableChecks[name]; sig != nil {
			sig.Set(on)
		}
	}
}

var toolLabel = s.Of(s.Width(64), fs(12), s.TextColor(colorTextSecondary), s.NoWrap(true))

func (st *dataToolState) resetResults() {
	st.resetSelections()
	st.transferRows.Set(nil)
	st.objects.Set(nil)
	st.diffs.Set(nil)
	st.preview.Set("")
	st.status.Set("")
}

func (st *dataToolState) hasResults(mode int) bool {
	switch mode {
	case toolStructureSync:
		return len(st.objects.Get()) > 0
	case toolDataSync:
		return len(st.diffs.Get()) > 0
	}
	return false
}

func (st *dataToolState) connID(name string) string {
	for i, n := range st.names {
		if n == name {
			return st.conns[i].ID
		}
	}
	return ""
}

func (st *dataToolState) tableNames(fallback string) []string {
	raw := strings.FieldsFunc(st.tables.Peek(), func(r rune) bool {
		return r == ',' || r == '\n' || r == '\t' || r == ' '
	})
	if len(raw) == 0 && fallback != "" {
		return []string{fallback}
	}
	return raw
}

// sameEndpoint reports that the source and target name the same connection
// and database: overwrite mode truncates the target first, so this would
// erase the very table being copied.
func (st *dataToolState) sameEndpoint() bool {
	return st.srcName.Peek() == st.tgtName.Peek() &&
		strings.TrimSpace(st.srcDB.Peek()) == strings.TrimSpace(st.tgtDB.Peek())
}

func (st *dataToolState) runTransfer() {
	if st.busy.Peek() {
		return
	}
	src, tgt := st.connID(st.srcName.Peek()), st.connID(st.tgtName.Peek())
	srcDB, tgtDB := strings.TrimSpace(st.srcDB.Peek()), strings.TrimSpace(st.tgtDB.Peek())
	if src == "" || tgt == "" {
		st.status.Set(bridge.Tr("tools.noConn"))
		return
	}
	if srcDB == "" || tgtDB == "" {
		st.status.Set(bridge.Tr("tools.needDB"))
		return
	}
	tables := st.tableNames(st.req.table)
	if len(tables) == 0 {
		st.status.Set(bridge.Tr("tools.needTables"))
		return
	}
	mode := "append"
	if st.overwrite.Peek() {
		mode = "overwrite"
	}
	req := services.DataTransferRequest{
		SourceConnID: src, SourceDB: srcDB, SourceSchema: st.req.sourceSchema,
		TargetConnID: tgt, TargetDB: tgtDB, Tables: tables,
		CreateTable: st.createTable.Peek(), TransferMode: mode, BatchSize: 500,
	}
	ctx := st.begin()
	transfer := st.app.deps.Transfer
	go func() {
		res, err := transfer.StartTransfer(ctx, req)
		canceled := ctx.Err() != nil
		st.app.post(func() {
			st.busy.Set(false)
			st.cancel = nil
			if canceled {
				st.status.Set(bridge.Tr("tools.canceled"))
				return
			}
			if err != nil {
				st.status.Set(tr("tools.transferFailed", "error", err.Error()))
				st.app.toastError(st.status.Peek())
				return
			}
			rows := make([]transferRow, 0, len(res.TableResults))
			var total int64
			for name, r := range res.TableResults {
				if r == nil {
					continue
				}
				rows = append(rows, transferRow{name: name, rows: r.Rows, err: r.Error})
				total += r.Rows
			}
			sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
			st.transferRows.Set(rows)
			st.status.Set(tr("tools.transferDone", "n", strconv.FormatInt(total, 10)))
			st.app.toast(st.status.Peek())
		})
	}()
}

func (st *dataToolState) compare(mode int) {
	if st.busy.Peek() || st.app.deps.Sync == nil {
		return
	}
	src, tgt := st.connID(st.srcName.Peek()), st.connID(st.tgtName.Peek())
	srcDB, tgtDB := strings.TrimSpace(st.srcDB.Peek()), strings.TrimSpace(st.tgtDB.Peek())
	if src == "" || tgt == "" {
		st.status.Set(bridge.Tr("tools.noConn"))
		return
	}
	if srcDB == "" || tgtDB == "" {
		st.status.Set(bridge.Tr("tools.needDB"))
		return
	}
	tables := st.tableNames("")
	ctx := st.begin()
	sync := st.app.deps.Sync
	if mode == toolStructureSync {
		req := services.SchemaCompareRequest{
			SourceConnID: src, SourceDB: srcDB, SourceSchema: st.req.sourceSchema,
			TargetConnID: tgt, TargetDB: tgtDB, Tables: tables,
		}
		go func() {
			res, err := sync.CompareSchemas(ctx, req)
			canceled := ctx.Err() != nil
			st.app.post(func() {
				st.busy.Set(false)
				st.cancel = nil
				if canceled {
					st.status.Set(bridge.Tr("tools.canceled"))
					return
				}
				if err != nil {
					st.status.Set(tr("tools.compareFailed", "error", err.Error()))
					st.app.toastError(st.status.Peek())
					return
				}
				st.setObjects(res.Objects)
				st.preview.Set(st.structurePreview(res.Objects))
				st.status.Set(tr("tools.compared", "n", strconv.Itoa(len(res.Objects))))
			})
		}()
		return
	}
	req := services.DataCompareRequest{
		SourceConnID: src, SourceDB: srcDB, SourceSchema: st.req.sourceSchema,
		TargetConnID: tgt, TargetDB: tgtDB, Tables: tables, BatchSize: 500,
	}
	go func() {
		res, err := sync.CompareData(ctx, req)
		canceled := ctx.Err() != nil
		st.app.post(func() {
			st.busy.Set(false)
			st.cancel = nil
			if canceled {
				st.status.Set(bridge.Tr("tools.canceled"))
				return
			}
			if err != nil {
				st.status.Set(tr("tools.compareFailed", "error", err.Error()))
				st.app.toastError(st.status.Peek())
				return
			}
			st.setDiffs(res.Tables)
			st.status.Set(tr("tools.compared", "n", strconv.Itoa(len(res.Tables))))
		})
	}()
}

func (st *dataToolState) structurePreview(objs []services.SchemaObjectDiff) string {
	var b strings.Builder
	for _, o := range objs {
		if len(o.Statements) == 0 || o.Error != "" {
			continue
		}
		fmt.Fprintf(&b, "-- %s (%s)\n%s\n\n", o.Name, o.Status, strings.Join(o.Statements, ";\n"))
	}
	return b.String()
}

func (st *dataToolState) apply(mode int) {
	if st.busy.Peek() || st.app.deps.Sync == nil {
		return
	}
	tgt := st.connID(st.tgtName.Peek())
	tgtDB := strings.TrimSpace(st.tgtDB.Peek())
	if tgt == "" || tgtDB == "" {
		st.status.Set(bridge.Tr("tools.needDB"))
		return
	}
	if mode == toolStructureSync {
		var statements []string
		for _, o := range st.objects.Peek() {
			if o.Error != "" || o.Status == "same" || len(o.Statements) == 0 || !st.objectChecked(o) {
				continue
			}
			if o.Destructive && !st.destructive.Peek() {
				continue
			}
			statements = append(statements, o.Statements...)
		}
		if len(statements) == 0 {
			st.status.Set(bridge.Tr("tools.nothing"))
			return
		}
		req := services.SchemaSyncExecRequest{TargetConnID: tgt, TargetDB: tgtDB, Statements: statements}
		ctx := st.begin()
		sync := st.app.deps.Sync
		go func() {
			res, err := sync.ExecuteSchemaSync(ctx, req)
			canceled := ctx.Err() != nil
			st.app.post(func() {
				st.busy.Set(false)
				st.cancel = nil
				if canceled {
					st.status.Set(bridge.Tr("tools.canceled"))
					return
				}
				if err != nil {
					st.status.Set(tr("tools.schemaFailed", "error", err.Error()))
					st.app.toastError(st.status.Peek())
					return
				}
				st.status.Set(tr("tools.schemaDone", "n", strconv.Itoa(res.Executed), "failed", strconv.Itoa(res.Failed)))
				st.app.toast(st.status.Peek())
			})
		}()
		return
	}

	var tables []string
	for _, d := range st.diffs.Peek() {
		if d.Skipped != "" || d.Error != "" || !st.diffChecked(d) {
			continue
		}
		if d.Inserts+d.Updates+d.Deletes == 0 {
			continue
		}
		tables = append(tables, d.Table)
	}
	if len(tables) == 0 {
		st.status.Set(bridge.Tr("tools.nothing"))
		return
	}
	src := st.connID(st.srcName.Peek())
	srcDB := strings.TrimSpace(st.srcDB.Peek())
	req := services.DataSyncExecRequest{
		SourceConnID: src, SourceDB: srcDB, SourceSchema: st.req.sourceSchema,
		TargetConnID: tgt, TargetDB: tgtDB, Tables: tables,
		AllowDelete: st.allowDelete.Peek(), BatchSize: 500,
	}
	ctx := st.begin()
	sync := st.app.deps.Sync
	go func() {
		res, err := sync.ExecuteDataSync(ctx, req)
		canceled := ctx.Err() != nil
		st.app.post(func() {
			st.busy.Set(false)
			st.cancel = nil
			if canceled {
				st.status.Set(bridge.Tr("tools.canceled"))
				return
			}
			if err != nil {
				st.status.Set(tr("tools.dataFailed", "error", err.Error()))
				st.app.toastError(st.status.Peek())
				return
			}
			var ins, upd, del int64
			for _, d := range res.Tables {
				ins += d.Inserts
				upd += d.Updates
				del += d.Deletes
			}
			st.status.Set(tr("tools.dataDone", "i", strconv.FormatInt(ins, 10),
				"u", strconv.FormatInt(upd, 10), "d", strconv.FormatInt(del, 10)))
			st.app.toast(st.status.Peek())
		})
	}()
}

// openDataTool opens the data tools dialog, prefilled from the active table
// tab when there is one.
func (a *App) openDataTool(mode int) {
	req := &dataToolRequest{mode: mode}
	if conn, ok := a.m.selected(); ok {
		req.sourceConnID = conn.ID
	}
	if tab := a.activeTab(); tab != nil && tab.kind == tabTable && tab.table != nil {
		req.sourceConnID = tab.connID
		req.sourceDB = tab.table.db
		req.sourceSchema = tab.table.schema
		req.table = tab.table.table
	}
	a.dataTool.Set(req)
}

// subscribe follows the services' progress events while an operation runs.
func (st *dataToolState) subscribe() {
	on := func(name string, fn func(map[string]any)) {
		st.unsubs = append(st.unsubs, bridge.Subscribe(name, func(data any) {
			if m, ok := data.(map[string]any); ok && st.busy.Peek() {
				fn(m)
			}
		}))
	}
	on("transfer:progress", func(m map[string]any) {
		st.status.Set(tr("tools.transferProgress", "n", fmt.Sprint(int64Of(m["rows"]))))
	})
	on("sync:schema-progress", func(m map[string]any) {
		if strOf(m["phase"]) == "object-start" {
			st.status.Set(tr("tools.compareObject", "name", strOf(m["name"])))
		}
	})
	on("sync:progress", func(m map[string]any) {
		st.status.Set(tr("tools.syncProgress", "i", fmt.Sprint(int64Of(m["index"])+1),
			"total", fmt.Sprint(int64Of(m["total"]))))
	})
	on("sync:data-progress", func(m map[string]any) {
		switch strOf(m["phase"]) {
		case "table-start", "progress":
			st.status.Set(tr("tools.dataProgress", "table", strOf(m["table"])))
		}
	})
}

// unsubscribe stops following progress events.
func (st *dataToolState) unsubscribe() {
	for _, off := range st.unsubs {
		off()
	}
	st.unsubs = nil
}

// stop cancels the running operation; its goroutine clears busy when it
// returns.
func (st *dataToolState) stop() {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.status.Set(bridge.Tr("tools.canceled"))
}

// begin starts an operation's context and marks the dialog busy.
func (st *dataToolState) begin() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	st.busy.Set(true)
	st.status.Set(bridge.Tr("tools.running"))
	return ctx
}

// end finishes an operation, keeping a cancellation's message.
func (st *dataToolState) end(ctx context.Context, err error, setStatus func()) {
	canceled := ctx.Err() != nil
	st.busy.Set(false)
	st.cancel = nil
	if canceled {
		st.status.Set(bridge.Tr("tools.canceled"))
		return
	}
	_ = err
	setStatus()
}

// objectKey names one structure diff in the selection map.
func objectKey(o services.SchemaObjectDiff) string { return o.Kind + ":" + o.Name }

// setObjects replaces the structure diff list, preselecting every object
// that can be applied without dropping anything.
func (st *dataToolState) setObjects(objs []services.SchemaObjectDiff) {
	checks := make(map[string]*ui.Signal[bool], len(objs))
	for _, o := range objs {
		on := o.Error == "" && o.Status != "same" && len(o.Statements) > 0 && !o.Destructive
		checks[objectKey(o)] = ui.NewSignal(on)
	}
	st.objChecks = checks
	st.objects.Set(objs)
}

func (st *dataToolState) objectChecked(o services.SchemaObjectDiff) bool {
	if sig, ok := st.objChecks[objectKey(o)]; ok {
		return sig.Peek()
	}
	return false
}

// setDiffs replaces the data diff list, preselecting tables with changes.
func (st *dataToolState) setDiffs(diffs []services.DataTableDiff) {
	checks := make(map[string]*ui.Signal[bool], len(diffs))
	for _, d := range diffs {
		on := d.Skipped == "" && d.Error == "" && d.Inserts+d.Updates+d.Deletes > 0
		checks[d.Table] = ui.NewSignal(on)
	}
	st.diffChecks = checks
	st.diffs.Set(diffs)
}

func (st *dataToolState) diffChecked(d services.DataTableDiff) bool {
	if sig, ok := st.diffChecks[d.Table]; ok {
		return sig.Peek()
	}
	return false
}

// selectObjects marks every selectable object or none of them.
func (st *dataToolState) selectObjects(on bool) {
	for key, sig := range st.objChecks {
		if !on {
			sig.Set(false)
			continue
		}
		for _, o := range st.objects.Peek() {
			if objectKey(o) == key {
				sig.Set(o.Error == "" && o.Status != "same" && len(o.Statements) > 0)
				break
			}
		}
	}
}

func (st *dataToolState) selectDiffs(on bool) {
	for _, sig := range st.diffChecks {
		sig.Set(on)
	}
}

// checkedCount counts the selected objects or tables.
func (st *dataToolState) checkedCount(mode int) (selected, total int) {
	if mode == toolStructureSync {
		for _, sig := range st.objChecks {
			if sig.Peek() {
				selected++
			}
		}
		return selected, len(st.objChecks)
	}
	for _, sig := range st.diffChecks {
		if sig.Peek() {
			selected++
		}
	}
	return selected, len(st.diffChecks)
}

// resetSelections clears the selection maps with the results.
func (st *dataToolState) resetSelections() {
	st.objChecks = nil
	st.diffChecks = nil
}

// applyTableChoices writes the checked tables into the tables field.
func (st *dataToolState) applyTableChoices() {
	var names []string
	for _, name := range st.tableOpts.Peek() {
		if sig := st.tableChecks[name]; sig != nil && sig.Peek() {
			names = append(names, name)
		}
	}
	st.tables.Set(strings.Join(names, ", "))
	st.tablePick.Set(false)
}
