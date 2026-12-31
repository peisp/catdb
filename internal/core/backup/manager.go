// Package backup coordinates durable jobs and archive publication.
package backup

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/egoist/mygo"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"catdb/internal/core/backup/archive"
	"catdb/internal/core/session"
	"catdb/internal/dbdriver"
	"catdb/internal/registry"
	"catdb/internal/storage"
)

type Request struct {
	Action, ID, Name, Connection, Directory, Path string
	Mixed, Store                                  bool
	MiBPerSecond, TimeoutSeconds                  int
	Limits                                        archive.Limits
	Options                                       dbdriver.RestoreOptions
	Plan                                          dbdriver.RestorePlan
}
type Manager struct {
	store    *storage.Store
	sessions *session.Manager
	mu       sync.Mutex
	active   map[string]*runningJob
	stopped  bool
	wg       sync.WaitGroup
}

func New(store *storage.Store, sessions *session.Manager) *Manager {
	return &Manager{store: store, sessions: sessions, active: map[string]*runningJob{}}
}
func (m *Manager) Records(ctx context.Context) ([]storage.BackupRecord, error) {
	return m.store.BackupRecords(ctx)
}
func (m *Manager) Jobs(ctx context.Context) ([]storage.BackupJob, error) {
	return m.store.BackupJobs(ctx)
}
func provider(driver string) (dbdriver.BackupProvider, error) {
	d, e := registry.Get(driver)
	if e != nil {
		return nil, e
	}
	p, ok := d.(dbdriver.BackupProvider)
	if !ok || p.BackupDriver() != driver {
		return nil, errors.New("backup unsupported")
	}
	return p, nil
}
func Supported(driver string) bool { _, e := provider(driver); return e == nil }

func (m *Manager) Run(ctx context.Context, q Request) (plan dbdriver.RestorePlan, err error) {
	if q.MiBPerSecond < 0 || q.MiBPerSecond > 1<<20 || q.TimeoutSeconds < 0 || q.TimeoutSeconds > 31536000 {
		return plan, errors.New("invalid limits")
	}
	var cancel context.CancelFunc
	if q.TimeoutSeconds > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(q.TimeoutSeconds)*time.Second)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	defer cancel()
	if q.Action == "create" || q.Action == "import" {
		q.ID = uuid.NewString()
	}
	j := storage.BackupJob{ID: uuid.NewString(), Kind: q.Action, BackupID: q.ID, Connection: q.Connection, Database: q.Options.Database, Status: "queued", Started: time.Now().Unix()}
	ctx, release, err := m.reserve(ctx, j.ID, q, cancel)
	if err != nil {
		return plan, err
	}
	defer release()
	if err = m.store.SaveBackupJob(ctx, j); err != nil {
		return plan, err
	}
	defer func() {
		j.Status = "succeeded"
		if err != nil {
			j.Status = "failed"
			j.Code = "operation_failed"
			j.Message = j.Kind + " · " + j.Phase + " · " + fmt.Sprintf("%T", err)
			if ctx.Err() != nil {
				j.Status = "canceled"
				j.Code = ctx.Err().Error()
			}
		}
		j.Finished = time.Now().Unix()
		if e := m.store.SaveBackupJob(context.WithoutCancel(ctx), j); err == nil {
			err = e
		}
	}()
	j.Status = "preflight"
	if err = m.store.SaveBackupJob(ctx, j); err != nil {
		return plan, err
	}
	start := time.Now()
	var last time.Time
	progress := func(phase string, objects, rows, size int64) error {
		j.Objects += objects
		j.Rows += rows
		j.Bytes += size
		if q.MiBPerSecond > 0 && size > 0 {
			wait := time.Duration(float64(j.Bytes)/float64(q.MiBPerSecond<<20)*1e9) - time.Since(start)
			if wait > time.Millisecond*10 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(wait):
				}
			}
		}
		if strings.HasPrefix(phase, "created ") || strings.HasPrefix(phase, "removed ") || strings.HasPrefix(phase, "completed ") {
			j.AppendResult(phase)
		}
		if phase != j.Phase || time.Since(last) > 500*time.Millisecond || rows > 0 && phase == "insert" {
			last = time.Now()
			j.Phase = phase
			j.Status = "running"
			if phase == "finalizing" {
				j.Status = phase
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return m.store.SaveBackupJob(ctx, j)
		}
		return ctx.Err()
	}
	if q.Action == "create" || q.Action == "import" {
		return plan, m.create(ctx, q, &j, progress, nil)
	}
	records, e := m.Records(ctx)
	if e != nil {
		return plan, e
	}
	for _, b := range records {
		if b.ID == q.ID {
			if q.Action != "preflight" && q.Action != "restore" {
				j.Connection, j.Database = b.Connection, b.Database
			}
			return m.apply(ctx, q, b, &j, progress)
		}
	}
	return plan, storage.ErrNotFound
}

