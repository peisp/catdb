package nativeapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/storage"
)

type fakeLaunchAuth struct {
	ids       []string
	passwords []string
	oks       []bool
}

func (f *fakeLaunchAuth) Submit(id, password string, ok bool) bool {
	f.ids = append(f.ids, id)
	f.passwords = append(f.passwords, password)
	f.oks = append(f.oks, ok)
	return true
}

func newLaunchAuthApp(t *testing.T) (*App, *fakeLaunchAuth, *ui.Tester) {
	t.Helper()
	auth := &fakeLaunchAuth{}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local MySQL", "")},
		live:  []string{"1"},
	})
	a.deps.LaunchAuth = auth
	tt := ui.NewTester(a.view, 1200, 760)
	return a, auth, tt
}

func TestLaunchAuthPromptsAndSubmits(t *testing.T) {
	a, auth, tt := newLaunchAuthApp(t)
	a.handleLaunchAuthRequest("r1", "Local MySQL", "root")
	tt.Frame()
	req := a.launchAuth.Peek()
	if req == nil {
		t.Fatal("password dialog did not open")
	}
	for _, want := range []string{"Local MySQL", "root", bridge.Tr("launchAuth.password")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in launch auth dialog: %q", want, tt.Texts())
		}
	}
	req.passwd.Set("secret")
	a.resolveLaunchAuth(true)
	if len(auth.ids) != 1 || auth.ids[0] != "r1" || auth.passwords[0] != "secret" || !auth.oks[0] {
		t.Fatalf("submitted = %+v %+v %+v", auth.ids, auth.passwords, auth.oks)
	}
	if a.launchAuth.Peek() != nil {
		t.Fatal("dialog stayed open")
	}
}

func TestLaunchAuthCancels(t *testing.T) {
	a, auth, tt := newLaunchAuthApp(t)
	a.handleLaunchAuthRequest("r2", "Local MySQL", "root")
	tt.Frame()
	a.resolveLaunchAuth(false)
	if len(auth.ids) != 1 || auth.ids[0] != "r2" || auth.oks[0] {
		t.Fatalf("submitted = %+v %+v", auth.ids, auth.oks)
	}
}

func TestLaunchAuthDismissReleasesBroker(t *testing.T) {
	a, auth, tt := newLaunchAuthApp(t)
	a.handleLaunchAuthRequest("r3", "Local MySQL", "root")
	tt.Frame()
	// DialogFor dismissal (Escape/backdrop) sets the signal without a button.
	a.launchAuth.Set(nil)
	tt.Frame()
	if len(auth.ids) != 1 || auth.ids[0] != "r3" || auth.oks[0] {
		t.Fatalf("dismiss did not cancel: %+v %+v", auth.ids, auth.oks)
	}
}

func TestLaunchAuthSecondRequestIsCancelled(t *testing.T) {
	a, auth, tt := newLaunchAuthApp(t)
	a.handleLaunchAuthRequest("r4", "Local MySQL", "root")
	tt.Frame()
	a.handleLaunchAuthRequest("r5", "Local MySQL", "root")
	if len(auth.ids) != 1 || auth.ids[0] != "r5" || auth.oks[0] {
		t.Fatalf("second request = %+v %+v", auth.ids, auth.oks)
	}
	if req := a.launchAuth.Peek(); req == nil || req.ID != "r4" {
		t.Fatalf("first dialog lost: %+v", req)
	}
}
