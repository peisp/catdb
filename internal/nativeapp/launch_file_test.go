package nativeapp

import (
	"os"
	"path/filepath"
	"testing"

	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/services"
	"catdb/internal/storage"
)

func TestApplyLaunchOpensFiles(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
		live:  []string{"1"},
	})
	selectConn(a, "1")
	tt := tester(a)
	path := filepath.Join(t.TempDir(), "script.sql")
	if err := os.WriteFile(path, []byte("select 1;\nselect 2;"), 0o644); err != nil {
		t.Fatal(err)
	}
	applyLaunch(a, services.LaunchOutcome{Files: []string{path}})
	tt.Frame()
	var found *wtab.WorkspaceTab
	for _, tab := range a.Tabs.Peek() {
		if tab.Kind == wtab.TabQuery {
			found = tab
		}
	}
	if found == nil {
		t.Fatalf("no query tab opened: %+v", a.Tabs.Peek())
	}
	if found.Title.Peek() != "script.sql" {
		t.Fatalf("title = %q", found.Title.Peek())
	}
	if got := found.Buffer.String(); got != "select 1;\nselect 2;" {
		t.Fatalf("buffer = %q", got)
	}
}
