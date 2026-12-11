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
	fa.sessions = []storage.AgentSession{{ID: "s1", ConnID: "1", Mode: "ask", Title: "Chat", Grants: []string{"select"}}}
	fa.messages = map[string][]storage.AgentMessage{
		"s1": {
			{ID: "m1", SessionID: "s1", Role: "user", Content: `{"text":"hello","extra":{"tables":[{"name":"users"}]}}`},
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
	for _, want := range []string{"AI Assistant", "Chat", "hello", "hi", "AI provider", "Model", "API key", "New chat",
		bridge.Tr("agent.scope"), "@ " + bridge.Tr("agent.mention"), "@users"} {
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

func TestAgentMentionsAttachToMessage(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	w.provModel.Set("test-model")
	w.provKey.Set("secret")
	w.provName.Set("Test")
	w.provBase.Set("https://example.test/v1")
	w.saveProvider()

	w.addMention("users")
	w.addMention("orders")
	w.addMention("users")
	if got := w.mentions.Peek(); len(got) != 2 || got[0] != "users" || got[1] != "orders" {
		t.Fatalf("mentions = %v", got)
	}
	tt.Frame()
	if !tt.HasText("@users") || !tt.HasText("@orders") {
		t.Fatalf("mention chips missing: %q", tt.Texts())
	}

	w.composer.Set("join them")
	w.send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fa.sent) > 0 && !w.running.Peek() {
			break
		}
	}
	if len(fa.mentions) != 1 || len(fa.mentions[0]) != 2 {
		t.Fatalf("sent mentions = %v", fa.mentions)
	}
	if len(w.mentions.Peek()) != 0 {
		t.Fatalf("mentions not cleared: %v", w.mentions.Peek())
	}
}

func TestAgentMentionLimit(t *testing.T) {
	_, _, w, _ := agentTestWindow(t)
	for _, name := range []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9"} {
		w.addMention(name)
	}
	if got := len(w.mentions.Peek()); got != 8 {
		t.Fatalf("mentions = %d, want 8", got)
	}
	if w.status.Peek() != bridge.Tr("agent.mentionLimit") {
		t.Fatalf("status = %q", w.status.Peek())
	}
}

func TestAgentScopeSelection(t *testing.T) {
	_, fa, w, _ := agentTestWindow(t)
	w.setScope("analytics", "")
	if len(fa.scopes) != 1 || fa.scopes[0] != "s1:analytics/" {
		t.Fatalf("scopes = %v", fa.scopes)
	}
	if w.scopeLabel.Peek() != "analytics" {
		t.Fatalf("scope label = %q", w.scopeLabel.Peek())
	}
	w.setScope("analytics", "")
	if len(fa.scopes) != 1 {
		t.Fatalf("unchanged scope persisted twice: %v", fa.scopes)
	}
	if w.app.deps.Agent.(*fakeAgent).sessions[0].CurrentDB != "analytics" {
		t.Fatalf("session scope = %+v", fa.sessions[0])
	}
}

func TestAgentGrantToggle(t *testing.T) {
	_, fa, w, _ := agentTestWindow(t)
	if w.hasGrant("insert") {
		t.Fatal("insert granted by default")
	}
	w.toggleGrant("insert")
	if !w.hasGrant("insert") {
		t.Fatal("insert not granted")
	}
	if len(fa.grants) != 1 || fa.grants[0] != "s1:select,insert" {
		t.Fatalf("grants calls = %v", fa.grants)
	}
	w.toggleGrant("insert")
	if w.hasGrant("insert") || len(fa.grants) != 2 {
		t.Fatalf("insert not revoked: %v", fa.grants)
	}
}

