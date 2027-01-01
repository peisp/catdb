package datatools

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
	"catdb/internal/nativeapp/agent"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"

	"catdb/locales"
)

const (
	ToolTransfer = iota
	ToolStructureSync
	ToolDataSync
)

type transferRow struct {
	name string
	Rows int64
	err  string
}

// DataToolState is the dialog's live state. It lives as long as the dialog.
type DataToolState struct {
	app           *core.App
	sourceSchema  string
	resultScope   comparisonScope
	resultVersion int
	connIDs       []string
	labels        map[string]string

	mode           int
	Source, Target toolEndpoint
	Tables         *ui.Signal[string]
	TablePick      *ui.Signal[bool]
	TableOpts      *ui.Signal[[]string]
	TableChecks    map[string]*ui.Signal[bool]
	tableSearch    *ui.Signal[string]
	tableRequest   int
	tableLoading   *ui.Signal[bool]
	tableErr       *ui.Signal[string]
	createTable    *ui.Signal[bool]
	overwrite      *ui.Signal[bool]
	allowDelete    *ui.Signal[bool]
	Destructive    *ui.Signal[bool]

	Busy   *ui.Signal[bool]
	Status *ui.Signal[string]
	cancel context.CancelFunc
	unsubs []func()

	TransferRows *ui.Signal[[]transferRow]
	Objects      *ui.Signal[[]services.SchemaObjectDiff]
	Diffs        *ui.Signal[[]services.DataTableDiff]
	ObjChecks    map[string]*ui.Signal[bool]
	DiffChecks   map[string]*ui.Signal[bool]
	Preview      *ui.Signal[string]
}

func DataToolDialogs(a *core.App) {
	ui.DialogFor(a.DataTool, func(req *core.DataToolRequest, panel ui.Element) {
		st := NewDataToolState(a, req)
		st.subscribe()
		ui.OnCleanup(func() {
			if st.cancel != nil {
				st.cancel()
			}
			st.unsubscribe()
		})
		// Keep progress and cancellation available on Escape or an outside
		// click. The operation owns the dialog until its worker returns.
		ui.Watch(a.DataTool.Get, func(current, previous *core.DataToolRequest) {
			if current == nil && previous == req && st.Busy.Peek() {
				a.DataTool.Set(req)
			}
		})
		panel.Style(widgets.DialogSize(780, 720))
		st.view(panel)
	})
}

type toolEndpoint struct {
	ConnID    *ui.Signal[string]
	DB        *ui.Signal[string]
	Databases *ui.Signal[[]string]
	request   int
}

func newEndpoint(connID, db string) toolEndpoint {
	return toolEndpoint{ConnID: ui.NewSignal(connID), DB: ui.NewSignal(db),
		Databases: ui.NewSignalFunc[[]string](nil, core.EqualSlices[string])}
}

func NewDataToolState(a *core.App, req *core.DataToolRequest) *DataToolState {
	conns := a.M.Conns.Peek()
	ids := make([]string, 0, len(conns))
	labels := make(map[string]string, len(conns))
	counts := make(map[string]int)
	for _, c := range conns {
		ids = append(ids, c.ID)
		label := c.Name
		if label == "" {
			label = c.ID
		}
		if c.Driver != "" {
			label += " · " + c.Driver
		}
		labels[c.ID] = label
		counts[label]++
	}
	for id, label := range labels {
		if counts[label] > 1 {
			labels[id] = label + " (" + id + ")"
		}
	}
	src := req.SourceConnID
	if _, ok := labels[src]; !ok && len(ids) > 0 {
		src = ids[0]
	}
	tables := ""
	if req.Mode == ToolTransfer {
		tables = req.Table
	}
	st := &DataToolState{
		app: a, sourceSchema: req.SourceSchema, connIDs: ids, labels: labels, mode: req.Mode,
		Source: newEndpoint(src, req.SourceDB), Target: newEndpoint(src, req.SourceDB),
		Tables:       ui.NewSignal(tables),
		TablePick:    ui.NewSignal(false),
		TableOpts:    ui.NewSignalFunc[[]string](nil, core.EqualSlices[string]),
		tableSearch:  ui.NewSignal(""),
		tableLoading: ui.NewSignal(false),
		tableErr:     ui.NewSignal(""),
		createTable:  ui.NewSignal(true),
		overwrite:    ui.NewSignal(false),
		allowDelete:  ui.NewSignal(false),
		Destructive:  ui.NewSignal(false),
		Busy:         ui.NewSignal(false),
		Status:       ui.NewSignal(""),
		TransferRows: ui.NewSignalFunc[[]transferRow](nil, func(a, b []transferRow) bool {
			return reflect.DeepEqual(a, b)
		}),
		Objects: ui.NewSignalFunc[[]services.SchemaObjectDiff](nil, func(a, b []services.SchemaObjectDiff) bool {
			return reflect.DeepEqual(a, b)
		}),
		Diffs: ui.NewSignalFunc[[]services.DataTableDiff](nil, func(a, b []services.DataTableDiff) bool {
			return reflect.DeepEqual(a, b)
		}),
		Preview: ui.NewSignal(""),
	}
	return st
}

