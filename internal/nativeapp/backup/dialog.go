package backup

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func summary(b storage.BackupRecord) string {
	return strings.Join([]string{b.Name, location(b), b.Driver, b.Version, time.Unix(b.Created, 0).Format("2006-01-02 15:04"), display(b.Status), display(b.Consistency)}, " · ")
}
func sourceInfo(b storage.BackupRecord) string {
	return fmt.Sprintf("%s · %s · %s %s", locales.BackupSourceDatabase(), location(b), b.Driver, b.Version)
}
func location(b storage.BackupRecord) string {
	if b.ConnectionName == "" {
		return b.Database
	}
	return b.ConnectionName + " / " + b.Database
}

func byteSize(n int64) string {
	size := float64(n)
	unit := "B"
	for _, next := range []string{"KiB", "MiB", "GiB", "TiB"} {
		if size < 1024 {
			break
		}
		size /= 1024
		unit = next
	}
	return fmt.Sprintf("%.1f %s", size, unit)
}

func archiveInfo(b storage.BackupRecord) string {
	return fmt.Sprintf("%s · %s · %s %d · %s %d", time.Unix(b.Created, 0).Format("2006-01-02 15:04"), byteSize(b.Size), locales.BackupObjects(), b.Objects, locales.BackupRows(), b.Rows)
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
	parts := []string{time.Unix(j.Started, 0).Format("2006-01-02 15:04:05"), display(j.Kind)}
	for _, v := range []string{j.Database, display(j.Status), display(j.Phase)} {
		if v != "" && v != parts[len(parts)-1] {
			parts = append(parts, v)
		}
	}
	parts = append(parts, fmt.Sprintf("%s %d · %s %d · %s · %ds · %s/s", locales.BackupObjects(), j.Objects, locales.BackupRows(), j.Rows, byteSize(j.Bytes), elapsed, byteSize(j.Bytes/max(1, elapsed))))
	return strings.Join(parts, " · ")
}
func jobDetails(j storage.BackupJob) string {
	lines := []string{jobLine(j)}
	for _, v := range []string{j.Message, j.Code, j.Safety, j.Plan, j.Result} {
		if v != "" {
			lines = append(lines, v)
		}
	}
	return strings.Join(lines, "\n")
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
		plan := q.Plan
		msg := fmt.Sprintf("%s\n%s · %s · %s\n%s · %d · %s · %d\n", summary(b), plan.Server, plan.Version, plan.Database, locales.BackupRebuild(), len(plan.Create), locales.BackupRemove(), len(plan.Remove))
		if q.Options.ReplaceDatabase {
			msg += locales.BackupReplaceRisk() + "\n"
		}
		if len(plan.Remove) > 0 && !q.Options.SkipSafety {
			msg += locales.BackupSafety() + "\n"
		}
		if !bridge.ConfirmDestructive(locales.BackupConfirm(), msg+locales.BackupRisk()) {
			return "", nil
		}
		if len(plan.Remove) > 0 && !bridge.ConfirmDestructive(locales.BackupOverwrite(), plan.Server+" · "+plan.Database+"\n"+locales.BackupRemove()+"\n"+strings.Join(plan.Remove, ", ")) {
			return "", nil
		}
		if len(plan.Remove) > 0 && q.Options.SkipSafety && !bridge.ConfirmDestructive(locales.BackupConfirm(), locales.BackupSkipConfirm()) {
			return "", nil
		}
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

func panelSize(panel ui.Element, width float32) {
	c := ui.Current()
	panel.Style(s.Width(width), s.MaxWidth(func() float32 { return max(0, c.Size().Get().Width-c.Theme().Space(6)) }),
		s.MaxHeight(func() float32 { return max(0, c.Size().Get().Height-c.Theme().Space(12)) }), widgets.Gap(12))
}

func row(body func()) {
	ui.Row().Style(widgets.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(body)
}

func Dialog(a *core.App) {
	ui.DialogFor(a.Backup, func(req *services.BackupRequest, panel ui.Element) {
		panelSize(panel, 850)
		c := ui.Current()
		svc := a.Deps.Backups
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		config := ui.NewSignal(settings{})
		defaultFolder := ui.NewSignal("")
		records := ui.NewSignalFunc[[]storage.BackupRecord](nil, core.EqualSlices[storage.BackupRecord])
		jobs := ui.NewSignalFunc[[]storage.BackupJob](nil, core.EqualSlices[storage.BackupJob])
		tab, jobID := ui.NewSignal(0), ui.NewSignal("")
		loaded, busy, pending := ui.NewSignal(false), ui.NewSignal(svc.Busy()), ui.NewSignal(false)
		metrics, status, failed := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(false)
		report := func(msg string) { failed.Set(true); status.Set(msg) }
		refresh := make(chan struct{}, 1)
		requestRefresh := func() {
			select {
			case refresh <- struct{}{}:
			default:
			}
		}
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			folder, folderErr := svc.DefaultDirectory(ctx)
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				if folderErr != nil {
					report(folderErr.Error())
					return
				}
				defaultFolder.Set(folder)
			})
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
					if e == nil {
						records.Set(list)
					}
					if err == nil {
						jobs.Set(tasks)
					}
					loaded.Set(true)
					busy.Set(svc.Busy())
					metrics.Set(strings.ReplaceAll(svc.Metrics(), "N/A", locales.BackupMonitorMissing()))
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
		run := func(q services.BackupRequest, b storage.BackupRecord) {
			if pending.Peek() {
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
					canceled := errors.Is(e, context.Canceled)
					failed.Set(e != nil && !canceled)
					switch {
					case canceled:
						msg = locales.BackupCanceled()
					case e != nil:
						msg = display(q.Action) + " · " + e.Error()
					case msg != "":
						msg = display(q.Action) + " · " + msg
					default:
						msg = locales.BackupCanceled()
					}
					if q.Action == "restore" && e != nil {
						msg += " · " + locales.BackupPartial()
					}
					status.Set(msg)
					busy.Set(svc.Busy())
					requestRefresh()
				})
			}()
		}
		source := newEndpoint(a, req, "")
		name, options := ui.NewSignal(""), ui.NewSignal(false)
		backupOptions(options, config, defaultFolder, svc, func() {
			failed.Set(false)
			status.Set(locales.CommonSaved())
		})
		files := newFileBrowser(a, req, config, records, loaded, pending, run, report)
		ui.Text(locales.BackupTitle()).Style(widgets.DialogTitle)
		ui.Tabs(tab, locales.BackupTab(), locales.BackupUserRestore(), locales.BackupJobs()).Style(widgets.TabRow).OnChange(func() { jobID.Set("") })
		ui.ScrollView().Style(widgets.Gap(10), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool { return tab.Get() == 0 }, func() {
				source.fields(a, locales.BackupSourceDatabase())
				ui.Text(locales.BackupName()).Style(widgets.SectionTitle)
				ui.TextInput(name).Label(locales.BackupName()).Placeholder(locales.BackupAutoName()).Style(s.Width(s.Fill))
				ui.Column().Style(widgets.Gap(6), widgets.Pad(12), s.Background(widgets.ColorChrome), s.Radius(8)).Children(func() {
					row(func() {
						ui.Text(locales.BackupFolder()).Style(widgets.SectionTitle)
						ui.Text(func() string {
							if path := config.Get().folder; path != "" {
								return path
							}
							return defaultFolder.Get()
						}).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
						ui.Button(locales.BackupOptions()).OnClick(func() { options.Set(true) })
					})
					ui.Text(func() string { return config.Get().summary() }).Style(widgets.WelcomeHint)
				})
				ui.Text(locales.BackupWarning()).Style(widgets.WelcomeHint)
			}, func() {})
			ui.Show(func() bool { return tab.Get() == 1 }, files, func() {})
			ui.Show(func() bool { return tab.Get() == 2 }, func() {
				taskList(jobs, jobID, loaded)
				ui.Show(func() bool { return metrics.Get() != "" }, func() { ui.Text(metrics.Get).Style(widgets.WelcomeHint, s.SingleLine(true)).TooltipTruncated() }, func() {})
			}, func() {})
		})
		row(func() {
			ui.Show(func() bool { return busy.Get() || pending.Get() }, func() { ui.Spinner().Style(s.Width(16), s.Height(16)) }, func() {})
			ui.Text(func() string {
				if busy.Get() && !failed.Get() {
					for _, j := range jobs.Get() {
						if runningJob(j) {
							return jobLine(j)
						}
					}
				}
				return status.Get()
			}).Style(widgets.WelcomeHint, s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.When(failed.Get, s.TextColor(widgets.ColorDanger))).TooltipTruncated()
			ui.Show(busy.Get, func() {
				ui.Button(locales.BackupCancelJob()).OnClick(func() {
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
					tab.Set(2)
					jobID.Set("")
					report(locales.BackupChooseJob())
				})
			}, func() {})
			ui.Button(locales.CommonClose()).OnClick(func() { a.Backup.Set(nil) })
			ui.Show(func() bool { return tab.Get() == 0 }, func() {
				ui.PrimaryButton(locales.BackupCreate()).Disabled(func() bool { return pending.Get() || source.incomplete() }).OnClick(func() {
					q := config.Peek().request("create", "")
					q.Connection = source.conn.Peek()
					q.Options.Database = source.db.Peek()
					q.Name = strings.TrimSpace(name.Peek())
					if q.Name == "" {
						q.Name = q.Options.Database + " " + time.Now().Format("2006-01-02 15:04")
					}
					run(q, storage.BackupRecord{})
				})
			}, func() {})
		})
	})
}
