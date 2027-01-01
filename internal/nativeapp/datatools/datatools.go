package datatools

import (
	"context"
	"fmt"
	"reflect"
	"slices"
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

	review         *ui.Signal[bool]
	mode           int
	Source, Target toolEndpoint
	Tables         *ui.Signal[[]string]
	tableCancel    context.CancelFunc
	allTables      *ui.Signal[bool]
	TableOpts      *ui.Signal[[]string]
	TableChecks    map[string]*ui.Signal[bool]
	tableSearch    *ui.Signal[string]
	tableRequest   int
	tableLoading   *ui.Signal[bool]
	tableErr       *ui.Signal[string]
	batchSize      *ui.Signal[float64]
	stopOnError    *ui.Signal[bool]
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
		if len(st.connIDs) > 0 {
			size := ui.Current().Size()
			panel.Style(s.Height(func() float32 { return min(720, max(0, size.Get().Height-32)) }))
		}
		st.view(panel)
	})
}

type toolEndpoint struct {
	ConnID    *ui.Signal[string]
	DB        *ui.Signal[string]
	Databases *ui.Signal[[]string]
	request   int
	version   *ui.Signal[string]
	cancel    context.CancelFunc
}

func newEndpoint(connID, db string) toolEndpoint {
	return toolEndpoint{version: ui.NewSignal(""), ConnID: ui.NewSignal(connID), DB: ui.NewSignal(db),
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
	var tables []string
	if req.Mode == ToolTransfer && req.Table != "" {
		tables = []string{req.Table}
	}
	st := &DataToolState{
		app: a, sourceSchema: req.SourceSchema, connIDs: ids, labels: labels, mode: req.Mode,
		Source: newEndpoint(src, req.SourceDB), Target: newEndpoint(src, ""),
		Tables:       ui.NewSignalFunc(tables, slices.Equal[[]string]),
		review:       ui.NewSignal(false),
		allTables:    ui.NewSignal(req.Mode != ToolTransfer && len(tables) == 0),
		TableOpts:    ui.NewSignalFunc[[]string](nil, core.EqualSlices[string]),
		tableSearch:  ui.NewSignal(""),
		tableLoading: ui.NewSignal(false),
		tableErr:     ui.NewSignal(""),
		batchSize:    ui.NewSignal(500.0),
		stopOnError:  ui.NewSignal(true),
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
	}
	return st
}

func (st *DataToolState) view(panel ui.Element) {
	ui.Column().Style(widgets.Gap(12), s.Height(s.Fill), s.MinHeight(0)).Children(func() {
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
		confirm := ui.NewSignal("")
		ui.DialogFor(confirm, func(message string, panel ui.Element) {
			panel.Style(widgets.DialogSize(440, 300))
			ui.Column().Style(widgets.Gap(12)).Children(func() {
				ui.Text(locales.ToolsApply()).Style(widgets.DialogTitle)
				ui.Text(message).Selectable()
				ui.Row().Style(widgets.DialogActions).Children(func() {
					ui.Button(locales.CommonCancel()).OnClick(func() { confirm.Set("") })
					ui.PrimaryButton(locales.ToolsApply()).OnClick(func() { confirm.Set(""); st.Apply(mode.Peek()) })
				})
			})
		})
		ui.Tabs(mode, locales.ToolsTransfer(), locales.ToolsStructSync(), locales.ToolsDataSync()).
			Style(widgets.TabRow, s.NoShrink(true)).Disabled(st.Busy.Get).
			OnChange(func() {
				st.mode = mode.Peek()
				if st.mode == ToolTransfer {
					st.allTables.Set(false)
				}
				st.resetResults()
			})

		ui.ScrollView().Style(s.Width(s.Fill), s.MinHeight(0), s.Grow(1), s.Basis(0)).Children(func() {
			ui.Column().Style(widgets.Gap(10), s.Padding(0, 12, 0, 0)).Children(func() {
				ui.Column().Style(widgets.Gap(12)).Disabled(st.Busy.Get).Children(func() {
					ui.Row().Style(widgets.Gap(12)).Children(func() {
						endpoint := func(label string, ep *toolEndpoint) {
							ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), widgets.Gap(6), widgets.Pad(8, 10), s.Radius(6), s.BorderWidth(1), s.BorderColor(widgets.ColorSeparator)).Children(func() {
								ui.Row().Style(s.Align(s.Center), widgets.Gap(8)).Children(func() {
									ui.Text(label).Style(widgets.GroupTitle, s.NoShrink(true))
									ui.Text(ep.version).Style(widgets.ViewStatus, s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.TextAlign(s.End)).TooltipTruncated()
								})
								ui.SelectNamed(ep.ConnID, st.connIDs, st.connLabel).Style(s.Width(s.Fill)).Tooltip(func() string { return st.connLabel(ep.ConnID.Get()) })
								ui.Combobox(ep.DB, ep.Databases.Get).Label(locales.ToolsDatabase()).Placeholder(locales.ToolsDatabase()).Style(s.Width(s.Fill))
							})
						}
						endpoint(locales.ToolsSource(), &st.Source)
						endpoint(locales.ToolsTarget(), &st.Target)
					})
					ui.Box().Style(s.Height(16)).Children(func() {
						ui.Show(func() bool { return strings.TrimSpace(st.Source.DB.Get()) != "" && st.SameEndpoint() }, func() {
							ui.Text(locales.ToolsSameSourceTarget()).Style(widgets.Fs(11), s.TextColor(widgets.ColorDanger), s.SingleLine(true)).TooltipTruncated()
						})
					})

					ui.Show(func() bool { return mode.Get() == ToolTransfer }, func() {
						ui.Row().Style(widgets.Gap(14), s.Align(s.Center), s.Wrap(true)).Children(func() {
							ui.Checkbox(st.createTable, locales.ToolsCreateTable())
							ui.Checkbox(st.overwrite, locales.ToolsOverwrite())
							st.batchControl()
						})
					}, func() {})
					ui.Show(func() bool { return mode.Get() == ToolStructureSync }, func() {
						ui.Row().Style(widgets.Gap(14), s.Wrap(true)).Children(func() {
							ui.Checkbox(st.Destructive, locales.ToolsIncludeDestructive())
							ui.Checkbox(st.stopOnError, locales.ToolsStopOnError())
						})
					}, func() {})
					ui.Show(func() bool { return mode.Get() == ToolDataSync }, func() {
						ui.Row().Style(widgets.Gap(14), s.Align(s.Center), s.Wrap(true)).Children(func() {
							ui.Checkbox(st.allowDelete, locales.ToolsAllowDelete())
							st.batchControl()
						})
					}, func() {})
					ui.Show(func() bool { return !st.review.Get() }, func() { st.tableGrid(mode) })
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
						ui.Button(locales.ObjectTreeSelectAll()).Disabled(func() bool { selected, eligible := st.CheckedCount(mode.Get()); return selected == eligible }).Style(s.Height(24), widgets.Fs(11)).
							OnClick(func() {
								if mode.Get() == ToolStructureSync {
									st.selectObjects(true)
								} else {
									st.selectDiffs(true)
								}
							})
						ui.Button(locales.ObjectTreeSelectNone()).Disabled(func() bool { selected, _ := st.CheckedCount(mode.Get()); return selected == 0 }).Style(s.Height(24), widgets.Fs(11)).
							OnClick(func() {
								if mode.Get() == ToolStructureSync {
									st.selectObjects(false)
								} else {
									st.selectDiffs(false)
								}
							})
					})
				}, func() {})

				ui.Column().Style(widgets.Gap(8)).Hidden(func() bool {
					return len(st.TransferRows.Get()) == 0 && len(st.Objects.Get()) == 0 && len(st.Diffs.Get()) == 0
				}).Children(func() {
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
						}).RowHeight(26).Style(s.Height(func() float32 { return float32(34 + min(8, len(st.TransferRows.Get()))*26) }))
					}, func() {})
					ui.Show(func() bool {
						return mode.Get() == ToolStructureSync && len(st.Objects.Get()) > 0
					}, func() {
						ui.Table(st.Objects, func(o services.SchemaObjectDiff) string { return o.Kind + ":" + o.Name },
							[]ui.TableColumn{
								{Title: "", ID: "sel", Width: 52, MinWidth: 48},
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
										ui.Show(func() bool { return st.objectEligible(o) }, func() { ui.Checkbox(sig, "").Disabled(st.Busy.Get) })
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
							}).RowHeight(26).Style(s.Height(func() float32 { return float32(34 + min(8, len(st.Objects.Get()))*26) }))
						ui.Text(locales.ToolsSqlPreview()).Style(widgets.SectionTitle)
						widgets.DDLCode(ui.NewMemo(st.SelectedPreview), locales.ToolsSqlPreview()).
							Style(s.Width(s.Fill), s.Height(140), s.Radius(6), s.BorderWidth(1),
								s.BorderColor(widgets.ColorSeparator), s.Overflow(s.Clip))
					}, func() {})
					ui.Show(func() bool {
						return mode.Get() == ToolDataSync && len(st.Diffs.Get()) > 0
					}, func() {
						detail := ui.NewSignal[*services.DataTableDiff](nil)
						dataDiffDialog(detail)
						ui.Table(st.Diffs, func(d services.DataTableDiff) string { return d.Table }, []ui.TableColumn{
							{Title: "", ID: "sel", Width: 52, MinWidth: 48},
							{Title: locales.ToolsName(), ID: "name", Width: 200, MinWidth: 100},
							{Title: locales.ToolsInserts(), ID: "ins", Width: 70, Align: s.End},
							{Title: locales.ToolsUpdates(), ID: "upd", Width: 70, Align: s.End},
							{Title: locales.ToolsDeletes(), ID: "del", Width: 70, Align: s.End},
							{Title: locales.ToolsSamples(), ID: "samples", Width: 85},
							{Title: locales.ToolsSkipped(), ID: "skipped", Width: 130},
							{Title: locales.ToolsError(), ID: "error", Width: 220, MinWidth: 80},
						}, func(d services.DataTableDiff, col int) {
							switch col {
							case 0:
								if sig := st.DiffChecks[d.Table]; sig != nil {
									ui.Checkbox(sig, "").Label(d.Table).Disabled(func() bool { return st.Busy.Get() || !st.diffEligible(d) })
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
								if len(d.Samples) > 0 {
									ui.Button(strconv.Itoa(len(d.Samples))).Label(d.Table + " · " + locales.ToolsSamples()).OnClick(func() { detail.Set(&d) })
								}
							case 6:
								ui.Text(skipReason(d.Skipped)).Style(widgets.GridPreview).TooltipTruncated()
							case 7:
								ui.Text(d.Error).Style(widgets.GridPreview, s.TextColor(widgets.ColorDanger)).TooltipTruncated()
							}
						}).RowHeight(26).Style(s.Height(func() float32 { return float32(34 + min(8, len(st.Diffs.Get()))*26) }))
					}, func() {})
				})
			})
		})
		ui.Row().Style(widgets.DialogActions, s.NoShrink(true)).Children(func() {
			ui.Button(locales.ToolsBackToTables()).Hidden(func() bool { return !st.review.Get() }).Disabled(st.Busy.Get).OnClick(st.resetResults)
			ui.Text(st.Status).Style(widgets.WelcomeHint, s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated().Selectable()
			ui.Show(func() bool { return st.Busy.Get() }, func() {
				ui.Spinner().Style(s.Width(12), s.Height(12))
				ui.Button(locales.CommonCancel()).OnClick(st.Stop)
			}, func() {
				ui.Button(locales.CommonClose()).OnClick(func() { st.app.DataTool.Set(nil) })
			})
			ui.Show(func() bool { return mode.Get() == ToolTransfer }, func() {
				ui.PrimaryButton(locales.ToolsStart()).Disabled(func() bool {
					return !st.ready() || len(st.Tables.Get()) == 0
				}).OnClick(st.RunTransfer)
			}, func() {})
			ui.Show(func() bool { return mode.Get() != ToolTransfer }, func() {
				ui.PrimaryButton(locales.ToolsCompare()).Hidden(st.review.Get).Disabled(func() bool {
					return !st.ready() || (!st.allTables.Get() && len(st.Tables.Get()) == 0)
				}).OnClick(func() { st.Compare(mode.Peek()) })
				ui.PrimaryButton(locales.ToolsApply()).Hidden(func() bool { return !st.review.Get() }).Disabled(func() bool {
					selected, _ := st.CheckedCount(mode.Get())
					return !st.ready() || selected == 0
				}).OnClick(func() {
					if message := st.confirmApply(mode.Peek()); message != "" {
						confirm.Set(message)
						return
					}
					st.Apply(mode.Peek())
				})
			}, func() {})
		})

	})
	st.watchDatabases(&st.Source)
	st.watchDatabases(&st.Target)
	initial := true
	ui.Watch(st.scope, func(current, previous comparisonScope) {
		if initial {
			initial = false
			st.LoadTableChoices()
			return
		}
		if current.source != previous.source || current.sourceDB != previous.sourceDB {
			st.clearSourceTables()
			st.LoadTableChoices()
		}
		st.resetResults()
	})
	ui.OnCleanup(func() {
		st.tableRequest++
		if st.tableCancel != nil {
			st.tableCancel()
		}
	})
}

