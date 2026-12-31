package backup

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func TestFileDetails(t *testing.T) {
	a := &core.App{M: core.NewModel(), Deps: core.Deps{Backups: services.NewBackupService(nil, nil)}}
	a.M.Set([]storage.ConnectionProfile{{ID: "dst", Driver: "mysql"}}, nil, nil)
	one := storage.BackupRecord{
		ID: "1", Name: "sales · 2026-12-31", ConnectionName: "Local",
		Database: "sales", Driver: "mysql", Version: "8.4.4",
		Status: "ready", Consistency: "inconsistent", Created: 1798675200, Size: 3391492,
		Path: "/Documents/CatDB/backups/mysql/1/sales-archive.catdbbackup", Hash: strings.Repeat("12345678", 8),
		Objects: 5, Rows: 14502,
		Metadata: `{"Objects":["1 table order items","2 table legacy","3 view overview","4 procedure monthly_report","5 table history"],"Rows":[14402,100,0,0,0],"Mixed":["legacy (MyISAM)"]}`,
	}
	two := one
	two.ID, two.Name, two.Database = "2", "inventory", "store"
	two.Imported, two.Consistency = true, "transactional_snapshot"
	two.Objects, two.Rows, two.Metadata = 1, 12, `{"Objects":["1 table products"]}`
	records := ui.NewSignalFunc([]storage.BackupRecord{one, two}, core.EqualSlices[storage.BackupRecord])
	tt := ui.NewTester(func() {
		ui.DialogFor(ui.NewSignal(true), func(_ bool, p ui.Element) {
			panelSize(p, 850)
			ui.ScrollView().Children(newFileBrowser(a, &services.BackupRequest{}, ui.NewSignal(settings{}), records, ui.NewSignal(true), ui.NewSignal(false), nil, nil))
		})
	}, 900, 650)
	defer tt.Close()
	tt.SetLocale("zh-CN")
	defer tt.SetLocale("")
	tt.Frame()
	click := func(s string) {
		t.Helper()
		if e := tt.Click(s); e != nil {
			t.Fatal(e)
		}
		tt.Frame()
	}
	click(one.Name)
	for _, s := range []string{"order items", "14402", locales.BackupNonTransactional(), locales.BackupObjectId(), locales.ToolsKind()} {
		if !tt.HasText(s) {
			t.Fatalf("missing %s, got %q", s, tt.Texts())
		}
	}
	click(locales.BackupCopyPath())
	if tt.Clipboard() != one.Path {
		t.Fatal("path truncated")
	}
	click(locales.BackupCopyHash())
	if tt.Clipboard() != one.Hash {
		t.Fatal("hash truncated")
	}
	click(locales.BackupObjectSearch())
	tt.Type("over")
	tt.Frame()
	if !tt.HasText("overview") || tt.HasText("order items") {
		t.Fatal("failed to filter objects")
	}
	click(two.Name)
	tt.Resize(800, 560)
	tt.Frame()
	if !tt.HasText("products") || !tt.HasText(locales.BackupRowsMissing()) || tt.HasText("order items") {
		t.Fatalf("stale selection %q", tt.Texts())
	}
	two.Metadata = `{"Objects":["1 table products"],"Rows":[12]}`
	records.Set([]storage.BackupRecord{one, two})
	tt.Frame()
	if tt.HasText(locales.BackupRowsMissing()) || !tt.HasText("products") {
		t.Fatal("refreshed index did not update the selection")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Errorf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}
