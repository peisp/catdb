package main

import (
	"path/filepath"
	"testing"

	"catdb/internal/storage"
)

// The Wails build exposed ${workspace} for a -con specification, pointing at
// the directory that holds the profile store.
func TestBuiltinVarsWorkspaceIsStoreDir(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "catdb.db"))
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer store.Close()

	got, ok := builtinVars(store).Resolve("workspace")
	if !ok || got != filepath.Dir(store.Path()) {
		t.Fatalf("${workspace} = %q, %v; want %q, true", got, ok, filepath.Dir(store.Path()))
	}
}
