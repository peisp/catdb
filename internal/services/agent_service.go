package services

import (
	"context"
	"fmt"

	"catdb/internal/agent"
	"catdb/internal/storage"
)

// AgentService is the thin service layer over internal/agent: input
// validation, forwarding to the engine, and session CRUD. Streaming output
// travels over agent:* events, not return values (AGENT_DESIGN.md §13).
type AgentService struct {
	store  *storage.Store
	engine *agent.Engine
}

// NewAgentService wires the storage and engine dependencies.
func NewAgentService(store *storage.Store, engine *agent.Engine) *AgentService {
	return &AgentService{store: store, engine: engine}
}

// --- sessions ---

// CreateSession opens a new session bound to connID. mode is "ask" or
// "agent"; provider/model default from settings when empty.
func (s *AgentService) CreateSession(ctx context.Context, connID, mode string) (storage.AgentSession, error) {
	if mode != "ask" && mode != "agent" {
		return storage.AgentSession{}, fmt.Errorf("AgentService: invalid mode %q", mode)
	}
	providerID, _ := s.store.GetSetting(ctx, "agent.provider")
	model, _ := s.store.GetSetting(ctx, "agent.model")
	return s.store.CreateAgentSession(ctx, storage.AgentSession{
		ConnID:     connID,
		Mode:       mode,
		ProviderID: providerID,
		Model:      model,
		Grants:     []string{"select"},
	})
}

// ListSessions returns sessions most recent first — all of them when connID
// is empty (the panel's global list, §10.2), one connection's otherwise.
func (s *AgentService) ListSessions(ctx context.Context, connID string) ([]storage.AgentSession, error) {
	return s.store.ListAgentSessions(ctx, connID)
}

// GetMessages returns a session's full message history (compacted included —
// the chat panel always shows everything, §9).
func (s *AgentService) GetMessages(ctx context.Context, sessID string) ([]storage.AgentMessage, error) {
	return s.store.ListAgentMessages(ctx, sessID)
}

// RenameSession sets a session's title.
func (s *AgentService) RenameSession(ctx context.Context, sessID, title string) error {
	return s.updateMeta(ctx, sessID, func(m *storage.AgentSessionMeta) { m.Title = title })
}

// DeleteSession removes a session and its messages (audit is preserved).
func (s *AgentService) DeleteSession(ctx context.Context, sessID string) error {
	s.engine.Cancel(sessID)
	return s.store.DeleteAgentSession(ctx, sessID)
}

// ClearSessions deletes every session and its messages (audit is preserved),
// cancelling any running loops first.
func (s *AgentService) ClearSessions(ctx context.Context) error {
	sessions, err := s.store.ListAgentSessions(ctx, "")
	if err != nil {
		return err
	}
	for _, sess := range sessions {
		s.engine.Cancel(sess.ID)
	}
	return s.store.ClearAgentSessions(ctx)
}

// SetMode switches a session between ask and agent mode.
func (s *AgentService) SetMode(ctx context.Context, sessID, mode string) error {
	if mode != "ask" && mode != "agent" {
		return fmt.Errorf("AgentService: invalid mode %q", mode)
	}
	return s.updateMeta(ctx, sessID, func(m *storage.AgentSessionMeta) { m.Mode = mode })
}

// SetGrants replaces the session's statement grants (§5 gate 3).
func (s *AgentService) SetGrants(ctx context.Context, sessID string, grants []string) error {
	return s.updateMeta(ctx, sessID, func(m *storage.AgentSessionMeta) { m.Grants = grants })
}

// SetConnection rebinds a message-less session to another connection (a new
// conversation may pick its connection freely, §10.2); once the conversation
// has history the binding is fixed.
func (s *AgentService) SetConnection(ctx context.Context, sessID, connID string) error {
	if connID == "" {
		return fmt.Errorf("AgentService: empty connId")
	}
	return s.store.SetAgentSessionConn(ctx, sessID, connID)
}

