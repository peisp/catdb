package nativeapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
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
		ui.Column().Style(s.Gap(10)).Children(func() {
			ui.Text(tr("launchAuth.title", "name", req.Name)).Style(s.FontSize(15),
				s.FontWeight(s.Semibold), s.TextColor(colorTextPrimary))
			ui.Text(bridge.Tr("launchAuth.hint")).Style(welcomeHint)
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.Text(bridge.Tr("launchAuth.user")).Style(s.Width(80), s.FontSize(12),
					s.TextColor(colorTextSecondary))
				ui.Text(req.User).Style(s.FontSize(12), s.Font("monospace"), s.TextColor(colorTextPrimary))
			})
			ui.TextInput(req.passwd).Password(true).
				OnSubmit(func() { a.resolveLaunchAuth(true) }).
				Label(bridge.Tr("launchAuth.password")).
				Style(s.Width(s.Fill), s.Height(28), s.FontSize(12))
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(bridge.Tr("common.cancel")).OnClick(func() { a.resolveLaunchAuth(false) })
				ui.PrimaryButton(bridge.Tr("launchAuth.connect")).OnClick(func() { a.resolveLaunchAuth(true) })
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