func TestAgentEditResend(t *testing.T) {
	_, fa, w, _ := agentTestWindow(t)
	w.provModel.Set("test-model")
	w.provKey.Set("secret")
	w.provName.Set("Test")
	w.provBase.Set("https://example.test/v1")
	w.saveProvider()

	w.beginEdit(agentMsgView{id: "m1", role: "user", text: "hello", mentions: []string{"users"}})
	if w.composer.Peek() != "hello" || len(w.mentions.Peek()) != 1 {
		t.Fatalf("edit seed = %q %v", w.composer.Peek(), w.mentions.Peek())
	}
	w.composer.Set("hello again")
	w.send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(fa.edits) > 0 && !w.running.Peek() {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(fa.edits) != 1 || fa.edits[0] != "m1:hello again" {
		t.Fatalf("edits = %v", fa.edits)
	}
	if w.editMsg.Peek() != nil {
		t.Fatal("edit state not cleared")
	}
}

func TestAgentCancelEdit(t *testing.T) {
	_, _, w, _ := agentTestWindow(t)
	w.beginEdit(agentMsgView{id: "m1", role: "user", text: "hello"})
	w.cancelEdit()
	if w.editMsg.Peek() != nil || w.composer.Peek() != "" {
		t.Fatalf("edit state = %v composer = %q", w.editMsg.Peek(), w.composer.Peek())
	}
}

func TestAgentTraceDialog(t *testing.T) {
	a, _, w, tt := agentTestWindow(t)
	ft := a.deps.Traces.(*fakeTrace)
	ft.text = `{"t":"2026-01-01","kind":"user","data":{"text":"hi"}}`

	w.openTrace()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !w.traceBusy.Peek() && w.traceBody.Peek() != "" {
			break
		}
	}
	tt.Frame()
	if !w.traceOpen.Peek() || !tt.HasText(`"kind":"user"`) {
		t.Fatalf("trace dialog = %q", tt.Texts())
	}
	w.clearTrace()
	if ft.cleared != 1 || w.traceBody.Peek() != "" {
		t.Fatalf("cleared = %d body = %q", ft.cleared, w.traceBody.Peek())
	}
}

func TestAgentTraceHiddenWithoutService(t *testing.T) {
	a, _, _, _ := agentTestWindow(t)
	a.deps.Traces = nil
	w := newAgentPanel(a, "1", "One")
	if w.traceOn {
		t.Fatal("trace enabled without a service")
	}
}

func TestParseAgentMessageRestoresResultTable(t *testing.T) {
	content := `{"result":{"callId":"t","content":"{\"columns\":[\"id\"]}","table":{"columns":["id","name"],"rows":[[1,"a"],[2,"b"]],"truncated":true}}}`
	v := parseAgentMessage(storage.AgentMessage{ID: "m9", SessionID: "s1", Seq: 9, Role: "tool", Content: content})
	if v.table == nil {
		t.Fatalf("table not restored: %+v", v)
	}
	if len(v.table.columns) != 2 || v.table.columns[0] != "id" || len(v.table.rows) != 2 {
		t.Fatalf("table = %+v", v.table)
	}
	if !v.table.truncated || v.table.rows[1][1] != "b" {
		t.Fatalf("table = %+v", v.table)
	}
	if v.table.rows[0][0] != float64(1) {
		t.Fatalf("json number = %#v", v.table.rows[0][0])
	}

	plain := parseAgentMessage(storage.AgentMessage{ID: "m10", Role: "tool", Content: `{"result":{"callId":"t","content":"ok"}}`})
	if plain.table != nil {
		t.Fatalf("unexpected table: %+v", plain.table)
	}
}

func TestAgentClearAllSessions(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	w.clearAll.Set(true)
	tt.Frame()
	if !tt.HasText(bridge.Tr("agent.clearAllTitle")) {
		t.Fatalf("confirm dialog missing: %q", tt.Texts())
	}
	w.clearSessions()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fa.sessions) == 0 && w.currentID.Peek() == "" {
			break
		}
	}
	if len(fa.sessions) != 0 {
		t.Fatalf("sessions not deleted: %+v", fa.sessions)
	}
	if w.currentID.Peek() != "" || len(w.messages.Peek()) != 0 || len(w.sessions.Peek()) != 0 {
		t.Fatalf("state after clear: id=%q messages=%d sessions=%d",
			w.currentID.Peek(), len(w.messages.Peek()), len(w.sessions.Peek()))
	}
}

func TestAgentProdConnectionIsReadOnly(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{func() storage.ConnectionProfile {
			c := testConn("1", "Prod", "")
			c.Environment = "prod"
			return c
		}()},
		live: []string{"1"},
	})
	a.selectConn("1")
	fa := a.deps.Agent.(*fakeAgent)
	fa.sessions = []storage.AgentSession{{ID: "s1", ConnID: "1", Mode: "agent", Title: "Chat", Grants: []string{"select"}}}
	fa.messages = map[string][]storage.AgentMessage{}
	w := newAgentPanel(a, "1", "Prod")
	t.Cleanup(w.unsubscribe)
	w.mode.Set(1)

	if !w.prod() {
		t.Fatal("prod connection not detected")
	}
	w.toggleGrant("insert")
	if len(fa.grants) != 0 {
		t.Fatalf("grants changed on prod: %+v", fa.grants)
	}
	tt := ui.NewTester(w.view, 920, 740)
	if !tt.HasText(bridge.Tr("agent.env.readOnly")) {
		t.Fatalf("missing read-only banner: %q", tt.Texts())
	}
}
