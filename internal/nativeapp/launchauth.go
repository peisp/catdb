package nativeapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/locales"
)

// launchAuthRequest is one pending `-con` authentication prompt. The broker
// parked the launch until resolveLaunchAuth answers it.
type launchAuthRequest struct {
	ID     string
	Name   string
	User   string
	passwd *ui.Signal[string]
}

// subscribeLaunchAuth answers the launcher's password requests: a `-con`
// without a password, for a connection the keyring has no secret for, parks
// until the user fills this dialog or cancels it.
func (a *App) subscribeLaunchAuth() {
	if a.deps.LaunchAuth == nil {
		return
	}
	bridge.Subscribe("connection:password-request", func(data any) {
		m, ok := data.(map[string]any)
		if !ok {
			return
		}
		a.handleLaunchAuthRequest(strOf(m["requestId"]), strOf(m["name"]), strOf(m["user"]))
	})
}

// handleLaunchAuthRequest shows the password dialog for one request. A second
// request while one is open is cancelled rather than queued.
func (a *App) handleLaunchAuthRequest(id, name, user string) {
	if id == "" || a.deps.LaunchAuth == nil {
		return
	}
	if a.launchAuth.Peek() != nil {
		a.deps.LaunchAuth.Submit(id, "", false)
		return
	}
	a.launchAuthID = id
	a.launchAuth.Set(&launchAuthRequest{ID: id, Name: name, User: user, passwd: ui.NewSignal("")})
}

// resolveLaunchAuth answers the broker and closes the dialog. ok=false means
// the user cancelled; either way the blocked launch is released.
func (a *App) resolveLaunchAuth(ok bool) {
	req := a.launchAuth.Peek()
	if req == nil {
		return
	}
	password := ""
	if ok {
		password = req.passwd.Peek()
	}
	a.launchAuthID = ""
	a.launchAuth.Set(nil)
	if a.deps.LaunchAuth != nil {
		a.deps.LaunchAuth.Submit(req.ID, password, ok)
	}
}

// launchAuthDialogs installs the dialog and a fallback for a dialog dismissed
// without a button (Escape / backdrop), which must still release the broker.
func (a *App) launchAuthDialogs() {
	ui.DialogFor(a.launchAuth, func(req *launchAuthRequest, panel ui.Element) {
		panel.Style(s.Width(400))
		ui.Column().Style(gap(10)).Children(func() {
			ui.Text(locales.LaunchAuthTitle(req.Name)).Style(fs(15),
				s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(locales.LaunchAuthHint()).Style(welcomeHint)
			ui.Row().Style(gap(8)).Children(func() {
				ui.Text(locales.LaunchAuthUser()).Style(s.Width(80), fs(12),
					s.TextColor(colorTextSecondary))
				ui.Text(req.User).Style(fs(12), s.Font("monospace"), s.TextColor(colorTextPrimary))
			})
			ui.TextInput(req.passwd).Password(true).
				OnSubmit(func() { a.resolveLaunchAuth(true) }).
				Label(locales.LaunchAuthPassword()).
				Style(s.Width(s.Fill), s.Height(28), fs(12))
			ui.Row().Style(gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(func() { a.resolveLaunchAuth(false) })
				ui.PrimaryButton(locales.LaunchAuthConnect()).OnClick(func() { a.resolveLaunchAuth(true) })
			})
		})
	})

	// DialogFor dismisses by setting the signal to nil without telling the
	// broker; the launch would then hang until its five-minute timeout.
	ui.Effect(func() {
		if a.launchAuth.Get() == nil && a.launchAuthID != "" {
			id := a.launchAuthID
			a.launchAuthID = ""
			if a.deps.LaunchAuth != nil {
				a.deps.LaunchAuth.Submit(id, "", false)
			}
		}
	})
}
