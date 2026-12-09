package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/services"
	"catdb/internal/storage"
)

func TestHandleLaunchSelectsAndOpensConsole(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{
			testConn("1", "One", ""),
			testConn("2", "Two", ""),
		},
		live: []string{"1"},
	})
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	a.HandleLaunch(services.LaunchOutcome{ConnectionIDs: []string{"2"}, ConsoleIDs: []string{"2"}})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if a.m.sel.Peek() == "2" && len(a.tabs.Peek()) == 1 {
			break
		}
	}
	if got := a.m.sel.Peek(); got != "2" {
		t.Fatalf("selected = %q", got)
	}
	tabs := a.tabs.Peek()
	if len(tabs) != 1 || tabs[0].connID != "2" || tabs[0].kind != tabQuery {
		t.Fatalf("tabs = %+v", tabs)
	}
	if a.pendingLaunch != nil {
		t.Fatal("pending launch was not consumed")
	}
}
