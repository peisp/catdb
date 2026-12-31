package backup

import (
	"context"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/services"
	"catdb/locales"
)

type settings struct {
	folder        string
	rate, timeout int
	mixed, store  bool
}

func (v settings) request(action, id string) services.BackupRequest {
	return services.BackupRequest{Action: action, ID: id, Directory: v.folder, MiBPerSecond: v.rate, TimeoutSeconds: v.timeout, Mixed: v.mixed, Store: v.store}
}

func (v settings) summary() string {
	policy, compression := locales.BackupDefaultPolicy(), locales.BackupCompressed()
	if v.mixed {
		policy = locales.BackupMixed()
	}
	if v.store {
		compression = locales.BackupStore()
	}
	parts := []string{policy, compression}
	if v.rate > 0 {
		parts = append(parts, strconv.Itoa(v.rate)+" MiB/s")
	}
	if v.timeout > 0 {
		parts = append(parts, strconv.Itoa(v.timeout)+" s")
	}
	return strings.Join(parts, "  ·  ")
}

func parseLimit(input string, limit int) (int, bool) {
	input = strings.TrimSpace(input)
	if input == "" {
		return 0, true
	}
	n, err := strconv.Atoi(input)
	return n, err == nil && n >= 0 && n <= limit
}

func backupOptions(open *ui.Signal[bool], active *ui.Signal[settings], defaultFolder *ui.Signal[string], svc *services.BackupService, saved func()) {
	ui.DialogFor(open, func(_ bool, panel ui.Element) {
		panelSize(panel, 620)
		c := ui.Current()
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		v := active.Peek()
		if v.folder == "" {
			v.folder = defaultFolder.Peek()
		}
		folder := ui.NewSignal(v.folder)
		rate, timeout := ui.NewSignal(strconv.Itoa(v.rate)), ui.NewSignal(strconv.Itoa(v.timeout))
		mixed, store := ui.NewSignal(v.mixed), ui.NewSignal(v.store)
		message, working := ui.NewSignal(""), ui.NewSignal(false)
		invalid := func() bool {
			_, a := parseLimit(rate.Get(), 1<<20)
			_, b := parseLimit(timeout.Get(), 31536000)
			return !a || !b
		}
		apply := func(remember bool) {
			if invalid() || working.Peek() {
				return
			}
			draft := settings{folder: folder.Peek(), mixed: mixed.Peek(), store: store.Peek()}
			draft.rate, _ = parseLimit(rate.Peek(), 1<<20)
			draft.timeout, _ = parseLimit(timeout.Peek(), 31536000)
			if !remember {
				active.Set(draft)
				open.Set(false)
				return
			}
			working.Set(true)
			go func() {
				err := svc.SetDefaultDirectory(ctx, draft.folder)
				var path string
				if err == nil {
					path, err = svc.DefaultDirectory(ctx)
				}
				c.Post(func() {
					if ctx.Err() != nil {
						return
					}
					working.Set(false)
					if err != nil {
						message.Set(err.Error())
						return
					}
					defaultFolder.Set(path)
					active.Set(draft)
					saved()
					open.Set(false)
				})
			}()
		}
		ui.Text(locales.BackupOptions()).Style(widgets.DialogTitle)
		ui.ScrollView().Style(widgets.Gap(10), s.MinHeight(0)).Children(func() {
			ui.Text(locales.BackupFolder()).Style(widgets.SectionTitle)
			row(func() {
				ui.TextInput(folder).Label(locales.BackupFolder()).Placeholder(locales.BackupRoot()).Style(s.Grow(1), s.MinWidth(0)).OnChange(func() { message.Set("") })
				ui.Button(locales.BackupBrowse()).Disabled(working.Get).OnClick(func() {
					opts := mygo.OpenDialogOptions{Parent: bridge.MainWindow(), Title: locales.BackupFolder(), Directory: true, CreateDirectories: true, DefaultPath: folder.Peek()}
					working.Set(true)
					go func() {
						paths, err := mygo.Dialog.Open(opts)
						c.Post(func() {
							if ctx.Err() != nil {
								return
							}
							working.Set(false)
							if err != nil {
								message.Set(err.Error())
								return
							}
							if len(paths) > 0 {
								folder.Set(paths[0])
								message.Set("")
							}
						})
					}()
				})
			})
			row(func() {
				number := func(title, placeholder string, value *ui.Signal[string]) {
					ui.Column().Style(widgets.Gap(5), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						ui.Text(title).Style(widgets.SectionTitle)
						ui.TextInput(value).Label(title).Placeholder(placeholder).Style(s.Width(s.Fill))
					})
				}
				number(locales.BackupLimitLabel(), locales.BackupLimit(), rate)
				number(locales.BackupTimeoutLabel(), locales.BackupTimeout(), timeout)
			})
			ui.Text(func() string {
				if invalid() {
					return locales.BackupInvalidLimits()
				}
				return locales.BackupLimitsHint()
			}).Style(widgets.WelcomeHint, s.When(invalid, s.TextColor(widgets.ColorDanger)))
			ui.Checkbox(mixed, locales.BackupMixed())
			ui.Checkbox(store, locales.BackupStore())
			ui.Show(func() bool { return message.Get() != "" }, func() { ui.Text(message.Get).Style(s.TextColor(widgets.ColorDanger)) }, func() {})
		})
		disabled := func() bool { return working.Get() || invalid() }
		ui.Row().Style(widgets.DialogActions).Children(func() {
			ui.Button(locales.BackupRemember()).Disabled(disabled).OnClick(func() { apply(true) })
			ui.Spacer()
			ui.Button(locales.CommonCancel()).OnClick(func() { open.Set(false) })
			ui.PrimaryButton(locales.CommonApply()).Disabled(disabled).OnClick(func() { apply(false) })
		})
	})
}