// SetNamespace switches the session's selected database/schema (§10.2).
func (s *AgentService) SetNamespace(ctx context.Context, sessID, db, schema string) error {
	return s.updateMeta(ctx, sessID, func(m *storage.AgentSessionMeta) {
		m.CurrentDB, m.CurrentSchema = db, schema
	})
}

// SetSessionModel switches the session's provider/model (takes effect next turn).
func (s *AgentService) SetSessionModel(ctx context.Context, sessID, providerID, model string) error {
	return s.store.SetAgentSessionModel(ctx, sessID, providerID, model)
}

// --- conversation ---

// SendMessage runs one agent turn. mentions are @table chips (§10.3) resolved
// against the session's current namespace. It blocks until the turn
// completes; cancelling ctx aborts the loop.
func (s *AgentService) SendMessage(ctx context.Context, sessID, text string, mentions []string) error {
	if text == "" {
		return fmt.Errorf("AgentService: empty message")
	}
	return s.engine.Send(ctx, sessID, text, mentions)
}

// EditResend rewrites a previously sent user message: the message and every
// later one are deleted, then a fresh turn runs with the new text. Same
// blocking/cancel semantics as SendMessage.
func (s *AgentService) EditResend(ctx context.Context, sessID, msgID, text string, mentions []string) error {
	if text == "" {
		return fmt.Errorf("AgentService: empty message")
	}
	if msgID == "" {
		return fmt.Errorf("AgentService: empty messageId")
	}
	return s.engine.Resend(ctx, sessID, msgID, text, mentions)
}

// Cancel stops the session's running loop, if any.
func (s *AgentService) Cancel(ctx context.Context, sessID string) error {
	s.engine.Cancel(sessID)
	return nil
}

// Compact manually folds the session's early rounds into a summary (§9).
func (s *AgentService) Compact(ctx context.Context, sessID string) error {
	return s.engine.ManualCompact(ctx, sessID)
}

// --- approvals & task transaction (M2, §5 gates 4/5) ---

// Approve resolves a pending statement approval or task plan.
// "task-verb" is accepted for older callers but cannot extend session grants.
func (s *AgentService) Approve(ctx context.Context, approvalID, scope string) error {
	if scope != "once" && scope != "task-verb" {
		return fmt.Errorf("AgentService: invalid approval scope %q", scope)
	}
	return s.engine.Approve(approvalID, scope)
}

// Reject declines a pending approval; reason (optional) is fed back to the model.
func (s *AgentService) Reject(ctx context.Context, approvalID, reason string) error {
	return s.engine.Reject(approvalID, reason)
}

// AgentTxStmt keeps the engine and native panel on the same Go event type.
type AgentTxStmt = agent.TxStatement

// PendingTx returns the current statements without opening a connection.
func (s *AgentService) PendingTx(sessID string) []AgentTxStmt {
	return s.engine.PendingTx(sessID)
}

// CommitTx commits the session's pending task transaction.
func (s *AgentService) CommitTx(ctx context.Context, sessID string) error {
	return s.engine.CommitTx(ctx, sessID)
}

// RollbackTx rolls the session's pending task transaction back.
func (s *AgentService) RollbackTx(ctx context.Context, sessID string) error {
	return s.engine.RollbackTx(ctx, sessID)
}

// updateMeta loads current session state, applies patch, writes it back —
// UpdateAgentSessionMeta overwrites all mutable fields together.
func (s *AgentService) updateMeta(ctx context.Context, sessID string, patch func(*storage.AgentSessionMeta)) error {
	sess, err := s.store.GetAgentSession(ctx, sessID)
	if err != nil {
		return err
	}
	meta := storage.AgentSessionMeta{
		Title: sess.Title, Mode: sess.Mode, Grants: sess.Grants,
		ProviderID: sess.ProviderID, Model: sess.Model,
		CurrentDB: sess.CurrentDB, CurrentSchema: sess.CurrentSchema,
	}
	patch(&meta)
	return s.store.UpdateAgentSessionMeta(ctx, sessID, meta)
}
