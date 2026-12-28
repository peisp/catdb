package nativeapp

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/llm"
	"catdb/internal/llmconfig"
	"catdb/internal/nativeapp/agent"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	"catdb/internal/storage"
	"catdb/locales"
)

func agentTestWindow(t *testing.T) (*core.App, *fakeAgent, *agent.AgentPanel, *ui.Tester) {
	t.Helper()
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", "")},
		live:  []string{"1"},
	})
	selectConn(a, "1")
	a.Deps.AgentSettings.(*fakeAgentSettings).providers = []llmconfig.ProviderConfig{
		{ID: "test", Name: "Test", DefaultModel: "test-model"},
	}
	fa := a.Deps.Agent.(*fakeAgent)
	fa.sessions = []storage.AgentSession{{ID: "s1", ConnID: "1", Mode: "ask", Title: "Chat", Grants: []string{"select"}}}
	fa.messages = map[string][]storage.AgentMessage{
		"s1": {
			{ID: "m1", SessionID: "s1", Role: "user", Content: `{"text":"hello","extra":{"tables":[{"name":"users"}]}}`},
			{ID: "m2", SessionID: "s1", Role: "assistant", Content: `{"text":"hi"}`},
		},
	}
	w := agent.NewAgentPanel(a, "1", "One")
	a.Agent = w
	tt := ui.NewTester(w.View, 920, 740)
	t.Cleanup(w.Unsubscribe)
	return a, fa, w, tt
}

func TestAgentPanelRendersSessionAndMessages(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	for _, want := range []string{"AI Assistant", "Chat", "hello", "hi", "test-model", "New chat",
		locales.AgentScope(), locales.AgentMention(), "@users"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in agent panel: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Chat"); err != nil {
		t.Fatal(err)
	}
	if menu := tt.Menu(); slices.Contains(menu, locales.AgentProvider()) || !slices.Contains(menu, locales.AgentOpenSettings()) {
		t.Fatalf("session menu = %v", menu)
	}
	if w.CurrentID.Peek() != "s1" {
		t.Fatalf("current session = %q", w.CurrentID.Peek())
	}
}

type agentSettingsActions struct {
	core.Actions
	section int
}

func (a *agentSettingsActions) OpenSettingsAt(section int) { a.section = section }

func TestAgentWithoutModelsLinksToSettings(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "One", "")}, live: []string{"1"}})
	selectConn(a, "1")
	actions := &agentSettingsActions{Actions: a.Actions}
	a.Actions = actions
	w := agent.NewAgentPanel(a, "1", "One")
	t.Cleanup(w.Unsubscribe)
	tt := ui.NewTester(w.View, 380, 660)
	if w.Ready.Peek() || tt.HasText(locales.AgentProvider()) || tt.HasText(locales.AgentProviderKey()) {
		t.Fatalf("unexpected provider controls: %v", tt.Texts())
	}
	if err := tt.Click(locales.AgentOpenSettings()); err != nil || actions.section != 1 {
		t.Fatalf("open settings: section=%d, err=%v", actions.section, err)
	}
}

func TestAgentSendsWithConfiguredModel(t *testing.T) {
	a, fa, w, tt := agentTestWindow(t)
	if !w.Ready.Peek() || w.ProviderModel != "test-model" {
		t.Fatal("saved model not loaded")
	}
	w.Composer.Set("select 1")
	w.Send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !w.Running.Peek() {
			break
		}
	}
	if len(fa.sent) != 1 || fa.sent[0] != "select 1" {
		t.Fatalf("sent = %+v", fa.sent)
	}
	fs := a.Deps.AgentSettings.(*fakeAgentSettings)
	if len(fs.saved) != 0 || len(fs.keys) != 0 || fs.tested != 0 || fs.defaults.Model != "" {
		t.Fatal("sending changed or tested provider settings")
	}
	if !tt.HasText("ok") {
		t.Fatalf("missing reply after send: %q", tt.Texts())
	}
}

func TestAgentApprovalCard(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	w.Cards.Set([]agent.AgentCard{{Id: "a1", Kind: "approval", Sql: "DELETE FROM t", Class: "write_dml", Verb: "delete"}})
	tt.Frame()
	if !tt.HasText(locales.AgentApproval()) || !tt.HasText("DELETE FROM t") {
		t.Fatalf("missing approval card: %q", tt.Texts())
	}
	if err := tt.Click(locales.AgentApproveOnce()); err != nil {
		t.Fatal(err)
	}
	if len(fa.approved) != 1 || fa.approved[0] != "a1:once" {
		t.Fatalf("approved = %+v", fa.approved)
	}
	cards := w.Cards.Peek()
	if len(cards) != 1 || cards[0].Status != "approved" {
		t.Fatalf("card not frozen as approved: %+v", cards)
	}
	if !tt.HasText(locales.AgentApproved()) {
		t.Fatalf("missing approved status: %q", tt.Texts())
	}
}

func TestAgentResultTableRenders(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.Results.Set([]agent.AgentResult{{
		Id: "r1", CallID: "c1", Columns: []string{"id", "name"},
		Rows: [][]any{{int64(1), "Ada"}, {int64(2), nil}},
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
	w.Rename.Set(sess)
	tt.Frame()
	if !tt.HasText(locales.AgentRenameTitle()) {
		t.Fatalf("rename dialog missing: %q", tt.Texts())
	}
	if err := tt.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	w.Remove.Set(sess)
	tt.Frame()
	if !tt.HasText(locales.AgentDeleteTitle()) {
		t.Fatalf("delete dialog missing: %q", tt.Texts())
	}
}

func TestAgentHeaderAlignsWithWorkspace(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local", "")},
		live:  []string{"1"},
	})
	selectConn(a, "1")
	tt := tester(a)
	tt.Frame()
	query.NewQueryTab(a, "1", "", "Orders", "demo", "", "", "")
	agent.ToggleAgent(a)
	t.Cleanup(a.Agent.Unsubscribe)
	tt.Frame()
	center := func(label string) float32 {
		t.Helper()
		box, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing control %q", label)
		}
		return box.Y + box.H/2
	}
	// Allow half a pixel for the tab strip's bottom border.
	for _, pair := range [][2]string{{"Orders", locales.AgentHistoryTitle()}, {locales.WorkspaceRun(), locales.AgentSwitchConnection()}} {
		if dy := center(pair[0]) - center(pair[1]); dy < -0.5 || dy > 0.5 {
			t.Errorf("%q and %q are misaligned by %v", pair[0], pair[1], dy)
		}
	}
}

