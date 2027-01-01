package nativeapp

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/storage"
	"catdb/locales"
)

// tester mounts the main window's view at its default size.
func tester(a *core.App) *ui.Tester {
	return ui.NewTester(func() { view(a) }, 1200, 760)
}

func TestStatusBarFitsConnectionAndUpdateVersion(t *testing.T) {
	oldVersion := mygo.App.Version()
	t.Cleanup(func() { mygo.App.SetVersion(oldVersion) })
	mygo.App.SetVersion("0.3.0-beta.1111")

	const connName = "Production MySQL · Singapore Reporting"
	const serverVersion = "8.0.36 MySQL Community Server"
	const serverUser = "reporting@mysql-primary.local"
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", connName, "")},
		live:  []string{"1"},
	})
	selectConn(a, "1")
	a.M.Server.Set(&dbdriver.ServerInfo{Version: serverVersion, User: serverUser})
	a.UpdateVersion.Set("0.3.0")
	const width = 530
	tt := ui.NewTester(func() { statusBar(a) }, width, core.StatusHeight)
	t.Cleanup(tt.Close)
	tt.Frame()

	button, ok := tt.AccessNamed(locales.StatusCheckUpdates())
	if !ok || button.UnclippedBounds.X+button.UnclippedBounds.W > width {
		t.Fatalf("update button should fit inside the status bar: %+v", button)
	}
	label, ok := tt.Find(versionLabel())
	bounds := button.UnclippedBounds
	if !ok || label.W <= 0 || label.X+label.W > bounds.X+bounds.W ||
		label.H >= core.StatusHeight || label.Center().Y != bounds.Center().Y {
		t.Fatalf("the version should fit on one centered line: label=%v button=%v", label, bounds)
	}
	var right float32
	for _, text := range []string{connName, locales.StatusConnected(), serverVersion, serverUser} {
		r, found := tt.Find(text)
		if !found || r.W <= 0 || r.X < right || r.X+r.W > bounds.X {
			t.Fatalf("%q should fit before the update button without overlapping its neighbours: %v", text, r)
		}
		right = r.X + r.W
	}
	if !strings.Contains(button.Description, a.UpdateVersion.Peek()) {
		t.Fatalf("update tooltip should contain the available version: %q", button.Description)
	}
	if !strings.Contains(button.Description, versionLabel()) {
		t.Fatalf("update tooltip should contain the full installed version: %q", button.Description)
	}
}

const trafficLightsLeft = 79

// testerOn mounts the view for a platform, with macOS's traffic lights to the
// left of the toolbar.
func testerOn(a *core.App, mac bool) *ui.Tester {
	tt := ui.NewTester(func() { viewFor(a, mac) }, 1200, 760)
	if mac {
		tt.SetTitleBar(ui.TitleBar{Height: 28, Left: trafficLightsLeft, Bottom: 25, ControlsLeft: 19})
	}
	return tt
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

	// The click starts loadServerInfo, which posts the version on a later frame.
	deadline := time.Now().Add(2 * time.Second)
	for a.M.Server.Peek() == nil && time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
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

// The sidebar runs the window's full height beside the main pane, with the
// toolbar at the top of the main pane and a draggable band above the
// connections. macOS makes the band tall enough for the traffic lights; the
// other platforms use half of it.
func TestSidebarRunsBesideToolbar(t *testing.T) {
	for _, test := range []struct {
		name string
		mac  bool
	}{
		{name: "Windows", mac: false},
		{name: "macOS", mac: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := newTestApp(t, &fakeConnections{
				conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
			})
			tt := testerOn(a, test.mac)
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
			if toggle.X < core.DefaultSidebar {
				t.Fatalf("sidebar toggle at x=%v, left of the sidebar", toggle.X)
			}
			if toggle.Y+toggle.H > float32(core.ToolbarHeight) {
				t.Fatalf("sidebar toggle ends at y=%v, below the toolbar", toggle.Y+toggle.H)
			}
			if _, ok := tt.Find(locales.SidebarRefresh()); ok {
				t.Fatal("the sidebar should not have a Connections header row")
			}
			group, ok := tt.Find(locales.SidebarUngrouped())
			if !ok {
				t.Fatalf("no connection group: %q", tt.Texts())
			}
			if test.mac {
				if group.Y < float32(core.ToolbarHeight) {
					t.Fatalf("macOS connection group starts at y=%v, over the traffic lights", group.Y)
				}
			} else if group.Y >= float32(core.ToolbarHeight) {
				t.Fatalf("connection group starts at y=%v, below the half-height drag band", group.Y)
			}
		})
	}
}

