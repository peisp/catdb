package bridge

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/locales"
)

func TestMachineUpdatePrompt(t *testing.T) {
	release := machineUpdateRelease{version: "1.2.0", notes: "### 更新日志\n\n- Improved sidebar"}
	for _, tc := range []struct {
		button  string
		install bool
	}{
		{locales.CommonCancel(), false},
		{locales.SettingsUpdateInstallRestart(), true},
	} {
		t.Run(tc.button, func(t *testing.T) {
			var calls int
			var install bool
			tt := ui.NewTester(func() {
				machineUpdatePrompt(release, func(confirmed bool) {
					calls++
					install = confirmed
				})
			}, 520, 420)
			t.Cleanup(tt.Close)
			tt.Frame()
			if !tt.HasText(locales.SettingsUpdateAvailable(release.version)) ||
				!tt.HasText("更新日志") || !tt.HasText("Improved sidebar") || calls != 0 {
				t.Fatalf("expected release notes before confirmation, got %q and %d actions", tt.Texts(), calls)
			}
			if err := tt.Click(tc.button); err != nil {
				t.Fatal(err)
			}
			if calls != 1 || install != tc.install {
				t.Fatalf("got %d actions, install = %v, want one action with install = %v", calls, install, tc.install)
			}
		})
	}
}
