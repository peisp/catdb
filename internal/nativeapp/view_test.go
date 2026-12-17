package nativeapp

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/nativeapp/core"
	"catdb/internal/storage"
	"catdb/locales"
)

// tester mounts the main window's view at its default size.
func tester(a *core.App) *ui.Tester {
	return ui.NewTester(func() { view(a) }, 1200, 760)
}

// testerOn mounts the window's view with a platform's shell layout.
func testerOn(a *core.App, mac bool) *ui.Tester {
	return ui.NewTester(func() { viewFor(a, mac) }, 1200, 760)
}

// An error toast offers Copy: the whole message goes to the clipboard and a
// confirmation says so.
func TestErrorToastCopiesItsMessage(t *testing.T) {
	a := liveApp(t)
	tt := tester(a)
	tt.Frame()
	const msg = "permission denied for table users"
	core.ToastError(a, msg)
	tt.Frame()
	if err := tt.Click(locales.CommonCopy()); err != nil {
		t.Fatalf("no Copy action on the error toast: %v (%q)", err, tt.Texts())
	}
	tt.Frame()
	if got := tt.Clipboard(); got != msg {
		t.Fatalf("clipboard = %q, want the message", got)
	}
	if !tt.HasText(locales.CommonCopied()) {
		t.Fatalf("no copied confirmation: %q", tt.Texts())
	}
}

// A connection that takes a while to open says so on the page: the
// workspace shows what it is waiting for, and the row shows a spinner.
func TestConnectingShowsThePageLoading(t *testing.T) {
	release := make(chan struct{})
	conns := &fakeConnections{
		conns:   []storage.ConnectionProfile{testConn("1", "Slow Server", "")},
		connect: func(string) error { <-release; return nil },
	}
	a := newTestApp(t, conns)
	selectConn(a, "1")
	tt := tester(a)
	tt.Frame()

	a.Actions.ConnectSelected()
	tt.Frame()
	if !tt.HasText(locales.DetailConnectingTo("Slow Server")) {
		t.Fatalf("no page loading state: %q", tt.Texts())
	}
	spinners := 0
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleProgress {
			spinners++
		}
	}
	if spinners == 0 {
		t.Fatal("no spinner while connecting")
	}
	if a.M.ConnectingID.Peek() != "1" {
		t.Fatalf("connecting id = %q", a.M.ConnectingID.Peek())
	}

	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !a.M.Connecting.Peek() {
			break
		}
	}
	tt.Frame()
	if tt.HasText(locales.DetailConnectingTo("Slow Server")) {
		t.Fatalf("the loading state stayed: %q", tt.Texts())
	}
	if !a.M.Live.PeekHas("1") {
		t.Fatal("the connection did not become live")
	}
}

