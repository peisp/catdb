package sidebar

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The toggle stays beside the macOS traffic lights, and on Windows keeps the
// Wails app's placement: 110 DIPs in while the sidebar is open, sliding to
// 10 DIPs as the sidebar closes.
func TestSidebarToggleLeft(t *testing.T) {
	cases := []struct {
		name          string
		bar           ui.TitleBar
		closed, width float32
		mac           bool
		want          float32
	}{
		{"macOS beside the traffic lights", ui.TitleBar{Left: 74}, 0, 210, true, 86},
		{"macOS keeps its place while closing", ui.TitleBar{Left: 74}, 210, 210, true, 86},
		{"Windows sidebar open", ui.TitleBar{}, 0, 210, false, 110},
		{"Windows sidebar half closed", ui.TitleBar{}, 105, 210, false, 60},
		{"Windows sidebar closed", ui.TitleBar{}, 210, 210, false, 10},
		{"Windows follows a narrower sidebar", ui.TitleBar{}, 180, 180, false, 10},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sidebarToggleLeft(c.bar, c.closed, c.width, c.mac); got != c.want {
				t.Fatalf("left = %v, want %v", got, c.want)
			}
		})
	}
}
