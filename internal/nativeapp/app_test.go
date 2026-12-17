package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo"

	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/services"
	"catdb/internal/storage"
)

// The traffic lights share the toolbar's center line, within the half DIP
// that whole-DIP traffic light positions allow.
func TestTrafficLightsCenterOnToolbar(t *testing.T) {
	if got := trafficLightPosition(false); got != nil {
		t.Fatalf("non-macOS traffic light position = %+v, want none", got)
	}
	p := trafficLightPosition(true)
	if p == nil {
		t.Fatal("macOS traffic light position is missing")
	}
	if p.X != macTrafficLightInset {
		t.Fatalf("traffic light x = %d, want %d", p.X, macTrafficLightInset)
	}
	center := float32(p.Y) + float32(macTrafficLightSize)/2
	want := float32(core.ToolbarHeight) / 2
	if center < want-0.5 || center > want+0.5 {
		t.Fatalf("traffic lights centered at y=%v with %d-tall buttons, want %v", center, macTrafficLightSize, want)
	}
}

// A window taller than the display's work area is shrunk and moved into it,
// so the workspace footer and status bar cannot sit behind the taskbar.
func TestFitWindowToWorkArea(t *testing.T) {
	display := func(x, y, w, h int) mygo.Display {
		return mygo.Display{WorkArea: mygo.Rectangle{X: x, Y: y, Width: w, Height: h}}
	}
	cases := []struct {
		name    string
		window  mygo.Rectangle
		display []mygo.Display
		want    mygo.Rectangle
	}{
		{
			name:    "already fits",
			window:  mygo.Rectangle{X: 100, Y: 100, Width: 1200, Height: 760},
			display: []mygo.Display{display(0, 0, 1920, 1040)},
			want:    mygo.Rectangle{X: 100, Y: 100, Width: 1200, Height: 760},
		},
		{
			name:    "taller than the work area",
			window:  mygo.Rectangle{X: 100, Y: 100, Width: 1200, Height: 760},
			display: []mygo.Display{display(0, 0, 1366, 720)},
			want:    mygo.Rectangle{X: 100, Y: 0, Width: 1200, Height: 720},
		},
		{
			name:    "larger than the work area",
			window:  mygo.Rectangle{X: -100, Y: -50, Width: 1400, Height: 900},
			display: []mygo.Display{display(0, 0, 1000, 700)},
			want:    mygo.Rectangle{X: 0, Y: 0, Width: 1000, Height: 700},
		},
		{
			name:   "moves to the display it overlaps most",
			window: mygo.Rectangle{X: 1500, Y: 100, Width: 1200, Height: 600},
			display: []mygo.Display{
				display(0, 0, 1920, 1040),
				display(1920, 0, 1920, 1040),
			},
			want: mygo.Rectangle{X: 1920, Y: 100, Width: 1200, Height: 600},
		},
		{
			name:    "off every display",
			window:  mygo.Rectangle{X: -5000, Y: -5000, Width: 1200, Height: 760},
			display: []mygo.Display{{Primary: true, WorkArea: mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}}},
			want:    mygo.Rectangle{X: 0, Y: 0, Width: 1200, Height: 760},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := fitBoundsToWorkArea(c.window, c.display); got != c.want {
				t.Fatalf("fitted = %+v, want %+v", got, c.want)
			}
		})
	}
}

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
