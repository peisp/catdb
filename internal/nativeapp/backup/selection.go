package backup

import (
	"encoding/json"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/widgets"
	"catdb/internal/storage"
	"catdb/locales"
)

func objectPicker(open *ui.Signal[bool], selected *ui.Signal[storage.BackupRecord], all *ui.Signal[bool], ids, mode *ui.Signal[string]) {
	ui.DialogFor(open, func(_ bool, panel ui.Element) {
		panel.Style(s.Width(540))
		var meta struct{ Objects []string }
		_ = json.Unmarshal([]byte(selected.Peek().Metadata), &meta)
		search := ui.NewSignal("")
		checks := map[string]*ui.Signal[bool]{}
		initial := "," + ids.Peek() + ","
		var choices []string
		for _, label := range meta.Objects {
			id, rest, _ := strings.Cut(label, " ")
			if mode.Peek() == "data" && !strings.HasPrefix(rest, "table ") {
				continue
			}
			checks[label] = ui.NewSignal(all.Peek() || strings.Contains(initial, ","+id+","))
			choices = append(choices, label)
		}
		matches := func() []string {
			var rows []string
			for _, v := range choices {
				if strings.Contains(strings.ToLower(v), strings.ToLower(search.Get())) {
					rows = append(rows, v)
				}
			}
			return rows
		}
		ui.Column().Style(widgets.Gap(10)).Children(func() {
			ui.Text(locales.BackupPick()).Style(widgets.DialogTitle)
			widgets.SearchField(search, locales.BackupObjects(), locales.BackupObjects(), s.Width(s.Fill))
			ui.List(matches, func(v string) string { return v }, func(v string, _ ui.ListRow) {
				ui.Checkbox(checks[v], v).Style(s.Width(s.Fill), s.Height(28)).Tooltip(v)
			}).RowHeight(28).Style(s.Height(270))
			ui.Row().Style(widgets.DialogActions).Children(func() {
				ui.Button(locales.ObjectTreeSelectMatches()).OnClick(func() {
					for _, v := range matches() {
						checks[v].Set(true)
					}
				})
				ui.Button(locales.ObjectTreeClearMatches()).OnClick(func() {
					for _, v := range matches() {
						checks[v].Set(false)
					}
				})
				ui.Spacer()
				ui.Button(locales.CommonCancel()).OnClick(func() { open.Set(false) })
				ui.PrimaryButton(locales.CommonApply()).OnClick(func() {
					var chosen []string
					for _, v := range choices {
						if checks[v].Peek() {
							id, _, _ := strings.Cut(v, " ")
							chosen = append(chosen, id)
						}
					}
					ids.Set(strings.Join(chosen, ","))
					all.Set(false)
					open.Set(false)
				})
			})
		})
	})
}
func display(code string) string {
	labels := map[string]func() string{
		"ready": locales.BackupReady, "missing": locales.BackupMissing, "failed": locales.BackupFailed, "corrupt": locales.BackupCorrupt, "unsupported": locales.BackupUnsupported, "creating": locales.BackupCreating,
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
