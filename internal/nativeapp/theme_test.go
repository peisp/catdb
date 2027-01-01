package nativeapp

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/widgets"
)

// TestStylesFollowThemeMetrics: text sized with fs and gaps with gap follow
// the window theme's FontSize and Spacing, as Theme.Rem and Theme.Space.
func TestStylesFollowThemeMetrics(t *testing.T) {
	tt := ui.NewTester(func() {
		c := ui.Current()
		ui.Column().Style(widgets.Gap(8), widgets.Pad(16)).Children(func() {
			ui.Text("body").Style(widgets.Fs(13))
			ui.Text("mini").Style(widgets.Fs(11))
			ui.Button("scale").OnClick(func() {
				th := *ui.LightTheme()
				th.FontSize = 26
				th.Spacing = 8
				c.SetTheme(&th)
			})
		})
	}, 400, 240)
	tt.Frame()

	body1, ok := tt.Find("body")
	if !ok {
		t.Fatal("no body text")
	}
	mini1, _ := tt.Find("mini")
	gap1 := mini1.Y - (body1.Y + body1.H)
	ratio1 := mini1.H / body1.H

	if err := tt.Click("scale"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	body2, _ := tt.Find("body")
	mini2, _ := tt.Find("mini")
	gap2 := mini2.Y - (body2.Y + body2.H)
	ratio2 := mini2.H / body2.H

	if body2.H <= body1.H*1.5 {
		t.Fatalf("text did not follow the theme's FontSize: %v then %v", body1.H, body2.H)
	}
	if math.Abs(float64(ratio2-ratio1)) > 0.02 {
		t.Fatalf("the type scale changed with the theme: %v then %v", ratio1, ratio2)
	}
	if gap2 <= gap1*1.5 {
		t.Fatalf("gap did not follow the theme's Spacing: %v then %v", gap1, gap2)
	}
	if body2.Y <= body1.Y {
		t.Fatalf("padding did not follow the theme's Spacing: %v then %v", body1.Y, body2.Y)
	}
}