// With the sidebar closed the main pane reaches the window's left edge: the
// toolbar clears controls on the left, and takes no inset without them.
func TestToolbarClearsLeftWindowControls(t *testing.T) {
	for _, test := range []struct {
		name string
		mac  bool
	}{
		{name: "Windows"},
		{name: "macOS", mac: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := newTestApp(t, &fakeConnections{
				conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
			})
			tt := testerOn(a, test.mac)
			tt.Frame()

			if err := tt.Click(locales.SidebarCollapse()); err != nil {
				t.Fatal(err)
			}
			tt.Advance(600 * time.Millisecond)
			show, ok := tt.Find(locales.SidebarExpand())
			if !ok {
				t.Fatalf("no sidebar toggle after hiding: %q", tt.Texts())
			}
			if test.mac {
				if show.X <= trafficLightsLeft {
					t.Fatalf("sidebar toggle at x=%v, over the traffic lights", show.X)
				}
			} else if show.X >= trafficLightsLeft {
				t.Fatalf("sidebar toggle at x=%v, reserving space without left controls", show.X)
			}
			if show.Y+show.H > float32(core.ToolbarHeight) {
				t.Fatalf("sidebar toggle ends at y=%v, below the toolbar", show.Y+show.H)
			}
		})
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

// The main pane never narrows below the toolbar's content: dragging the
// sidebar wider stops where the window's edge minus that width is reached.
func TestSidebarStopsAtToolbarWidth(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	const width = 900
	tt := ui.NewTester(func() { view(a) }, width, 760)
	tt.Frame()
	tt.Drag(ui.Point{X: core.DefaultSidebar, Y: 300}, ui.Point{X: 480, Y: 300})
	tt.Frame()
	mainMin := toolbarContentWidth(a.Ctx.Load(), ui.TitleBar{}, core.DefaultSidebar, 0)
	want := float32(width) - mainMin
	if got := a.SidebarWidth.Peek(); got > want+0.5 {
		t.Fatalf("sidebar width = %v, want at most %v to keep the main pane %v wide", got, want, mainMin)
	}
}

// Windows puts minimize, maximize and close over the toolbar's right end, so
// the minimum main pane width leaves their room as well.
func TestToolbarMinimumLeavesWindowsButtonsRoom(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
	})
	const width = 1050
	const buttons = 138
	bar := ui.TitleBar{Height: core.ToolbarHeight, Right: buttons, Bottom: core.ToolbarHeight}
	tt := ui.NewTester(func() { viewFor(a, false) }, width, 760)
	tt.SetTitleBar(bar)
	tt.Frame()
	tt.Drag(ui.Point{X: core.DefaultSidebar, Y: 300}, ui.Point{X: 480, Y: 300})
	tt.Frame()
	withButtons := toolbarContentWidth(a.Ctx.Load(), bar, core.DefaultSidebar, 0)
	withoutButtons := toolbarContentWidth(a.Ctx.Load(), ui.TitleBar{}, core.DefaultSidebar, 0)
	if withButtons < withoutButtons+buttons-0.5 {
		t.Fatalf("main minimum %v leaves no room for the %v window buttons beside %v",
			withButtons, buttons, withoutButtons)
	}
	want := float32(width) - withButtons
	if got := a.SidebarWidth.Peek(); got > want+0.5 {
		t.Fatalf("sidebar width = %v, want at most %v to leave the window buttons their room",
			got, want)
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