func (st *DataToolState) view(panel ui.Element) {
	ui.Column().Style(widgets.Gap(12)).Children(func() {
		ui.Text(locales.ToolsTitle()).Style(widgets.DialogTitle)
		if len(st.connIDs) == 0 {
			ui.Text(locales.ToolsNoConn()).Style(widgets.WelcomeHint)
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonClose()).Disabled(func() bool { return st.Busy.Get() }).
					OnClick(func() { st.app.DataTool.Set(nil) })
				ui.Show(func() bool { return st.Busy.Get() }, func() {
					ui.Button(locales.CommonCancel()).OnClick(st.Stop)
				}, func() {})
			})
			return
		}

		mode := ui.NewSignal(st.mode)
		ui.Column().Style(widgets.Gap(12)).Disabled(st.Busy.Get).Children(func() {
			ui.Tabs(mode, locales.ToolsTransfer(), locales.ToolsStructSync(), locales.ToolsDataSync()).
				Style(widgets.TabRow).
				OnChange(func() {
					st.mode = mode.Peek()
					st.resetResults()
				})

			endpointRow := func(label string, ep *toolEndpoint) {
				ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(label).Style(toolLabel)
					ui.SelectNamed(ep.ConnID, st.connIDs, st.connLabel).Style(s.Width(s.Percent(40)), s.MinWidth(0)).
						Tooltip(func() string { return st.connLabel(ep.ConnID.Get()) })
					ui.Text(locales.ToolsDatabase()).Style(toolLabel)
					ui.Combobox(ep.DB, ep.Databases.Get).Placeholder(locales.ToolsDatabase()).Style(s.Grow(1), s.MinWidth(0))
				})
			}
			endpointRow(locales.ToolsSource(), &st.Source)
			endpointRow(locales.ToolsTarget(), &st.Target)
			ui.Show(func() bool { return st.SameEndpoint() }, func() {
				ui.Text(locales.ToolsSameSourceTarget()).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.LineHeight(1.35))
			}, func() {})
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(locales.ToolsTables()).Style(toolLabel)
				ui.TextInput(st.Tables).Placeholder(func() string {
					if mode.Get() == ToolTransfer {
						return locales.ToolsTablesHintTransfer()
					}
					return locales.ToolsTablesHint()
				}).Style(s.Grow(1))
				ui.Button(locales.ToolsChooseTables()).Style(s.Height(24), widgets.Fs(11)).
					OnClick(st.OpenTablePicker)
			})

			ui.Show(func() bool { return mode.Get() == ToolTransfer }, func() {
				ui.Row().Style(widgets.Gap(14), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Checkbox(st.createTable, locales.ToolsCreateTable())
					ui.Checkbox(st.overwrite, locales.ToolsOverwrite())
				})
			}, func() {})
			ui.Show(func() bool { return mode.Get() == ToolStructureSync }, func() {
				ui.Checkbox(st.Destructive, locales.ToolsIncludeDestructive())
			}, func() {})
			ui.Show(func() bool { return mode.Get() == ToolDataSync }, func() {
				ui.Checkbox(st.allowDelete, locales.ToolsAllowDelete())
			}, func() {})
		})

		ui.Row().Style(widgets.DialogActions).Children(func() {
			ui.Show(func() bool { return st.Busy.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
				ui.Button(locales.CommonCancel()).OnClick(st.Stop)
			}, func() {
				ui.Button(locales.CommonClose()).OnClick(func() { st.app.DataTool.Set(nil) })
			})
			ui.Show(func() bool { return mode.Get() == ToolTransfer }, func() {
				ui.PrimaryButton(locales.ToolsStart()).Disabled(func() bool {
					return st.Busy.Get() || st.SameEndpoint()
				}).OnClick(st.RunTransfer)
			}, func() {})
			ui.Show(func() bool { return mode.Get() != ToolTransfer }, func() {
				ui.Button(locales.ToolsCompare()).Disabled(func() bool {
					return st.Busy.Get() || st.SameEndpoint()
				}).OnClick(func() { st.Compare(mode.Peek()) })
				ui.PrimaryButton(locales.ToolsApply()).Disabled(func() bool {
					return st.Busy.Get() || st.SameEndpoint() || !st.hasResults(mode.Peek())
				}).OnClick(func() { st.Apply(mode.Peek()) })
			}, func() {})
		})

		ui.Show(func() bool { return st.Status.Get() != "" }, func() {
			ui.Text(st.Status).Style(widgets.WelcomeHint, s.MaxLines(3)).TooltipTruncated().Selectable()
		})

		ui.Show(func() bool {
			return (mode.Get() == ToolStructureSync && len(st.Objects.Get()) > 0) ||
				(mode.Get() == ToolDataSync && len(st.Diffs.Get()) > 0)
		}, func() {
			ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Disabled(st.Busy.Get).Children(func() {
				ui.Text(func() string {
					selected, total := st.CheckedCount(mode.Get())
					return locales.ToolsSelectedOf(strconv.Itoa(selected), strconv.Itoa(total))
				}).Style(toolLabel, s.Width(s.Auto))
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.ObjectTreeSelectAll()).Style(s.Height(24), widgets.Fs(11)).
					OnClick(func() {
						if mode.Get() == ToolStructureSync {
							st.selectObjects(true)
						} else {
							st.selectDiffs(true)
						}
					})
				ui.Button(locales.ObjectTreeSelectNone()).Style(s.Height(24), widgets.Fs(11)).
					OnClick(func() {
						if mode.Get() == ToolStructureSync {
							st.selectObjects(false)
						} else {
							st.selectDiffs(false)
						}
					})
			})
		}, func() {})

		ui.ScrollView().Style(s.MaxHeight(320), s.MinHeight(0)).Hidden(func() bool {
			return len(st.TransferRows.Get()) == 0 && len(st.Objects.Get()) == 0 && len(st.Diffs.Get()) == 0
		}).Children(func() {
			ui.Column().Style(widgets.Gap(8)).Children(func() {
				ui.Show(func() bool {
					return mode.Get() == ToolTransfer && len(st.TransferRows.Get()) > 0
				}, func() {
					ui.Table(st.TransferRows, func(r transferRow) string { return r.name }, []ui.TableColumn{
						{Title: locales.ToolsName(), ID: "name", Width: 220, MinWidth: 100},
						{Title: locales.ToolsRows(), ID: "rows", Width: 100, Align: s.End},
						{Title: locales.ToolsError(), ID: "error", Width: 300, MinWidth: 120},
					}, func(r transferRow, col int) {
						switch col {
						case 0:
							ui.Text(r.name).Style(widgets.GridPreview).TooltipTruncated()
						case 1:
							ui.Text(strconv.FormatInt(r.Rows, 10)).Style(widgets.GridCell)
						case 2:
							ui.Text(r.err).Style(widgets.GridPreview, s.TextColor(widgets.ColorDanger)).TooltipTruncated()
						}
					}).RowHeight(22)
				}, func() {})
				ui.Show(func() bool {
					return mode.Get() == ToolStructureSync && len(st.Objects.Get()) > 0
				}, func() {
					ui.Table(st.Objects, func(o services.SchemaObjectDiff) string { return o.Kind + ":" + o.Name },
						[]ui.TableColumn{
							{Title: "", ID: "sel", Width: 32},
							{Title: locales.ToolsName(), ID: "name", Width: 220, MinWidth: 100},
							{Title: locales.ToolsKind(), ID: "kind", Width: 80},
							{Title: locales.ToolsStatus(), ID: "status", Width: 80},
							{Title: locales.ToolsDestructive(), ID: "destructive", Width: 100},
							{Title: locales.ToolsStatements(), ID: "statements", Width: 80, Align: s.End},
							{Title: locales.ToolsError(), ID: "error", Width: 220, MinWidth: 80},
						}, func(o services.SchemaObjectDiff, col int) {
							switch col {
							case 0:
								if sig := st.ObjChecks[ObjectKey(o)]; sig != nil {
									ui.Checkbox(sig, "").Disabled(st.Busy.Get)
								}
							case 1:
								ui.Text(o.Name).Style(widgets.GridPreview).TooltipTruncated()
							case 2:
								ui.Text(o.Kind).Style(widgets.GridCell)
							case 3:
								ui.Text(o.Status).Style(widgets.GridCell)
							case 4:
								ui.Text(widgets.YesNo(o.Destructive)).Style(widgets.GridCell)
							case 5:
								ui.Text(strconv.Itoa(len(o.Statements))).Style(widgets.GridCell)
							case 6:
								ui.Text(o.Error).Style(widgets.GridPreview, s.TextColor(widgets.ColorDanger)).TooltipTruncated()
							}
						}).RowHeight(22)
					ui.Text(locales.ToolsSqlPreview()).Style(widgets.SectionTitle)
					widgets.DDLCode(st.Preview, locales.ToolsSqlPreview()).
						Style(s.Width(s.Fill), s.Height(140), s.Radius(6), s.BorderWidth(1),
							s.BorderColor(widgets.ColorSeparator), s.Overflow(s.Clip))
				}, func() {})
				ui.Show(func() bool {
					return mode.Get() == ToolDataSync && len(st.Diffs.Get()) > 0
				}, func() {
					ui.Table(st.Diffs, func(d services.DataTableDiff) string { return d.Table }, []ui.TableColumn{
						{Title: "", ID: "sel", Width: 32},
						{Title: locales.ToolsName(), ID: "name", Width: 200, MinWidth: 100},
						{Title: locales.ToolsInserts(), ID: "ins", Width: 70, Align: s.End},
						{Title: locales.ToolsUpdates(), ID: "upd", Width: 70, Align: s.End},
						{Title: locales.ToolsDeletes(), ID: "del", Width: 70, Align: s.End},
						{Title: locales.ToolsSkipped(), ID: "skipped", Width: 130},
						{Title: locales.ToolsError(), ID: "error", Width: 220, MinWidth: 80},
					}, func(d services.DataTableDiff, col int) {
						switch col {
						case 0:
							if sig := st.DiffChecks[d.Table]; sig != nil {
								ui.Checkbox(sig, "").Disabled(st.Busy.Get)
							}
						case 1:
							ui.Text(d.Table).Style(widgets.GridPreview).TooltipTruncated()
						case 2:
							ui.Text(strconv.FormatInt(d.Inserts, 10)).Style(widgets.GridCell)
						case 3:
							ui.Text(strconv.FormatInt(d.Updates, 10)).Style(widgets.GridCell)
						case 4:
							ui.Text(strconv.FormatInt(d.Deletes, 10)).Style(widgets.GridCell)
						case 5:
							ui.Text(d.Skipped).Style(widgets.GridPreview).TooltipTruncated()
						case 6:
							ui.Text(d.Error).Style(widgets.GridPreview, s.TextColor(widgets.ColorDanger)).TooltipTruncated()
						}
					}).RowHeight(22)
				}, func() {})
			})
		})
	})
	st.watchDatabases(&st.Source)
	st.watchDatabases(&st.Target)
	initial := true
	ui.Watch(st.scope, func(current, previous comparisonScope) {
		if initial {
			initial = false
			return
		}
		if current.source != previous.source || current.sourceDB != previous.sourceDB {
			st.clearSourceTables()
		}
		st.resetResults()
	})
	st.tableDialog()
}

