package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/conneditor"
	"catdb/internal/nativeapp/core"
	tbl "catdb/internal/nativeapp/table"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func dbEditorApp(t *testing.T) (*core.App, *fakeMetadata, *ui.Tester) {
	t.Helper()
	meta := &fakeMetadata{
		dbFields: []dbdriver.DatabaseOptionField{
			{Key: "charset", Label: "Charset", Options: []string{"utf8mb4", "latin1"}, Default: "utf8mb4"},
			{Key: "collation", Label: "Collation", DependsOn: "charset",
				OptionsBy: map[string][]string{
					"utf8mb4": {"utf8mb4_general_ci", "utf8mb4_bin"},
					"latin1":  {"latin1_swedish_ci"},
				},
				DefaultBy: map[string]string{
					"utf8mb4": "utf8mb4_general_ci",
					"latin1":  "latin1_swedish_ci",
				}},
		},
	}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
		drivers: []services.DriverInfo{{
			Name:         "mysql",
			Capabilities: dbdriver.Capabilities{Views: true, DatabaseEditor: true},
		}},
	})
	a.Deps.Metadata = meta
	selectConn(a, "1")
	tt := tester(a)
	return a, meta, tt
}

func waitDBEditor(t *testing.T, tt *ui.Tester, open func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if open() {
			return
		}
	}
	t.Fatal("database editor did not open")
}

func TestDatabaseEditorCreate(t *testing.T) {
	a, meta, tt := dbEditorApp(t)
	meta.dbBuild = "CREATE DATABASE `app` CHARACTER SET = utf8mb4"
	conneditor.AskNewDatabase(a, "1")
	waitDBEditor(t, tt, func() bool { return a.DBEditor.Peek() != nil })
	tt.Frame()

	req := a.DBEditor.Peek()
	if req == nil || req.Mode != "create" {
		t.Fatalf("request = %+v", req)
	}
	for _, want := range []string{locales.DatabaseNewTitle(), locales.DatabaseName(),
		"Charset", "Collation", locales.DatabaseCreate()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in database dialog: %q", want, tt.Texts())
		}
	}

	// The dependent collation snaps to the charset default.
	if got := req.FieldByKey("collation").Val.Peek(); got != "utf8mb4_general_ci" {
		t.Fatalf("collation = %q", got)
	}
	req.SetField(req.FieldByKey("charset"), "latin1")
	req.SyncDependents()
	if got := req.FieldByKey("collation").Val.Peek(); got != "latin1_swedish_ci" {
		t.Fatalf("collation after charset change = %q", got)
	}

	req.Name.Set("app")
	req.Err.Set("")
	conneditor.SubmitDBEditor(a, req)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if meta.dbCreateReq != "" && a.DBEditor.Peek() == nil {
			break
		}
	}
	if meta.dbCreateReq != "app" {
		t.Fatalf("created = %q", meta.dbCreateReq)
	}
	if a.DBEditor.Peek() != nil {
		t.Fatal("database dialog stayed open")
	}
}

func TestDatabaseEditorEditSendsChangedOptionsOnly(t *testing.T) {
	a, meta, tt := dbEditorApp(t)
	meta.dbValues = map[string]string{"charset": "utf8mb4", "collation": "utf8mb4_bin"}
	meta.dbBuild = "ALTER DATABASE `app` CHARACTER SET = latin1"
	conneditor.AskEditDatabase(a, "1", "app")
	waitDBEditor(t, tt, func() bool { return a.DBEditor.Peek() != nil })

	req := a.DBEditor.Peek()
	if req == nil || req.Mode != "edit" {
		t.Fatalf("request = %+v", req)
	}
	if req.Name.Peek() != "app" {
		t.Fatalf("name = %q", req.Name.Peek())
	}
	if got := req.FieldByKey("collation").Val.Peek(); got != "utf8mb4_bin" {
		t.Fatalf("prefilled collation = %q", got)
	}

	req.SetField(req.FieldByKey("charset"), "latin1")
	req.SyncDependents()
	conneditor.SubmitDBEditor(a, req)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if meta.dbAlterReq != "" {
			break
		}
	}
	if meta.dbAlterReq != "app" {
		t.Fatalf("altered = %q", meta.dbAlterReq)
	}
	if len(meta.dbAlterOpts) != 2 || meta.dbAlterOpts["charset"] != "latin1" ||
		meta.dbAlterOpts["collation"] != "latin1_swedish_ci" {
		t.Fatalf("alter options = %+v", meta.dbAlterOpts)
	}
	if _, ok := meta.dbAlterOpts["other"]; ok {
		t.Fatal("unchanged field leaked into the alter options")
	}
}

func TestDatabaseEditorRejectsInvalidNames(t *testing.T) {
	a, meta, tt := dbEditorApp(t)
	conneditor.AskNewDatabase(a, "1")
	waitDBEditor(t, tt, func() bool { return a.DBEditor.Peek() != nil })
	req := a.DBEditor.Peek()
	for _, name := range []string{"", "a b", "a.b", "a`b"} {
		req.Name.Set(name)
		conneditor.SubmitDBEditor(a, req)
		if meta.dbCreateReq != "" {
			t.Fatalf("created with invalid name %q", name)
		}
		if req.Err.Peek() == "" {
			t.Fatalf("no error for %q", name)
		}
	}
}

func TestDatabaseEditorHiddenWithoutCapability(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "SQLite", "")},
		live:  []string{"1"},
	})
	selectConn(a, "1")
	tt := tester(a)
	tt.Frame()
	if tt.HasText(locales.ObjectTreeNewDatabase()) {
		t.Fatal("new database button shown for a driver without the capability")
	}
}

func TestTruncateTableDialogAndApply(t *testing.T) {
	a, meta, tt, tab := manageTableApp(t)
	tbl.AskTruncateTable(a, tab.Table)
	tt.Frame()
	if a.TableTrunc.Peek() == nil {
		t.Fatal("truncate dialog did not open")
	}
	for _, want := range []string{locales.TableTruncateTitle(), locales.TableTruncate()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in truncate dialog: %q", want, tt.Texts())
		}
	}
	req := a.TableTrunc.Peek()
	tbl.TruncateTable(a, req)
	waitManage(t, tt, func() bool {
		return meta.truncatedTbl == "t" && a.TableTrunc.Peek() == nil
	})
	if meta.truncatedTbl != "t" {
		t.Fatalf("truncated = %q", meta.truncatedTbl)
	}
	if a.TableTrunc.Peek() != nil {
		t.Fatal("truncate dialog stayed open")
	}
}
