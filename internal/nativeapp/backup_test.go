package nativeapp

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	objtree "catdb/internal/nativeapp/tree"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

var setupBackupMenu = sync.OnceFunc(func() { mygo.Use(updater.Plugin) })

func TestBackupDialog(t *testing.T) {
	a, tt := backupTester(t, testConn("1", "Local MySQL", ""))
	setupBackupMenu()
	previous := mygo.App.Menu()
	defer mygo.App.SetMenu(previous)
	buildMenu(a)
	for _, menu := range mygo.App.Menu().Items() {
		if menu.Label != locales.MenuFile() {
			continue
		}
		for _, item := range menu.Submenu {
			if item.Label == locales.BackupTitle() {
				item.Click(item, nil)
			}
		}
	}
	if a.Backup.Peek() == nil {
		t.Fatal("File menu did not open backup manager")
	}
	tt.Frame()
	for _, label := range []string{locales.BackupTitle(), locales.BackupCreate(), locales.BackupUserRestore(), locales.BackupWarning()} {
		if !tt.HasText(label) {
			t.Fatalf("missing %s: %q", label, tt.Texts())
		}
	}
	if e := tt.Click(locales.CommonClose()); e != nil {
		t.Fatal(e)
	}
	tt.Frame()
	if a.Backup.Peek() != nil {
		t.Fatal("dialog did not close")
	}
}

func backupTester(t *testing.T, profiles ...storage.ConnectionProfile) (*core.App, *ui.Tester) {
	t.Helper()
	f := &fakeConnections{conns: profiles}
	if len(profiles) > 0 {
		f.live = []string{profiles[0].ID}
	}
	a := newTestApp(t, f)
	store, err := storage.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	a.Deps.Backups = services.NewBackupService(store, nil)
	tt := tester(a)
	t.Cleanup(tt.Close)
	if len(profiles) > 0 {
		selectConn(a, profiles[0].ID)
	}
	tt.Frame()
	return a, tt
}

