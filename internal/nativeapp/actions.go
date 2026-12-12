package nativeapp

import (
	wtab "catdb/internal/nativeapp/tab"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	"catdb/internal/nativeapp/settings"
	tbl "catdb/internal/nativeapp/table"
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
	loadTreeRoots(s.a)
}

func (s shellActions) LoadTableData(t *wtab.TableState) {
	tbl.LoadTableData(s.a, t)
}

func (s shellActions) SelectConn(id string) {
	selectConn(s.a, id)
}

func (s shellActions) ReloadNode(n *core.TreeNode) {
	reloadNode(s.a, n)
}

func (s shellActions) RefreshTree() {
	refreshTree(s.a)
}

func (s shellActions) ReloadTableTabs(connID, db, schema string) {
	reloadTableTabs(s.a, connID, db, schema)
}