func (st *DataToolState) connLabel(id string) string { return st.labels[id] }

func (st *DataToolState) watchDatabases(endpoint *toolEndpoint) {
	ui.Watch(endpoint.ConnID.Get, func(connID, previous string) {
		if previous != "" {
			endpoint.DB.Set("")
		}
		st.LoadDatabases(endpoint)
	})
}

func (st *DataToolState) clearSourceTables() {
	st.sourceSchema = ""
	st.Tables.Set("")
	st.tableRequest++
	st.TablePick.Set(false)
	st.TableOpts.Set(nil)
	st.TableChecks = nil
}

func (st *DataToolState) LoadDatabases(endpoint *toolEndpoint) {
	endpoint.request++
	request := endpoint.request
	endpoint.Databases.Set(nil)
	connID := endpoint.ConnID.Peek()
	meta := st.app.Deps.Metadata
	if connID == "" || meta == nil {
		return
	}
	go func() {
		dbs, err := meta.ListDatabases(context.Background(), connID)
		if err == nil {
			core.Post(st.app, func() {
				if request == endpoint.request && connID == endpoint.ConnID.Peek() {
					endpoint.Databases.Set(dbs)
				}
			})
		}
	}()
}

// OpenTablePicker shows the source database's tables so the user can tick the
// ones the tool works on.
func (st *DataToolState) OpenTablePicker() {
	if st.Busy.Peek() {
		return
	}
	st.tableSearch.Set("")
	st.TablePick.Set(true)
	st.loadTableChoices()
}

