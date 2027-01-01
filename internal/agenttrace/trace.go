// Package agenttrace records the agent's complete model interaction — every
// ChatRequest verbatim (system prompt, message array, tool defs), every
// assembled response, tool execution, approval and compaction — as
// append-only JSONL, one local file per session, for the Trace inspector.
package agenttrace

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"catdb/internal/storage"
)

// Record is one JSONL line. Kind is one of: user | request | response | tool |
// approval | plan | compact | done | error. Data is kind-specific.
type Record struct {
	Time time.Time       `json:"t"`
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data"`
}

// filesMu serializes appends, reads, and clears within the application.
var filesMu sync.Mutex

// Recorder appends trace records and is safe for concurrent use.
type Recorder struct {
	dir string
}

// NewRecorder resolves the trace directory (<app config dir>/agent-traces).
// Returns a no-op recorder when the directory is unavailable.
func NewRecorder() *Recorder {
	dir, err := traceDir()
	if err != nil {
		return &Recorder{}
	}
	return &Recorder{dir: dir}
}

// Rec appends one record to the session's trace file. Errors are swallowed —
// tracing must never affect the agent loop.
func (r *Recorder) Rec(sessID, kind string, data any) {
	if r == nil || r.dir == "" || checkID(sessID) != nil {
		return
	}
	payload, err := json.Marshal(data)
	if err != nil {
		payload, _ = json.Marshal(map[string]string{"marshalError": err.Error()})
	}
	line, err := json.Marshal(Record{Time: time.Now(), Kind: kind, Data: payload})
	if err != nil {
		return
	}
	filesMu.Lock()
	defer filesMu.Unlock()
	f, err := os.OpenFile(filepath.Join(r.dir, sessID+".jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}

// SessionInfo describes one trace file for the session list.
type SessionInfo struct {
	SessionID string    `json:"sessionId"`
	Size      int64     `json:"size"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ListSessions scans the trace dir, most recently updated first.
func ListSessions() ([]SessionInfo, error) {
	dir, err := traceDir()
	if err != nil {
		return nil, err
	}
	filesMu.Lock()
	defer filesMu.Unlock()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("agenttrace: read dir: %w", err)
	}
	var out []SessionInfo
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !strings.HasSuffix(name, ".jsonl") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, SessionInfo{
			SessionID: strings.TrimSuffix(name, ".jsonl"),
			Size:      info.Size(),
			UpdatedAt: info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// ReadSession returns the session's raw JSONL trace, or an empty trace if the
// session has yet to record anything or its trace has been cleared.
func ReadSession(sessID string) (string, error) {
	if err := checkID(sessID); err != nil {
		return "", err
	}
	dir, err := traceDir()
	if err != nil {
		return "", err
	}
	filesMu.Lock()
	defer filesMu.Unlock()
	b, err := os.ReadFile(filepath.Join(dir, sessID+".jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("agenttrace: read session: %w", err)
	}
	return string(b), nil
}

// Clear deletes every trace file.
func Clear() error {
	dir, err := traceDir()
	if err != nil {
		return err
	}
	filesMu.Lock()
	defer filesMu.Unlock()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("agenttrace: read dir: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func traceDir() (string, error) {
	base, err := storage.AppConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "agent-traces")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("agenttrace: create %s: %w", dir, err)
	}
	return dir, nil
}

// checkID rejects session IDs that could escape the trace dir (they are
// UUIDs in practice; this is a path-traversal guard for the service surface).
func checkID(sessID string) error {
	if sessID == "" || strings.ContainsAny(sessID, `/\`) || strings.Contains(sessID, "..") {
		return fmt.Errorf("agenttrace: invalid session id %q", sessID)
	}
	return nil
}
