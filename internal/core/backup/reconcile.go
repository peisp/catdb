package backup

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"catdb/internal/core/backup/archive"
	"catdb/internal/storage"
	"github.com/google/uuid"
)

// Only inspect the managed layout. Recovered files have no trusted digest
// and are subject to the same review as imports. Never resurrect a removed index.
func (m *Manager) discover(ctx context.Context, records []storage.BackupRecord) error {
	roots, ignored, e := m.store.BackupLocations(ctx)
	if e != nil {
		return e
	}
	roots = append(roots, filepath.Join(filepath.Dir(m.store.Path()), "backups"))
	ids := map[string]bool{}
	for _, b := range records {
		ignored[b.Path] = true
		ids[b.ID] = true
	}
	visited := map[string]bool{}
	for _, root := range roots {
		if visited[root] {
			continue
		}
		visited[root] = true
		e = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil || path == root || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			imported := parts[0] == "imported"
			if d.IsDir() {
				if len(parts) == 1 && !imported && !Supported(parts[0]) || len(parts) > 2 || imported && len(parts) > 1 {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || ignored[path] || imported && len(parts) != 2 || !imported && len(parts) != 3 {
				return nil
			}
			base, ok := strings.CutSuffix(d.Name(), ".catdbbackup")
			if !ok || uuid.Validate(base) != nil {
				return nil
			}
			f, err := os.Open(path)
			if err != nil {
				return nil
			}
			r, err := archive.Open(ctx, f)
			f.Close()
			if err != nil || ids[r.Manifest.ID] {
				return ctx.Err()
			}
			b := recordFor(r, root, path, storage.ConnectionProfile{}, true)
			if e := m.store.InsertBackup(ctx, b, root == filepath.Join(filepath.Dir(m.store.Path()), "backups")); e != nil {
				return e
			}
			ids[b.ID] = true
			b.Status = "ready"
			return m.store.UpdateBackup(ctx, b)
		})
		if e != nil && !errors.Is(e, fs.ErrNotExist) {
			return e
		}
	}
	return ctx.Err()
}