func (st *DataToolState) loadTableChoices() {
	st.tableRequest++
	request := st.tableRequest
	st.TableOpts.Set(nil)
	st.tableLoading.Set(false)
	connID, db := st.Source.ConnID.Peek(), strings.TrimSpace(st.Source.DB.Peek())
	if connID == "" || db == "" || st.app.Deps.Metadata == nil {
		st.tableErr.Set(locales.ToolsNeedDB())
		return
	}
	chosen := map[string]bool{}
	for _, name := range st.tableNames() {
		chosen[name] = true
	}
	st.tableLoading.Set(true)
	st.tableErr.Set("")
	meta, schema := st.app.Deps.Metadata, st.sourceSchema
	go func() {
		tables, err := meta.ListTables(context.Background(), connID, db, schema)
		core.Post(st.app, func() {
			if request != st.tableRequest {
				return
			}
			st.tableLoading.Set(false)
			if err != nil {
				st.tableErr.Set(err.Error())
				return
			}
			names := make([]string, 0, len(tables))
			st.TableChecks = map[string]*ui.Signal[bool]{}
			for _, t := range tables {
				names = append(names, t.Name)
				st.TableChecks[t.Name] = ui.NewSignal(chosen[t.Name])
			}
			st.TableOpts.Set(names)
		})
	}()
}

