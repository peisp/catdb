package backup

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/egoist/mygo"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func summary(b storage.BackupRecord) string {
	return strings.Join([]string{b.Name, b.ConnectionName, b.Database, b.Driver, b.Version, time.Unix(b.Created, 0).Format("2006-01-02 15:04"), display(b.Status), display(b.Consistency)}, " · ")
}
func sourceInfo(b storage.BackupRecord) string {
	return fmt.Sprintf("%s · %s / %s · %s %s", locales.BackupSourceDatabase(), b.ConnectionName, b.Database, b.Driver, b.Version)
}
func archiveInfo(b storage.BackupRecord) string {
	size := float64(b.Size)
	unit := "B"
	for _, next := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if size < 1024 {
			break
		}
		size /= 1024
		unit = next
	}
	return fmt.Sprintf("%s · %.1f %s · %s %d · %s %d", time.Unix(b.Created, 0).Format("2006-01-02 15:04"), size, unit, locales.BackupObjects(), b.Objects, locales.BackupRows(), b.Rows)
}
func details(b storage.BackupRecord) string {
	var meta struct{ Objects, Mixed []string }
	_ = json.Unmarshal([]byte(b.Metadata), &meta)
	v := strings.Join([]string{b.Name, sourceInfo(b), archiveInfo(b), display(b.Status) + " · " + display(b.Consistency), b.Path, "SHA-256 " + b.Hash, strings.Join(meta.Mixed, ", "), strings.Join(meta.Objects, "\n")}, "\n")
	if b.Imported {
		v = locales.BackupExternal() + "\n" + v
	}
	return v
}

func runningJob(j storage.BackupJob) bool {
	switch j.Status {
	case "queued", "running", "preflight", "finalizing":
		return true
	}
	return false
}

func jobLine(j storage.BackupJob) string {
	end := j.Finished
	if end == 0 {
		end = time.Now().Unix()
	}
	elapsed := max(0, end-j.Started)
	return fmt.Sprintf("%s · %s · %s · %s · %s · %s %d · %s %d · %d B · %ds · %d B/s", time.Unix(j.Started, 0).Format("15:04:05"), display(j.Kind), j.Database, display(j.Status), display(j.Phase), locales.BackupObjects(), j.Objects, locales.BackupRows(), j.Rows, j.Bytes, elapsed, j.Bytes/max(1, elapsed))
}
func jobDetails(j storage.BackupJob) string {
	return strings.Join([]string{jobLine(j), j.Message, j.Code, j.Safety, j.Plan, j.Result}, "\n")
}

func execute(svc *services.BackupService, q services.BackupRequest, b storage.BackupRecord) (string, error) {
	ctx := context.Background()
	var err error
	switch q.Action {
	case "create":
		if q.Mixed && !bridge.ConfirmDestructive(locales.BackupCreate(), locales.BackupRiskMixed()) {
			return "", nil
		}
	case "import", "locate":
		q.Path, err = bridge.OpenFileSimple(locales.BackupTitle(), []bridge.SimpleFilter{{DisplayName: locales.BackupRecords(), Pattern: "*.catdbbackup"}})
	case "copy", "sql":
		ext := ".catdbbackup"
		if q.Action == "sql" {
			ext = ".sql"
		}
		q.Path, err = bridge.SaveFileSimple(locales.BackupTitle(), b.ID+ext, nil)
	case "delete", "forget":
		op := locales.BackupDelete()
		if q.Action == "forget" {
			op = locales.BackupForget()
		}
		if !bridge.ConfirmDestructive(locales.BackupConfirm(), op+"\n"+b.Path) {
			return "", nil
		}
	case "restore":
		q.Action = "preflight"
		plan, e := svc.Run(ctx, q)
		if e != nil {
			return "", e
		}
		msg := fmt.Sprintf("%s · %s · %s\n%s\n%s\n%s\n%s\n", plan.Server, plan.Version, plan.Database, locales.BackupRebuild(), strings.Join(plan.Create, ", "), locales.BackupRemove(), strings.Join(plan.Remove, ", "))
		if q.Options.ReplaceDatabase {
			msg = locales.BackupReplace() + "\n" + msg
		}
		for _, fk := range plan.ForeignKeys {
			msg += fk[0] + "." + fk[1] + "\n"
		}
		if len(plan.Remove) > 0 && !q.Options.SkipSafety {
			msg += locales.BackupSafety() + "\n"
		}
		msg = summary(b) + "\n" + msg
		if !bridge.ConfirmDestructive(locales.BackupConfirm(), msg+locales.BackupRisk()) {
			return "", nil
		}
		if len(plan.Remove) > 0 && !bridge.ConfirmDestructive(locales.BackupOverwrite(), plan.Server+" · "+plan.Database+"\n"+locales.BackupRemove()+"\n"+strings.Join(plan.Remove, ", ")) {
			return "", nil
		}
		if len(plan.Remove) > 0 && q.Options.SkipSafety && !bridge.ConfirmDestructive(locales.BackupConfirm(), locales.BackupSkipConfirm()) {
			return "", nil
		}
		q.Plan = plan
		q.Action = "restore"
	}
	if err != nil {
		return "", err
	}
	if q.Path == "" && (q.Action == "copy" || q.Action == "sql" || q.Action == "import" || q.Action == "locate") {
		return "", nil
	}
	_, err = svc.Run(ctx, q)
	if err != nil {
		return "", err
	}
	return locales.BackupDone(), nil
}