func TestAgentPanelTogglesInMainWindow(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", ""), testConn("2", "Two", "")},
	})
	selectConn(a, "1")
	tt := tester(a)
	agent.ToggleAgent(a)
	t.Cleanup(a.Agent.Unsubscribe)
	tt.Frame()
	if !a.AgentOpen.Peek() || a.Agent == nil || a.Agent.ConnID() != "1" {
		t.Fatalf("panel not open: open=%v agent=%+v", a.AgentOpen.Peek(), a.Agent)
	}
	if !tt.HasText(locales.AgentTitle()) {
		t.Fatalf("agent panel missing: %q", tt.Texts())
	}
	selectConn(a, "2")
	tt.Frame()
	if !a.AgentOpen.Peek() || a.Agent.ConnID() != "1" {
		t.Fatal("selecting a workspace connection redirected the conversation")
	}
	w := a.Agent.(*agent.AgentPanel)
	w.Composer.Set("draft")
	if err := tt.Click(locales.AgentSwitchConnection()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Two"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.ConnID() != "2" || !w.Draft.Peek() || w.Composer.Peek() != "draft" {
		t.Fatal("switch lost draft or failed to change connection")
	}
	agent.ToggleAgent(a)
	tt.Frame()
	if a.AgentOpen.Peek() {
		t.Fatal("second toggle must close the drawer")
	}
	selectConn(a, "1")
	agent.ToggleAgent(a)
	tt.Frame()
	if w.ConnID() != "2" || a.Agent != w || w.Composer.Peek() != "draft" {
		t.Fatal("drawer did not resume the same conversation")
	}
}

func TestAgentMentionsAttachToMessage(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)

	w.AddMention("users")
	w.AddMention("orders")
	w.AddMention("users")
	if got := w.Mentions.Peek(); len(got) != 2 || got[0] != "users" || got[1] != "orders" {
		t.Fatalf("mentions = %v", got)
	}
	tt.Frame()
	if w.Composer.Peek() != "@users @orders " {
		t.Fatalf("inline references missing: %q", w.Composer.Peek())
	}

	w.Composer.Set("@users @orders join them")
	w.Send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !w.Running.Peek() {
			break
		}
	}
	if len(fa.mentions) != 1 || len(fa.mentions[0]) != 2 {
		t.Fatalf("sent mentions = %v", fa.mentions)
	}
	if len(w.Mentions.Peek()) != 0 {
		t.Fatalf("mentions not cleared: %v", w.Mentions.Peek())
	}
}

func TestAgentMentionLimit(t *testing.T) {
	_, _, w, _ := agentTestWindow(t)
	for _, name := range []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9"} {
		w.AddMention(name)
	}
	if got := len(w.Mentions.Peek()); got != 8 {
		t.Fatalf("mentions = %d, want 8", got)
	}
	if w.Status.Peek() != locales.AgentMentionLimit() {
		t.Fatalf("status = %q", w.Status.Peek())
	}
}

func TestAgentScopeSelection(t *testing.T) {
	_, fa, w, _ := agentTestWindow(t)
	w.SetScope("analytics", "")
	if len(fa.scopes) != 1 || fa.scopes[0] != "s1:analytics/" {
		t.Fatalf("scopes = %v", fa.scopes)
	}
	if w.ScopeLabel.Peek() != "analytics" {
		t.Fatalf("scope label = %q", w.ScopeLabel.Peek())
	}
	w.SetScope("analytics", "")
	if len(fa.scopes) != 1 {
		t.Fatalf("unchanged scope persisted twice: %v", fa.scopes)
	}
	if w.App.Deps.Agent.(*fakeAgent).sessions[0].CurrentDB != "analytics" {
		t.Fatalf("session scope = %+v", fa.sessions[0])
	}
}

func TestAgentGrantToggle(t *testing.T) {
	_, fa, w, _ := agentTestWindow(t)
	if w.HasGrant("insert") {
		t.Fatal("insert granted by default")
	}
	w.ToggleGrant("insert")
	if !w.HasGrant("insert") {
		t.Fatal("insert not granted")
	}
	if len(fa.grants) != 1 || fa.grants[0] != "s1:select,insert" {
		t.Fatalf("grants calls = %v", fa.grants)
	}
	w.ToggleGrant("insert")
	if w.HasGrant("insert") || len(fa.grants) != 2 {
		t.Fatalf("insert not revoked: %v", fa.grants)
	}
}

func TestAgentEditResend(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)

	w.BeginEdit(agent.AgentMsgView{Id: "m1", Role: "user", Text: "hello", Mentions: []string{"users"}})
	if w.Composer.Peek() != "hello @users" || len(w.Mentions.Peek()) != 1 {
		t.Fatalf("edit seed = %q %v", w.Composer.Peek(), w.Mentions.Peek())
	}
	w.Composer.Set("hello again")
	w.Send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !w.Running.Peek() {
			break
		}

	}
	if len(fa.edits) != 1 || fa.edits[0] != "m1:hello again" {
		t.Fatalf("edits = %v", fa.edits)
	}
	if w.EditMsg.Peek() != nil {
		t.Fatal("edit state not cleared")
	}
}

func TestAgentCancelEdit(t *testing.T) {
	_, _, w, _ := agentTestWindow(t)
	w.BeginEdit(agent.AgentMsgView{Id: "m1", Role: "user", Text: "hello"})
	w.CancelEdit()
	if w.EditMsg.Peek() != nil || w.Composer.Peek() != "" {
		t.Fatalf("edit state = %v composer = %q", w.EditMsg.Peek(), w.Composer.Peek())
	}
}

