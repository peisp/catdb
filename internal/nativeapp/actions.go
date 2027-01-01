package nativeapp

import (
	wtab "catdb/internal/nativeapp/tab"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	"catdb/internal/nativeapp/settings"
	tbl "catdb/internal/nativeapp/table"
	dbtables "catdb/internal/nativeapp/tables"
	objtree "catdb/internal/nativeapp/tree"
	"catdb/internal/storage"
)

// shellActions is the app's cross-feature surface for the feature packages.
type shellActions struct{ a *core.App }

func (s shellActions) NewQueryTab(connID, sql, title, db, schema, savedID, savedName string) *wtab.WorkspaceTab {
	return query.NewQueryTab(s.a, connID, sql, title, db, schema, savedID, savedName)
}

func (s shellActions) OpenSettingsAt(section int) {
	settings.OpenSettingsAt(s.a, section)
}

func (s shellActions) OnConnectionSaved(saved storage.ConnectionProfile) {
	onConnectionSaved(s.a, saved)
}

func (s shellActions) ReloadTreeRoots() {
	objtree.LoadTreeRoots(s.a)
}

func (s shellActions) LoadTableData(t *wtab.TableState) {
	tbl.LoadTableData(s.a, t)
}

func (s shellActions) SelectConn(id string) {
	selectConn(s.a, id)
}

func (s shellActions) ReloadNode(n *core.TreeNode) {
	objtree.ReloadNode(s.a, n)
}

func (s shellActions) RefreshTree() {
	objtree.RefreshTree(s.a)
}

func (s shellActions) ReloadTableTabs(connID, db, schema string) {
	dbtables.ReloadTableTabs(s.a, connID, db, schema)
}

func (s shellActions) ToggleSidebar() {
	toggleSidebar(s.a)
}

func (s shellActions) ConnectSelected() {
	connectSelected(s.a)
}

func (s shellActions) ConnectThen(connID string, done func(bool)) {
	connectThen(s.a, connID, done)
}

func (s shellActions) DisconnectSelected() {
	disconnectSelected(s.a)
}

func (s shellActions) Refresh() {
	refresh(s.a)
}
