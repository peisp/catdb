package core

import (
	wtab "catdb/internal/nativeapp/tab"
)

func TabsForConn(a *App, connID string) []*wtab.WorkspaceTab {
	var out []*wtab.WorkspaceTab
	for _, t := range a.Tabs.Get() {
		if t.ConnID == connID {
			out = append(out, t)
		}
	}
	return out
}

// ActivateTab makes a tab the visible one.
func ActivateTab(a *App, id string) {
	t := TabByID(a, id)
	if t == nil {
		return
	}
	a.ActiveTabID.Set(id)
	a.LastTab[t.ConnID] = id
	if conn, ok := a.M.Selected(); !ok || conn.ID != t.ConnID {
		a.Actions.SelectConn(t.ConnID)
	}
}
