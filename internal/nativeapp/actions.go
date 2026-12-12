package nativeapp

import (
	wtab "catdb/internal/nativeapp/tab"

	"catdb/internal/nativeapp/core"
)

// shellActions is the app's cross-feature surface for the feature packages.
type shellActions struct{ a *core.App }

func (s shellActions) NewQueryTab(connID, sql, title, db, schema, savedID, savedName string) *wtab.WorkspaceTab {
	return newQueryTab(s.a, connID, sql, title, db, schema, savedID, savedName)
}

func (s shellActions) OpenSettingsAt(section int) {
	openSettingsAt(s.a, section)
}
