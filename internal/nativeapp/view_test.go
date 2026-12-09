package nativeapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/storage"
)

func TestMainWindowRendersConnections(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{
			testConn("1", "Local MySQL", ""),
			testConn("2", "Staging", "g1"),
		},
		groups: []storage.Group{{ID: "g1", Name: "Work"}},
		live:   []string{"1"},
	})
	tt := ui.NewTester(a.view, 1200, 760)

	for _, want := range []string{"Connections", "Ungrouped", "Local MySQL", "Work", "Staging", "catdb"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %q", want, tt.Texts())
		}
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("signals read once, outside any binding: %v", got)
	}
}

func TestSelectConnectionShowsWorkspace(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns:  []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:   []string{"1"},
		server: dbServerInfo("8.0.36", "root@localhost"),
	})
	tt := ui.NewTester(a.view, 1200, 760)

	if !tt.HasText("Double-click a connection in the sidebar") {
		t.Fatalf("welcome hint missing: %q", tt.Texts())
	}

	if err := tt.Click("Local MySQL"); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"Run a query to see its results.", "New Query", "Connected", "8.0.36"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q after selecting: %q", want, tt.Texts())
		}
	}
	if got := tt.Untracked(); len(got) > 0 {
		t.Fatalf("signals read once, outside any binding: %v", got)
	}
}

func TestToggleSidebar(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	tt := ui.NewTester(a.view, 1200, 760)

	if err := tt.Click("Hide Sidebar"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Local MySQL") {
		t.Fatalf("sidebar should be hidden, texts %q", tt.Texts())
	}
	if !tt.HasText("Show Sidebar") {
		t.Fatalf("toggle label should say Show Sidebar, texts %q", tt.Texts())
	}
	if err := tt.Click("Show Sidebar"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Local MySQL") {
		t.Fatalf("sidebar should be back, texts %q", tt.Texts())
	}
}

func TestWelcomeWithoutConnections(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	tt := ui.NewTester(a.view, 1200, 760)

	if !tt.HasText("No connections yet") {
		t.Fatalf("empty welcome missing: %q", tt.Texts())
	}
}

func TestThemeButtonCyclesPreference(t *testing.T) {
	bridge.InitTheme(bridge.ThemeLight)
	t.Cleanup(func() { bridge.InitTheme(bridge.ThemeSystem) })

	settings := &fakeSettings{}
	a := New(Deps{Connections: &fakeConnections{}, Settings: settings})
	tt := ui.NewTester(a.view, 1200, 760)

	if err := tt.Click("Light"); err != nil {
		t.Fatal(err)
	}
	if settings.theme != bridge.ThemeDark {
		t.Fatalf("theme = %q after a click, want %q", settings.theme, bridge.ThemeDark)
	}
}

func TestClickingConnectionFocusesItsRow(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	tt := ui.NewTester(a.view, 1200, 760)

	if err := tt.Click("Local MySQL"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("Local MySQL") {
		t.Fatal("clicking a connection should focus its row (accent selection)")
	}
	if err := tt.Click("Hide Sidebar"); err != nil {
		t.Fatal(err)
	}
	if tt.Focused("Local MySQL") {
		t.Fatal("hiding the sidebar should take focus from the row")
	}
}
