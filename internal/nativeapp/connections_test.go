package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	sidepane "catdb/internal/nativeapp/sidebar"
	"catdb/internal/storage"
)

func TestMoveConnectionToGroup(t *testing.T) {
	conns := &fakeConnections{
		conns:  []storage.ConnectionProfile{testConn("1", "Local", "")},
		groups: []storage.Group{{ID: "g1", Name: "Work"}},
	}
	a := newTestApp(t, conns)
	tt := tester(a)
	sidepane.MoveConnection(a, "1", "g1")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		conn, err := conns.GetConnection(t.Context(), "1")
		if err == nil && conn.GroupID == "g1" {
			return
		}
	}
	conn, err := conns.GetConnection(t.Context(), "1")
	t.Fatalf("group = %q (err=%v)", conn.GroupID, err)
}

func TestDragConnectionToGroup(t *testing.T) {
	conns := &fakeConnections{
		conns:  []storage.ConnectionProfile{testConn("1", "Local", "")},
		groups: []storage.Group{{ID: "g1", Name: "Work"}},
	}
	a := newTestApp(t, conns)
	tt := tester(a)
	from, ok := tt.Find("Local")
	if !ok {
		t.Fatalf("connection row missing: %q", tt.Texts())
	}
	to, ok := tt.Find("Work")
	if !ok {
		t.Fatalf("group header missing: %q", tt.Texts())
	}
	tt.Drag(ui.Point{X: from.X + from.W/2, Y: from.Y + from.H/2},
		ui.Point{X: to.X + to.W/2, Y: to.Y + to.H/2})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		conn, err := conns.GetConnection(t.Context(), "1")
		if err == nil && conn.GroupID == "g1" {
			return
		}
	}
	conn, err := conns.GetConnection(t.Context(), "1")
	t.Fatalf("group after drop = %q (err=%v)", conn.GroupID, err)
}