func Dialog(a *core.App) {
	ui.DialogFor(a.Backup, func(req *services.BackupRequest, panel ui.Element) {
		c := ui.Current()
		panel.Style(s.Width(850), s.MaxHeight(func() float32 { return c.Size().Get().Height - c.Theme().Space(6) }))
		svc := a.Deps.Backups
		source := newEndpoint(a, req)
		target := newEndpoint(a, req)
		name, root := ui.NewSignal(""), ui.NewSignal("")
		rename := ui.NewSignal("")
		options := ui.NewSignal(false)
		rate, timeout := ui.NewSignal(""), ui.NewSignal("")
		mixed, store := ui.NewSignal(false), ui.NewSignal(false)
		mode, ids, all := ui.NewSignal("full"), ui.NewSignal(""), ui.NewSignal(true)
		replace := ui.NewSignal(false)
		overwrite, skip := ui.NewSignal(false), ui.NewSignal(false)
		records := ui.NewSignalFunc[[]storage.BackupRecord](nil, core.EqualSlices[storage.BackupRecord])
		jobs := ui.NewSignalFunc[[]storage.BackupJob](nil, core.EqualSlices[storage.BackupJob])
		search, status, detail := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
		selected := ui.NewSignal(storage.BackupRecord{})
		tab := ui.NewSignal(0)
		picker, wizard := ui.NewSignal(false), ui.NewSignal(false)
		fileState, consistency, origin := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
		jobID := ui.NewSignal("")
		objectPicker(picker, selected, all, ids, mode)
		busy := ui.NewSignal(svc.Busy())
		pending, loaded, failed := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
		report := func(msg string) { failed.Set(true); status.Set(msg) }

		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)

		metrics := ui.NewSignal("")
		refresh := make(chan struct{}, 1)
		go func() {
			folder, err := svc.DefaultDirectory(ctx)
			if err == nil && folder != "" {
				c.Post(func() {
					if ctx.Err() == nil && root.Peek() == "" {
						root.Set(folder)
					}
				})
			}
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				list, e := svc.Records(ctx)
				tasks, err := svc.Jobs(ctx)
				if ctx.Err() != nil {
					return
				}
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					metrics.Set(strings.ReplaceAll(svc.Metrics(), "N/A", locales.BackupMonitorMissing()))
					loaded.Set(true)
					records.Set(list)
					jobs.Set(tasks)
					if b := selected.Peek(); b.ID != "" {
						for _, current := range list {
							if current.ID == b.ID && current != b {
								selected.Set(current)
								if tab.Peek() == 1 {
									detail.Set(details(current))
								}
								break
							}
						}
					}
					if id := jobID.Peek(); id != "" {
						for _, j := range tasks {
							if j.ID == id {
								detail.Set(jobDetails(j))
								break
							}
						}
					}
					busy.Set(svc.Busy())
					if e != nil {
						report(e.Error())
					} else if err != nil {
						report(err.Error())
					}
				})
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				case <-refresh:
				}
			}
		}()
		run := func(action string) {
			b := selected.Peek()
			endpoint := target
			if action == "create" {
				endpoint = source
			}
			q := services.BackupRequest{
				Action: action, ID: b.ID, Name: name.Peek(), Connection: endpoint.conn.Peek(),
				Directory: root.Peek(), Mixed: mixed.Peek(), Store: store.Peek(),
				Options: dbdriver.RestoreOptions{
					Database: endpoint.db.Peek(), Mode: mode.Peek(), All: all.Peek(),
					Overwrite:       overwrite.Peek(),
					ReplaceDatabase: replace.Peek() && overwrite.Peek() && all.Peek() && mode.Peek() == "full",
					SkipSafety:      skip.Peek() && overwrite.Peek(),
				},
			}
			if action == "rename" {
				q.Name = rename.Peek()
			}
			if action == "create" && strings.TrimSpace(q.Name) == "" {
				q.Name = q.Options.Database + " " + time.Now().Format("2006-01-02 15:04")
			}
			if action != "rename" && action != "forget" && action != "delete" {
				for sig, dest := range map[*ui.Signal[string]]*int{rate: &q.MiBPerSecond, timeout: &q.TimeoutSeconds} {
					if sig.Peek() != "" {
						v, e := strconv.Atoi(sig.Peek())
						if e != nil || v < 0 || (sig == rate && v > 1<<20) || (sig == timeout && v > 31536000) {
							report(locales.BackupInvalidLimits())
							return
						}
						*dest = v
					}
				}
			}
			if !q.Options.All && (action == "restore" || action == "sql") {
				for _, v := range strings.Split(ids.Peek(), ",") {
					id, e := strconv.ParseUint(strings.TrimSpace(v), 10, 64)
					if e != nil || id == 0 {
						report(locales.BackupInvalidIds())
						return
					}
					q.Options.IDs = append(q.Options.IDs, id)
				}
			}
			if (action == "create" || action == "restore") && endpoint.incomplete() {
				report(locales.BackupChooseDatabase())
				return
			}
			pending.Set(true)
			failed.Set(false)
			status.Set(locales.BackupRunning())
			go func() {
				msg, e := execute(svc, q, b)
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					pending.Set(false)
					failed.Set(e != nil)
					if e == context.Canceled {
						failed.Set(false)
						msg = locales.BackupCanceled()
					} else if e != nil {
						msg = display(action) + " · " + e.Error()
						if action == "restore" {
							msg += " · " + locales.BackupPartial()
						}
					} else if msg != "" {
						msg = display(action) + " · " + msg
						if (action == "forget" || action == "delete") && selected.Peek().ID == b.ID {
							selected.Set(storage.BackupRecord{})
							rename.Set("")
							detail.Set("")
						}
					} else {
						msg = locales.BackupCanceled()
					}
					status.Set(msg)
					busy.Set(svc.Busy())
					select {
					case refresh <- struct{}{}:
					default:
					}
				})
			}()
		}
		button := func(label, action string) {
			ui.Button(label).Disabled(func() bool {
				if pending.Get() {
					return true
				}
				if action == "import" {
					return false
				}
				b := selected.Get()
				return b.ID == "" || (action == "rename" && (strings.TrimSpace(rename.Get()) == "" || rename.Get() == b.Name)) || (action == "sql" || action == "copy") && b.Status != "ready"
			}).OnClick(func() { run(action) })
		}
		input := func(sig *ui.Signal[string], label string) {
			ui.TextInput(sig).Label(label).Placeholder(label).Style(s.Grow(1), s.MinWidth(0))
		}
		row := func(body func()) { ui.Row().Style(widgets.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(body) }
		scope := func() {
			ui.SelectNamed(mode, []string{"full", "schema", "data"}, func(v string) string {
				return map[string]string{"full": locales.BackupFull(), "schema": locales.BackupSchema(), "data": locales.BackupData()}[v]
			}).Style(s.Width(165)).OnChange(func() { all.Set(true); ids.Set("") })
			ui.Checkbox(all, locales.BackupAll())
			ui.Button(locales.BackupPick()).Disabled(func() bool { return selected.Get().ID == "" }).OnClick(func() { picker.Set(true) })
			ui.TextInput(ids).Placeholder(locales.BackupIds()).Label(locales.BackupIds()).Disabled(all.Get).Style(s.MinWidth(0), s.Grow(1))
		}
		ui.DialogFor(wizard, func(_ bool, box ui.Element) {
			box.Style(s.Width(680))
			step := ui.NewSignal(0)
			ui.Column().Style(widgets.Gap(12)).Children(func() {
				ui.Text(locales.BackupUserRestore()).Style(widgets.DialogTitle)
				b := selected.Peek()
				ui.Text(b.Name).Style(s.SingleLine(true)).TooltipTruncated()
				ui.Text(sourceInfo(b))
				ui.Text(archiveInfo(b))
				ui.Text(b.Path).Style(widgets.WelcomeHint, s.SingleLine(true)).TooltipTruncated()
				if b.Imported {
					ui.Text(locales.BackupExternal()).Style(widgets.WelcomeHint)
				}
				ui.Tabs(step, locales.BackupTargetStep(), locales.BackupScopeStep(), locales.BackupConflictStep()).Style(widgets.TabRow)
				ui.Show(func() bool { return step.Get() == 0 }, func() {
					target.fields(a)
				}, func() {})
				ui.Show(func() bool { return step.Get() == 1 }, func() { row(scope) }, func() {})
				ui.Show(func() bool { return step.Get() == 2 }, func() {
					ui.Checkbox(overwrite, locales.BackupOverwrite())
					ui.Checkbox(replace, locales.BackupReplace()).Disabled(func() bool { return !overwrite.Get() || !all.Get() || mode.Get() != "full" })
					ui.Checkbox(skip, locales.BackupSkip()).Disabled(func() bool { return !overwrite.Get() })
					ui.Text(func() string {
						if !overwrite.Get() {
							return locales.BackupNoConflict()
						}
						if skip.Get() {
							return locales.BackupSkipConfirm()
						}
						return locales.BackupSafety()
					})
				}, func() {})
				ui.Text(locales.BackupPartialRisk()).Style(widgets.WelcomeHint)
				row(func() {
					ui.Button(locales.CommonCancel()).OnClick(func() { wizard.Set(false) })
					ui.Spacer()
					ui.Button(locales.BackupPrevious()).Disabled(func() bool { return step.Get() == 0 }).OnClick(func() { step.Set(step.Peek() - 1) })
					ui.PrimaryButton(func() string {
						if step.Get() == 2 {
							return locales.BackupReviewStep()
						}
						return locales.BackupForward()
					}).Disabled(func() bool {
						return target.incomplete() || step.Get() > 0 && !all.Get() && strings.TrimSpace(ids.Get()) == ""
					}).OnClick(func() {
						if step.Peek() < 2 {
							step.Set(step.Peek() + 1)
							return
						}
						wizard.Set(false)
						run("restore")
					})
				})
			})
		})
		ui.ScrollView().Style(widgets.Gap(10), s.MinHeight(0)).Children(func() {
			row(func() {
				ui.Text(locales.BackupTitle()).Style(widgets.DialogTitle)
				ui.Text(locales.BackupWarning()).Style(widgets.WelcomeHint)
			})
			ui.Tabs(tab, locales.BackupTab(), locales.BackupUserRestore(), locales.BackupJobs()).Style(widgets.TabRow).OnChange(func() {
				jobID.Set("")
				detail.Set("")
				if tab.Peek() == 1 && selected.Peek().ID != "" {
					detail.Set(details(selected.Peek()))
				}
			})
			ui.Show(func() bool { return tab.Get() == 0 }, func() {
				source.fields(a)
				row(func() {
					input(name, locales.BackupName())
					ui.Button(locales.BackupOptions()).OnClick(func() { options.Set(true) })
					ui.PrimaryButton(locales.BackupCreate()).Disabled(func() bool { return pending.Get() || source.incomplete() }).OnClick(func() { run("create") })
				})
				ui.DialogFor(options, func(_ bool, box ui.Element) {
					box.Style(s.Width(620))
					ui.Column().Style(widgets.Gap(12)).Children(func() {
						ui.Text(locales.BackupOptions()).Style(widgets.DialogTitle)
						row(func() {
							input(root, locales.BackupRoot())
							ui.Button(locales.BackupRemember()).OnClick(func() {
								path := root.Peek()
								go func() {
									e := svc.SetDefaultDirectory(ctx, path)
									c.Post(func() {
										if ctx.Err() != nil {
											return
										}
										options.Set(false)
										if e != nil {
											report(e.Error())
										} else {
											failed.Set(false)
											status.Set(locales.CommonSaved())
										}
									})
								}()
							})
						})
						row(func() { input(rate, locales.BackupLimit()); input(timeout, locales.BackupTimeout()) })
						ui.Checkbox(mixed, locales.BackupMixed())
						ui.Checkbox(store, locales.BackupStore())
						row(func() { ui.Spacer(); ui.Button(locales.CommonClose()).OnClick(func() { options.Set(false) }) })
					})
				})
			}, func() {})
			ui.Show(func() bool { return tab.Get() != 0 }, func() {
				ui.Show(func() bool { return tab.Get() == 1 }, func() {
					row(func() { ui.Text(locales.BackupRecords()); ui.Spacer(); button(locales.BackupImport(), "import") })
					row(func() {
						widgets.SearchField(search, locales.BackupSearch(), locales.BackupSearch(), s.Grow(1), s.MinWidth(0))
						filter := func(value *ui.Signal[string], title string, opts ...string) {
							ui.SelectNamed(value, append([]string{""}, opts...), func(code string) string {
								if code == "" {
									return title
								}
								return display(code)
							}).Label(title).Style(s.Width(146))
						}
						filter(fileState, locales.BackupAllStatus(), "ready", "missing", "corrupt", "unsupported", "creating", "failed")
						filter(consistency, locales.BackupAllConsistency(), "transactional_snapshot", "inconsistent")
						filter(origin, locales.BackupOrigin(), "local", "imported")
					})
					matches := func() []storage.BackupRecord {
						var out []storage.BackupRecord
						for _, b := range records.Get() {
							if fileState.Get() != "" && fileState.Get() != b.Status || consistency.Get() != "" && consistency.Get() != b.Consistency || origin.Get() != "" && (origin.Get() == "imported") != b.Imported {
								continue
							}
							if strings.Contains(strings.ToLower(summary(b)), strings.ToLower(search.Get())) {
								out = append(out, b)
							}
						}
						return out
					}
					ui.Watch(func() bool {
						id := selected.Get().ID
						if id == "" {
							return false
						}
						for _, b := range matches() {
							if b.ID == id {
								return false
							}
						}
						return true
					}, func(hidden, _ bool) {
						if hidden {
							selected.Set(storage.BackupRecord{})
							rename.Set("")
							detail.Set("")
						}
					})
					ui.Show(func() bool { return len(matches()) == 0 }, func() {
						ui.Column().Style(s.Height(130), s.Align(s.Center), s.Justify(s.Center), widgets.Gap(8)).Children(func() {
							widgets.PaneIcon(widgets.Icons.Backup)
							ui.Text(func() string {
								if !loaded.Get() {
									return locales.BackupLoading()
								}
								if len(records.Get()) == 0 {
									return locales.BackupEmpty()
								}
								return locales.BackupNoMatches()
							}).Style(widgets.WelcomeHint)
						})
					}, func() {
						ui.List(matches, func(b storage.BackupRecord) string { return b.ID + b.Path + summary(b) }, func(b storage.BackupRecord, _ ui.ListRow) {
							ui.Button(summary(b)).ContextMenu(func(m *ui.Menu) {
								m.Item(locales.BackupReveal()).OnClick(func() {
									go func() {
										if err := mygo.Shell.RevealItem(b.Path); err != nil {
											c.Post(func() {
												if ctx.Err() == nil {
													report(err.Error())
												}
											})
										}
									}()
								})
							}).Style(s.Width(s.Fill), s.Height(30), s.When(func() bool { return selected.Get().ID == b.ID }, s.Background(widgets.ColorAccentSoft))).OnClick(func() {
								selected.Set(b)
								rename.Set(b.Name)
								detail.Set(details(b))
								ids.Set("")
								all.Set(true)
								overwrite.Set(false)
								replace.Set(false)
								skip.Set(false)
							})
						}).RowHeight(30).Style(s.Height(130))
					})
					row(func() {
						button(locales.BackupVerify(), "verify")
						button(locales.BackupCopy(), "copy")
						button(locales.BackupLocate(), "locate")
						ui.TextInput(rename).Label(locales.BackupRename()).Placeholder(locales.BackupRename()).Disabled(func() bool { return selected.Get().ID == "" }).Style(s.MinWidth(0), s.Grow(1))
						button(locales.BackupRename(), "rename")
						button(locales.BackupForget(), "forget")
						button(locales.BackupDelete(), "delete")
					})
					row(func() {
						scope()
						button(locales.BackupSql(), "sql")
						ui.PrimaryButton(locales.BackupRestore()).Disabled(func() bool { return pending.Get() || len(target.ids) == 0 || selected.Get().Status != "ready" }).OnClick(func() { overwrite.Set(false); skip.Set(false); replace.Set(false); wizard.Set(true) })
					})
				}, func() {
					ui.Show(func() bool { return loaded.Get() && len(jobs.Get()) == 0 }, func() { ui.Text(locales.BackupNoJobs()).Style(widgets.WelcomeHint, s.Height(245)) }, func() {
						ui.List(jobs.Get, func(j storage.BackupJob) string { return j.ID + jobLine(j) }, func(j storage.BackupJob, _ ui.ListRow) {
							ui.Button(jobLine(j)).Style(s.Width(s.Fill), s.Height(30), s.When(func() bool { return jobID.Get() == j.ID }, s.Background(widgets.ColorAccentSoft))).OnClick(func() {
								jobID.Set(j.ID)
								detail.Set(jobDetails(j))
							})
						}).RowHeight(30).Style(s.Height(245))
					})
				})
				ui.Show(func() bool { return metrics.Get() != "" }, func() { ui.Text(metrics.Get).Style(widgets.WelcomeHint, s.SingleLine(true)).TooltipTruncated() }, func() {})
				ui.Show(func() bool { return tab.Get() == 1 }, func() {
					ui.TextArea(detail).Placeholder(locales.BackupSelectFile()).ReadOnly(true).Lines(4, 4).Label(locales.BackupDetails()).Style(s.Width(s.Fill))
				}, func() {
					ui.TextArea(detail).Placeholder(locales.BackupTaskDetails()).ReadOnly(true).Lines(4, 4).Label(locales.BackupTaskDetails()).Style(s.Width(s.Fill))
				})
			}, func() {})
		})
		row(func() {
			ui.Text(func() string {
				if !failed.Get() && busy.Get() {
					for _, j := range jobs.Get() {
						if runningJob(j) {
							return jobLine(j)
						}
					}
				}
				return status.Get()
			}).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.When(failed.Get, s.TextColor(widgets.ColorDanger))).TooltipTruncated()
			ui.Button(locales.BackupCancelJob()).Disabled(func() bool { return !busy.Get() }).OnClick(func() {
				var running []string
				for _, j := range jobs.Peek() {
					if runningJob(j) {
						if j.ID == jobID.Peek() {
							svc.CancelJob(j.ID)
							return
						}
						if j.Kind != "safety" {
							running = append(running, j.ID)
						}
					}
				}
				if jobID.Peek() == "" && len(running) == 1 {
					svc.CancelJob(running[0])
					return
				}
				jobID.Set("")
				tab.Set(2)
				detail.Set(locales.BackupChooseJob())
			})
			ui.Button(locales.CommonClose()).OnClick(func() { a.Backup.Set(nil) })
		})
	})
}
