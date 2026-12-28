package services

import (
	"context"
	"time"

	"catdb/internal/agenttrace"
	"catdb/internal/storage"
)

// AgentTraceService exposes local agent interaction traces to the inspector.
type AgentTraceService struct {
	store *storage.Store
}

func NewAgentTraceService(store *storage.Store) *AgentTraceService {
	return &AgentTraceService{store: store}
}

// TraceSession is one traced session for the list pane, joined with the
// stored session's title (the trace outlives a deleted session — Title falls
// back to empty and the UI shows the raw id).
type TraceSession struct {
	SessionID string    `json:"sessionId"`
	Title     string    `json:"title"`
	Size      int64     `json:"size"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ListTraceSessions returns traced sessions, most recently updated first.
func (s *AgentTraceService) ListTraceSessions(ctx context.Context) ([]TraceSession, error) {
	infos, err := agenttrace.ListSessions()
	if err != nil {
		return nil, err
	}
	out := make([]TraceSession, 0, len(infos))
	for _, in := range infos {
		ts := TraceSession{SessionID: in.SessionID, Size: in.Size, UpdatedAt: in.UpdatedAt}
		if sess, err := s.store.GetAgentSession(ctx, in.SessionID); err == nil {
			ts.Title = sess.Title
		}
		out = append(out, ts)
	}
	return out, nil
}

// GetTrace returns the session's raw JSONL trace; the UI parses lines.
func (s *AgentTraceService) GetTrace(ctx context.Context, sessID string) (string, error) {
	return agenttrace.ReadSession(sessID)
}

// ClearTraces deletes all trace files.
func (s *AgentTraceService) ClearTraces(ctx context.Context) error {
	return agenttrace.Clear()
}
