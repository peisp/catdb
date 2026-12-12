package services

import (
	"context"
	"log"
	"strconv"
	"sync"

	"catdb/bridge"
	"catdb/internal/storage"
)

// This file holds the service-layer half of the command-line launch flow
// (docs/CLI_CON_DESIGN.md §4.4): the result shape the UI consumes and the
// ephemeral housekeeping.
//
// The flow's ENGINE lives in internal/launch, not here: internal/cli already
// imports this package for ConnectionDraft, so services cannot import cli back.
// internal/launch is the one package that sees both, and it hands its result
// back in the types declared below.

// LaunchError is one user-visible failure from a `-con` specification. Slug is
// a stable identifier the UI maps to `error.launch.<slug>` (CLAUDE.md's i18n
// rule: no localized text crosses the Go boundary); Name is the connection the
// failure concerns and Detail the raw technical message, both fed to the
// message as {name} / {error}.
type LaunchError struct {
	Slug   string `json:"slug"`
	Name   string `json:"name,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// LaunchOutcome is what the UI needs to act on a processed command line: which
// connections to show, which ones asked for a SQL console, and what went wrong.
type LaunchOutcome struct {
	// ConnectionIDs are the profiles located or created, in spec order.
	ConnectionIDs []string `json:"connectionIds"`
	// ConsoleIDs is the subset whose spec carried openConsole=true.
	ConsoleIDs []string `json:"consoleIds"`
	// Files are -f scripts to open in query tabs, resolved against the
	// launcher's working directory.
	Files []string `json:"files,omitempty"`
	// Errors are the user-visible failures. Parser/translation warnings are
	// NOT here — those are technical English and go to the log.
	Errors []LaunchError `json:"errors"`
}

// LaunchPasswordBroker is the UI half of the launch-time authentication prompt
// (docs/CLI_CON_DESIGN.md §6.2): Prompt emits "connection:password-request" and
// parks; the native dialog answers through Submit.
//
// It is a rendezvous, nothing more. Requests are keyed so a late or duplicate
// answer cannot land on the wrong one.
type LaunchPasswordBroker struct {
	mu      sync.Mutex
	seq     uint64
	waiting map[string]chan launchPasswordReply
}

type launchPasswordReply struct {
	password string
	ok       bool
}

// NewLaunchPasswordBroker returns a ready broker. One per process.
func NewLaunchPasswordBroker() *LaunchPasswordBroker {
	return &LaunchPasswordBroker{waiting: map[string]chan launchPasswordReply{}}
}

// Prompt emits "connection:password-request" {requestId, name, user} via
// bridge.Emit and blocks until Submit or ctx done.
//
// ok=false covers every way of not getting a password: the user cancelled, the
// caller's deadline expired, or no window was listening at all (Emit drops
// events with no app — the caller's timeout then ends the wait).
func (b *LaunchPasswordBroker) Prompt(ctx context.Context, name, user string) (string, bool) {
	id, ch := b.register()
	defer b.forget(id)

	bridge.Emit("connection:password-request", map[string]any{
		"requestId": id,
		"name":      name,
		"user":      user,
	})

	select {
	case reply := <-ch:
		return reply.password, reply.ok
	case <-ctx.Done():
		return "", false
	}
}

// Submit delivers an answer to the waiting Prompt. Reports whether a request
// with that id was still waiting — a false means the prompt had already been
// answered or had given up, and the answer is discarded.
func (b *LaunchPasswordBroker) Submit(requestID, password string, ok bool) bool {
	b.mu.Lock()
	ch, waiting := b.waiting[requestID]
	if waiting {
		delete(b.waiting, requestID)
	}
	b.mu.Unlock()
	if !waiting {
		return false
	}
	// Buffered on registration, so this never blocks even if Prompt has just
	// lost the race to its own ctx.
	ch <- launchPasswordReply{password: password, ok: ok}
	return true
}

func (b *LaunchPasswordBroker) register() (string, chan launchPasswordReply) {
	ch := make(chan launchPasswordReply, 1)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seq++
	id := "launch-pw-" + strconv.FormatUint(b.seq, 10)
	b.waiting[id] = ch
	return id, ch
}

func (b *LaunchPasswordBroker) forget(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.waiting, id)
}

// CleanupEphemeralConnections deletes every ephemeral profile and its keyring
// entry. Run at startup (sweeping leftovers from a crash or a kill -9) and
// again from ConnectionService.ServiceShutdown. Returns the number removed.
func CleanupEphemeralConnections(ctx context.Context, store *storage.Store, secrets *storage.Secrets) int {
	ids, err := store.DeleteEphemeralConnections(ctx)
	if err != nil {
		log.Printf("launch: sweep ephemeral connections: %v", err)
		return 0
	}
	for _, id := range ids {
		if err := secrets.Delete(id); err != nil {
			log.Printf("launch: drop keyring entry for ephemeral connection %s: %v", id, err)
		}
	}
	return len(ids)
}

// ServiceShutdown drops the connections the command line created with
// `save=false`. main.go calls it on exit; the startup sweep is the fallback
// for a crash or a kill -9.
func (s *ConnectionService) ServiceShutdown() error {
	if n := CleanupEphemeralConnections(context.Background(), s.store, s.secrets); n > 0 {
		log.Printf("launch: removed %d ephemeral connection(s) on shutdown", n)
	}
	return nil
}
