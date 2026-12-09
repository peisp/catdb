package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/services"
	"catdb/internal/storage"
)

func dbEditorApp(t *testing.T) (*App, *fakeMetadata, *ui.Tester) {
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
	a.deps.Metadata = meta
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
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
	a.askNewDatabase("1")
	waitDBEditor(t, tt, func() bool { return a.dbEditor.Peek() != nil })
	tt.Frame()

	req := a.dbEditor.Peek()
	if req == nil || req.mode != "create" {
		t.Fatalf("request = %+v", req)
	}
	for _, want := range []string{bridge.Tr("database.newTitle"), bridge.Tr("database.name"),
		"Charset", "Collation", bridge.Tr("database.create")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in database dialog: %q", want, tt.Texts())
		}
	}

	// The dependent collation snaps to the charset default.
	if got := req.fieldByKey("collation").val.Peek(); got != "utf8mb4_general_ci" {
		t.Fatalf("collation = %q", got)
	}
	req.setField(req.fieldByKey("charset"), "latin1")
	req.syncDependents()
	if got := req.fieldByKey("collation").val.Peek(); got != "latin1_swedish_ci" {
		t.Fatalf("collation after charset change = %q", got)
	}

	req.name.Set("app")
	req.err.Set("")
	a.submitDBEditor(req)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if meta.dbCreateReq != "" && a.dbEditor.Peek() == nil {
			break
		}
	}
	if meta.dbCreateReq != "app" {
		t.Fatalf("created = %q", meta.dbCreateReq)
	}
	if a.dbEditor.Peek() != nil {
		t.Fatal("database dialog stayed open")
	}
}

func TestDatabaseEditorEditSendsChangedOptionsOnly(t *testing.T) {
	a, meta, tt := dbEditorApp(t)
	meta.dbValues = map[string]string{"charset": "utf8mb4", "collation": "utf8mb4_bin"}
	meta.dbBuild = "ALTER DATABASE `app` CHARACTER SET = latin1"
	a.askEditDatabase("1", "app")
	waitDBEditor(t, tt, func() bool { return a.dbEditor.Peek() != nil })

	req := a.dbEditor.Peek()
	if req == nil || req.mode != "edit" {
		t.Fatalf("request = %+v", req)
	}
	if req.name.Peek() != "app" {
		t.Fatalf("name = %q", req.name.Peek())
	}
	if got := req.fieldByKey("collation").val.Peek(); got != "utf8mb4_bin" {
		t.Fatalf("prefilled collation = %q", got)
	}

	req.setField(req.fieldByKey("charset"), "latin1")
	req.syncDependents()
	a.submitDBEditor(req)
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
	a.askNewDatabase("1")
	waitDBEditor(t, tt, func() bool { return a.dbEditor.Peek() != nil })
	req := a.dbEditor.Peek()
	for _, name := range []string{"", "a b", "a.b", "a`b"} {
		req.name.Set(name)
		a.submitDBEditor(req)
		if meta.dbCreateReq != "" {
			t.Fatalf("created with invalid name %q", name)
		}
		if req.err.Peek() == "" {
			t.Fatalf("no error for %q", name)
		}
	}
}

func TestDatabaseEditorHiddenWithoutCapability(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "SQLite", "")},
		live:  []string{"1"},
	})
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tt.Frame()
	if tt.HasText(bridge.Tr("objectTree.newDatabase")) {
		t.Fatal("new database button shown for a driver without the capability")
	}
}

func TestTruncateTableDialogAndApply(t *testing.T) {
	a, meta, tt, tab := manageTableApp(t)
	a.askTruncateTable(tab.table)
	tt.Frame()
	if a.tableTrunc.Peek() == nil {
		t.Fatal("truncate dialog did not open")
	}
	for _, want := range []string{bridge.Tr("table.truncateTitle"), bridge.Tr("table.truncate")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in truncate dialog: %q", want, tt.Texts())
		}
	}
	req := a.tableTrunc.Peek()
	a.truncateTable(req)
	waitManage(t, tt, func() bool {
		return meta.truncatedTbl == "t" && a.tableTrunc.Peek() == nil
	})
	if meta.truncatedTbl != "t" {
		t.Fatalf("truncated = %q", meta.truncatedTbl)
	}
	if a.tableTrunc.Peek() != nil {
		t.Fatal("truncate dialog stayed open")
	}
}