// tableDialog lets the user choose tables from the source database.
func (st *DataToolState) tableDialog() {
	ui.DialogFor(st.TablePick, func(_ bool, panel ui.Element) {
		panel.Style(widgets.DialogSize(440, 600))
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Row().Style(s.Align(s.Center), widgets.Gap(8)).Children(func() {
				ui.Text(locales.ToolsTablePicker()).Style(widgets.DialogTitle, s.Grow(1))
				ui.Text(func() string {
					names := st.TableOpts.Get()
					n := 0
					for _, name := range names {
						if st.TableChecks[name].Get() {
							n++
						}
					}
					return locales.ToolsSelectedOf(strconv.Itoa(n), strconv.Itoa(len(names)))
				}).Style(widgets.ViewStatus)
			})
			widgets.SearchField(st.tableSearch, locales.ToolsSearchTables(), locales.ToolsSearchTables(), s.Width(s.Fill), s.Height(28)).Focus()
			ui.Show(func() bool { return st.tableLoading.Get() }, func() {
				ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(12), s.Height(12))
					ui.Text(locales.ObjectTreeLoading()).Style(widgets.WelcomeHint)
				})
			}, func() {})
			ui.Show(func() bool { return st.tableErr.Get() != "" }, func() {
				ui.Text(func() string { return st.tableErr.Get() }).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.NoWrap(false), s.SingleLine(true)).TooltipTruncated()
			}, func() {})
			matches := ui.NewMemoFunc(st.filteredTableChoices, core.EqualSlices[string])
			ui.List(matches.Get, func(name string) string { return name }, func(name string, _ ui.ListRow) {
				ui.Checkbox(st.TableChecks[name], name).Style(s.Width(s.Fill), s.Height(28), widgets.Pad(0, 6), s.Radius(6),
					s.Hover(s.Background(widgets.ColorHoverFill))).Tooltip(name)
			}).RowHeight(28).Style(s.Width(s.Fill), s.MaxHeight(308))
			empty := func() bool { return len(matches.Get()) == 0 }
			ui.Show(func() bool {
				return !st.tableLoading.Get() && st.tableErr.Get() == "" && empty()
			}, func() {
				ui.Text(func() string {
					if len(st.TableOpts.Get()) == 0 {
						return locales.ToolsNoTables()
					}
					return locales.CommonNoMatches()
				}).Style(widgets.WelcomeHint)
			})
			ui.Row().Style(widgets.DialogActions).Children(func() {
				filtered := func() bool { return len(matches.Get()) < len(st.TableOpts.Get()) }
				ui.Button(func() string {
					if filtered() {
						return locales.ObjectTreeSelectMatches()
					}
					return locales.ObjectTreeSelectAll()
				}).Disabled(empty).
					OnClick(func() { st.CheckAllTables(true) })
				ui.Button(func() string {
					if filtered() {
						return locales.ObjectTreeClearMatches()
					}
					return locales.ObjectTreeSelectNone()
				}).Disabled(empty).
					OnClick(func() { st.CheckAllTables(false) })
				ui.Box().Style(s.Grow(1))
				ui.Button(locales.CommonCancel()).OnClick(func() { st.TablePick.Set(false) })
				ui.PrimaryButton(locales.CommonApply()).Disabled(func() bool { return st.tableLoading.Get() || st.tableErr.Get() != "" || len(st.TableOpts.Get()) == 0 }).OnClick(st.ApplyTableChoices)
			})
		})
	})
}

// filteredTableChoices lists the loaded tables matching the search.
func (st *DataToolState) filteredTableChoices() []string {
	q := strings.ToLower(strings.TrimSpace(st.tableSearch.Get()))
	names := st.TableOpts.Get()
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

// CheckAllTables changes only the visible matches, preserving choices outside the filter.
func (st *DataToolState) CheckAllTables(on bool) {
	for _, name := range st.filteredTableChoices() {
		if sig := st.TableChecks[name]; sig != nil {
			sig.Set(on)
		}
	}
}

var toolLabel = s.Of(s.Width(64), widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))

type comparisonScope struct {
	source, sourceDB, target, targetDB, tables string
}

func (st *DataToolState) scope() comparisonScope {
	return comparisonScope{st.Source.ConnID.Get(), st.Source.DB.Get(), st.Target.ConnID.Get(), st.Target.DB.Get(), st.Tables.Get()}
}

func (st *DataToolState) resetResults() {
	st.resultVersion++
	st.resetSelections()
	st.TransferRows.Set(nil)
	st.Objects.Set(nil)
	st.Diffs.Set(nil)
	st.Preview.Set("")
	st.Status.Set("")
}

func (st *DataToolState) hasResults(mode int) bool {
	switch mode {
	case ToolStructureSync:
		return len(st.Objects.Get()) > 0
	case ToolDataSync:
		return len(st.Diffs.Get()) > 0
	}
	return false
}

func (st *DataToolState) tableNames() []string {
	return strings.FieldsFunc(st.Tables.Peek(), func(r rune) bool {
		return r == ',' || r == '\n' || r == '\t' || r == ' '
	})
}

// SameEndpoint reports that the source and target name the same connection
// and database: overwrite mode truncates the target first, so this would
// erase the very table being copied.
func (st *DataToolState) SameEndpoint() bool {
	return st.Source.ConnID.Get() == st.Target.ConnID.Get() &&
		strings.TrimSpace(st.Source.DB.Get()) == strings.TrimSpace(st.Target.DB.Get())
}

