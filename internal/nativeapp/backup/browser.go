package backup

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

type runAction func(services.BackupRequest, storage.BackupRecord)

func newFileBrowser(a *core.App, req *services.BackupRequest, config *ui.Signal[settings], records *ui.Signal[[]storage.BackupRecord], loaded, pending *ui.Signal[bool], run runAction, report func(string)) func() {
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	search, fileState, consistency, origin := ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal(""), ui.NewSignal("")
	selected, rename := ui.NewSignal(""), ui.NewSignal("")
	wizard, export := ui.NewSignal(storage.BackupRecord{}), ui.NewSignal(storage.BackupRecord{})
	restoreDialog(a, req, wizard, config, a.Deps.Backups.Run, run)
	sqlDialog(export, config, run)
	matches := ui.NewMemoFunc(func() []storage.BackupRecord {
		needle := strings.ToLower(strings.TrimSpace(search.Get()))
		var out []storage.BackupRecord
		for _, b := range records.Get() {
			if fileState.Get() != "" && fileState.Get() != b.Status || consistency.Get() != "" && consistency.Get() != b.Consistency || origin.Get() != "" && (origin.Get() == "imported") != b.Imported {
				continue
			}
			if needle == "" || strings.Contains(strings.ToLower(summary(b)+" "+b.Path), needle) {
				out = append(out, b)
			}
		}
		return out
	}, core.EqualSlices[storage.BackupRecord])
	current := ui.NewMemo(func() storage.BackupRecord {
		id := selected.Get()
		for _, b := range matches.Get() {
			if b.ID == id {
				return b
			}
		}
		return storage.BackupRecord{}
	})
	ui.Watch(current.Get, func(b, prev storage.BackupRecord) {
		if b.ID != prev.ID || b.Name != prev.Name {
			rename.Set(b.Name)
		}
		if b.ID == "" {
			selected.Set("")
			return
		}
	})
	action := func(op string) {
		b := current.Peek()
		q := config.Peek().request(op, b.ID)
		switch op {
		case "import":
			b = storage.BackupRecord{}
			q.ID = ""
		case "rename":
			q = services.BackupRequest{Action: op, ID: b.ID, Name: strings.TrimSpace(rename.Peek())}
		case "delete", "forget":
			q = services.BackupRequest{Action: op, ID: b.ID}
		}
		run(q, b)
	}
	unavailable := func() bool { return pending.Get() || current.Get().ID == "" || current.Get().Status == "creating" }
	notReady := func() bool { return unavailable() || current.Get().Status != "ready" }
	height := func() float32 { return min(440, max(224, c.Size().Get().Height-336)) }
	return func() {
		ui.Row().Style(widgets.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			widgets.SearchField(search, locales.BackupSearch(), locales.BackupSearch(), s.Grow(1), s.MinWidth(120), s.Basis(170))
			filter := func(value *ui.Signal[string], title string, opts ...string) {
				ui.SelectNamed(value, append([]string{""}, opts...), func(code string) string {
					if code == "" {
						return title
					}
					return display(code)
				}).Label(title).Style(s.Width(134))
			}
			filter(fileState, locales.BackupAllStatus(), "ready", "missing", "corrupt", "unsupported", "creating", "failed")
			filter(consistency, locales.BackupAllConsistency(), "transactional_snapshot", "inconsistent")
			filter(origin, locales.BackupOrigin(), "local", "imported")
			ui.Button(locales.BackupClearFilters()).Disabled(func() bool {
				return search.Get() == "" && fileState.Get() == "" && consistency.Get() == "" && origin.Get() == ""
			}).OnClick(func() {
				search.Set("")
				fileState.Set("")
				consistency.Set("")
				origin.Set("")
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Height(height), widgets.Gap(12), s.Align(s.Stretch)).Children(func() {
			ui.Column().Style(s.Width(s.Percent(37)), s.MinWidth(0), widgets.Gap(6)).Children(func() {
				row(func() {
					ui.Text(func() string {
						return locales.BackupFileCount(strconv.Itoa(len(matches.Get())), strconv.Itoa(len(records.Get())))
					}).Style(widgets.WelcomeHint, s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
					ui.Button(locales.BackupImport()).Disabled(pending.Get).OnClick(func() { action("import") })
				})
				ui.Show(func() bool { return len(matches.Get()) == 0 }, func() {
					ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Align(s.Center), s.Justify(s.Center), widgets.Gap(8)).Children(func() {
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
					ui.List(matches.Get, func(b storage.BackupRecord) string { return b.ID }, func(b storage.BackupRecord, r ui.ListRow) {
						r.Element().ContextMenu(func(m *ui.Menu) {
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
						})
						kind := locales.BackupLocal()
						if b.Imported {
							kind = locales.BackupImported()
						}
						ui.Column().Style(s.Width(s.Fill), widgets.Gap(2), widgets.Pad(5, 8)).Children(func() {
							row(func() {
								ui.Text(b.Name).Style(widgets.SectionTitle, s.MinWidth(0), s.Grow(1), s.SingleLine(true)).TooltipTruncated()
								ui.Text(byteSize(b.Size)).Style(widgets.WelcomeHint)
							})
							row(func() {
								ui.Text(location(b)).Style(widgets.WelcomeHint, s.MinWidth(0), s.Grow(1), s.SingleLine(true)).TooltipTruncated()
								ui.Text(time.Unix(b.Created, 0).Format("2006-01-02 15:04")).Style(widgets.WelcomeHint)
							})
							ui.Text(kind+" · "+display(b.Status)+" · "+display(b.Consistency)).Style(widgets.WelcomeHint, s.SingleLine(true), s.When(b.Status != "ready" || b.Consistency == "inconsistent", s.TextColor(widgets.ColorDanger))).TooltipTruncated()
						})
					}).RowHeight(70).RowLabel(summary).Select(selected).SelectionColor(widgets.ColorSelectionRow).SelectionTextColor(widgets.ColorTextPrimary).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
				})
				ui.Show(func() bool { return current.Get().Imported }, func() {
					ui.Text(locales.BackupExternal()).Style(widgets.WelcomeHint, s.MaxLines(3)).TooltipTruncated()
				}, func() {})
			})
			ui.Box().Style(s.Width(1), s.Background(widgets.ColorSeparator))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Basis(0), widgets.Gap(5)).Children(func() {
				ui.DynamicOn(current.Get, func(b storage.BackupRecord) { fileDetails(a, b) })
			})
		})
		ui.Row().Style(widgets.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Button(locales.BackupVerify()).Disabled(unavailable).OnClick(func() { action("verify") })
			ui.Button(locales.BackupLocate()).Disabled(unavailable).OnClick(func() { action("locate") })
			ui.Button(locales.BackupCopy()).Disabled(notReady).OnClick(func() { action("copy") })
			ui.Spacer()
			ui.Button(locales.BackupSql()).Disabled(func() bool { return notReady() || !a.Deps.Backups.Supported(current.Get().Driver) }).OnClick(func() { export.Set(current.Peek()) })
			ui.PrimaryButton(locales.BackupRestore()).Disabled(func() bool { return notReady() || !hasConnection(a, current.Get().Driver) }).OnClick(func() { wizard.Set(current.Peek()) })
		})
		ui.Show(func() bool {
			return current.Get().ID != "" && (current.Get().Status != "ready" || !hasConnection(a, current.Get().Driver))
		}, func() {
			ui.Text(func() string {
				if current.Get().Status != "ready" {
					return locales.BackupFileUnavailable()
				}
				return locales.BackupNoConnection()
			}).Style(widgets.WelcomeHint)
		}, func() {})
		ui.Row().Style(widgets.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.TextInput(rename).Label(locales.BackupRename()).Placeholder(locales.BackupRename()).Disabled(unavailable).Style(s.MinWidth(120), s.Grow(1), s.Basis(160))
			ui.Button(locales.BackupRename()).Disabled(func() bool {
				return unavailable() || strings.TrimSpace(rename.Get()) == "" || strings.TrimSpace(rename.Get()) == current.Get().Name
			}).OnClick(func() { action("rename") })
			ui.Button(locales.BackupForget()).Disabled(unavailable).OnClick(func() { action("forget") })
			ui.Button(locales.BackupDelete()).Style(widgets.DangerAction).Disabled(notReady).OnClick(func() { action("delete") })
		})
	}
}

func hasConnection(a *core.App, driver string) bool {
	for _, conn := range a.M.Conns.Get() {
		if conn.Driver == driver && a.Deps.Backups.Supported(driver) {
			return true
		}
	}
	return false
}

func taskList(jobs *ui.Signal[[]storage.BackupJob], jobID *ui.Signal[string], loaded *ui.Signal[bool]) {
	detail := ui.NewSignal("")
	ui.Watch(func() storage.BackupJob {
		id := jobID.Get()
		for _, j := range jobs.Get() {
			if j.ID == id {
				return j
			}
		}
		return storage.BackupJob{}
	}, func(j, _ storage.BackupJob) {
		if j.ID == "" {
			detail.Set("")
			return
		}
		detail.Set(jobDetails(j))
	})
	ui.Show(func() bool { return len(jobs.Get()) == 0 }, func() {
		ui.Text(func() string {
			if !loaded.Get() {
				return locales.BackupLoading()
			}
			return locales.BackupNoJobs()
		}).Style(widgets.WelcomeHint, s.Height(180), s.TextAlign(s.Center))
	}, func() {
		ui.List(jobs.Get, func(j storage.BackupJob) string { return j.ID }, func(j storage.BackupJob, _ ui.ListRow) {
			ui.Row().Style(s.Width(s.Fill), widgets.Gap(10), widgets.Pad(0, 8), s.Align(s.Center), s.Height(36)).Children(func() {
				ui.Text(time.Unix(j.Started, 0).Format("01-02 15:04:05")).Style(widgets.WelcomeHint)
				ui.Text(display(j.Kind)).Style(widgets.SectionTitle)
				ui.Text(j.Database).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
				ui.Text(byteSize(j.Bytes)).Style(widgets.WelcomeHint)
				ui.Text(display(j.Status)).Style(s.When(j.Status == "succeeded", s.TextColor(widgets.ColorSuccess)), s.When(j.Status == "failed" || j.Status == "interrupted", s.TextColor(widgets.ColorDanger)))
			})
		}).RowHeight(36).Select(jobID).SelectionColor(widgets.ColorSelectionRow).SelectionTextColor(widgets.ColorTextPrimary).RowLabel(jobLine).Style(s.Height(216), s.Width(s.Fill))
	})
	ui.Text(locales.BackupTaskDetails()).Style(widgets.SectionTitle)
	ui.TextArea(detail).Placeholder(locales.BackupTaskDetails()).ReadOnly(true).Lines(6, 6).Label(locales.BackupTaskDetails()).Style(s.Width(s.Fill))
}