func dataDiffDialog(detail *ui.Signal[*services.DataTableDiff]) {
	ui.DialogFor(detail, func(d *services.DataTableDiff, panel ui.Element) {
		panel.Style(widgets.DialogSize(560, 460))
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(d.Table).Style(widgets.DialogTitle).TooltipTruncated()
			ui.Text(locales.ToolsScanned(strconv.FormatInt(d.ScannedSource, 10), strconv.FormatInt(d.ScannedTarget, 10))).Style(widgets.WelcomeHint)
			var lines []string
			for _, sample := range d.Samples {
				line := fmt.Sprintf("%s  %v", strings.ToUpper(sample.Kind), sample.Key)
				if len(sample.Columns) > 0 {
					line += "  ·  " + strings.Join(sample.Columns, ", ")
				}
				lines = append(lines, line)
			}
			ui.ScrollView().Style(s.MaxHeight(240)).Children(func() { ui.Text(strings.Join(lines, "\n")).Selectable() })
			ui.Row().Style(widgets.DialogActions).Children(func() { ui.Button(locales.CommonClose()).OnClick(func() { detail.Set(nil) }) })
		})
	})
}

func skipReason(reason string) string {
	switch reason {
	case "no-primary-key":
		return locales.ToolsNoPrimaryKey()
	case "pk-mismatch":
		return locales.ToolsKeyMismatch()
	case "missing-on-target":
		return locales.ToolsMissingTarget()
	case "no-common-columns":
		return locales.ToolsNoCommonColumns()
	default:
		return reason
	}
}

