package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// One private job marker survives abrupt process termination. The marker
// points only to this job's unpublished file, never to the destination.
func (m *Manager) journalRoot() string {
	return filepath.Join(filepath.Dir(m.store.Path()), "backup-jobs")
}

func (m *Manager) publish(ctx context.Context, id, path string, write func(*os.File) error) error {
	if uuid.Validate(id) != nil || len(id) != 36 {
		return errors.New("invalid job id")
	}
	dir := m.journalRoot()
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	partial, e := filepath.Abs(filepath.Join(filepath.Dir(path), ".catdb-"+id+".partial"))
	if e != nil {
		return e
	}
	f, e := os.OpenFile(partial, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	marker := filepath.Join(dir, id)
	journal, e := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		f.Close()
		os.Remove(partial)
		return e
	}
	defer os.Remove(marker)
	defer os.Remove(partial)
	defer f.Close()
	if e = privateFile(journal); e == nil {
		_, e = journal.WriteString(partial)
	}
	if e == nil {
		e = journal.Sync()
	}
	if closeErr := journal.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return finishPublication(ctx, path, f, write)
}

func (m *Manager) recoverPartials(ctx context.Context) error {
	dir := m.journalRoot()
	entries, e := os.ReadDir(dir)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	for _, entry := range entries {
		if e = ctx.Err(); e != nil {
			return e
		}
		id := entry.Name()
		if len(id) != 36 || uuid.Validate(id) != nil || !entry.Type().IsRegular() {
			continue
		}
		marker := filepath.Join(dir, id)
		data, e := os.ReadFile(marker)
		if e != nil {
			continue
		}
		path := string(data)
		if !filepath.IsAbs(path) || filepath.Base(path) != ".catdb-"+id+".partial" {
			continue
		}
		info, e := os.Lstat(path)
		if e == nil && info.Mode().IsRegular() {
			e = os.Remove(path)
		}
		if e == nil || errors.Is(e, os.ErrNotExist) {
			_ = os.Remove(marker)
		}
	}
	return nil
}