func TestAgentTraceDialog(t *testing.T) {
	a, _, _, tt := agentTestWindow(t)
	a.Deps.Traces.(*fakeTrace).traces = map[string]string{
		"s1": `{"t":"2026-01-01T10:00:00Z","kind":"request","data":{"req":{"Model":"test-model","System":"inspect schema"}}}
{"kind":"tool","data":{"name":"run_sql","isError":true,"result":"unknown table"}}`,
		"old-session": `{"t":"2026-01-01T10:01:00Z","kind":"tool","data":{"name":"query","durationMs":5}}`,
	}

	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	waitFor := func(label string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Advance(2 * time.Millisecond)
			if tt.HasText(label) {
				return
			}
		}
		t.Fatalf("missing %q in trace dialog: %q", label, tt.Texts())
	}

	click("Chat")
	if err := tt.ChooseMenuItem(locales.AgentTrace()); err != nil {
		t.Fatal(err)
	}
	waitFor(locales.AgentTraceRequest())
	waitFor("inspect schema")
	click(locales.AgentTraceIssues("1"))
	waitFor("unknown table")
	click(locales.AgentTraceRequest() + " test-model")
	waitFor(locales.AgentTraceCopyRequest())
	waitFor("inspect schema")
	click(locales.AgentTraceSystem())
	tt.Frame()
	if tt.HasText("inspect schema") {
		t.Fatal("system prompt did not collapse")
	}
	click(locales.AgentTraceSystem())
	waitFor("inspect schema")
	click(locales.AgentTraceRaw())
	waitFor(`"System": "inspect schema"`)
	click(locales.AgentTraceRefresh())
	waitFor(locales.AgentTraceCopyRequest())
	click(locales.AgentTraceCopyRequest())
	if got := tt.Clipboard(); !strings.Contains(got, `"System": "inspect schema"`) || strings.Contains(got, `"kind"`) {
		t.Fatalf("copied request = %q", got)
	}

	click(locales.AgentTraceSessions())
	if err := tt.ChooseMenuItem("old-session"); err != nil {
		t.Fatalf("%v, menu = %v", err, tt.Menu())
	}
	waitFor("query · 5 ms")

	click(locales.AgentTraceClear())
	waitFor(locales.AgentTraceClearConfirm())
	click(locales.CommonCancel())
	waitFor("query · 5 ms")
	click(locales.AgentTraceClear())
	click(locales.AgentTraceClear())
	waitFor(locales.AgentTraceCleared())
	waitFor(locales.AgentTraceNoSessions())
}

func TestAgentTraceHiddenWithoutService(t *testing.T) {
	a, _, _, _ := agentTestWindow(t)
	a.Deps.Traces = nil
	w := agent.NewAgentPanel(a, "1", "One")
	tt := ui.NewTester(w.View, 920, 740)
	t.Cleanup(w.Unsubscribe)
	if err := tt.Click("Chat"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(tt.Menu(), locales.AgentTrace()) {
		t.Fatal("trace enabled without a service")
	}
}

func TestParseAgentMessageRestoresResultTable(t *testing.T) {
	content := `{"result":{"callId":"t","content":"{\"columns\":[\"id\"]}","table":{"columns":["id","name"],"rows":[[1,"a"],[2,"b"]],"truncated":true}}}`
	v := agent.ParseAgentMessage(storage.AgentMessage{ID: "m9", SessionID: "s1", Seq: 9, Role: "tool", Content: content})
	if v.Table == nil {
		t.Fatalf("table not restored: %+v", v)
	}
	if len(v.Table.Columns) != 2 || v.Table.Columns[0] != "id" || len(v.Table.Rows) != 2 {
		t.Fatalf("table = %+v", v.Table)
	}
	if !v.Table.Truncated || v.Table.Rows[1][1] != "b" {
		t.Fatalf("table = %+v", v.Table)
	}
	if v.Table.Rows[0][0] != float64(1) {
		t.Fatalf("json number = %#v", v.Table.Rows[0][0])
	}

	plain := agent.ParseAgentMessage(storage.AgentMessage{ID: "m10", Role: "tool", Content: `{"result":{"callId":"t","content":"ok"}}`})
	if plain.Table != nil {
		t.Fatalf("unexpected table: %+v", plain.Table)
	}
}

func TestAgentClearAllSessions(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	w.ClearAll.Set(true)
	tt.Frame()
	if !tt.HasText(locales.AgentClearAllTitle()) {
		t.Fatalf("confirm dialog missing: %q", tt.Texts())
	}
	w.ClearSessions()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if w.CurrentID.Peek() == "" {
			break
		}
	}
	if len(fa.sessions) != 0 {
		t.Fatalf("sessions not deleted: %+v", fa.sessions)
	}
	if w.CurrentID.Peek() != "" || len(w.Messages.Peek()) != 0 || len(w.Sessions.Peek()) != 0 {
		t.Fatalf("state after clear: id=%q messages=%d sessions=%d",
			w.CurrentID.Peek(), len(w.Messages.Peek()), len(w.Sessions.Peek()))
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
	selectConn(a, "1")
	fa := a.Deps.Agent.(*fakeAgent)
	fa.sessions = []storage.AgentSession{{ID: "s1", ConnID: "1", Mode: "agent", Title: "Chat", Grants: []string{"select"}}}
	fa.messages = map[string][]storage.AgentMessage{}
	w := agent.NewAgentPanel(a, "1", "Prod")
	t.Cleanup(w.Unsubscribe)
	w.Mode.Set(1)

	if !w.Prod() {
		t.Fatal("prod connection not detected")
	}
	w.ToggleGrant("insert")
	if len(fa.grants) != 0 {
		t.Fatalf("grants changed on prod: %+v", fa.grants)
	}
	tt := ui.NewTester(w.View, 920, 740)
	if !tt.HasText(locales.AgentEnvReadOnly()) {
		t.Fatalf("missing read-only banner: %q", tt.Texts())
	}
}

func TestAgentHistorySearches(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.HistoryOpen.Set(true)
	tt.Frame()
	if !tt.HasText(locales.AgentHistoryTitle()) || !tt.HasText("Chat") {
		t.Fatalf("history dialog missing: %q", tt.Texts())
	}
	w.HistoryQuery.Set("nothing-matches")
	tt.Frame()
	if !tt.HasText(locales.AgentNoMatches()) {
		t.Fatalf("missing no-match state: %q", tt.Texts())
	}
	w.HistoryQuery.Set("cha")
	tt.Frame()
	if got := w.FilteredSessions(); len(got) != 1 || got[0].ID != "s1" {
		t.Fatalf("filtered sessions = %+v", got)
	}
}

func TestAgentEnterSends(t *testing.T) {
	a, fa, w, tt := agentTestWindow(t)
	_ = a
	w.Ready.Set(true)
	tt.Frame()
	if err := tt.Focus(locales.AgentMessageInput()); err != nil {
		t.Fatal(err)
	}
	tt.Type("hello")
	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !w.Running.Peek() {
			break
		}
	}
	if len(fa.sent) != 1 || fa.sent[0] != "hello" {
		t.Fatalf("sent = %+v", fa.sent)
	}
	if got := w.Composer.Peek(); got != "" {
		t.Fatalf("composer = %q after sending", got)
	}
}

