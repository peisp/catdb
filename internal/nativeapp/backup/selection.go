package backup

import (
	"encoding/json"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/widgets"
	"catdb/internal/storage"
	"catdb/locales"
)

type scope struct {
	mode, ids   *ui.Signal[string]
	all, picker *ui.Signal[bool]
	objects     []string
}

func newScope(b storage.BackupRecord) *scope {
	var meta storage.BackupMetadata
	_ = json.Unmarshal([]byte(b.Metadata), &meta)
	v := &scope{ui.NewSignal("full"), ui.NewSignal(""), ui.NewSignal(true), ui.NewSignal(false), meta.Objects}
	v.objectPicker()
	return v
}

func modeLabel(mode string) string {
	switch mode {
	case "schema":
		return locales.BackupSchema()
	case "data":
		return locales.BackupData()
	default:
		return locales.BackupFull()
	}
}

func eligible(label, mode string) bool {
	_, rest, _ := strings.Cut(label, " ")
	return mode != "data" || strings.HasPrefix(rest, "table ")
}

// IDs in the V1 index are contiguous and start at one.
func selection(objects []string, mode string, all bool, input string) (dbdriver.RestoreOptions, bool) {
	opt := dbdriver.RestoreOptions{Mode: mode, All: all}
	if all {
		for _, label := range objects {
			if eligible(label, mode) {
				return opt, true
			}
		}
		return opt, false
	}
	seen := make(map[uint64]bool)
	for field := range strings.SplitSeq(input, ",") {
		id, err := strconv.ParseUint(strings.TrimSpace(field), 10, 64)
		if err != nil || id == 0 || id > uint64(len(objects)) || seen[id] || !eligible(objects[id-1], mode) {
			return opt, false
		}
		seen[id] = true
		opt.IDs = append(opt.IDs, id)
	}
	return opt, len(opt.IDs) > 0
}

func (v *scope) valid() bool {
	_, ok := selection(v.objects, v.mode.Get(), v.all.Get(), v.ids.Get())
	return ok
}

func (v *scope) fields() {
	row(func() {
		ui.SelectNamed(v.mode, []string{"full", "schema", "data"}, modeLabel).Style(s.Width(184)).OnChange(func() {
			v.all.Set(true)
			v.ids.Set("")
		})
		ui.Checkbox(v.all, locales.BackupAll())
		ui.Spacer()
		ui.Button(locales.BackupPick()).OnClick(func() { v.picker.Set(true) })
	})
	ui.Show(func() bool { return !v.all.Get() }, func() {
		ui.TextInput(v.ids).Placeholder(locales.BackupIds()).Label(locales.BackupIds()).Style(s.Width(s.Fill))
	}, func() {})
	ui.Show(func() bool { return !v.valid() }, func() {
		ui.Text(locales.BackupInvalidIds()).Style(widgets.WelcomeHint, s.TextColor(widgets.ColorDanger))
	}, func() {})
}

func (v *scope) objectPicker() {
	ui.DialogFor(v.picker, func(_ bool, panel ui.Element) {
		panelSize(panel, 560)
		search := ui.NewSignal("")
		checks := map[string]*ui.Signal[bool]{}
		initial := map[uint64]bool{}
		for field := range strings.SplitSeq(v.ids.Peek(), ",") {
			id, _ := strconv.ParseUint(strings.TrimSpace(field), 10, 64)
			initial[id] = true
		}
		var choices []string
		for i, label := range v.objects {
			if !eligible(label, v.mode.Peek()) {
				continue
			}
			checks[label] = ui.NewSignal(v.all.Peek() || initial[uint64(i+1)])
			choices = append(choices, label)
		}
		matches := func() []string {
			needle := strings.ToLower(strings.TrimSpace(search.Get()))
			var rows []string
			for _, label := range choices {
				if strings.Contains(strings.ToLower(label), needle) {
					rows = append(rows, label)
				}
			}
			return rows
		}
		count := ui.NewMemo(func() int {
			n := 0
			for _, check := range checks {
				if check.Get() {
					n++
				}
			}
			return n
		})
		row(func() {
			ui.Text(locales.BackupPick()).Style(widgets.DialogTitle)
			ui.Spacer()
			ui.Text(func() string { return locales.BackupSelected(strconv.Itoa(count.Get()), strconv.Itoa(len(choices))) }).Style(widgets.WelcomeHint)
		})
		widgets.SearchField(search, locales.BackupObjects(), locales.BackupObjects(), s.Width(s.Fill))
		ui.Show(func() bool { return len(matches()) == 0 }, func() {
			ui.Text(locales.BackupNoObjects()).Style(widgets.WelcomeHint, s.Height(150))
		}, func() {
			ui.List(matches, func(label string) string { return label }, func(label string, _ ui.ListRow) {
				ui.Checkbox(checks[label], label).Style(s.Width(s.Fill), s.Height(28)).Tooltip(label)
			}).RowHeight(28).Style(s.Height(270), s.MinHeight(0))
		})
		ui.Row().Style(widgets.DialogActions).Children(func() {
			setMatches := func(on bool) {
				for _, label := range matches() {
					checks[label].Set(on)
				}
			}
			ui.Button(locales.ObjectTreeSelectMatches()).OnClick(func() { setMatches(true) })
			ui.Button(locales.ObjectTreeClearMatches()).OnClick(func() { setMatches(false) })
			ui.Spacer()
			ui.Button(locales.CommonCancel()).OnClick(func() { v.picker.Set(false) })
			ui.PrimaryButton(locales.CommonApply()).Disabled(func() bool { return count.Get() == 0 }).OnClick(func() {
				var chosen []string
				for _, label := range choices {
					if checks[label].Peek() {
						id, _, _ := strings.Cut(label, " ")
						chosen = append(chosen, id)
					}
				}
				v.ids.Set(strings.Join(chosen, ","))
				v.all.Set(false)
				v.picker.Set(false)
			})
		})
	})
}
func display(code string) string {
	labels := map[string]func() string{
		"copying": locales.BackupCopying, "ready": locales.BackupReady, "missing": locales.BackupMissing, "failed": locales.BackupFailed, "corrupt": locales.BackupCorrupt, "unsupported": locales.BackupUnsupported, "creating": locales.BackupCreating,
		"transactional_snapshot": locales.BackupSnapshot, "inconsistent": locales.BackupInconsistent, "queued": locales.BackupQueued, "preflight": locales.BackupPreflight, "running": locales.BackupRunningJob, "succeeded": locales.BackupSucceeded, "canceled": locales.BackupCanceled, "interrupted": locales.BackupInterrupted, "finalizing": locales.BackupFinalizing,
		"snapshot": locales.BackupSnapshot, "safety": locales.BackupSafetyJob, "restore": locales.BackupUserRestore, "create": locales.BackupCreate, "import": locales.BackupImport, "verify": locales.BackupVerify, "copy": locales.BackupCopy, "sql": locales.BackupSql, "delete": locales.BackupDelete, "forget": locales.BackupForget, "locate": locales.BackupLocate, "rename": locales.BackupRename, "insert": locales.BackupInsert, "export": locales.BackupSql, "local": locales.BackupLocal, "imported": locales.BackupImported,
	}
	if fn := labels[code]; fn != nil {
		return fn()
	}
	if n, ok := strings.CutPrefix(code, "checking "); ok {
		return locales.BackupChecking() + " " + n
	}
	return code
}