func (st *DataToolState) RunTransfer() {
	if st.Busy.Peek() {
		return
	}
	src, tgt := st.Source.ConnID.Peek(), st.Target.ConnID.Peek()
	srcDB, tgtDB := strings.TrimSpace(st.Source.DB.Peek()), strings.TrimSpace(st.Target.DB.Peek())
	if src == "" || tgt == "" {
		st.Status.Set(locales.ToolsNoConn())
		return
	}
	if srcDB == "" || tgtDB == "" {
		st.Status.Set(locales.ToolsNeedDB())
		return
	}
	tables := st.tableNames()
	if len(tables) == 0 {
		st.Status.Set(locales.ToolsNeedTables())
		return
	}
	mode := "append"
	if st.overwrite.Peek() {
		mode = "overwrite"
	}
	req := services.DataTransferRequest{
		SourceConnID: src, SourceDB: srcDB, SourceSchema: st.sourceSchema,
		TargetConnID: tgt, TargetDB: tgtDB, Tables: tables,
		CreateTable: st.createTable.Peek(), TransferMode: mode, BatchSize: 500,
	}
	ctx := st.Begin()
	transfer := st.app.Deps.Transfer
	go func() {
		res, err := transfer.StartTransfer(ctx, req)
		canceled := ctx.Err() != nil
		core.Post(st.app, func() {
			st.Busy.Set(false)
			st.cancel = nil
			if canceled {
				st.Status.Set(locales.ToolsCanceled())
				return
			}
			if err != nil {
				st.Status.Set(locales.ToolsTransferFailed(err.Error()))
				core.ToastError(st.app, st.Status.Peek())
				return
			}
			rows := make([]transferRow, 0, len(res.TableResults))
			var total int64
			for name, r := range res.TableResults {
				if r == nil {
					continue
				}
				rows = append(rows, transferRow{name: name, Rows: r.Rows, err: r.Error})
				total += r.Rows
			}
			sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
			st.TransferRows.Set(rows)
			st.Status.Set(locales.ToolsTransferDone(strconv.FormatInt(total, 10)))
			core.Toast(st.app, st.Status.Peek())
		})
	}()
}

func (st *DataToolState) Compare(mode int) {
	if st.Busy.Peek() || st.app.Deps.Sync == nil {
		return
	}
	src, tgt := st.Source.ConnID.Peek(), st.Target.ConnID.Peek()
	srcDB, tgtDB := strings.TrimSpace(st.Source.DB.Peek()), strings.TrimSpace(st.Target.DB.Peek())
	if src == "" || tgt == "" {
		st.Status.Set(locales.ToolsNoConn())
		return
	}
	if srcDB == "" || tgtDB == "" {
		st.Status.Set(locales.ToolsNeedDB())
		return
	}
	tables := st.tableNames()
	st.resetResults()
	version, scope := st.resultVersion, st.scope()
	ctx := st.Begin()
	sync := st.app.Deps.Sync
	if mode == ToolStructureSync {
		req := services.SchemaCompareRequest{
			SourceConnID: src, SourceDB: srcDB, SourceSchema: st.sourceSchema,
			TargetConnID: tgt, TargetDB: tgtDB, Tables: tables,
		}
		go func() {
			res, err := sync.CompareSchemas(ctx, req)
			canceled := ctx.Err() != nil
			core.Post(st.app, func() {
				st.Busy.Set(false)
				st.cancel = nil
				if version != st.resultVersion || scope != st.scope() {
					return
				}
				if canceled {
					st.Status.Set(locales.ToolsCanceled())
					return
				}
				if err != nil {
					st.Status.Set(locales.ToolsCompareFailed(err.Error()))
					core.ToastError(st.app, st.Status.Peek())
					return
				}
				st.SetObjects(res.Objects)
				st.Preview.Set(st.structurePreview(res.Objects))
				st.Status.Set(locales.ToolsCompared(strconv.Itoa(len(res.Objects))))
			})
		}()
		return
	}
	req := services.DataCompareRequest{
		SourceConnID: src, SourceDB: srcDB, SourceSchema: st.sourceSchema,
		TargetConnID: tgt, TargetDB: tgtDB, Tables: tables, BatchSize: 500,
	}
	go func() {
		res, err := sync.CompareData(ctx, req)
		canceled := ctx.Err() != nil
		core.Post(st.app, func() {
			st.Busy.Set(false)
			st.cancel = nil
			if version != st.resultVersion || scope != st.scope() {
				return
			}
			if canceled {
				st.Status.Set(locales.ToolsCanceled())
				return
			}
			if err != nil {
				st.Status.Set(locales.ToolsCompareFailed(err.Error()))
				core.ToastError(st.app, st.Status.Peek())
				return
			}
			st.SetDiffs(res.Tables)
			st.Status.Set(locales.ToolsCompared(strconv.Itoa(len(res.Tables))))
		})
	}()
}

