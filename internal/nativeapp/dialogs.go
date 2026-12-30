package nativeapp

import (
	"catdb/internal/nativeapp/backup"
	"catdb/internal/nativeapp/conneditor"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/datatools"
	"catdb/internal/nativeapp/query"
	sidepane "catdb/internal/nativeapp/sidebar"
	"catdb/internal/nativeapp/structureview"
	tbl "catdb/internal/nativeapp/table"
	wspace "catdb/internal/nativeapp/workspace"
)

// dialogs mounts every dialog the window shows: each feature brings its own.
func dialogs(a *core.App) {
	wspace.TabDialogs(a)
	launchAuthDialogs(a)
	tbl.TableDialogs(a)
	conneditor.DBDialogs(a)
	datatools.ExportDialogs(a)
	structureview.StructureDialogs(a)
	datatools.DataToolDialogs(a)
	backup.Dialog(a)
	cellViewDialogs(a)
	cellEditDialogs(a)
	query.ConnectRunDialogs(a)
	query.SavedQueryDialogs(a)
	sidepane.Dialogs(a)
}
