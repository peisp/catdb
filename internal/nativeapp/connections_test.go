package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/storage"
)

func TestMoveConnectionToGroup(t *testing.T) {
	conns := &fakeConnections{
		conns:  []storage.ConnectionProfile{testConn("1", "Local", "")},
		groups: []storage.Group{{ID: "g1", Name: "Work"}},
	}
	a := newTestApp(t, conns)
	tt := ui.NewTester(a.view, 1200, 760)
	a.moveConnection("1", "g1")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(conns.conns) > 0 && conns.conns[0].GroupID == "g1" {
			return
		}
	}
	t.Fatalf("group = %q", conns.conns[0].GroupID)
}
