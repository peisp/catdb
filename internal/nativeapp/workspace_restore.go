package nativeapp

import (
	"context"
	"encoding/json"

	wtab "catdb/internal/nativeapp/tab"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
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
	SavedSQL  string `json:"savedSql,omitempty"`
	Dirty     bool   `json:"dirty,omitempty"`
	SavedID   string `json:"savedId,omitempty"`
	SavedName string `json:"savedName,omitempty"`
}

// maxRestoredTabs bounds a malformed/old snapshot.
const maxRestoredTabs = 100

// restoreWorkspaceOnce rebuilds the query tabs saved by saveWorkspace. It runs
// once, after the window is shown (signals and the editor need the UI loop).
func restoreWorkspaceOnce(a *core.App) {
	if a.WorkspaceRestored {
		return
	}
	a.WorkspaceRestored = true
	if a.Deps.Settings == nil {
		return
	}
	raw, err := a.Deps.Settings.GetWorkspace(context.Background())
	if err != nil || raw == "" {
		return
	}
	var snap workspaceSnapshot
	if json.Unmarshal([]byte(raw), &snap) != nil {
		return
	}
	if snap.SelConn != "" {
		if _, ok := a.M.Lookup(snap.SelConn); ok {
			selectConn(a, snap.SelConn)
		}
	}
	var ids []string
	activeID := ""
	for i, st := range snap.Tabs {
		if len(ids) >= maxRestoredTabs {
			break
		}
		if _, ok := a.M.Lookup(st.ConnID); !ok {
			continue
		}
		savedSQL := st.SQL
		if st.Dirty {
			savedSQL = st.SavedSQL
		}
		tab := query.RestoreQueryTab(a, st.ConnID, st.SQL, savedSQL, st.Title, st.DB, st.Schema, st.SavedID, st.SavedName)
		ids = append(ids, tab.Id)
		if i == snap.Active {
			activeID = tab.Id
		}
	}
	if activeID != "" {
		core.ActivateTab(a, activeID)
	}
}

// saveWorkspace snapshots the query tabs for the next launch. Runs on the UI
// thread (window close), so a small synchronous write is fine.
func saveWorkspace(a *core.App) {
	if a.Deps.Settings == nil || !a.WorkspaceRestored {
		return
	}
	snap := workspaceSnapshot{Active: -1}
	if conn, ok := a.M.Selected(); ok {
		snap.SelConn = conn.ID
	}
	for _, t := range a.Tabs.Peek() {
		if t.Kind != wtab.TabQuery || len(snap.Tabs) >= maxRestoredTabs {
			continue
		}
		if t.Id == a.ActiveTabID.Peek() {
			snap.Active = len(snap.Tabs)
		}
		snap.Tabs = append(snap.Tabs, workspaceSnapshotTab{
			ConnID: t.ConnID, DB: t.Db, Schema: t.Schema, Title: t.Title.Peek(),
			SQL: t.Buffer.String(), SavedSQL: t.SavedSQL, Dirty: t.Dirty(),
			SavedID: t.SavedID, SavedName: t.SavedName,
		})
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return
	}
	_ = a.Deps.Settings.SetWorkspace(context.Background(), string(raw))
}
