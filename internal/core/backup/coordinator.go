package backup

import (
	"context"
	"errors"
	"sort"
	"strings"

	"catdb/internal/dbdriver"
)

type runningJob struct {
	id, kind, resource, target, metrics string
	cancel                              context.CancelFunc
}
type jobKey struct{}

func (m *Manager) Busy() bool { m.mu.Lock(); defer m.mu.Unlock(); return len(m.active) != 0 }
func (m *Manager) CancelJob(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.active {
		if id == "" || j.id == id {
			j.cancel()
		}
	}
}
func (m *Manager) Cancel() { m.CancelJob("") }
func (m *Manager) Shutdown() {
	m.mu.Lock()
	m.stopped = true
	for _, j := range m.active {
		j.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
}
func (m *Manager) Metrics() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, j := range m.active {
		if j.metrics != "" {
			out = append(out, j.kind+" · "+j.metrics)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}
func (m *Manager) reserve(ctx context.Context, id string, q Request, cancel context.CancelFunc) (context.Context, func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return nil, nil, errors.New("backup manager closed")
	}
	kind := q.Action
	if kind == "preflight" {
		kind = "restore"
	}
	if kind == "import" {
		kind = "create"
	}
	for _, other := range m.active {
		if (q.ID != "" && q.ID == other.resource) || kind == other.kind {
			return nil, nil, errors.New("conflicting backup job")
		}
	}
	j := &runningJob{id: id, kind: kind, resource: q.ID, cancel: cancel}
	m.active[id] = j
	m.wg.Add(1)
	return context.WithValue(ctx, jobKey{}, j), func() {
		m.mu.Lock()
		delete(m.active, id)
		m.mu.Unlock()
		m.wg.Done()
	}, nil
}

// Resolve aliases on the dedicated connection, not by comparing profile names.
func (m *Manager) claim(ctx context.Context, drv dbdriver.BackupProvider, c dbdriver.Connection, db string) error {
	server, e := drv.BackupIdentity(ctx, c)
	if e != nil {
		return e
	}
	if server == "" {
		return errors.New("unknown server identity")
	}
	target := server + "\x00" + strings.ToLower(db)
	j := ctx.Value(jobKey{}).(*runningJob)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, other := range m.active {
		if j != other && other.target == target {
			return errors.New("database already in use by another backup job")
		}
	}
	if j.target != "" && target != j.target {
		return errors.New("server identity changed")
	}
	j.target = target
	return nil
}
func (m *Manager) reserveSafety(ctx context.Context, id string) (func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, other := range m.active {
		if other.kind == "create" {
			return nil, errors.New("backup slot busy; overwrite aborted")
		}
	}
	parent := ctx.Value(jobKey{}).(*runningJob)
	m.active[id] = &runningJob{id: id, resource: id, kind: "create", cancel: parent.cancel}
	return func() { m.mu.Lock(); delete(m.active, id); m.mu.Unlock() }, nil
}