func TestBackupToolbar(t *testing.T) {
	a, tt := backupTester(t, testConn("1", "Local MySQL", ""))
	a.Tree.Reset("1", "mysql")
	roots := objtree.BuildRoots(a, []string{"sales"})
	a.Tree.Roots.Set(roots)
	a.Tree.LoadedRoots.Set(true)
	a.Tree.Sel.Set(roots[0].Key)
	tt.Frame()
	for _, n := range roots[0].Kids {
		if n.Label == locales.BackupTitle() || n.Key == "backup:sales" {
			t.Fatal("backup node remains")
		}
	}
	if err := tt.RightClick("sales"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(tt.Menu(), locales.BackupTitle()) {
		t.Fatal("database menu still contains backup")
	}
	tt.CloseMenu()
	if err := tt.Click(locales.BackupTitle()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if r := a.Backup.Peek(); r == nil || r.Connection != "1" || r.Options.Database != "sales" {
		t.Fatalf("toolbar scope: %+v", r)
	}
	checkBackupButton(t, tt, locales.BackupCreate(), true)
	if err := tt.Click(locales.BackupOptions()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.BackupMixed()) {
		t.Fatal("missing consistency option")
	}
}

func checkBackupButton(t *testing.T, tt *ui.Tester, label string, enabled bool) {
	t.Helper()
	if b, ok := tt.AccessByRole(ui.RoleButton, label); !ok || b.Disabled == enabled {
		t.Fatalf("%s enabled should be %t: %+v", label, enabled, b)
	}
}

func TestBackupWithoutDatabase(t *testing.T) {
	for _, driver := range []string{"mysql", "sqlite", ""} {
		t.Run(driver, func(t *testing.T) {
			var profiles []storage.ConnectionProfile
			if driver != "" {
				c := testConn("1", "Local", "")
				c.Driver = driver
				profiles = append(profiles, c)
			}
			a, tt := backupTester(t, profiles...)
			if err := tt.Click(locales.BackupTitle()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			checkBackupButton(t, tt, locales.BackupCreate(), false)
			if driver == "mysql" {
				if !tt.HasText(locales.BackupChooseDatabase()) {
					t.Fatal("no database guidance")
				}
				if err := tt.Click(locales.ToolsDatabase()); err != nil {
					t.Fatal(err)
				}
				tt.Type("sales")

				tt.Frame()
				checkBackupButton(t, tt, locales.BackupCreate(), true)
			} else if a.Backup.Peek().Connection != "" || !tt.HasText(locales.BackupNoConnection()) {
				t.Fatal("no supported connection guidance")
			}
		})
	}
}

func TestBackupToolbarRestore(t *testing.T) {
	a, tt := backupTester(t, testConn("1", "Local MySQL", ""))
	query.NewQueryTab(a, "1", "", "", "sales", "", "", "")
	_, err := a.Deps.Backups.Run(t.Context(), services.BackupRequest{Action: "import", Directory: t.TempDir(), Path: filepath.Join("..", "core", "backup", "archive", "testdata", "v1.catdbbackup")})
	if err != nil {
		t.Fatal(err)
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click(locales.BackupTitle())
	if r := a.Backup.Peek(); r == nil || r.Options.Database != "sales" {
		t.Fatalf("missing query database: %+v", r)
	}
	if tt.HasText(locales.BackupImport()) {
		t.Fatal("import visible on backup tab")
	}
	click(locales.BackupUserRestore())
	if tt.HasText(locales.BackupCreate()) {
		t.Fatal("backup controls visible on restore tab")
	}
	var record string
	for deadline := time.Now().Add(3 * time.Second); record == "" && time.Now().Before(deadline); {
		tt.Frame()
		for _, label := range tt.Texts() {
			if strings.Contains(label, " · "+locales.BackupReady()+" · ") {
				record = label
				break
			}
		}
	}
	if record == "" {
		t.Fatalf("imported archive missing: %q", tt.Texts())
	}
	if err := tt.RightClick(record); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(tt.Menu(), locales.BackupReveal()) {
		t.Fatal("missing file location action")
	}
	tt.CloseMenu()
	click(record)
	checkBackupButton(t, tt, locales.BackupRestore(), true)
	click(locales.BackupRestore())
	click(locales.BackupForward())
	click(locales.BackupForward())
	if !tt.HasText(locales.BackupNoConflict()) || !tt.HasText(locales.BackupReviewStep()) {
		t.Fatal("missing preflight or unsafe default")
	}
	click(locales.CommonCancel())
	click(locales.BackupJobs())
	click(locales.BackupUserRestore())
	checkBackupButton(t, tt, locales.BackupRestore(), true)
	click(locales.BackupSql())
	click(locales.BackupAll())
	checkBackupButton(t, tt, locales.BackupSql(), false)
	click(locales.BackupIds())
	tt.Type("1")
	tt.Frame()
	checkBackupButton(t, tt, locales.BackupSql(), true)
	click(locales.CommonCancel())
	click(locales.BackupSearch())
	tt.Type("unmatched-filter")
	tt.Frame()
	checkBackupButton(t, tt, locales.BackupRestore(), false)
	checkBackupButton(t, tt, locales.BackupDelete(), false)
	if !tt.HasText(locales.BackupNoMatches()) {
		t.Fatal("missing filtered empty state")
	}
	click(locales.BackupClearFilters())
	if !tt.HasText(record) {
		t.Fatal("reset did not restore the file list")
	}
	checkBackupButton(t, tt, locales.BackupDelete(), false)
}

func TestBackupSwitchConnection(t *testing.T) {
	a, tt := backupTester(t, testConn("1", "Source", ""), testConn("2", "Target", ""))
	tt.Resize(900, 600)
	tt.Frame()
	for _, label := range []string{locales.BackupTitle(), locales.ToolsDatabase()} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	tt.Type("sales")
	checkBackupButton(t, tt, locales.BackupCreate(), true)
	if err := tt.Click(locales.BackupConnection()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Target · 127.0.0.1:3306"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	checkBackupButton(t, tt, locales.BackupCreate(), false)
	if !tt.HasText(locales.BackupOffline()) || a.M.Live.Has("2") {
		t.Fatal("switching should leave the target disconnected and clear the database")
	}
}
