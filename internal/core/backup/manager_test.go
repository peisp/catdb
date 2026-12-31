package backup

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/egoist/mygo"
	"os"
	"path/filepath"
	"testing"

	"catdb/internal/core/backup/archive"
	"catdb/internal/storage"
	"github.com/google/uuid"
)

func TestPublication(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "output")
	ctx, cancel := context.WithCancel(t.Context())
	if !errors.Is(publish(ctx, path, func(f *os.File) error { cancel(); return nil }), context.Canceled) {
		t.Fatal("cancel")
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatal("partial file leaked")
	}
	if e := os.WriteFile(path, []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	if publish(t.Context(), path, func(f *os.File) error { return nil }) == nil {
		t.Fatal("overwrote existing file")
	}
	if b, _ := os.ReadFile(path); string(b) != "original" {
		t.Fatal("destination changed")
	}
}

func TestImportLifecycle(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	s, e := storage.Open(filepath.Join(dir, "test.db"))
	must(e)
	defer s.Close()
	m := New(s, nil)
	defer m.Shutdown()
	id := uuid.NewString()
	f, e := os.CreateTemp(dir, "source")
	must(e)
	w := archive.New(f, id, "sample", true)
	w.Manifest.Source.Database = "sample"
	w.Manifest.Source.Driver = "test"
	w.Database = map[string]string{"name": "sample"}
	must(w.Close())
	must(f.Close())
	q := Request{Action: "import", Directory: dir, Path: f.Name()}
	_, e = m.Run(ctx, q)
	must(e)
	if _, e = m.Run(ctx, q); e == nil {
		t.Fatal("accepted duplicate id")
	}
	get := func() storage.BackupRecord {
		r, e := m.Records(ctx)
		must(e)
		if len(r) != 1 {
			t.Fatal(r)
		}
		return r[0]
	}
	b := get()
	if !b.Imported || b.Status != "ready" || b.Hash == "" {
		t.Fatal(b)
	}
	exported := filepath.Join(dir, "copy.catdbbackup")
	_, e = m.Run(ctx, Request{Action: "copy", ID: id, Path: exported})
	must(e)
	history, e := m.Jobs(ctx)
	must(e)
	for _, kind := range []string{"copy", "import"} {
		found := false
		for _, job := range history {
			if job.Kind == kind && job.Status == "succeeded" {
				found = true
				if job.Database != "sample" || job.Bytes != b.Size || job.Bytes == 0 {
					t.Fatal(job)
				}
			}
		}
		if !found {
			t.Fatal("missing job", kind)
		}
	}
	moved := filepath.Join(dir, "moved")
	must(os.Rename(b.Path, moved))
	must(s.SaveBackupJob(ctx, storage.BackupJob{ID: "lost", Status: "running"}))
	must(m.Reconcile(ctx))
	if get().Status != "missing" {
		t.Fatal("missing")
	}
	jobs, e := m.Jobs(ctx)
	must(e)
	for _, j := range jobs {
		if j.ID == "lost" && j.Status != "interrupted" {
			t.Fatal(j)
		}
	}
	_, e = m.Run(ctx, Request{Action: "locate", ID: id, Path: moved})
	must(e)
	if get().Status != "ready" {
		t.Fatal("relocation")
	}
	_, e = m.Run(ctx, Request{Action: "forget", ID: id})
	must(e)
	_, e = os.Stat(moved)
	must(e)
}

