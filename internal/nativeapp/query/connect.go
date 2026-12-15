package query

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/nativeapp/widgets"
	"catdb/locales"
)

// promptConnectRun asks whether to open the tab's connection before running
// its SQL. One prompt at a time: a second Run while it is open keeps it.
func promptConnectRun(a *core.App, t *wtab.WorkspaceTab, explain, selectionOnly bool) {
	if t == nil || a.ConnectRun.Peek() != nil {
		return
	}
	a.ConnectRun.Set(&core.ConnectRunRequest{
		ConnID:        t.ConnID,
		Tab:           t,
		SelectionOnly: selectionOnly,
		Explain:       explain,
	})
}

// needsConnect reports whether a tab's connection is known but not open.
func needsConnect(a *core.App, connID string) bool {
	if connID == "" {
		return false
	}
	if _, ok := a.M.Lookup(connID); !ok {
		return false
	}
	return !a.M.Live.PeekHas(connID)
}

// ConnectRunDialogs asks before opening a query tab's connection; accepting
// opens it and runs the SQL that asked for it.
func ConnectRunDialogs(a *core.App) {
	ui.DialogFor(a.ConnectRun, func(r *core.ConnectRunRequest, panel ui.Element) {
		panel.Style(s.Width(400))
		name := r.ConnID
		if conn, ok := a.M.Lookup(r.ConnID); ok {
			name = conn.Name
		}
		close := func() { a.ConnectRun.Set(nil) }
		ui.Column().Style(widgets.Gap(12)).Children(func() {
			ui.Text(locales.WorkspaceConnectRunTitle()).Style(widgets.Fs(15), s.FontWeight(s.Semibold))
			ui.Text(locales.WorkspaceConnectRunMessage(name)).Style(widgets.WelcomeHint)
			ui.Row().Style(widgets.Gap(8), s.Justify(s.End)).Children(func() {
				ui.Button(locales.CommonCancel()).OnClick(close)
				ui.PrimaryButton(locales.WorkspaceConnectAndRun()).OnClick(func() {
					close()
					a.Actions.ConnectThen(r.ConnID, func(ok bool) {
						if !ok || r.Tab == nil || core.TabByID(a, r.Tab.Id) == nil {
							return
						}
						if r.Explain {
							ExplainQuery(a, r.Tab)
						} else {
							RunQuery(a, r.Tab, r.SelectionOnly)
						}
					})
				})
			})
		})
	})
}
