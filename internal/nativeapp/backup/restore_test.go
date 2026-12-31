package backup

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
	_ "catdb/plugins/mysqldrv"
)

func TestSelection(t *testing.T) {
	objects := []string{"1 table a", "2 view b", "3 table c"}
	for _, input := range []string{"", "0", "1,", "1,01", "-1", "4", "1, 2", "1.5"} {
		if _, ok := selection(objects, "data", false, input); ok {
			t.Errorf("accepted invalid data selection %q", input)
		}
	}
	if opt, ok := selection(objects, "data", false, "1, 3"); !ok || opt.All || !slices.Equal(opt.IDs, []uint64{1, 3}) {
		t.Fatal(opt)
	}
	if opt, ok := selection(objects, "full", true, "1, 3"); !ok || !opt.All || len(opt.IDs) > 0 {
		t.Fatal(opt)
	}
	if _, ok := selection([]string{"1 view v"}, "data", true, ""); ok {
		t.Fatal("accepted data restore with no tables")
	}
}

func TestRestoreReview(t *testing.T) {
	a := &core.App{M: core.NewModel(), Deps: core.Deps{Backups: services.NewBackupService(nil, nil)}}
	a.M.Set([]storage.ConnectionProfile{{ID: "target", Driver: "mysql", Name: "test"}}, nil, []string{"target"})
	b := storage.BackupRecord{ID: "b", Driver: "mysql", Database: "source", Name: "sample", Metadata: `{"Objects":["1 table a","2 view b"]}`}
	open := ui.NewSignal(b)
	req := &services.BackupRequest{Connection: "target", Options: dbdriver.RestoreOptions{Database: "dst"}}
	var executed *services.BackupRequest
	check := func(_ context.Context, q services.BackupRequest) (dbdriver.RestorePlan, error) {
		if q.Action != "preflight" || q.Connection != "target" || q.Options.Database != "dst" || q.ID != "b" {
			t.Errorf("unexpected request %+v", q)
		}
		if !q.Options.Overwrite {
			return dbdriver.RestorePlan{}, errors.New("conflict")
		}
		return dbdriver.RestorePlan{Token: "checked", Database: q.Options.Database, Server: "test-server", Remove: []string{"table a"}, Create: []string{"table a", "view b"}}, nil
	}
	tt := ui.NewTester(func() {
		restoreDialog(a, req, open, ui.NewSignal(settings{}), check, func(q services.BackupRequest, _ storage.BackupRecord) { executed = &q })
	}, 800, 560)
	defer tt.Close()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	wait := func(label string) {
		t.Helper()
		for until := time.Now().Add(3 * time.Second); time.Now().Before(until); {
			tt.Frame()
			if tt.HasText(label) {
				return
			}
		}
		t.Fatalf("missing %q in %q", label, tt.Texts())
	}
	tt.Frame()
	click(locales.BackupForward())
	click(locales.BackupPick())
	click(locales.ObjectTreeClearMatches())
	if button, ok := tt.AccessByRole(ui.RoleButton, locales.CommonApply()); !ok || !button.Disabled {
		t.Fatal("empty selection can be applied")
	}
	click(locales.CommonCancel())
	click(locales.BackupForward())
	click(locales.BackupReviewStep())
	wait(locales.BackupPreflight() + " · conflict")
	click(locales.BackupOverwrite())
	click(locales.BackupSkip())
	click(locales.BackupReplace())
	click(locales.BackupOverwrite())
	click(locales.BackupOverwrite())
	if !tt.HasText(locales.BackupSafety()) || tt.HasText(locales.BackupReplaceRisk()) {
		t.Fatal("unsafe choices retained")
	}
	click(locales.BackupReviewStep())
	wait(locales.BackupReview())
	if executed != nil || !tt.HasText(locales.BackupSafety()) {
		t.Fatal("review did not stop before execution")
	}
	click(locales.BackupPrevious())
	if tt.HasText(locales.BackupStartRestore()) {
		t.Fatal("stale plan is actionable")
	}
	click(locales.BackupReviewStep())
	wait(locales.BackupReview())
	click(locales.BackupStartRestore())
	if executed == nil || executed.Action != "restore" || executed.Plan.Token != "checked" || executed.Options.SkipSafety || executed.Options.ReplaceDatabase || !executed.Options.Overwrite {
		t.Fatalf("unexpected restore %+v", executed)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Errorf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestOptionsDraft(t *testing.T) {
	open := ui.NewSignal(true)
	active := ui.NewSignal(settings{})
	tt := ui.NewTester(func() { backupOptions(open, active, ui.NewSignal(""), nil, func() {}) }, 800, 560)
	defer tt.Close()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	tt.Frame()
	click(locales.BackupMixed())
	field, ok := tt.AccessByRole(ui.RoleTextField, locales.BackupLimitLabel())
	if !ok {
		t.Fatal("missing rate field")
	}
	tt.ClickAt(ui.Point{X: field.Bounds.X + field.Bounds.W/2, Y: field.Bounds.Y + field.Bounds.H/2})
	tt.Type("x")
	tt.Frame()
	for _, label := range []string{locales.CommonApply(), locales.BackupRemember()} {
		if button, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !button.Disabled {
			t.Fatalf("%s accepted invalid limit", label)
		}
	}
	click(locales.CommonCancel())
	if active.Peek() != (settings{}) {
		t.Fatal("canceled edits leaked")
	}
	open.Set(true)
	tt.Frame()
	click(locales.BackupStore())
	click(locales.CommonApply())
	if active.Peek() != (settings{store: true}) {
		t.Fatal(active.Peek())
	}
}
