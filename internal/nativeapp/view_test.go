package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/storage"
	"catdb/locales"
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
	// The pane closes over its spring before the list goes.
	tt.Advance(600 * time.Millisecond)
	if tt.HasText("Local MySQL") {
		t.Fatalf("sidebar should be hidden, texts %q", tt.Texts())
	}
	if !tt.HasText("Show Sidebar") {
		t.Fatalf("toggle label should say Show Sidebar, texts %q", tt.Texts())
	}
	if err := tt.Click("Show Sidebar"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(600 * time.Millisecond)
	if !tt.HasText("Local MySQL") {
		t.Fatalf("sidebar should be back, texts %q", tt.Texts())
	}
}

// TestSidebarDividerResizes checks the sidebar's edge: the pointer drags it
// between its limits, and a double click puts it back at its default.
func TestSidebarDividerResizes(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	tt := ui.NewTester(a.view, 1200, 760)

	tt.Drag(ui.Point{X: defaultSidebar, Y: 300}, ui.Point{X: 300, Y: 300})
	if got := a.sidebarWidth.Peek(); got != 300 {
		t.Fatalf("dragged to %v, want 300", got)
	}
	tt.Drag(ui.Point{X: 300, Y: 300}, ui.Point{X: 100, Y: 300})
	if got := a.sidebarWidth.Peek(); got != sidebarMin {
		t.Fatalf("dragged past the minimum to %v, want %v", got, sidebarMin)
	}
	tt.PressButton(ui.Point{X: sidebarMin, Y: 300}, 0, 2)
	tt.ReleaseButton(ui.Point{X: sidebarMin, Y: 300}, 0)
	if got := a.sidebarWidth.Peek(); got != defaultSidebar {
		t.Fatalf("double click left %v, want %v", got, defaultSidebar)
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
	settings := &fakeSettings{}
	a := New(Deps{Connections: &fakeConnections{}, Settings: settings})
	a.themePref.Set(bridge.ThemeLight)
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

// TestLocaleSwitchSaysMessagesAgain checks that the window's texts follow the
// app's language in place: the catalogs' messages are said again as it
// changes, so no window has to be rebuilt for a language switch.
func TestLocaleSwitchSaysMessagesAgain(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	tt := ui.NewTester(a.view, 1200, 760)

	en := locales.SidebarTitle()
	zh := locales.In("zh-CN").SidebarTitle()
	if en == zh {
		t.Fatalf("the Chinese title is the English one (%q): the catalog is not in the test binary", en)
	}
	if !tt.HasText(en) {
		t.Fatalf("missing %q in %q", en, tt.Texts())
	}

	tt.SetLocale("zh-CN")
	defer tt.SetLocale("")

	if !tt.HasText(zh) {
		t.Fatalf("after switching: missing %q in %q", zh, tt.Texts())
	}
}