func (st *DataToolState) structurePreview(objs []services.SchemaObjectDiff) string {
	var b strings.Builder
	for _, o := range objs {
		if len(o.Statements) == 0 || o.Error != "" {
			continue
		}
		fmt.Fprintf(&b, "-- %s (%s)\n%s\n\n", o.Name, o.Status, strings.Join(o.Statements, ";\n"))
	}
	return b.String()
}

func (st *DataToolState) Apply(mode int) {
	if st.Busy.Peek() || st.app.Deps.Sync == nil {
		return
	}
	if st.scope() != st.resultScope {
		st.resetResults()
		return
	}
	tgt := st.Target.ConnID.Peek()
	tgtDB := strings.TrimSpace(st.Target.DB.Peek())
	if tgt == "" || tgtDB == "" {
		st.Status.Set(locales.ToolsNeedDB())
		return
	}
	if mode == ToolStructureSync {
		var statements []string
		for _, o := range st.Objects.Peek() {
			if o.Error != "" || o.Status == "same" || len(o.Statements) == 0 || !st.ObjectChecked(o) {
				continue
			}
			if o.Destructive && !st.Destructive.Peek() {
				continue
			}
			statements = append(statements, o.Statements...)
		}
		if len(statements) == 0 {
			st.Status.Set(locales.ToolsNothing())
			return
		}
		req := services.SchemaSyncExecRequest{TargetConnID: tgt, TargetDB: tgtDB, Statements: statements}
		ctx := st.Begin()
		sync := st.app.Deps.Sync
		go func() {
			res, err := sync.ExecuteSchemaSync(ctx, req)
			canceled := ctx.Err() != nil
			core.Post(st.app, func() {
				st.Busy.Set(false)
				st.cancel = nil
				if canceled {
					st.Status.Set(locales.ToolsCanceled())
					return
				}
				if err != nil {
					st.Status.Set(locales.ToolsSchemaFailed(err.Error()))
					core.ToastError(st.app, st.Status.Peek())
					return
				}
				st.Status.Set(locales.ToolsSchemaDone(strconv.Itoa(res.Executed), strconv.Itoa(res.Failed)))
				core.Toast(st.app, st.Status.Peek())
			})
		}()
		return
	}

	var tables []string
	for _, d := range st.Diffs.Peek() {
		if d.Skipped != "" || d.Error != "" || !st.DiffChecked(d) {
			continue
		}
		if d.Inserts+d.Updates+d.Deletes == 0 {
			continue
		}
		tables = append(tables, d.Table)
	}
	if len(tables) == 0 {
		st.Status.Set(locales.ToolsNothing())
		return
	}
	src := st.Source.ConnID.Peek()
	srcDB := strings.TrimSpace(st.Source.DB.Peek())
	req := services.DataSyncExecRequest{
		SourceConnID: src, SourceDB: srcDB, SourceSchema: st.sourceSchema,
		TargetConnID: tgt, TargetDB: tgtDB, Tables: tables,
		AllowDelete: st.allowDelete.Peek(), BatchSize: 500,
	}
	ctx := st.Begin()
	sync := st.app.Deps.Sync
	go func() {
		res, err := sync.ExecuteDataSync(ctx, req)
		canceled := ctx.Err() != nil
		core.Post(st.app, func() {
			st.Busy.Set(false)
			st.cancel = nil
			if canceled {
				st.Status.Set(locales.ToolsCanceled())
				return
			}
			if err != nil {
				st.Status.Set(locales.ToolsDataFailed(err.Error()))
				core.ToastError(st.app, st.Status.Peek())
				return
			}
			var ins, upd, del int64
			for _, d := range res.Tables {
				ins += d.Inserts
				upd += d.Updates
				del += d.Deletes
			}
			st.Status.Set(locales.ToolsDataDone(strconv.FormatInt(ins, 10), strconv.FormatInt(upd, 10), strconv.FormatInt(del, 10)))
			core.Toast(st.app, st.Status.Peek())
		})
	}()
}

// OpenDataTool opens the data tools dialog, prefilled from the active table
// tab when there is one.
func OpenDataTool(a *core.App, mode int) {
	req := &core.DataToolRequest{Mode: mode}
	if conn, ok := a.M.Selected(); ok {
		req.SourceConnID = conn.ID
	}
	if tab := core.ActiveTab(a); tab != nil && tab.Kind == wtab.TabTable && tab.Table != nil {
		req.SourceConnID = tab.ConnID
		req.SourceDB = tab.Table.Db
		req.SourceSchema = tab.Table.Schema
		req.Table = tab.Table.Table
	}
	a.DataTool.Set(req)
}

