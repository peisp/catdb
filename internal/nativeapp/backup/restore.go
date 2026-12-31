package backup

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func planText(plan dbdriver.RestorePlan) string {
	var lines []string
	for _, group := range []struct {
		title string
		names []string
	}{
		{locales.BackupRemove(), plan.Remove}, {locales.BackupRebuild(), plan.Create},
	} {
		lines = append(lines, fmt.Sprintf("%s (%d)", group.title, len(group.names)))
		lines = append(lines, group.names...)
	}
	for _, fk := range plan.ForeignKeys {
		lines = append(lines, fk[0]+"."+fk[1])
	}
	return strings.Join(lines, "\n")
}

func sqlDialog(open *ui.Signal[storage.BackupRecord], config *ui.Signal[settings], run runAction) {
	ui.DialogFor(open, func(b storage.BackupRecord, panel ui.Element) {
		panelSize(panel, 600)
		v := newScope(b)
		ui.Text(locales.BackupSql()).Style(widgets.DialogTitle)
		ui.Text(b.Name + " · " + sourceInfo(b)).Style(s.SingleLine(true)).TooltipTruncated()
		v.fields()
		ui.Text(locales.BackupSqlHint()).Style(widgets.WelcomeHint)
		ui.Row().Style(widgets.DialogActions).Children(func() {
			ui.Button(locales.CommonCancel()).OnClick(func() { open.Set(storage.BackupRecord{}) })
			ui.PrimaryButton(locales.BackupSql()).Disabled(func() bool { return !v.valid() }).OnClick(func() {
				q := config.Peek().request("sql", b.ID)
				q.Options, _ = selection(v.objects, v.mode.Peek(), v.all.Peek(), v.ids.Peek())
				open.Set(storage.BackupRecord{})
				run(q, b)
			})
		})
	})
}

type checkRestore func(context.Context, services.BackupRequest) (dbdriver.RestorePlan, error)

