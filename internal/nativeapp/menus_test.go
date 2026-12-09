package nativeapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/storage"
)

func TestConnectionMenuDeletes(t *testing.T) {
	fake := &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")}}
	a := newTestApp(t, fake)
	tt := ui.NewTester(a.view, 1200, 760)

	if err := tt.RightClick("Local MySQL"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(bridge.Tr("ctx.conn.delete")); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(bridge.Tr("common.delete")); err != nil {
		t.Fatal(err)
	}
	if len(fake.deleted) != 1 || fake.deleted[0] != "1" {
		t.Fatalf("deleted = %v", fake.deleted)
	}
}

func TestGroupMenuCreatesGroup(t *testing.T) {
	fake := &fakeConnections{
		conns:  []storage.ConnectionProfile{testConn("1", "Local MySQL", "g1")},
		groups: []storage.Group{{ID: "g1", Name: "Work"}},
	}
	a := newTestApp(t, fake)
	tt := ui.NewTester(a.view, 1200, 760)

	if err := tt.RightClick("Work"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem(bridge.Tr("ctx.sidebar.newGroup")); err != nil {
		t.Fatal(err)
	}
	tt.Type("Staging")
	if err := tt.Click(bridge.Tr("common.save")); err != nil {
		t.Fatal(err)
	}
	if len(fake.savedGrp) != 1 || fake.savedGrp[0].Name != "Staging" {
		t.Fatalf("saved groups = %+v", fake.savedGrp)
	}
}
