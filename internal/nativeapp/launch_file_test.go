package nativeapp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/services"
	"catdb/internal/storage"
)

func TestApplyLaunchOpensFiles(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
		live:  []string{"1"},
	})
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	path := filepath.Join(t.TempDir(), "script.sql")
	if err := os.WriteFile(path, []byte("select 1;\nselect 2;"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.applyLaunch(services.LaunchOutcome{Files: []string{path}})
	tt.Frame()
	var found *workspaceTab
	for _, tab := range a.tabs.Peek() {
		if tab.kind == tabQuery {
			found = tab
		}
	}
	if found == nil {
		t.Fatalf("no query tab opened: %+v", a.tabs.Peek())
	}
	if found.title.Peek() != "script.sql" {
		t.Fatalf("title = %q", found.title.Peek())
	}
	if got := found.buffer.String(); got != "select 1;\nselect 2;" {
		t.Fatalf("buffer = %q", got)
	}
}