func TestAgentSQLBlockActions(t *testing.T) {
	a, _, w, tt := agentTestWindow(t)
	tab := query.NewQueryTab(a, "1", "", "", "", "", "", "")
	w.Messages.Set([]agent.AgentMsgView{{Id: "m9", Role: "assistant", Text: "```sql\nSELECT 1\n```"}})
	tt.Frame()
	if !tt.HasText(locales.AgentSqlInsert()) || !tt.HasText(locales.AgentSqlNewTab()) {
		t.Fatalf("missing SQL block actions: %q", tt.Texts())
	}
	if err := tt.Click(locales.AgentSqlInsert()); err != nil {
		t.Fatal(err)
	}
	if got := tab.Buffer.String(); !strings.Contains(got, "SELECT 1") {
		t.Fatalf("buffer = %q after insert", got)
	}
}

func TestAgentMarkdownKeepsLineBreaks(t *testing.T) {
	src := "line one\nline two\n\n```sql\nSELECT 1\nSELECT 2\n```\n"
	got := agent.AgentMarkdownText(src)
	if !strings.Contains(got, "line one  \nline two") {
		t.Fatalf("single newline not kept: %q", got)
	}
	if strings.Contains(got, "SELECT 1  \n") {
		t.Fatalf("code fence changed: %q", got)
	}
}

func TestAgentApprovalCardFreezesDecision(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	card := agent.AgentCard{Id: "a1", Kind: "approval", Sql: "UPDATE t SET x = 1",
		Class: "update", Verb: "update", Warning: "no-where-clause"}
	w.Cards.Set([]agent.AgentCard{card})
	tt.Frame()
	if !tt.HasText(locales.AgentWarnNoWhere()) {
		t.Fatalf("warning not translated: %q", tt.Texts())
	}
	if tt.HasText(locales.AgentApproveVerb("update")) {
		t.Fatal("auto-approve offered when the engine did not offer it")
	}
	w.Decide(card, false, "", "too risky")
	tt.Frame()
	if got := w.Cards.Peek(); len(got) != 1 || got[0].Status != "rejected" || got[0].Reason != "too risky" {
		t.Fatalf("card = %+v", got)
	}
	if !tt.HasText(locales.AgentRejectedReason("too risky")) {
		t.Fatalf("missing frozen rejection: %q", tt.Texts())
	}
}

func TestAgentTxBarBlocksSending(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	w.TxStmts.Set([]agent.AgentTxStmt{{SQL: "UPDATE t SET x = 1", Rows: 3}})
	tt.Frame()
	want := locales.AgentTxPending("1", "3")
	if !tt.HasText(want) {
		t.Fatalf("missing tx summary %q: %q", want, tt.Texts())
	}
	w.Composer.Set("another")
	w.Send()
	if got := w.ErrBar.Peek(); got != locales.AgentErrTxPending() {
		t.Fatalf("send was not blocked: %q", got)
	}
	if len(fa.sent) != 0 {
		t.Fatalf("sent while tx pending: %+v", fa.sent)
	}
	if err := tt.Click(locales.AgentTxDetails()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("UPDATE t SET x = 1") {
		t.Fatalf("tx detail missing: %q", tt.Texts())
	}
	w.Tx(true)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(w.TxStmts.Peek()) == 0 {
			break
		}
	}
	if len(fa.tx) != 1 || fa.tx[0] != "commit:s1" {
		t.Fatalf("commit = %+v", fa.tx)
	}
}