// subscribe follows the services' progress events while an operation runs.
func (st *DataToolState) subscribe() {
	on := func(name string, fn func(map[string]any)) {
		st.unsubs = append(st.unsubs, bridge.Subscribe(name, func(data any) {
			if m, ok := data.(map[string]any); ok && st.Busy.Peek() {
				fn(m)
			}
		}))
	}
	on("transfer:progress", func(m map[string]any) {
		st.Status.Set(locales.ToolsTransferProgress(fmt.Sprint(agent.Int64Of(m["rows"]))))
	})
	on("sync:schema-progress", func(m map[string]any) {
		if agent.StrOf(m["phase"]) == "object-start" {
			st.Status.Set(locales.ToolsCompareObject(agent.StrOf(m["name"])))
		}
	})
	on("sync:progress", func(m map[string]any) {
		st.Status.Set(locales.ToolsSyncProgress(fmt.Sprint(agent.Int64Of(m["index"])+1), fmt.Sprint(agent.Int64Of(m["total"]))))
	})
	on("sync:data-progress", func(m map[string]any) {
		switch agent.StrOf(m["phase"]) {
		case "table-start", "progress":
			st.Status.Set(locales.ToolsDataProgress(agent.StrOf(m["table"])))
		}
	})
}

// unsubscribe stops following progress events.
func (st *DataToolState) unsubscribe() {
	for _, off := range st.unsubs {
		off()
	}
	st.unsubs = nil
}

// Stop cancels the running operation; its goroutine clears busy when it
// returns.
func (st *DataToolState) Stop() {
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.Status.Set(locales.ToolsCanceled())
}

// Begin starts an operation's context and marks the dialog busy.
func (st *DataToolState) Begin() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	st.Busy.Set(true)
	st.Status.Set(locales.ToolsRunning())
	return ctx
}

// end finishes an operation, keeping a cancellation's message.
func (st *DataToolState) end(ctx context.Context, err error, setStatus func()) {
	canceled := ctx.Err() != nil
	st.Busy.Set(false)
	st.cancel = nil
	if canceled {
		st.Status.Set(locales.ToolsCanceled())
		return
	}
	_ = err
	setStatus()
}

// ObjectKey names one structure diff in the selection map.
func ObjectKey(o services.SchemaObjectDiff) string { return o.Kind + ":" + o.Name }

// SetObjects replaces the structure diff list, preselecting every object
// that can be applied without dropping anything.
func (st *DataToolState) SetObjects(objs []services.SchemaObjectDiff) {
	st.resultScope = st.scope()
	checks := make(map[string]*ui.Signal[bool], len(objs))
	for _, o := range objs {
		on := o.Error == "" && o.Status != "same" && len(o.Statements) > 0 && !o.Destructive
		checks[ObjectKey(o)] = ui.NewSignal(on)
	}
	st.ObjChecks = checks
	st.Objects.Set(objs)
}

func (st *DataToolState) ObjectChecked(o services.SchemaObjectDiff) bool {
	if sig, ok := st.ObjChecks[ObjectKey(o)]; ok {
		return sig.Peek()
	}
	return false
}

// SetDiffs replaces the data diff list, preselecting tables with changes.
func (st *DataToolState) SetDiffs(diffs []services.DataTableDiff) {
	st.resultScope = st.scope()
	checks := make(map[string]*ui.Signal[bool], len(diffs))
	for _, d := range diffs {
		on := d.Skipped == "" && d.Error == "" && d.Inserts+d.Updates+d.Deletes > 0
		checks[d.Table] = ui.NewSignal(on)
	}
	st.DiffChecks = checks
	st.Diffs.Set(diffs)
}

func (st *DataToolState) DiffChecked(d services.DataTableDiff) bool {
	if sig, ok := st.DiffChecks[d.Table]; ok {
		return sig.Peek()
	}
	return false
}

// selectObjects marks every selectable object or none of them.
func (st *DataToolState) selectObjects(on bool) {
	for key, sig := range st.ObjChecks {
		if !on {
			sig.Set(false)
			continue
		}
		for _, o := range st.Objects.Peek() {
			if ObjectKey(o) == key {
				sig.Set(o.Error == "" && o.Status != "same" && len(o.Statements) > 0)
				break
			}
		}
	}
}

func (st *DataToolState) selectDiffs(on bool) {
	for _, sig := range st.DiffChecks {
		sig.Set(on)
	}
}

// CheckedCount counts the selected objects or tables.
func (st *DataToolState) CheckedCount(mode int) (selected, total int) {
	if mode == ToolStructureSync {
		objects := st.Objects.Get()
		for _, o := range objects {
			if st.ObjChecks[ObjectKey(o)].Get() {
				selected++
			}
		}
		return selected, len(objects)
	}
	diffs := st.Diffs.Get()
	for _, d := range diffs {
		if st.DiffChecks[d.Table].Get() {
			selected++
		}
	}
	return selected, len(diffs)
}

// resetSelections clears the selection maps with the results.
func (st *DataToolState) resetSelections() {
	st.ObjChecks = nil
	st.DiffChecks = nil
}

// ApplyTableChoices writes the checked tables into the tables field.
func (st *DataToolState) ApplyTableChoices() {
	var names []string
	for _, name := range st.TableOpts.Peek() {
		if sig := st.TableChecks[name]; sig != nil && sig.Peek() {
			names = append(names, name)
		}
	}
	st.Tables.Set(strings.Join(names, ", "))
	st.TablePick.Set(false)
}