func (m *Manager) apply(ctx context.Context, q Request, b storage.BackupRecord, j *storage.BackupJob, p dbdriver.BackupProgress) (plan dbdriver.RestorePlan, err error) {
	switch q.Action {
	case "rename":
		if strings.TrimSpace(q.Name) == "" {
			return plan, errors.New("empty name")
		}
		b.Name = q.Name
		return plan, m.store.UpdateBackup(ctx, b)
	case "forget":
		return plan, m.store.ForgetBackup(ctx, b.ID)
	case "locate":
		b.Path = q.Path
	}
	f, e := os.Open(b.Path)
	if e != nil {
		if q.Action != "locate" && errors.Is(e, os.ErrNotExist) {
			b.Status = "missing"
			_ = m.store.UpdateBackup(ctx, b)
		}
		return plan, e
	}
	defer f.Close()
	r, e := archive.OpenWithLimits(ctx, f, q.Limits)
	if e == nil && r.Hash != b.Hash {
		e = errors.New("archive changed")
	}
	if e != nil {
		if q.Action != "locate" && ctx.Err() == nil && !errors.Is(e, archive.ErrLimit) {
			b.Status = "corrupt"
			if errors.Is(e, archive.ErrUnsupported) {
				b.Status = "unsupported"
			}
			_ = m.store.UpdateBackup(ctx, b)
		}
		return plan, e
	}
	switch q.Action {
	case "locate", "verify":
		b.Metadata = archiveMetadata(r)
		b.Status = "ready"
		return plan, m.store.UpdateBackup(ctx, b)
	case "delete":
		original, e := f.Stat()
		if e != nil {
			return plan, e
		}
		current, e := os.Lstat(b.Path)
		if e != nil || !os.SameFile(original, current) {
			return plan, errors.New("file replaced")
		}
		if e = f.Close(); e != nil {
			return plan, e
		}
		if e = os.Remove(b.Path); e != nil {
			return plan, e
		}
		return plan, m.store.ForgetBackup(ctx, b.ID)
	case "copy":
		return plan, m.publish(ctx, j.ID, q.Path, func(out *os.File) error { return copyFile(ctx, out, f, p) })
	}
	drv, e := provider(b.Driver)
	if e != nil {
		return plan, e
	}
	if q.Action == "sql" {
		return plan, m.publish(ctx, j.ID, q.Path, func(out *os.File) error {
			if strings.HasSuffix(q.Path, ".gz") {
				z := gzip.NewWriter(out)
				if e := drv.ExportSQL(ctx, r, q.Options, z, p); e != nil {
					return e
				}
				return z.Close()
			}
			return drv.ExportSQL(ctx, r, q.Options, out, p)
		})
	}
	if q.Action != "preflight" && q.Action != "restore" {
		return plan, errors.New("unknown backup operation")
	}
	// Provenance is derived from the local index, never a request flag.
	q.Options.External = b.Imported
	profile, e := m.store.GetConnection(ctx, q.Connection)
	if e != nil {
		return plan, e
	}
	if profile.Driver != b.Driver {
		return plan, errors.New("driver mismatch")
	}
	c, e := m.sessions.OpenDedicated(ctx, q.Connection)
	if e != nil {
		return plan, e
	}
	defer c.Close()
	if e = m.claim(ctx, drv, c, q.Options.Database); e != nil {
		return plan, e
	}
	plan, e = drv.PreflightRestore(ctx, c, r, q.Options)
	if e != nil {
		return plan, e
	}
	plan.Connection = q.Connection
	raw, _ := json.Marshal(plan)
	j.Plan = string(raw)
	if q.Action == "preflight" {
		return plan, nil
	}
	if q.Plan.Token != plan.Token || q.Plan.Connection != q.Connection {
		return plan, errors.New("preflight required")
	}
	if len(plan.Remove) > 0 && !q.Options.SkipSafety {
		safety := q
		safety.ID = uuid.NewString()
		safety.Name = "Safety " + q.Options.Database
		safety.Mixed = false
		safety.Action = "create"
		release, e := m.reserveSafety(ctx, safety.ID)
		if e != nil {
			return plan, e
		}
		defer release()
		j.Safety = safety.ID
		if e = m.store.SaveBackupJob(ctx, *j); e != nil {
			return plan, e
		}
		child := storage.BackupJob{ID: safety.ID, BackupID: safety.ID, Kind: "safety", Connection: q.Connection, Database: q.Options.Database, Started: time.Now().Unix(), Status: "running"}
		if e = m.store.SaveBackupJob(ctx, child); e != nil {
			return plan, e
		}
		var lastChild time.Time
		e = m.create(ctx, safety, &child, func(phase string, n, rows, size int64) error {
			child.Objects += n
			child.Rows += rows
			child.Bytes += size
			if phase != child.Phase || time.Since(lastChild) > time.Second {
				child.Phase = phase
				lastChild = time.Now()
				if e := m.store.SaveBackupJob(ctx, child); e != nil {
					return e
				}
			}
			return p("safety "+phase, 0, 0, size)
		}, c)
		child.Finished = time.Now().Unix()
		child.Status = "succeeded"
		if e != nil {
			child.Status = "failed"
			if ctx.Err() != nil {
				child.Status = "canceled"
			}
		}
		if save := m.store.SaveBackupJob(context.WithoutCancel(ctx), child); save != nil {
			return plan, save
		}
		if e != nil {
			return plan, e
		}
	}
	if e = p("restore", 0, 0, 0); e != nil {
		return plan, e
	}
	defer m.monitor(ctx, drv, c)()
	return plan, drv.Restore(ctx, c, r, q.Options, plan, p)
}

