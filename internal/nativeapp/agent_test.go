package nativeapp

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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
	for _, want := range []string{"AI Assistant", "Chat", "hello", "hi", "AI provider", "Model", "API key", "New chat",
		locales.AgentScope(), "@ " + locales.AgentMention(), "@users"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in agent panel: %q", want, tt.Texts())
		}
	}
	if w.CurrentID.Peek() != "s1" {
		t.Fatalf("current session = %q", w.CurrentID.Peek())
	}
}

func TestAgentProviderSaveAndSend(t *testing.T) {
	a, fa, w, tt := agentTestWindow(t)
	w.ProvModel.Set("test-model")
	w.ProvKey.Set("secret")
	w.ProvName.Set("Test")
	w.ProvBase.Set("https://example.test/v1")
	w.SaveProvider()
	if len(fa.messages) == 0 {
		t.Fatal("fake messages missing")
	}
	fs := a.Deps.AgentSettings.(*fakeAgentSettings)
	if len(fs.saved) != 1 || len(fs.keys) != 1 || fs.defaults.Model != "test-model" {
		t.Fatalf("saved=%+v keys=%+v defaults=%+v", fs.saved, fs.keys, fs.defaults)
	}
	if !w.Ready.Peek() || w.SetupOpen.Peek() {
		t.Fatalf("provider not ready: ready=%v setup=%v", w.Ready.Peek(), w.SetupOpen.Peek())
	}
	tt.Frame()

	w.Composer.Set("select 1")
	w.Send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fa.sent) > 0 && !w.Running.Peek() {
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
	w.ModelEdit.Set(sess)
	tt.Frame()
	if !tt.HasText(locales.AgentModelTitle()) {
		t.Fatalf("model dialog missing: %q", tt.Texts())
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

func TestAgentPanelTogglesInMainWindow(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "One", ""), testConn("2", "Two", "")},
		live:  []string{"1", "2"},
	})
	selectConn(a, "1")
	tt := tester(a)
	agent.ToggleAgent(a)
	tt.Frame()
	if !a.AgentOpen.Peek() || a.Agent == nil || a.Agent.ConnID() != "1" {
		t.Fatalf("panel not open: open=%v agent=%+v", a.AgentOpen.Peek(), a.Agent)
	}
	if !tt.HasText(locales.AgentTitle()) {
		t.Fatalf("agent panel missing: %q", tt.Texts())
	}
	selectConn(a, "2")
	tt.Frame()
	if a.AgentOpen.Peek() {
		t.Fatal("panel must close when the connection changes")
	}
	selectConn(a, "1")
	agent.ToggleAgent(a)
	tt.Frame()
	agent.ToggleAgent(a)
	tt.Frame()
	if a.AgentOpen.Peek() {
		t.Fatal("second toggle must close the panel")
	}
}

func TestAgentMentionsAttachToMessage(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	w.ProvModel.Set("test-model")
	w.ProvKey.Set("secret")
	w.ProvName.Set("Test")
	w.ProvBase.Set("https://example.test/v1")
	w.SaveProvider()

	w.AddMention("users")
	w.AddMention("orders")
	w.AddMention("users")
	if got := w.Mentions.Peek(); len(got) != 2 || got[0] != "users" || got[1] != "orders" {
		t.Fatalf("mentions = %v", got)
	}
	tt.Frame()
	if !tt.HasText("@users") || !tt.HasText("@orders") {
		t.Fatalf("mention chips missing: %q", tt.Texts())
	}

	w.Composer.Set("join them")
	w.Send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fa.sent) > 0 && !w.Running.Peek() {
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
	_, fa, w, _ := agentTestWindow(t)
	w.ProvModel.Set("test-model")
	w.ProvKey.Set("secret")
	w.ProvName.Set("Test")
	w.ProvBase.Set("https://example.test/v1")
	w.SaveProvider()

	w.BeginEdit(agent.AgentMsgView{Id: "m1", Role: "user", Text: "hello", Mentions: []string{"users"}})
	if w.Composer.Peek() != "hello" || len(w.Mentions.Peek()) != 1 {
		t.Fatalf("edit seed = %q %v", w.Composer.Peek(), w.Mentions.Peek())
	}
	w.Composer.Set("hello again")
	w.Send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(fa.edits) > 0 && !w.Running.Peek() {
			break
		}
		time.Sleep(time.Millisecond)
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
	a, _, w, tt := agentTestWindow(t)
	ft := a.Deps.Traces.(*fakeTrace)
	ft.text = `{"t":"2026-01-01","kind":"user","data":{"text":"hi"}}`

	w.OpenTrace()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !w.TraceBusy.Peek() && w.TraceBody.Peek() != "" {
			break
		}
	}
	tt.Frame()
	if !w.TraceOpen.Peek() || !tt.HasText(`"kind":"user"`) {
		t.Fatalf("trace dialog = %q", tt.Texts())
	}
	w.ClearTrace()
	if ft.cleared != 1 || w.TraceBody.Peek() != "" {
		t.Fatalf("cleared = %d body = %q", ft.cleared, w.TraceBody.Peek())
	}
}

func TestAgentTraceHiddenWithoutService(t *testing.T) {
	a, _, _, _ := agentTestWindow(t)
	a.Deps.Traces = nil
	w := agent.NewAgentPanel(a, "1", "One")
	if w.TraceOn {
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
		if len(fa.sessions) == 0 && w.CurrentID.Peek() == "" {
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
	w.SetupOpen.Set(false)
	tt.Frame()
	if err := tt.Focus(locales.AgentMessageInput()); err != nil {
		t.Fatal(err)
	}
	tt.Type("hello")
	tt.Key(0, ui.KeyEnter)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fa.sent) > 0 && !w.Running.Peek() {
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
		Class: "update", Verb: "update", Warning: "no-where-clause", AutoOffered: false}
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
		if len(fa.tx) > 0 && len(w.TxStmts.Peek()) == 0 {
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
	if err := tt.Click("run_sql"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("SELECT 1") || !tt.HasText("ok") {
		t.Fatalf("tool details missing: %q", tt.Texts())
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
	if !tt.HasText("run_sql") || !tt.HasText("1 row affected") {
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
	w.SetupOpen.Set(false)
	w.Composer.Set("hello")
	w.Send()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fa.sent) > 0 && !w.Running.Peek() {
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

	w.LoadAgentSchemas("db")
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
	w.SetScope("db", "public")
	if len(fa.scopes) == 0 || fa.scopes[len(fa.scopes)-1] != "s1:db/public" {
		t.Fatalf("scopes = %+v", fa.scopes)
	}
	if got := w.ScopeLabel.Peek(); got != "db.public" {
		t.Fatalf("scope label = %q", got)
	}
}

func TestAgentMentionExtraction(t *testing.T) {
	mentions := agent.ExtractMentions("join @users with @Orders and @unknown", []string{"users", "orders"}, []string{"orders"})
	if len(mentions) != 2 || mentions[0] != "orders" || mentions[1] != "users" {
		t.Fatalf("mentions = %+v", mentions)
	}
}

func TestAgentMentionSuggest(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	w.Ready.Set(true)
	w.SetupOpen.Set(false)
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