func (st *DataToolState) connLabel(id string) string { return st.labels[id] }

func (st *DataToolState) watchDatabases(endpoint *toolEndpoint) {
	ui.OnCleanup(func() {
		endpoint.request++
		if endpoint.cancel != nil {
			endpoint.cancel()
		}
	})
	ui.Watch(endpoint.ConnID.Get, func(connID, previous string) {
		if previous != "" {
			endpoint.DB.Set("")
		}
		st.LoadDatabases(endpoint)
	})
}

func (st *DataToolState) clearSourceTables() {
	st.sourceSchema = ""
	st.Tables.Set(nil)
	st.allTables.Set(st.mode != ToolTransfer)
	st.tableRequest++
	st.tableSearch.Set("")
	st.TableOpts.Set(nil)
	st.TableChecks = nil
}

func (st *DataToolState) LoadDatabases(endpoint *toolEndpoint) {
	if endpoint.cancel != nil {
		endpoint.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	endpoint.cancel = cancel
	endpoint.version.Set("")
	endpoint.request++
	request := endpoint.request
	endpoint.Databases.Set(nil)
	connID := endpoint.ConnID.Peek()
	if connections := st.app.Deps.Connections; connID != "" && connections != nil {
		go func() {
			info, err := connections.GetServerInfo(ctx, connID)
			if err == nil && ctx.Err() == nil && info.Version != "" {
				core.Post(st.app, func() {
					if request == endpoint.request {
						endpoint.version.Set(locales.ToolsServerVersion(info.Version))
					}
				})
			}
		}()
	}
	meta := st.app.Deps.Metadata
	if connID == "" || meta == nil {
		return
	}
	go func() {
		dbs, err := meta.ListDatabases(ctx, connID)
		if err == nil {
			core.Post(st.app, func() {
				if request == endpoint.request && connID == endpoint.ConnID.Peek() {
					endpoint.Databases.Set(dbs)
				}
			})
		}
	}()
}

func (st *DataToolState) LoadTableChoices() {
	if st.tableCancel != nil {
		st.tableCancel()
		st.tableCancel = nil
	}
	st.tableErr.Set("")
	st.tableRequest++
	request := st.tableRequest
	st.TableOpts.Set(nil)
	st.tableLoading.Set(false)
	connID, db := st.Source.ConnID.Peek(), strings.TrimSpace(st.Source.DB.Peek())
	if connID == "" || db == "" || st.app.Deps.Metadata == nil {
		return
	}
	st.tableLoading.Set(true)
	meta, schema := st.app.Deps.Metadata, st.sourceSchema
	ctx, cancel := context.WithCancel(context.Background())
	st.tableCancel = cancel
	go func() {
		defer cancel()
		tables, err := meta.ListTables(ctx, connID, db, schema)
		core.Post(st.app, func() {
			if request != st.tableRequest {
				return
			}
			st.tableLoading.Set(false)
			if err != nil {
				st.tableErr.Set(err.Error())
				return
			}
			chosen := map[string]bool{}
			for _, name := range st.Tables.Peek() {
				chosen[name] = true
			}
			names := make([]string, 0, len(tables))
			st.TableChecks = map[string]*ui.Signal[bool]{}
			for _, t := range tables {
				names = append(names, t.Name)
				st.TableChecks[t.Name] = ui.NewSignal(chosen[t.Name] || st.allTables.Peek())
			}
			st.TableOpts.Set(names)
			if st.allTables.Peek() {
				st.Tables.Set(names)
			}
		})
	}()
}

// tableGrid edits the task scope directly. Search only changes the visible rows.
func (st *DataToolState) tableGrid(mode *ui.Signal[int]) {
	matches := ui.NewMemoFunc(st.filteredTableChoices, core.EqualSlices[string])
	size := ui.Current().Size()
	ui.Column().Style(widgets.Gap(6)).Children(func() {
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text(locales.ToolsTables()).Style(widgets.GroupTitle)
			widgets.SearchField(st.tableSearch, locales.ToolsSearchTables(), locales.ToolsSearchTables(), s.MinWidth(110), s.Width(160), s.Grow(1))
			filtered := func() bool { return len(matches.Get()) < len(st.TableOpts.Get()) }
			empty := func() bool { return len(matches.Get()) == 0 }
			ui.Button(func() string {
				if filtered() {
					return locales.ObjectTreeSelectMatches()
				}
				return locales.ToolsSelectTables()
			}).Disabled(empty).OnClick(func() { st.CheckAllTables(true) })
			ui.Button(func() string {
				if filtered() {
					return locales.ObjectTreeClearMatches()
				}
				return locales.ToolsClearTables()
			}).Disabled(empty).OnClick(func() { st.CheckAllTables(false) })
		})
		widgets.GridCheckRows(matches, func(name string) *ui.Signal[bool] { return st.TableChecks[name] }, st.applyTableChoices).
			Style(s.Width(s.Fill), s.Height(func() float32 {
				return max(56, min(280, size.Get().Height-450))
			}))
		ui.Row().Style(widgets.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Show(st.tableLoading.Get, func() { ui.Spinner().Style(s.Width(12), s.Height(12)) })
			ui.Text(func() string {
				switch {
				case st.tableLoading.Get():
					return locales.ObjectTreeLoading()
				case st.tableErr.Get() != "":
					return st.tableErr.Get()
				case strings.TrimSpace(st.Source.DB.Get()) == "":
					return locales.ToolsPickSourceDB()
				case len(st.TableOpts.Get()) == 0:
					return locales.ToolsNoTables()
				case len(matches.Get()) == 0:
					return locales.CommonNoMatches()
				case mode.Get() != ToolTransfer && st.allTables.Get():
					return locales.ToolsAllScopeHint()
				default:
					return locales.ToolsSelectedOf(strconv.Itoa(len(st.Tables.Get())), strconv.Itoa(len(st.TableOpts.Get())))
				}
			}).Style(widgets.ViewStatus, s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
			ui.Show(func() bool { return st.tableErr.Get() != "" }, func() { ui.Button(locales.CtxRefresh()).OnClick(st.LoadTableChoices) })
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
	st.applyTableChoices()
	if on && st.mode != ToolTransfer && strings.TrimSpace(st.tableSearch.Peek()) == "" {
		st.allTables.Set(true)
	}
}

var toolLabel = s.Of(s.Width(64), widgets.Fs(12), s.TextColor(widgets.ColorTextSecondary), s.NoWrap(true))

type comparisonScope struct {
	source, sourceDB, target, targetDB, tables string
	all                                        bool
}

func (st *DataToolState) scope() comparisonScope {
	return comparisonScope{st.Source.ConnID.Get(), st.Source.DB.Get(), st.Target.ConnID.Get(), st.Target.DB.Get(), strings.Join(st.Tables.Get(), "\x00"), st.allTables.Get()}
}

func (st *DataToolState) resetResults() {
	st.review.Set(false)
	st.resultVersion++
	st.resetSelections()
	st.TransferRows.Set(nil)
	st.Objects.Set(nil)
	st.Diffs.Set(nil)
	st.Status.Set("")
}

func (st *DataToolState) batchControl() {
	ui.Row().Style(widgets.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(locales.ToolsBatchSize()).Style(widgets.GroupTitle)
		input := ui.NumberInput(st.batchSize, 1, 10000, 1).Label(locales.ToolsBatchSize())
		input.Input().Style(s.MinWidth(80), s.NoShrink(true))
	})
}

func (st *DataToolState) ready() bool {
	return !st.Busy.Get() && st.Source.ConnID.Get() != "" && st.Target.ConnID.Get() != "" &&
		strings.TrimSpace(st.Source.DB.Get()) != "" && strings.TrimSpace(st.Target.DB.Get()) != "" && !st.SameEndpoint()
}

// SameEndpoint reports that the source and target name the same connection
// and database: overwrite mode truncates the target first, so this would
// erase the very table being copied.
func (st *DataToolState) SameEndpoint() bool {
	return st.Source.ConnID.Get() == st.Target.ConnID.Get() &&
		strings.TrimSpace(st.Source.DB.Get()) == strings.TrimSpace(st.Target.DB.Get())
}

func (st *DataToolState) RunTransfer() {
	if st.Busy.Peek() || st.SameEndpoint() {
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
	tables := st.Tables.Peek()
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
		CreateTable: st.createTable.Peek(), TransferMode: mode, BatchSize: int(st.batchSize.Peek()),
	}
	st.TransferRows.Set(nil)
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
	tables := st.Tables.Peek()
	if len(tables) == 0 && !st.allTables.Peek() {
		st.Status.Set(locales.ToolsNeedTables())
		return
	}
	if st.allTables.Peek() {
		tables = nil
	}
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
				st.Status.Set(locales.ToolsCompared(strconv.Itoa(len(res.Objects))))
			})
		}()
		return
	}
	req := services.DataCompareRequest{
		SourceConnID: src, SourceDB: srcDB, SourceSchema: st.sourceSchema,
		TargetConnID: tgt, TargetDB: tgtDB, Tables: tables, BatchSize: int(st.batchSize.Peek()),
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

func (st *DataToolState) SelectedPreview() string {
	var b strings.Builder
	for _, o := range st.Objects.Get() {
		if !st.objectEligible(o) || !st.ObjChecks[ObjectKey(o)].Get() {
			continue
		}
		fmt.Fprintf(&b, "-- %s (%s)\n%s\n\n", o.Name, o.Status, strings.Join(o.Statements, ";\n"))
	}
	return b.String()
}

func (st *DataToolState) confirmApply(mode int) string {
	target := st.connLabel(st.Target.ConnID.Peek()) + " / " + strings.TrimSpace(st.Target.DB.Peek())
	if mode == ToolStructureSync {
		for _, o := range st.Objects.Peek() {
			if o.Destructive && st.objectEligible(o) && st.ObjectChecked(o) {
				return locales.ToolsConfirmDestructive(target)
			}
		}
	} else if st.allowDelete.Peek() {
		var deletes int64
		for _, d := range st.Diffs.Peek() {
			if st.diffEligible(d) && st.DiffChecked(d) {
				deletes += d.Deletes
			}
		}
		if deletes > 0 {
			return locales.ToolsConfirmDeletes(strconv.FormatInt(deletes, 10), target)
		}
	}
	return ""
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
			if !st.objectEligible(o) || !st.ObjectChecked(o) {
				continue
			}
			statements = append(statements, o.Statements...)
		}
		if len(statements) == 0 {
			st.Status.Set(locales.ToolsNothing())
			return
		}
		req := services.SchemaSyncExecRequest{TargetConnID: tgt, TargetDB: tgtDB, Statements: statements, StopOnError: st.stopOnError.Peek()}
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
		if !st.diffEligible(d) || !st.DiffChecked(d) {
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
		AllowDelete: st.allowDelete.Peek(), BatchSize: int(st.batchSize.Peek()),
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
			st.Status.Set(agent.StrOf(m["table"]) + " · " + locales.ToolsScanned(fmt.Sprint(agent.Int64Of(m["scannedSource"])), fmt.Sprint(agent.Int64Of(m["scannedTarget"]))))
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
	st.review.Set(true)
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
	st.review.Set(true)
	st.resultScope = st.scope()
	checks := make(map[string]*ui.Signal[bool], len(diffs))
	for _, d := range diffs {
		on := st.diffEligible(d)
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
	for _, o := range st.Objects.Peek() {
		st.ObjChecks[ObjectKey(o)].Set(on && st.objectEligible(o))
	}
}

func (st *DataToolState) objectEligible(o services.SchemaObjectDiff) bool {
	return o.Error == "" && o.Status != "same" && len(o.Statements) > 0 && (!o.Destructive || st.Destructive.Get())
}

func (st *DataToolState) diffEligible(d services.DataTableDiff) bool {
	return d.Error == "" && d.Skipped == "" && (d.Inserts > 0 || d.Updates > 0 || (d.Deletes > 0 && st.allowDelete.Get()))
}

func (st *DataToolState) selectDiffs(on bool) {
	for _, d := range st.Diffs.Peek() {
		st.DiffChecks[d.Table].Set(on && st.diffEligible(d))
	}
}

// CheckedCount counts the selected objects or tables.
func (st *DataToolState) CheckedCount(mode int) (selected, total int) {
	if mode == ToolStructureSync {
		objects := st.Objects.Get()
		for _, o := range objects {
			if !st.objectEligible(o) {
				continue
			}
			total++
			if st.ObjChecks[ObjectKey(o)].Get() {
				selected++
			}
		}
		return selected, total
	}
	diffs := st.Diffs.Get()
	for _, d := range diffs {
		if !st.diffEligible(d) {
			continue
		}
		total++
		if st.DiffChecks[d.Table].Get() {
			selected++
		}
	}
	return selected, total
}

// resetSelections clears the selection maps with the results.
func (st *DataToolState) resetSelections() {
	st.ObjChecks = nil
	st.DiffChecks = nil
}

func (st *DataToolState) applyTableChoices() {
	var names []string
	for _, name := range st.TableOpts.Peek() {
		if sig := st.TableChecks[name]; sig != nil && sig.Peek() {
			names = append(names, name)
		}
	}
	st.allTables.Set(false)
	st.Tables.Set(names)
}
