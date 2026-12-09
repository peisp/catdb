package nativeapp

import (
	"context"
	"encoding/json"
)

// workspaceSnapshot is the persisted open-query-tabs state, stored in
// app_settings as JSON. Only query tabs are restored; table tabs reload from
// the database and would open stale data.
type workspaceSnapshot struct {
	Tabs    []workspaceSnapshotTab `json:"tabs"`
	Active  int                    `json:"active"`
	SelConn string                 `json:"conn,omitempty"`
}

type workspaceSnapshotTab struct {
	ConnID    string `json:"connId"`
	DB        string `json:"db,omitempty"`
	Schema    string `json:"schema,omitempty"`
	Title     string `json:"title,omitempty"`
	SQL       string `json:"sql"`
	SavedID   string `json:"savedId,omitempty"`
	SavedName string `json:"savedName,omitempty"`
}

// maxRestoredTabs bounds a malformed/old snapshot.
const maxRestoredTabs = 100

// restoreWorkspaceOnce rebuilds the query tabs saved by saveWorkspace. It runs
// once, after the window is shown (signals and the editor need the UI loop).
func (a *App) restoreWorkspaceOnce() {
	if a.workspaceRestored {
		return
	}
	a.workspaceRestored = true
	if a.deps.Settings == nil {
		return
	}
	raw, err := a.deps.Settings.GetWorkspace(context.Background())
	if err != nil || raw == "" {
		return
	}
	var snap workspaceSnapshot
	if json.Unmarshal([]byte(raw), &snap) != nil {
		return
	}
	if snap.SelConn != "" {
		if _, ok := a.m.lookup(snap.SelConn); ok {
			a.selectConn(snap.SelConn)
		}
	}
	var ids []string
	activeID := ""
	for i, st := range snap.Tabs {
		if len(ids) >= maxRestoredTabs {
			break
		}
		if _, ok := a.m.lookup(st.ConnID); !ok {
			continue
		}
		tab := a.newQueryTab(st.ConnID, st.SQL, st.Title, st.DB, st.Schema, st.SavedID, st.SavedName)
		ids = append(ids, tab.id)
		if i == snap.Active {
			activeID = tab.id
		}
	}
	if activeID != "" {
		a.activateTab(activeID)
	}
}

// saveWorkspace snapshots the query tabs for the next launch. Runs on the UI
// thread (window close), so a small synchronous write is fine.
func (a *App) saveWorkspace() {
	if a.deps.Settings == nil || !a.workspaceRestored {
		return
	}
	snap := workspaceSnapshot{Active: -1}
	if conn, ok := a.m.selected(); ok {
		snap.SelConn = conn.ID
	}
	for _, t := range a.tabs.Peek() {
		if t.kind != tabQuery || len(snap.Tabs) >= maxRestoredTabs {
			continue
		}
		if t.id == a.activeTabID.Peek() {
			snap.Active = len(snap.Tabs)
		}
		snap.Tabs = append(snap.Tabs, workspaceSnapshotTab{
			ConnID: t.connID, DB: t.db, Schema: t.schema, Title: t.title.Peek(),
			SQL: t.buffer.String(), SavedID: t.savedID, SavedName: t.savedName,
		})
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return
	}
	_ = a.deps.Settings.SetWorkspace(context.Background(), string(raw))
}
