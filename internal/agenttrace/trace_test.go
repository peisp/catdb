package agenttrace

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

func TestTraceLifecycle(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
		t.Setenv(key, dir)
	}
	r := NewRecorder()
	if !strings.HasPrefix(r.dir, dir) {
		t.Fatalf("unexpected trace directory %q", r.dir)
	}
	r.Rec("../escape", "user", nil)
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() { r.Rec("chat", "tool", map[string]int{"id": i}) })
	}
	wg.Wait()
	sessions, err := ListSessions()
	if err != nil || len(sessions) != 1 || sessions[0].SessionID != "chat" {
		t.Fatalf("sessions: %v, %v", sessions, err)
	}
	raw, err := ReadSession("chat")
	if err != nil || int64(len(raw)) != sessions[0].Size || strings.Count(raw, "\n") != 10 {
		t.Fatalf("read: %q, %v", raw, err)
	}
	for line := range strings.SplitSeq(strings.TrimSpace(raw), "\n") {
		var record Record
		if json.Unmarshal([]byte(line), &record) != nil || record.Kind != "tool" || record.Time.IsZero() {
			t.Fatalf("invalid record: %s", line)
		}
	}
	if err := Clear(); err != nil {
		t.Fatal(err)
	}
	if raw, err := ReadSession("chat"); raw != "" || err != nil {
		t.Fatalf("after clear: %q, %v", raw, err)
	}
}
