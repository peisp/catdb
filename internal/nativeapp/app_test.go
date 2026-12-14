package nativeapp

import (
	"testing"
	"time"

	wtab "catdb/internal/nativeapp/tab"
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
	selectConn(a, "1")
	tt := tester(a)
	HandleLaunch(a, services.LaunchOutcome{ConnectionIDs: []string{"2"}, ConsoleIDs: []string{"2"}})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if a.M.Sel.Peek() == "2" && len(queryTabsOf(a, "2")) == 1 {
			break
		}
	}
	if got := a.M.Sel.Peek(); got != "2" {
		t.Fatalf("selected = %q", got)
	}
	var tabs []*wtab.WorkspaceTab
	for _, tab := range a.Tabs.Peek() {
		if tab.ConnID == "2" {
			tabs = append(tabs, tab)
		}
	}
	if len(tabs) != 2 || !tabs[0].Pinned || tabs[1].Kind != wtab.TabQuery {
		t.Fatalf("tabs = %+v", tabs)
	}
	if a.PendingLaunch != nil {
		t.Fatal("pending launch was not consumed")
	}
}
