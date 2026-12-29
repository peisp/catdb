package nativeapp

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/nativeapp/agent"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// subscribeLaunchAuth answers the launcher's password requests: a `-con`
// without a password, for a connection the keyring has no secret for, parks
// until the user fills this dialog or cancels it.
func subscribeLaunchAuth(a *core.App) {
	if a.Deps.LaunchAuth == nil {
		return
	}
	bridge.Subscribe("connection:password-request", func(data any) {
		m, ok := data.(map[string]any)
		if !ok {
			return
		}
		handleLaunchAuthRequest(a, agent.StrOf(m["requestId"]), agent.StrOf(m["name"]), agent.StrOf(m["user"]))
	})
}

// handleLaunchAuthRequest shows the password dialog for one request. A second
// request while one is open is cancelled rather than queued.
func handleLaunchAuthRequest(a *core.App, id, name, user string) {
	if id == "" || a.Deps.LaunchAuth == nil {
		return
	}
	if a.LaunchAuth.Peek() != nil {
		a.Deps.LaunchAuth.Submit(id, "", false)
		return
	}
	a.LaunchAuthID = id
	a.LaunchAuth.Set(&core.LaunchAuthRequest{ID: id, Name: name, User: user, Passwd: ui.NewSignal("")})
}

// resolveLaunchAuth answers the broker and closes the dialog. ok=false means
// the user cancelled; either way the blocked launch is released.
func resolveLaunchAuth(a *core.App, ok bool) {
	req := a.LaunchAuth.Peek()
	if req == nil {
		return
	}
	password := ""
	if ok {
		password = req.Passwd.Peek()
	}
	a.LaunchAuthID = ""
	a.LaunchAuth.Set(nil)
	if a.Deps.LaunchAuth != nil {
		a.Deps.LaunchAuth.Submit(req.ID, password, ok)
	}
}

// launchAuthDialogs installs the dialog and a fallback for a dialog dismissed
// without a button (Escape / backdrop), which must still release the broker.
func launchAuthDialogs(a *core.App) {
	ui.DialogFor(a.LaunchAuth, func(req *core.LaunchAuthRequest, panel ui.Element) {
		panel.Style(s.Width(400))
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.LaunchAuthTitle(req.Name)).Style(widgets.DialogTitle)
			ui.Text(locales.LaunchAuthHint()).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8)).Children(func() {
				ui.Text(locales.LaunchAuthUser()).Style(s.Width(80), widgets.Fs(12),
					s.TextColor(widgets.ColorTextSecondary))
				ui.Text(req.User).Style(widgets.Fs(12), s.Font("monospace"), s.TextColor(widgets.ColorTextPrimary))
			})
			visible := ui.NewSignal(false)
			ui.Row().Style(widgets.Gap(6)).Children(func() {
				ui.TextInput(req.Passwd).Password(func() bool { return !visible.Get() }).
					OnSubmit(func() { resolveLaunchAuth(a, true) }).
					Label(locales.LaunchAuthPassword()).
					Style(s.Grow(1), s.MinWidth(0), s.Height(28), widgets.Fs(12))
				widgets.CredentialToggle(visible)
			})
			ui.Row().Style(widgets.DialogActions).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(func() { resolveLaunchAuth(a, false) })
				ui.PrimaryButton(locales.LaunchAuthConnect()).OnClick(func() { resolveLaunchAuth(a, true) })
			})
		})
	})

	// DialogFor dismisses by setting the signal to nil without telling the
	// broker; the launch would then hang until its five-minute timeout.
	ui.Effect(func() {
		if a.LaunchAuth.Get() == nil && a.LaunchAuthID != "" {
			id := a.LaunchAuthID
			a.LaunchAuthID = ""
			if a.Deps.LaunchAuth != nil {
				a.Deps.LaunchAuth.Submit(id, "", false)
			}
		}
	})
}