func (m *Manager) create(ctx context.Context, q Request, j *storage.BackupJob, p dbdriver.BackupProgress, dedicated dbdriver.Connection) error {
	root := q.Directory
	if root == "" {
		var e error
		root, e = m.DefaultDirectory(ctx)
		if e != nil {
			return e
		}
	}
	builtin, err := documentsBackupDirectory()
	if err != nil {
		return err
	}
	def := root == builtin
	if info, e := os.Stat(root); !def && (e != nil || !info.IsDir() || !filepath.IsAbs(root)) {
		return errors.New("invalid backup directory")
	}
	imported := q.Action == "import"
	var profile storage.ConnectionProfile
	var drv dbdriver.BackupProvider
	var e error
	dir := filepath.Join(root, "imported")
	if !imported {
		profile, e = m.store.GetConnection(ctx, q.Connection)
		if e != nil {
			return e
		}
		drv, e = provider(profile.Driver)
		if e != nil {
			return e
		}
		if !filepath.IsLocal(profile.ID) || filepath.Base(profile.ID) != profile.ID || profile.ID == "." {
			return errors.New("invalid connection id")
		}
		dir = filepath.Join(root, profile.Driver, profile.ID)
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	path := filepath.Join(dir, q.ID+".catdbbackup")
	var b storage.BackupRecord
	inserted := false
	e = m.publish(ctx, j.ID, path, func(out *os.File) error {
		if imported {
			f, e := os.Open(q.Path)
			if e != nil {
				return e
			}
			defer f.Close()
			if e = copyFile(ctx, out, f, p); e != nil {
				return e
			}
		} else {
			c := dedicated
			if c == nil {
				var err error
				c, err = m.sessions.OpenDedicated(ctx, q.Connection)
				if err != nil {
					return err
				}
				defer c.Close()
			}
			if err := m.claim(ctx, drv, c, q.Options.Database); err != nil {
				return err
			}
			defer m.monitor(ctx, drv, c)()
			w := archive.New(out, q.ID, q.Name, q.Store)
			if e = drv.Backup(ctx, c, q.Options.Database, q.Mixed, w, p); e != nil {
				return e
			}
			if e = w.Close(); e != nil {
				return e
			}
		}
		if e := p("finalizing", 0, 0, 0); e != nil {
			return e
		}
		r, e := archive.OpenWithLimits(ctx, out, q.Limits)
		if e != nil {
			return e
		}
		j.BackupID = r.Manifest.ID
		j.Database = r.Manifest.Source.Database
		b = recordFor(r, root, path, profile, imported)
		if e := m.store.InsertBackup(ctx, b, def); e != nil {
			return e
		}
		inserted = true
		return nil
	})
	if e != nil {
		if inserted {
			b.Status = "failed"
			_ = m.store.UpdateBackup(context.WithoutCancel(ctx), b)
		}
		return e
	}
	b.Status = "ready"
	return m.store.UpdateBackup(context.WithoutCancel(ctx), b)
}

func copyFile(ctx context.Context, out, in *os.File, progress dbdriver.BackupProgress) error {
	info, e := in.Stat()
	if e != nil {
		return e
	}
	if free, e := freeSpace(filepath.Dir(out.Name())); e != nil {
		return e
	} else if free < uint64(info.Size()) {
		return errors.New("insufficient free space for copy")
	}
	if !info.Mode().IsRegular() {
		return errors.New("regular file required")
	}
	buf := make([]byte, 128<<10)
	for {
		if e := ctx.Err(); e != nil {
			return e
		}
		n, e := in.Read(buf)
		if n > 0 {
			if _, err := out.Write(buf[:n]); err != nil {
				return err
			}
			if err := progress("copying", 0, 0, int64(n)); err != nil {
				return err
			}
		}
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
	}
}

func archiveMetadata(r *archive.Reader) string {
	index := storage.BackupMetadata{
		Objects: make([]string, len(r.Objects)),
		Rows:    make([]int64, len(r.Objects)),
		Mixed:   r.Manifest.Consistency.Mixed,
	}
	for i, o := range r.Objects {
		index.Objects[i] = fmt.Sprintf("%d %s %s", o.ID, o.Kind, o.Name)
		index.Rows[i] = o.Rows
	}
	raw, _ := json.Marshal(index)
	return string(raw)
}

func recordFor(r *archive.Reader, root, path string, profile storage.ConnectionProfile, imported bool) storage.BackupRecord {
	a := r.Manifest
	return storage.BackupRecord{ID: a.ID, Name: a.Name, Root: root, Path: path, Driver: a.Source.Driver, Connection: profile.ID, ConnectionName: profile.Name, Database: a.Source.Database, Version: a.Source.Version, Size: r.Size, Hash: r.Hash, Consistency: a.Consistency.Data, Objects: int64(len(r.Objects)), Rows: a.Statistics.Rows, Created: a.Created.Unix(), Metadata: archiveMetadata(r), Imported: imported}
}

func finishPublication(ctx context.Context, path string, f *os.File, write func(*os.File) error) error {
	if free, e := freeSpace(filepath.Dir(path)); e != nil {
		return e
	} else if free == 0 {
		return errors.New("backup volume is full")
	}
	if e := privateFile(f); e != nil {
		return e
	}
	if e := write(f); e != nil {
		return e
	}
	if e := f.Sync(); e != nil {
		return e
	}
	if e := f.Close(); e != nil {
		return e
	}
	if e := ctx.Err(); e != nil {
		return e
	}
	return publishExclusive(f.Name(), path)
}

func (m *Manager) Reconcile(ctx context.Context) error {
	if e := m.recoverPartials(ctx); e != nil {
		return e
	}
	if e := m.store.InterruptBackups(ctx); e != nil {
		return e
	}
	records, e := m.Records(ctx)
	if e != nil {
		return e
	}
	for _, b := range records {
		if b.Status == "failed" {
			continue
		}
		if _, e = os.Stat(b.Path); errors.Is(e, os.ErrNotExist) {
			if b.Status == "creating" {
				b.Status = "failed"
			} else {
				b.Status = "missing"
			}
		} else if b.Status == "creating" || b.Status == "missing" {
			f, e := os.Open(b.Path)
			if e != nil {
				continue
			}
			r, e := archive.Open(ctx, f)
			f.Close()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			b.Status = "corrupt"
			if e == nil && r.Hash == b.Hash {
				b.Status = "ready"
			}
		} else {
			continue
		}
		if e = m.store.UpdateBackup(ctx, b); e != nil {
			return e
		}
	}
	return m.discover(ctx, records)
}

func (m *Manager) DefaultDirectory(ctx context.Context) (string, error) {
	path, err := m.store.GetSetting(ctx, "backup.directory")
	if path != "" || err != nil {
		return path, err
	}
	return documentsBackupDirectory()
}
func documentsBackupDirectory() (string, error) {
	dir, err := mygo.App.Path(mygo.PathDocuments)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "CatDB", "backups"), nil
}
func (m *Manager) SetDefaultDirectory(ctx context.Context, path string) error {
	if builtin, err := documentsBackupDirectory(); err == nil && path == builtin {
		path = ""
	}
	if path != "" {
		info, e := os.Stat(path)
		if e != nil {
			return e
		}
		if !info.IsDir() || !filepath.IsAbs(path) {
			return errors.New("invalid backup directory")
		}
	}
	return m.store.SetSetting(ctx, "backup.directory", path)
}