func TestMainWindowRendersConnections(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{
			testConn("1", "Local MySQL", ""),
			testConn("2", "Staging", "g1"),
		},
		groups: []storage.Group{{ID: "g1", Name: "Work"}},
		live:   []string{"1"},
	})
	tt := tester(a)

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
	tt := tester(a)

	if !tt.HasText("Double-click a connection in the sidebar") {
		t.Fatalf("welcome hint missing: %q", tt.Texts())
	}

	if err := tt.Click("Local MySQL"); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{locales.TablesTitle(), locales.TablesNewTable(), locales.TablesEmpty(), "New Query", "Connected", "8.0.36"} {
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
	tt := tester(a)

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

// On Windows the compact toolbar spans the window above the sidebar, with the
// sidebar toggle leading the toolbar on either platform.
func TestWindowsToolbarSitsAboveSidebar(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	tt := testerOn(a, false)
	tt.Frame()

	newConnection, ok := tt.Find(locales.ToolbarNewConnection())
	if !ok {
		t.Fatalf("no New Connection button: %q", tt.Texts())
	}
	if newConnection.X >= core.DefaultSidebar {
		t.Fatalf("New Connection starts at x=%v, inside the sidebar instead of above it", newConnection.X)
	}
	if newConnection.Y+newConnection.H > float32(core.ToolbarHeight) {
		t.Fatalf("New Connection ends at y=%v, below the compact toolbar", newConnection.Y+newConnection.H)
	}

	toggle, ok := tt.Find(locales.SidebarCollapse())
	if !ok {
		t.Fatalf("no sidebar toggle: %q", tt.Texts())
	}
	if toggle.X >= newConnection.X {
		t.Fatalf("sidebar toggle at x=%v, after New Connection at x=%v", toggle.X, newConnection.X)
	}
	if toggle.Y+toggle.H > float32(core.ToolbarHeight) {
		t.Fatalf("sidebar toggle ends at y=%v, below the compact toolbar", toggle.Y+toggle.H)
	}
	if _, ok := tt.Find(locales.SidebarRefresh()); ok {
		t.Fatal("the sidebar should not have a Connections header row")
	}
	connection, ok := tt.Find("Local MySQL")
	if !ok {
		t.Fatalf("no connection row: %q", tt.Texts())
	}
	if connection.Y < float32(core.ToolbarHeight) {
		t.Fatalf("connection row starts at y=%v, above the toolbar", connection.Y)
	}

	if err := tt.Click(locales.SidebarCollapse()); err != nil {
		t.Fatal(err)
	}
	tt.Advance(600 * time.Millisecond)
	if tt.HasText("Local MySQL") {
		t.Fatalf("the connection should be hidden with the sidebar, texts %q", tt.Texts())
	}
	show, ok := tt.Find(locales.SidebarExpand())
	if !ok {
		t.Fatalf("no sidebar toggle after hiding: %q", tt.Texts())
	}
	if show.Y+show.H > float32(core.ToolbarHeight) {
		t.Fatalf("sidebar toggle ends at y=%v, below the compact toolbar", show.Y+show.H)
	}
}

// On macOS the sidebar still runs beside the main pane's toolbar, under the
// traffic lights.
func TestMacToolbarSitsBesideSidebar(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	tt := testerOn(a, true)
	tt.Frame()

	newConnection, ok := tt.Find(locales.ToolbarNewConnection())
	if !ok {
		t.Fatalf("no New Connection button: %q", tt.Texts())
	}
	if newConnection.X < core.DefaultSidebar {
		t.Fatalf("New Connection starts at x=%v, left of the sidebar", newConnection.X)
	}
	if newConnection.Y+newConnection.H > float32(core.ToolbarHeight) {
		t.Fatalf("New Connection ends at y=%v, below the toolbar", newConnection.Y+newConnection.H)
	}
	toggle, ok := tt.Find(locales.SidebarCollapse())
	if !ok {
		t.Fatalf("no sidebar toggle: %q", tt.Texts())
	}
	if toggle.Y+toggle.H > float32(core.ToolbarHeight) {
		t.Fatalf("sidebar toggle ends at y=%v, below the toolbar", toggle.Y+toggle.H)
	}
	if toggle.X < core.DefaultSidebar {
		t.Fatalf("sidebar toggle at x=%v, left of the sidebar", toggle.X)
	}
}

// TestSidebarDividerResizes checks the sidebar's edge: the pointer drags it
// between its limits, and a double click puts it back at its default.
func TestSidebarDividerResizes(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	tt := tester(a)

	tt.Drag(ui.Point{X: core.DefaultSidebar, Y: 300}, ui.Point{X: 300, Y: 300})
	if got := a.SidebarWidth.Peek(); got != 300 {
		t.Fatalf("dragged to %v, want 300", got)
	}
	tt.Drag(ui.Point{X: 300, Y: 300}, ui.Point{X: 100, Y: 300})
	if got := a.SidebarWidth.Peek(); got != core.SidebarMin {
		t.Fatalf("dragged past the minimum to %v, want %v", got, core.SidebarMin)
	}
	tt.PressButton(ui.Point{X: core.SidebarMin, Y: 300}, 0, 2)
	tt.ReleaseButton(ui.Point{X: core.SidebarMin, Y: 300}, 0)
	if got := a.SidebarWidth.Peek(); got != core.DefaultSidebar {
		t.Fatalf("double click left %v, want %v", got, core.DefaultSidebar)
	}
}

// Dragging the sidebar's edge past its minimum width closes the sidebar.
func TestSidebarDragPastMinimumCloses(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	tt := tester(a)

	tt.Drag(ui.Point{X: core.DefaultSidebar, Y: 300}, ui.Point{X: core.SidebarCollapseWidth - 10, Y: 300})
	if !a.Collapsed.Peek() {
		t.Fatal("dragging past the minimum width should close the sidebar")
	}
	if got := a.SidebarWidth.Peek(); got != core.SidebarMin {
		t.Fatalf("sidebar width after the collapse = %v, want %v", got, core.SidebarMin)
	}
}

func TestWelcomeWithoutConnections(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	tt := tester(a)

	if !tt.HasText("No connections yet") {
		t.Fatalf("empty welcome missing: %q", tt.Texts())
	}
}

// The status bar's connection details give way to its controls: a long name
// or server user may clip, but the controls stay in the window.
func TestStatusBarFitsWindowWithLongNames(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", strings.Repeat("Very Long Connection Name ", 5), "")},
		live:  []string{"1"},
	})
	selectConn(a, "1")
	info := dbServerInfo("8.0.36", strings.Repeat("root", 30))
	a.M.Server.Set(&info)
	tt := ui.NewTester(func() { viewFor(a, false) }, core.MinWidth, 760)
	tt.Frame()

	update, ok := tt.Find(locales.StatusCheckUpdates())
	if !ok {
		t.Fatalf("no update control in the status bar: %q", tt.Texts())
	}
	if update.X+update.W > core.MinWidth {
		t.Fatalf("update control ends at x=%v, beyond the window width %d", update.X+update.W, core.MinWidth)
	}
}

func TestThemeButtonCyclesPreference(t *testing.T) {
	settings := &fakeSettings{}
	a := New(core.Deps{Connections: &fakeConnections{}, Settings: settings})
	a.ThemePref.Set(bridge.ThemeLight)
	tt := tester(a)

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
	tt := tester(a)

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
	tt := tester(a)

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
