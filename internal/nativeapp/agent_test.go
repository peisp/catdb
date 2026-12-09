package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/storage"
)

func agentTestWindow(t *testing.T) (*App, *fakeAgent, *agentPanel, *ui.Tester) {
	t.Helper()
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
		live:  []string{"1"},
	})
	a.selectConn("1")
	fa := a.deps.Agent.(*fakeAgent)
	fa.sessions = []storage.AgentSession{{ID: "s1", ConnID: "1", Mode: "ask", Title: "Chat"}}
	fa.messages = map[string][]storage.AgentMessage{
		"s1": {
			{ID: "m1", SessionID: "s1", Role: "user", Content: `{"text":"hello"}`},
			{ID: "m2", SessionID: "s1", Role: "assistant", Content: `{"text":"hi"}`},
		},
	}
	w := newAgentPanel(a, "1", "One")
	tt := ui.NewTester(w.view, 920, 740)
	t.Cleanup(w.unsubscribe)
	return a, fa, w, tt
}

func TestAgentPanelRendersSessionAndMessages(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	for _, want := range []string{"AI Assistant", "Chat", "hello", "hi", "AI provider", "Model", "API key", "New chat"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in agent panel: %q", want, tt.Texts())
		}
	}
	if w.currentID.Peek() != "s1" {
		t.Fatalf("current session = %q", w.currentID.Peek())
	}
}

func TestAgentProviderSaveAndSend(t *testing.T) {
	a, fa, w, tt := agentTestWindow(t)
	w.provModel.Set("test-model")
	w.provKey.Set("secret")
	w.provName.Set("Test")
	w.provBase.Set("https://example.test/v1")
	w.saveProvider()
	if len(fa.messages) == 0 {
		t.Fatal("fake messages missing")
	}
	fs := a.deps.AgentSettings.(*fakeAgentSettings)
	if len(fs.saved) != 1 || len(fs.keys) != 1 || fs.defaults.Model != "test-model" {
		t.Fatalf("saved=%+v keys=%+v defaults=%+v", fs.saved, fs.keys, fs.defaults)
	}
	if !w.ready.Peek() || w.setupOpen.Peek() {
		t.Fatalf("provider not ready: ready=%v setup=%v", w.ready.Peek(), w.setupOpen.Peek())
	}
	tt.Frame()

	w.composer.Set("select 1")
	w.send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fa.sent) > 0 && !w.running.Peek() {
			break
		}
	}
	if len(fa.sent) != 1 || fa.sent[0] != "select 1" {
		t.Fatalf("sent = %+v", fa.sent)
	}
	if !tt.HasText("ok") {
		t.Fatalf("missing reply after send: %q", tt.Texts())
	}
}

func TestAgentApprovalCard(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	w.cards.Set([]agentCard{{id: "a1", kind: "approval", sql: "DELETE FROM t", class: "write_dml", verb: "delete"}})
	tt.Frame()
	if !tt.HasText(bridge.Tr("agent.approval")) || !tt.HasText("DELETE FROM t") {
		t.Fatalf("missing approval card: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("agent.approveOnce")); err != nil {
		t.Fatal(err)
	}
	if len(fa.approved) != 1 || fa.approved[0] != "a1:once" {
		t.Fatalf("approved = %+v", fa.approved)
	}
	if len(w.cards.Peek()) != 0 {
		t.Fatalf("card not removed: %+v", w.cards.Peek())
	}
}

func TestAgentResultTableRenders(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.results.Set([]agentResult{{
		id: "r1", callID: "c1", columns: []string{"id", "name"},
		rows: [][]any{{int64(1), "Ada"}, {int64(2), nil}},
	}})
	tt.Frame()
	for _, want := range []string{"Result · 2 rows", "id", "name", "Ada", "NULL"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in result table: %q", want, tt.Texts())
		}
	}
}

func TestAgentSessionDialogsOpen(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	sess := &storage.AgentSession{ID: "s1", Title: "Chat", Mode: "ask", Model: "m1"}
	w.rename.Set(sess)
	tt.Frame()
	if !tt.HasText(bridge.Tr("agent.renameTitle")) {
		t.Fatalf("rename dialog missing: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("common.cancel")); err != nil {
		t.Fatal(err)
	}
	w.modelEdit.Set(sess)
	tt.Frame()
	if !tt.HasText(bridge.Tr("agent.modelTitle")) {
		t.Fatalf("model dialog missing: %q", tt.Texts())
	}
	if err := tt.Click(bridge.Tr("common.cancel")); err != nil {
		t.Fatal(err)
	}
	w.remove.Set(sess)
	tt.Frame()
	if !tt.HasText(bridge.Tr("agent.deleteTitle")) {
		t.Fatalf("delete dialog missing: %q", tt.Texts())
	}
}

func TestAgentPanelTogglesInMainWindow(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", ""), testConn("2", "Two", "")},
		live:  []string{"1", "2"},
	})
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	a.toggleAgent()
	tt.Frame()
	if !a.agentOpen.Peek() || a.agent == nil || a.agent.connID != "1" {
		t.Fatalf("panel not open: open=%v agent=%+v", a.agentOpen.Peek(), a.agent)
	}
	if !tt.HasText(bridge.Tr("agent.title")) {
		t.Fatalf("agent panel missing: %q", tt.Texts())
	}
	a.selectConn("2")
	tt.Frame()
	if a.agentOpen.Peek() {
		t.Fatal("panel must close when the connection changes")
	}
	a.selectConn("1")
	a.toggleAgent()
	tt.Frame()
	a.toggleAgent()
	tt.Frame()
	if a.agentOpen.Peek() {
		t.Fatal("second toggle must close the panel")
	}
}