func TestAgentToolStepCard(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.ToolSteps.Set([]agent.AgentToolStep{{
		Id: "t1", Name: "run_sql", Summary: "1 row",
		Args: `{"sql":"SELECT 1"}`, Result: "ok",
	}})
	tt.Frame()
	if !tt.HasText("run_sql") || !tt.HasText("1 row") {
		t.Fatalf("missing tool card: %q", tt.Texts())
	}
	if !tt.HasText("SELECT 1") || !tt.HasText("ok") {
		t.Fatal("run_sql must start expanded")
	}
	if err := tt.Click(locales.AgentToolCopySql()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("SELECT 1") || tt.Clipboard() != "SELECT 1" {
		t.Fatal("copying SQL should leave the tool open")
	}
	if err := tt.Click("run_sql"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("SELECT 1") || tt.HasText("ok") {
		t.Fatal("run_sql did not collapse")
	}
}

func TestAgentHistoryToolCard(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	fa.messages["s1"] = []storage.AgentMessage{
		{ID: "m1", SessionID: "s1", Seq: 1, Role: "assistant",
			Content: `{"toolCalls":[{"id":"c1","name":"run_sql","args":{"sql":"SELECT 1"}}]}`},
		{ID: "m2", SessionID: "s1", Seq: 2, Role: "tool",
			Content: `{"result":{"callId":"c1","content":"1 row affected","isError":false}}`},
	}
	w.LoadMessages()
	tt.Frame()
	if !tt.HasText("run_sql") || tt.HasText("→ run_sql") || !tt.HasText("1 row affected") {
		t.Fatalf("history tool card missing: %q", tt.Texts())
	}
}

func TestAgentUsageTotalsAndCost(t *testing.T) {
	_, _, w, _ := agentTestWindow(t)
	w.ProviderModel = "m"
	w.Pricing = map[string]llmconfig.ModelPricing{
		"m": {InputPer1M: 3, OutputPer1M: 15},
	}
	w.BaseIn, w.BaseOut, w.TurnIn, w.TurnOut = 1000, 500, 500, 500
	w.UpdateUsage()
	want := locales.AgentTokensTotal("2.5k") + " · $0.0195"
	if got := w.Tokens.Peek(); got != want {
		t.Fatalf("usage = %q, want %q", got, want)
	}
}

func TestAgentDoneHints(t *testing.T) {
	if got := agent.DoneHint("max_iterations", false); got != locales.AgentHintMaxIterations() {
		t.Fatalf("max iterations hint = %q", got)
	}
	if got := agent.DoneHint("token_budget", false); got != locales.AgentHintTokenBudget() {
		t.Fatalf("token budget hint = %q", got)
	}
	if got := agent.DoneHint("end_turn", true); got != locales.AgentHintDelivery() {
		t.Fatalf("delivery hint = %q", got)
	}
	if got := agent.DoneHint("end_turn", false); got != "" {
		t.Fatalf("unexpected hint %q", got)
	}
}

func TestAgentLoadSumsHistoryTokens(t *testing.T) {
	_, fa, w, _ := agentTestWindow(t)
	in, out := 1200, 300
	fa.messages["s1"] = []storage.AgentMessage{
		{ID: "m1", SessionID: "s1", Seq: 1, Role: "assistant", Content: `{"text":"hi"}`, TokensIn: &in, TokensOut: &out},
	}
	w.LoadMessages()
	want := locales.AgentTokensTotal("1.5k")
	if got := w.Tokens.Peek(); got != want {
		t.Fatalf("usage = %q, want %q", got, want)
	}
}

func TestAgentDraftSessionSavedOnFirstSend(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	before := len(fa.sessions)
	w.NewSession()
	if !w.Draft.Peek() || w.CurrentID.Peek() != "" {
		t.Fatalf("draft = %v id = %q", w.Draft.Peek(), w.CurrentID.Peek())
	}
	if len(fa.sessions) != before {
		t.Fatalf("new chat persisted early: %+v", fa.sessions)
	}
	w.Ready.Set(true)
	w.Composer.Set("hello")
	w.Send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !w.Running.Peek() {
			break
		}
	}
	if w.CurrentID.Peek() == "" || w.Draft.Peek() {
		t.Fatalf("session not created on send: id=%q draft=%v", w.CurrentID.Peek(), w.Draft.Peek())
	}
	if len(fa.sessions) != before+1 {
		t.Fatalf("sessions = %d, want %d", len(fa.sessions), before+1)
	}
}

func TestAgentScopeSchema(t *testing.T) {
	a, fa, w, tt := agentTestWindow(t)
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.schemas = map[string][]string{"db": {"public", "sales"}}
	driver := a.Drivers["mysql"]
	driver.Capabilities.Schemas = true
	a.Drivers["mysql"] = driver

	w.SetScope("db", "")
	tt.Frame()
	if err := tt.Click(locales.AgentSchema()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(w.SchemaNames.Peek()) == 2 {
			break
		}
	}
	if got := w.SchemaNames.Peek(); len(got) != 2 || got[1] != "sales" {
		t.Fatalf("schemas = %+v", got)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(fa.scopes) == 0 || fa.scopes[len(fa.scopes)-1] != "s1:db/public" {
		t.Fatalf("scopes = %+v", fa.scopes)
	}
	if got := w.ScopeLabel.Peek(); got != "db.public" {
		t.Fatalf("scope label = %q", got)
	}
}

func TestAgentMentionExtraction(t *testing.T) {
	mentions := agent.ExtractMentions("join @users with @Orders and @unknown", []string{"users", "orders"}, []string{"orders"})
	if len(mentions) != 2 || mentions[0] != "users" || mentions[1] != "orders" {
		t.Fatalf("mentions = %+v", mentions)
	}
}

func TestAgentMentionSuggest(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.Ready.Set(true)
	tt.Frame()
	w.MenuTables.Set([]string{"users", "orders"})
	tt.Frame()
	if err := tt.Focus(locales.AgentMessageInput()); err != nil {
		t.Fatal(err)
	}
	tt.Type("@us")
	tt.Frame()
	if !tt.HasText("users") || w.Composer.Peek() != "@us" {
		t.Fatalf("suggest missing: composer=%q texts=%q", w.Composer.Peek(), tt.Texts())
	}
	if err := tt.Click("users"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := w.Composer.Peek(); got != "@users " {
		t.Fatalf("composer = %q", got)
	}
	if !w.HasMention("users") {
		t.Fatalf("mention chip missing: %+v", w.Mentions.Peek())
	}
}

func TestProviderModelsFeedTheSessionPicker(t *testing.T) {
	_, _, w, _ := agentTestWindow(t)
	w.Providers = []llmconfig.ProviderConfig{{
		ID: "p1",
		Models: []llm.ModelInfo{
			{ID: "gpt-4o"}, {ID: "gpt-4o-mini"}, {ID: ""},
		},
	}}
	got := w.ProviderModels("p1")
	if len(got) != 2 || got[0] != "gpt-4o" || got[1] != "gpt-4o-mini" {
		t.Fatalf("models = %+v", got)
	}
	if len(w.ProviderModels("missing")) != 0 {
		t.Fatal("unknown provider returned models")
	}
}

func TestAgentResultTSVAndOrder(t *testing.T) {
	rows := []agent.AgentRow{
		{Index: 0, Cells: []any{int64(10), "b"}},
		{Index: 1, Cells: []any{int64(2), "a\tb"}},
	}
	if !agent.AgentCellLess(rows[1].Cells, rows[0].Cells, 0) {
		t.Fatal("numeric order compares as text")
	}
	if got := agent.AgentRowsTSV([]string{"id", "name"}, rows); got != "id\tname\n10\tb\n2\ta b\n" {
		t.Fatalf("tsv = %q", got)
	}
}

func TestAgentGrantsAreInlineAndDraftChoicesPersist(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	w.NewSession()
	w.Mode.Set(1)
	tt.Frame()
	if !tt.HasText(locales.AgentGrants()) || !tt.HasText(locales.AgentGrantInsert()) {
		t.Fatalf("Agent grants are not in the composer dock: %q", tt.Texts())
	}
	if err := tt.Click(locales.AgentGrantInsert()); err != nil {
		t.Fatal(err)
	}
	if !w.HasGrant("insert") {
		t.Fatal("the draft did not keep the insert grant")
	}
	w.SetScope("analytics", "")

	w.Ready.Set(true)
	w.Composer.Set("hello")
	w.Send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !w.Running.Peek() {
			break
		}
	}
	if len(fa.grants) == 0 || !strings.Contains(fa.grants[len(fa.grants)-1], "select,insert") {
		t.Fatalf("draft grants not applied to the new session: %v", fa.grants)
	}
	if len(fa.scopes) == 0 || !strings.HasSuffix(fa.scopes[len(fa.scopes)-1], ":analytics/") {
		t.Fatalf("draft namespace not applied to the new session: %v", fa.scopes)
	}
	if !w.HasGrant("insert") || w.ScopeLabel.Peek() != "analytics" {
		t.Fatalf("new session lost its draft choices: grants=%v scope=%q", w.HasGrant("insert"), w.ScopeLabel.Peek())
	}
}

func TestAgentModelPickerChangesSessionModel(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	w.Ready.Set(true)
	w.Providers = []llmconfig.ProviderConfig{{
		ID: "p1", Name: "Test Provider",
		Models: []llm.ModelInfo{{ID: "m1"}, {ID: "m2"}},
	}}
	tt.Frame()
	if err := tt.Click(locales.AgentModel()); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	if !slices.Contains(menu, "m2") || slices.Contains(menu, "Test Provider") {
		t.Fatalf("expected direct model choices, got %v", menu)
	}
	if err := tt.ChooseMenuItem("m2"); err != nil {
		t.Fatalf("choose model: %v (menu %q)", err, menu)
	}
	tt.Frame()
	if len(fa.sessions) == 0 || fa.sessions[0].Model != "m2" {
		t.Fatalf("session model not changed: %+v", fa.sessions)
	}
	if !tt.HasText("m2") {
		t.Fatalf("the model picker still shows the old model: %q", tt.Texts())
	}
}

func TestAgentResultTablesDockUnderTheirTool(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.Running.Set(true)
	w.ToolSteps.Set([]agent.AgentToolStep{
		{Id: "t1", Name: "run_sql", Summary: "Ada", Args: `{"sql":"SELECT name FROM users"}`},
		{Id: "t2", Name: "second_tool", Summary: "two"},
	})
	w.Results.Set([]agent.AgentResult{{
		Id: "r1", CallID: "t1", Columns: []string{"name"}, Rows: [][]any{{"Ada"}},
	}})
	tt.Frame()
	if !tt.HasText("Ada") || !tt.HasText(locales.AgentResultRows("1")) {
		t.Fatalf("streaming result missing: %q", tt.Texts())
	}
	text := strings.Join(tt.Texts(), "\n")
	first := strings.Index(text, "run_sql")
	cell := strings.Index(text, "Ada")
	second := strings.Index(text, "second_tool")
	if first < 0 || cell < 0 || second < 0 || first > cell || cell > second {
		t.Fatalf("a tool result is not docked under its own card: %q", text)
	}
	w.Results.Set(append(slices.Clone(w.Results.Peek()), agent.AgentResult{Id: "r2", CallID: "t1", Columns: []string{"name"}, Rows: [][]any{{"Grace"}}}))
	tt.Frame()
	if !tt.HasText("Ada") || !tt.HasText("Grace") {
		t.Fatal("new result reset the expanded tool")
	}
	if err := tt.Click("run_sql"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Ada") || tt.HasText("Grace") {
		t.Fatal("collapsing the tool left a grid visible")
	}
}

func TestAgentThinkingIsCollapsedUntilAsked(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	fa.messages["s1"] = []storage.AgentMessage{
		{ID: "m1", SessionID: "s1", Role: "user", Content: `{"text":"question"}`},
		{ID: "m2", SessionID: "s1", Role: "assistant", Content: `{"text":"answer","thinking":"hidden reasoning"}`},
	}
	w.LoadMessages()
	tt.Frame()
	if tt.HasText("hidden reasoning") {
		t.Fatal("thinking is expanded by default")
	}
	if err := tt.Click(locales.AgentThoughts()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("hidden reasoning") {
		t.Fatalf("clicking the thinking label did not reveal it: %q", tt.Texts())
	}
	if err := tt.Click(locales.AgentThoughts()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("hidden reasoning") || !tt.HasText("answer") {
		t.Fatal("collapsing reasoning should leave the answer visible")
	}
}

func TestAgentHistoryReplacesTheChatInsideTheDrawer(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.HistoryOpen.Set(true)
	tt.Frame()
	if !tt.HasText(locales.AgentBack()) || !tt.HasText(locales.AgentSearchSessions()) {
		t.Fatalf("in-drawer history controls missing: %q", tt.Texts())
	}
	if err := tt.Click(locales.AgentBack()); err != nil {
		t.Fatal(err)
	}
	if w.HistoryOpen.Peek() {
		t.Fatal("Back did not close the history view")
	}
	tt.Frame()
	if !tt.HasText(locales.AgentMessageInput()) {
		t.Fatalf("the chat did not come back: %q", tt.Texts())
	}
}

type delayedAgentMetadata struct {
	*fakeMetadata
	databases atomic.Int32
	tables    atomic.Int32
	started   chan context.Context
	release   chan struct{}
}

func (m *delayedAgentMetadata) ListDatabases(context.Context, string) ([]string, error) {
	m.databases.Add(1)
	return []string{"analytics"}, nil
}
func (m *delayedAgentMetadata) ListTables(ctx context.Context, _, db, _ string) ([]dbdriver.TableInfo, error) {
	if m.tables.Add(1) == 1 {
		m.started <- ctx
		<-m.release
		return []dbdriver.TableInfo{{Name: "old_table"}}, nil
	}
	return []dbdriver.TableInfo{{Name: db + "_table"}}, nil
}

func TestAgentLoadsMetadataOnDemandAndDiscardsOldScope(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Offline", "")}})
	meta := &delayedAgentMetadata{fakeMetadata: &fakeMetadata{}, started: make(chan context.Context, 1), release: make(chan struct{})}
	a.Deps.Metadata = meta
	w := agent.NewAgentPanel(a, "1", "Offline")
	t.Cleanup(w.Unsubscribe)
	tt := ui.NewTester(w.View, 380, 660)
	w.HistoryOpen.Set(true)
	tt.Frame()
	w.HistoryOpen.Set(false)
	tt.Frame()
	if meta.databases.Load() != 0 || meta.tables.Load() != 0 {
		t.Fatal("history opened a disconnected database")
	}
	if err := tt.Click(locales.AgentMention()); err != nil {
		t.Fatal(err)
	}
	select {
	case ctx := <-meta.started:
		w.SetScope("analytics", "")
		if ctx.Err() == nil {
			t.Fatal("old table request still active")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("mention picker did not load tables: %v", tt.Texts())
	}
	close(meta.release)
	w.Composer.Set("")
	tt.Frame()
	if err := tt.Focus(locales.AgentMessageInput()); err != nil {
		t.Fatal(err)
	}
	tt.Type("@ana")
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		tt.Advance(2 * time.Millisecond)
		if tt.HasText("analytics_table") {
			break
		}
	}
	if !tt.HasText("analytics_table") || tt.HasText("old_table") {
		t.Fatalf("wrong table picker: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if w.Composer.Peek() != "@analytics_table " {
		t.Fatalf("completion: %q", w.Composer.Peek())
	}
	w.Composer.Set("edited")
	tt.Frame()
	if len(w.Mentions.Peek()) != 0 {
		t.Fatal("removed token is still pinned")
	}
}

func TestAgentKeepsPendingSessionAndArchivesDeletedConnection(t *testing.T) {
	a, fa, w, tt := agentTestWindow(t)
	w.TxStmts.Set([]agent.AgentTxStmt{{SQL: "UPDATE t SET x=1"}})
	w.NewSession()
	if w.CurrentID.Peek() != "s1" || len(w.TxStmts.Peek()) != 1 {
		t.Fatal("new chat hid an uncommitted transaction")
	}
	w.TxStmts.Set(nil)
	a.M.Set(nil, nil, nil)
	w.Ready.Set(true)
	w.Composer.Set("stay local")
	tt.Frame()
	w.Send()
	if w.Running.Peek() || !tt.HasText(locales.AgentMissingConnection()) || !tt.HasText("hello") || len(fa.sent) != 0 {
		t.Fatal("deleted connection must leave a read-only transcript")
	}
}

func TestAgentDraftModelDoesNotReplaceDefault(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "Local", "")}})
	f := a.Deps.AgentSettings.(*fakeAgentSettings)
	f.providers = []llmconfig.ProviderConfig{{ID: "p1", Name: "Local", Type: llmconfig.TypeOpenAICompat, DefaultModel: "primary", Models: []llm.ModelInfo{{ID: "other"}}}}
	w := agent.NewAgentPanel(a, "1", "Local")
	t.Cleanup(w.Unsubscribe)
	tt := ui.NewTester(w.View, 380, 660)
	if !tt.HasText("primary") || !w.Ready.Peek() {
		t.Fatal("keyless provider not available")
	}
	if err := tt.Click(locales.AgentModel()); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("other"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("other") {
		t.Fatal("draft override missing")
	}
	w.NewSession()
	tt.Frame()
	if !tt.HasText("primary") {
		t.Fatal("draft override leaked into next conversation")
	}
}

func TestAgentStarterFillsAnEditableDraft(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	tt.Resize(300, 540)
	w.NewSession()
	tt.Frame()
	if err := tt.Click(locales.AgentExploreTables()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.Composer.Peek() != locales.AgentExplorePrompt() || len(fa.sent) != 0 || len(fa.sessions) != 1 || !tt.Focused(locales.AgentMessageInput()) {
		t.Fatalf("unexpected draft %q, sent %v, focus %v", w.Composer.Peek(), fa.sent, tt.Focused(locales.AgentMessageInput()))
	}
	tt.Type("!")
	if w.Composer.Peek() != locales.AgentExplorePrompt()+"!" || tt.HasText(locales.AgentWriteQuery()) {
		t.Fatal("starter did not leave an editable draft")
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("reactive issues: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestAgentCopyAndEscapeRestoreDraft(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	tt.Resize(380, 640)
	if err := tt.Click(locales.AgentCopyReply()); err != nil || tt.Clipboard() != "hi" {
		t.Fatalf("copy reply: %v, %q", err, tt.Clipboard())
	}
	w.Composer.Set("draft @orders")
	w.Mentions.Set([]string{"orders"})
	tt.Frame()
	if err := tt.Click(locales.AgentEditMessage()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused(locales.AgentMessageInput()) || w.Composer.Peek() != "hello @users" {
		t.Fatal("edit did not focus the message")
	}
	tt.Key(0, ui.KeyEscape)
	if w.Composer.Peek() != "draft @orders" || !slices.Equal(w.Mentions.Peek(), []string{"orders"}) || w.EditMsg.Peek() != nil {
		t.Fatalf("draft=%q mentions=%v", w.Composer.Peek(), w.Mentions.Peek())
	}
}

func TestAgentPickerSearchAndAttachment(t *testing.T) {
	a, fa, w, tt := agentTestWindow(t)
	a.Deps.Metadata = &fakeMetadata{dbs: []string{"sales", "analytics"}, tables: map[string][]dbdriver.TableInfo{"analytics": {{Name: "users"}, {Name: "orders"}, {Name: "products"}}}}
	tt.Resize(300, 540)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	wait := func(label string) {
		t.Helper()
		for deadline := time.Now().Add(time.Second); !tt.HasText(label) && time.Now().Before(deadline); {
			tt.Advance(time.Millisecond)
		}
		if !tt.HasText(label) {
			t.Fatal(label, tt.Texts())
		}
	}
	if err := tt.Focus(locales.AgentMessageInput()); err != nil {
		t.Fatal(err)
	}
	tt.Type("draft")
	tt.Frame()
	click(locales.AgentScope())
	wait("analytics")
	tt.Type("ana")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if w.ScopeLabel.Peek() != "analytics" || len(fa.scopes) != 1 {
		t.Fatal("scope not selected", tt.Texts())
	}
	click(locales.AgentMention())
	wait("orders")
	tt.Type("ord")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !w.HasMention("orders") || tt.HasText("products") {
		t.Fatal("table search failed", tt.Texts())
	}
	click(locales.AgentDone())
	click(locales.AgentMention())
	click("users")
	click("products")
	click("products")
	click(locales.AgentDone())
	if !slices.Equal(w.Mentions.Peek(), []string{"orders", "users"}) || w.Composer.Peek() != "draft @orders @users " || !tt.Focused(locales.AgentMessageInput()) {
		t.Fatalf("attachments=%v draft=%q focus=%v", w.Mentions.Peek(), w.Composer.Peek(), tt.Focused(locales.AgentMessageInput()))
	}
	click(locales.AgentModeAgent())
	if !tt.HasText(locales.AgentGrants()) || w.Mode.Peek() != 1 {
		t.Fatal("missing permissions")
	}
	click(locales.AgentModeAsk())
	if tt.HasText(locales.AgentGrants()) || !slices.Equal(fa.modes, []string{"agent", "ask"}) || w.Composer.Peek() != "draft @orders @users " || len(w.Mentions.Peek()) != 2 {
		t.Fatal("mode switch changed draft", fa.modes)
	}
	w.SetScope("sales", "")
	if len(w.Mentions.Peek()) != 0 || len(w.MenuTables.Peek()) != 0 || w.Composer.Peek() != "draft orders users " {
		t.Fatal("old context retained or draft lost")
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestAgentAttachmentRemovalKeepsText(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.MenuTables.Set([]string{"users", "users_log"})
	w.Composer.Set("compare @users with @users_log ")
	tt.Frame()
	if err := tt.Click(locales.AgentMention()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("users"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.AgentDone()); err != nil {
		t.Fatal(err)
	}
	if got := agent.ExtractMentions(w.Composer.Peek(), w.MenuTables.Peek(), w.Mentions.Peek()); !slices.Equal(got, []string{"users_log"}) || w.Composer.Peek() != "compare with @users_log " {
		t.Fatal(got, w.Composer.Peek())
	}
	w.SetScope("sales", "")
	if w.Composer.Peek() != "compare with users_log " {
		t.Fatal("stale marker", w.Composer.Peek())
	}
}

func TestAgentInlineMentionsAfterText(t *testing.T) {
	for _, prefix := range []string{"请查询@", "查询，＠", "join@", "select from @", "📊近七天@"} {
		t.Run(prefix, func(t *testing.T) {
			_, _, w, tt := agentTestWindow(t)
			w.NewSession()
			w.MenuTables.Set([]string{"orders", "users"})
			tt.Frame()
			if err := tt.Focus(locales.AgentMessageInput()); err != nil {
				t.Fatal(err)
			}
			tt.Type(prefix)
			if !tt.HasText("orders") {
				t.Fatalf("missing completion after %q: %v", prefix, tt.Texts())
			}
			tt.Type("us")
			tt.Key(0, ui.KeyEnter)
			want := strings.TrimRight(prefix, "@＠") + "@users "
			if w.Composer.Peek() != want || !w.HasMention("users") {
				t.Fatalf("draft %q mentions %v", w.Composer.Peek(), w.Mentions.Peek())
			}
			tt.Type("和@or")
			tt.Key(0, ui.KeyTab)
			if w.Composer.Peek() != want+"和@orders " || len(w.Mentions.Peek()) != 2 {
				t.Fatal(w.Composer.Peek(), w.Mentions.Peek())
			}
		})
	}
}

func TestAgentMentionAtCaretWithSuffix(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.MenuTables.Set([]string{"users", "users_log"})
	tt.Frame()
	if err := tt.Focus(locales.AgentMessageInput()); err != nil {
		t.Fatal(err)
	}
	tt.Type("查一下的结构")
	for range 3 {
		tt.Key(0, ui.KeyLeft)
	}
	tt.Type("@us")
	if err := tt.Click("users"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if w.Composer.Peek() != "查一下@users 的结构" || !w.HasMention("users") {
		t.Fatal(w.Composer.Peek(), w.Mentions.Peek())
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyBackspace)
	if w.HasMention("users") {
		t.Fatal("edited token kept a stale reference")
	}
}

func TestAgentOneHeaderBeforeEachReply(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	fa.messages["s1"] = []storage.AgentMessage{
		{ID: "u1", Role: "user", Content: `{"text":"first question"}`},
		{ID: "a1", Role: "assistant", Content: `{"thinking":"notes","toolCalls":[{"id":"c","name":"lookup","args":{}}]}`},
		{ID: "t", Role: "tool", Content: `{"result":{"callId":"c","content":"found"}}`},
		{ID: "a2", Role: "assistant", Content: `{"text":"first answer"}`},
		{ID: "u2", Role: "user", Content: `{"text":"second question"}`},
	}
	w.LoadMessages()
	w.Running.Set(true)
	w.ToolSteps.Set([]agent.AgentToolStep{{Id: "live", Name: "live_tool", Summary: "ok"}})
	tt.Frame()
	texts := tt.Texts()
	// The drawer's title icon also has the assistant's accessible label.
	start := slices.Index(texts, "first question")
	if start < 0 {
		t.Fatal(texts)
	}
	var order []string
	for _, text := range texts[start:] {
		switch text {
		case "first question", "first answer", "second question", "live_tool", locales.AgentTitle():
			order = append(order, text)
		}
	}
	if !slices.Equal(order, []string{"first question", locales.AgentTitle(), "first answer", "second question", locales.AgentTitle(), "live_tool"}) {
		t.Fatalf("reply order %q", texts)
	}
	if err := tt.Click(locales.AgentCopyReply()); err != nil || tt.Clipboard() != "first answer" {
		t.Fatalf("copy reply: %v %q", err, tt.Clipboard())
	}
}

func TestAgentFollowUpAfterApproval(t *testing.T) {
	for _, commit := range []bool{true, false} {
		action := locales.AgentRollback()
		if commit {
			action = locales.AgentCommit()
		}
		t.Run(action, func(t *testing.T) {
			_, fa, w, tt := agentTestWindow(t)
			w.Mode.Set(1)
			card := agent.AgentCard{Id: "a", Kind: "approval", Sql: "DELETE FROM t WHERE id=7", Verb: "delete"}
			w.Cards.Set([]agent.AgentCard{card})
			tt.Frame()
			if err := tt.Click(locales.AgentApproveOnce()); err != nil {
				t.Fatal(err)
			}
			// The send path must recover a transaction even without a UI notification.
			fa.pending = []agent.AgentTxStmt{{SQL: card.Sql, Rows: 1}}
			w.Composer.Set("follow-up")
			w.Send()
			tt.Frame()
			if len(fa.sent) != 0 || w.Composer.Peek() != "follow-up" || !tt.HasText(locales.AgentTxPending("1", "1")) {
				t.Fatalf("missing transaction or draft: %v", tt.Texts())
			}
			if err := tt.Click(action); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(2 * time.Second)
			for w.TxStmts.Peek() != nil && time.Now().Before(deadline) {
				tt.Advance(2 * time.Millisecond)
			}
			if w.TxStmts.Peek() != nil || w.ErrBar.Peek() != "" {
				t.Fatalf("transaction not resolved: %q", w.ErrBar.Peek())
			}
			w.Send()
			for w.Running.Peek() && time.Now().Before(deadline) {
				tt.Advance(2 * time.Millisecond)
			}
			if w.Running.Peek() || !slices.Equal(fa.sent, []string{"follow-up"}) || !tt.HasText("follow-up") || !tt.HasText("ok") {
				t.Fatalf("lost follow-up: %q", tt.Texts())
			}
		})
	}
}

func TestAgentTimelineNotices(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	tt.Resize(380, 680)
	fa.messages["s1"] = append(fa.messages["s1"],
		storage.AgentMessage{ID: "summary", Role: "summary", Content: `{"text":"Earlier facts","count":6}`},
		storage.AgentMessage{ID: "switch", Role: "notice", Content: `{"notice":"model-switched","text":"second"}`},
		storage.AgentMessage{ID: "next", Role: "user", Content: `{"text":"Next question"}`},
		storage.AgentMessage{ID: "limit", Role: "notice", Content: `{"notice":"max_iterations"}`})
	for range 2 {
		w.LoadMessages()
		tt.Frame()
		lines := strings.Join(tt.Texts(), "\n")
		if strings.Count(lines, locales.AgentCompactDone()) != 1 || strings.Contains(lines, "Earlier facts") {
			t.Fatalf("unexpected summary: %s", lines)
		}
		for _, want := range []string{"hi", locales.AgentCompactDone(), locales.AgentCompactCount("6"), locales.AgentModelSwitched("second"), "Next question", locales.AgentHintMaxIterations()} {
			_, tail, found := strings.Cut(lines, want)
			if !found {
				t.Fatalf("missing or misplaced %q: %q", want, tt.Texts())
			}
			lines = tail
		}
	}
	if err := tt.Click(locales.AgentCompactSummary()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Earlier facts") {
		t.Fatalf("missing expanded summary: %q", tt.Texts())
	}
}