func restoreDialog(a *core.App, req *services.BackupRequest, open *ui.Signal[storage.BackupRecord], config *ui.Signal[settings], check checkRestore, run runAction) {
	ui.DialogFor(open, func(b storage.BackupRecord, panel ui.Element) {
		panelSize(panel, 700)
		c := ui.Current()
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		target := newEndpoint(a, req, b.Driver)
		v := newScope(b)
		overwrite, replace, skip := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
		step := ui.NewSignal(0)
		checking, problem := ui.NewSignal(false), ui.NewSignal("")
		review := ui.NewSignal[*services.BackupRequest](nil)
		closeWizard := func() { cancel(); open.Set(storage.BackupRecord{}) }
		resetPolicy := func() { overwrite.Set(false); replace.Set(false); skip.Set(false) }
		preflight := func() {
			opt, ok := selection(v.objects, v.mode.Peek(), v.all.Peek(), v.ids.Peek())
			if !ok || target.incomplete() || checking.Peek() {
				return
			}
			q := config.Peek().request("preflight", b.ID)
			q.Connection = target.conn.Peek()
			opt.Database = target.db.Peek()
			opt.Overwrite = overwrite.Peek()
			opt.ReplaceDatabase = opt.Overwrite && opt.All && opt.Mode == "full" && replace.Peek()
			opt.SkipSafety = opt.Overwrite && skip.Peek()
			q.Options = opt
			checking.Set(true)
			problem.Set("")
			go func() {
				plan, err := check(ctx, q)
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					checking.Set(false)
					if err != nil {
						problem.Set(locales.BackupPreflight() + " · " + err.Error())
						return
					}
					q.Plan = plan
					q.Action = "restore"
					review.Set(&q)
				})
			}()
		}

		row(func() {
			ui.Text(locales.BackupUserRestore()).Style(widgets.DialogTitle)
			ui.Text(b.Name).Style(widgets.SectionTitle, s.Grow(1), s.MinWidth(0), s.SingleLine(true)).TooltipTruncated()
		})
		ui.ScrollView().Style(widgets.Gap(10), s.MinHeight(0)).Children(func() {
			ui.Column().Style(widgets.Gap(3), widgets.Pad(10, 12), s.Background(widgets.ColorChrome), s.Radius(8)).Children(func() {
				ui.Text(sourceInfo(b)).Style(s.SingleLine(true)).TooltipTruncated()
				ui.Text(archiveInfo(b)+" · "+display(b.Consistency)).Style(widgets.WelcomeHint, s.SingleLine(true)).TooltipTruncated()
				ui.Text(b.Path).Style(widgets.WelcomeHint, s.SingleLine(true)).TooltipTruncated()
			})
			if b.Imported {
				ui.Text(locales.BackupExternal()).Style(widgets.WelcomeHint)
			}
			ui.Show(func() bool { return review.Get() != nil }, func() {
				q := review.Peek()
				ui.Text(locales.BackupReview()).Style(widgets.SectionTitle)
				ui.Text(target.names[q.Connection] + " / " + q.Plan.Database + " · " + modeLabel(q.Options.Mode)).Style(s.SingleLine(true)).TooltipTruncated()
				ui.Text(q.Plan.Server+" · "+q.Plan.Version).Style(widgets.WelcomeHint, s.SingleLine(true)).TooltipTruncated()
				ui.TextArea(ui.NewSignal(planText(q.Plan))).ReadOnly(true).Lines(6, 6).Label(locales.BackupReview()).Style(s.Width(s.Fill))
				if q.Options.ReplaceDatabase {
					ui.Text(locales.BackupReplaceRisk()).Style(s.TextColor(widgets.ColorDanger))
				}
				if len(q.Plan.Remove) > 0 {
					if q.Options.SkipSafety {
						ui.Text(locales.BackupNoSafety()).Style(s.TextColor(widgets.ColorDanger))
					} else {
						ui.Text(locales.BackupSafety())
					}
				}
			}, func() {
				ui.Tabs(step, locales.BackupTargetStep(), locales.BackupScopeStep(), locales.BackupConflictStep()).Style(widgets.TabRow).Disabled(checking.Get).OnChange(func() { problem.Set(""); resetPolicy() })
				ui.Show(func() bool { return step.Get() == 0 }, func() {
					target.fields(a, locales.BackupTarget())
					ui.Show(func() bool {
						return b.Connection != "" && target.conn.Get() == b.Connection && strings.EqualFold(target.db.Get(), b.Database)
					}, func() {
						ui.Text(locales.BackupSameDatabase()).Style(widgets.WelcomeHint, s.TextColor(widgets.ColorDanger))
					}, func() {})
				}, func() {})
				ui.Show(func() bool { return step.Get() == 1 }, v.fields, func() {})
				ui.Show(func() bool { return step.Get() == 2 }, func() {
					ui.Text(func() string {
						if target.incomplete() {
							return locales.BackupChooseDatabase()
						}
						if !v.valid() {
							return locales.BackupInvalidIds()
						}
						count := locales.BackupAll()
						if !v.all.Get() {
							count = locales.BackupSelected(strconv.Itoa(strings.Count(v.ids.Get(), ",")+1), strconv.Itoa(len(v.objects)))
						}
						return target.names[target.conn.Get()] + " / " + target.db.Get() + " · " + modeLabel(v.mode.Get()) + " · " + count
					}).Style(widgets.SectionTitle, s.SingleLine(true)).TooltipTruncated()
					ui.Checkbox(overwrite, locales.BackupOverwrite()).Disabled(checking.Get).OnChange(func() { replace.Set(false); skip.Set(false); problem.Set("") })
					ui.Show(overwrite.Get, func() {
						ui.Checkbox(replace, locales.BackupReplace()).Disabled(func() bool { return checking.Get() || !v.all.Get() || v.mode.Get() != "full" }).OnChange(func() { problem.Set("") })
						ui.Show(replace.Get, func() {
							ui.Text(locales.BackupReplaceRisk()).Style(widgets.WelcomeHint, s.TextColor(widgets.ColorDanger))
						}, func() {})
						ui.Checkbox(skip, locales.BackupSkip()).Disabled(checking.Get).OnChange(func() { problem.Set("") })
						ui.Text(func() string {
							if skip.Get() {
								return locales.BackupNoSafety()
							}
							return locales.BackupSafety()
						}).Style(widgets.WelcomeHint, s.When(skip.Get, s.TextColor(widgets.ColorDanger)))
					}, func() { ui.Text(locales.BackupNoConflict()).Style(widgets.WelcomeHint) })
					ui.Show(func() bool { return problem.Get() != "" }, func() { ui.Text(problem.Get).Style(s.TextColor(widgets.ColorDanger)) }, func() {})
				}, func() {})
			})
			ui.Text(locales.BackupPartialRisk()).Style(widgets.WelcomeHint)
		})
		row(func() {
			ui.Button(locales.CommonCancel()).OnClick(closeWizard)
			ui.Spacer()
			ui.Show(checking.Get, func() { ui.Spinner().Style(s.Width(16), s.Height(16)) }, func() {})
			ui.Button(locales.BackupPrevious()).Disabled(func() bool { return checking.Get() || step.Get() == 0 }).OnClick(func() {
				if review.Peek() != nil {
					review.Set(nil)
					return
				}
				resetPolicy()
				problem.Set("")
				step.Set(step.Peek() - 1)
			})
			ui.PrimaryButton(func() string {
				if review.Get() != nil {
					return locales.BackupStartRestore()
				}
				if checking.Get() {
					return locales.BackupRunning()
				}
				if step.Get() == 2 {
					return locales.BackupReviewStep()
				}
				return locales.BackupForward()
			}).Disabled(func() bool { return checking.Get() || target.incomplete() || step.Get() > 0 && !v.valid() }).OnClick(func() {
				if q := review.Peek(); q != nil {
					closeWizard()
					run(*q, b)
					return
				}
				if step.Peek() < 2 {
					resetPolicy()
					step.Set(step.Peek() + 1)
					return
				}
				preflight()
			})
		})
	})
}