func TestVerifyUpdatesLegacyIndex(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, err := storage.Open(filepath.Join(dir, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m := New(s, nil)
	defer m.Shutdown()
	_, err = m.Run(ctx, Request{Action: "import", Directory: dir, Path: filepath.Join("archive", "testdata", "v1.catdbbackup")})
	if err != nil {
		t.Fatal(err)
	}
	read := func() storage.BackupRecord {
		t.Helper()
		list, err := m.Records(ctx)
		if err != nil || len(list) != 1 {
			t.Fatalf("records %v: %v", list, err)
		}
		return list[0]
	}
	b := read()
	var meta storage.BackupMetadata
	if err := json.Unmarshal([]byte(b.Metadata), &meta); err != nil || len(meta.Rows) != 1 || meta.Rows[0] != 1 {
		t.Fatalf("index %v: %v", meta, err)
	}
	b.Metadata = `{"Objects":["1 table items"]}`
	b.Name = "Renamed"
	if err := s.UpdateBackup(ctx, b); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Run(ctx, Request{Action: "verify", ID: b.ID}); err != nil {
		t.Fatal(err)
	}
	got := read()
	var updated storage.BackupMetadata
	if err := json.Unmarshal([]byte(got.Metadata), &updated); err != nil || len(updated.Rows) != 1 || updated.Rows[0] != 1 || got.Name != b.Name || !got.Imported || got.Hash != b.Hash {
		t.Fatalf("verify: %+v %v", got, err)
	}
}

func TestRecoveryPreservesIntent(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s, e := storage.Open(filepath.Join(dir, "app.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	m := New(s, nil)
	defer m.Shutdown()
	mygo.App.SetPath(mygo.PathDocuments, dir)
	t.Cleanup(func() { mygo.App.SetPath(mygo.PathDocuments, "") })
	root := filepath.Join(dir, "CatDB", "backups", "imported")
	if e = os.MkdirAll(root, 0700); e != nil {
		t.Fatal(e)
	}
	id := uuid.NewString()
	path := filepath.Join(root, id+".catdbbackup")
	e = publish(ctx, path, func(f *os.File) error {
		w := archive.New(f, id, "orphan", false)
		w.Manifest.Source.Database = "demo"
		w.Manifest.Source.Driver = "mysql"
		w.Manifest.Source.Flavor = "mysql"
		w.Manifest.Source.Version = "8.4.4"
		w.Manifest.Consistency.Mode = "snapshot"
		w.Manifest.Consistency.Data = "transactional_snapshot"
		w.Manifest.Consistency.Schema = "conditional"
		w.Database = map[string]string{"name": "demo"}
		return w.Close()
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = m.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	list, e := m.Records(ctx)
	if e != nil || len(list) != 1 || !list[0].Imported || list[0].Status != "ready" {
		t.Fatal(list, e)
	}
	if _, e = m.Run(ctx, Request{Action: "forget", ID: id}); e != nil {
		t.Fatal(e)
	}
	if e = m.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	list, e = m.Records(ctx)
	if e != nil || len(list) != 0 {
		t.Fatal(list, e)
	}
	if _, e = os.Stat(path); e != nil {
		t.Fatal(e)
	}
}

func TestCoordinator(t *testing.T) {
	m := New(nil, nil)
	defer m.Shutdown()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, release, e := m.reserve(ctx, "r", Request{ID: "file", Action: "restore"}, cancel)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	for _, q := range []Request{{Action: "restore", ID: "other"}, {Action: "delete", ID: "file"}} {
		if _, _, e = m.reserve(ctx, "other", q, cancel); e == nil {
			t.Fatal("conflict", q)
		}
	}
	other, stop := context.WithCancel(t.Context())
	defer stop()
	_, done, e := m.reserve(other, "b", Request{Action: "create", ID: "other"}, stop)
	if e != nil {
		t.Fatal(e)
	}
	defer done()
	m.CancelJob("r")
	if ctx.Err() == nil || other.Err() != nil {
		t.Fatal("cancellation leaked")
	}
}

func TestCrashRecoveryOnlyRemovesOwnedPartial(t *testing.T) {
	dir := t.TempDir()
	s, e := storage.Open(filepath.Join(dir, "app.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	m := New(s, nil)
	defer m.Shutdown()
	if e = os.MkdirAll(m.journalRoot(), 0700); e != nil {
		t.Fatal(e)
	}
	id := uuid.NewString()
	file := filepath.Join(dir, ".catdb-"+id+".partial")
	other := filepath.Join(dir, "other.partial")
	for _, path := range []string{file, other} {
		if e = os.WriteFile(path, []byte("partial"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	for key, path := range map[string]string{id: file, uuid.NewString(): other} {
		if e = os.WriteFile(filepath.Join(m.journalRoot(), key), []byte(path), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e = m.Reconcile(t.Context()); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(file); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	if _, e = os.Stat(other); e != nil {
		t.Fatal(e)
	}
}

// Publish without ever replacing an existing destination.
func publish(ctx context.Context, path string, write func(*os.File) error) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".catdb-*.partial")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	return finishPublication(ctx, path, f, write)
}
