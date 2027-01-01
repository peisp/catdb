package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"catdb/internal/dbdriver"
	"catdb/internal/llm"
	"catdb/internal/llm/llmtest"
	"catdb/internal/storage"
)

// --- agent-mode fakes: querier / tx / dedicated connection -------------------

// dbProbe records everything the fakes executed.
type dbProbe struct {
	mu        sync.Mutex
	execs     []string // via pooled querier or tx
	txExecs   []string // via task tx only
	committed bool
	rolled    bool
	closed    bool
}

func (p *dbProbe) log(dst *[]string, sql string) {
	p.mu.Lock()
	*dst = append(*dst, sql)
	p.mu.Unlock()
}

type fakeRS struct {
	cols []string
	rows [][]any
	done bool
}

func (r *fakeRS) Columns() []dbdriver.ColumnMeta {
	out := make([]dbdriver.ColumnMeta, len(r.cols))
	for i, c := range r.cols {
		out[i] = dbdriver.ColumnMeta{Name: c}
	}
	return out
}
func (r *fakeRS) Next(batch int) ([][]any, bool, error) {
	if r.done {
		return nil, true, nil
	}
	r.done = true
	return r.rows, true, nil
}
func (r *fakeRS) Close() error { return nil }

type fakeQuerier struct {
	probe *dbProbe
	dst   *[]string
}

func (q fakeQuerier) Exec(ctx context.Context, sql string, args ...any) (dbdriver.ExecResult, error) {
	q.probe.log(q.dst, sql)
	return dbdriver.ExecResult{RowsAffected: 3}, nil
}
func (q fakeQuerier) Query(ctx context.Context, sql string, args ...any) (dbdriver.ResultSet, error) {
	q.probe.log(q.dst, sql)
	return &fakeRS{cols: []string{"id", "name"}, rows: [][]any{{1, "a"}, {2, "b"}}}, nil
}
func (q fakeQuerier) Explain(ctx context.Context, sql string) (dbdriver.ResultSet, error) {
	return &fakeRS{cols: []string{"plan"}, rows: [][]any{{"scan"}}}, nil
}

type fakeTx struct {
	fakeQuerier
	probe *dbProbe
}

func (t fakeTx) Commit() error {
	t.probe.mu.Lock()
	defer t.probe.mu.Unlock()
	t.probe.committed = true
	return nil
}
func (t fakeTx) Rollback() error {
	t.probe.mu.Lock()
	defer t.probe.mu.Unlock()
	t.probe.rolled = true
	return nil
}

// dedicatedConn is what Engine.dedicated returns for the task tx.
type dedicatedConn struct {
	dbdriver.Connection
	probe *dbProbe
}

func (c *dedicatedConn) Begin(ctx context.Context, opts *dbdriver.TxOptions) (dbdriver.Tx, error) {
	return fakeTx{fakeQuerier: fakeQuerier{probe: c.probe, dst: &c.probe.txExecs}, probe: c.probe}, nil
}
func (c *dedicatedConn) Close() error {
	c.probe.mu.Lock()
	defer c.probe.mu.Unlock()
	c.probe.closed = true
	return nil
}

// agentConn is the pooled connection fake for agent-mode tests.
type agentConn struct {
	dbdriver.Connection
	probe *dbProbe
}

func (c agentConn) Metadata() dbdriver.Metadata { return fakeMeta{} }
func (c agentConn) Querier() dbdriver.Querier {
	return fakeQuerier{probe: c.probe, dst: &c.probe.execs}
}

type agentDriver struct{ fakeDriver }

func (agentDriver) Capabilities() dbdriver.Capabilities {
	return dbdriver.Capabilities{Transactions: true}
}

// decision scripts the auto-responder for approval / plan events.
type decision struct {
	approve bool
	scope   string
	reason  string
}

// newAgentEngine builds an engine + store with a connection (environment env)
// and an agent-mode session granted the verbs in grants. Approval and plan
// events are auto-answered from the decisions queue, in order.
func newAgentEngine(t *testing.T, p llm.Provider, env string, grants []string, decisions []decision) (*Engine, *storage.Store, string, *dbProbe, *eventLog) {
	t.Helper()
	store, err := storage.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })

	conn, err := store.SaveConnection(context.Background(), storage.ConnectionProfile{
		Name: "c", Driver: "mysql", Environment: env,
	})
	if err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateAgentSession(context.Background(), storage.AgentSession{
		ConnID: conn.ID, Mode: "agent", ProviderID: "p1", Model: "m1", Grants: grants,
	})
	if err != nil {
		t.Fatal(err)
	}

	probe := &dbProbe{}
	log := &eventLog{}
	e := &Engine{
		store:   store,
		resolve: func(ctx context.Context, id string) (llm.Provider, error) { return p, nil },
		connect: func(ctx context.Context, id string) (dbdriver.Connection, dbdriver.Driver, error) {
			return agentConn{probe: probe}, agentDriver{}, nil
		},
		dedicated: func(ctx context.Context, id string) (dbdriver.Connection, error) {
			return &dedicatedConn{probe: probe}, nil
		},
		broker:        newApprovalBroker(),
		txm:           newTxManager(),
		maxIterations: 25,
	}
	// Auto-responder: answer approval/plan events from the queue.
	var dmu sync.Mutex
	queue := append([]decision(nil), decisions...)
	e.emit = func(name string, data any) {
		log.emit(name, data)
		if name != "agent:approval" && name != "agent:plan" {
			return
		}
		m := data.(map[string]any)
		id, _ := m["approvalID"].(string)
		if id == "" {
			id, _ = m["planID"].(string)
		}
		dmu.Lock()
		if len(queue) == 0 {
			dmu.Unlock()
			t.Errorf("unexpected %s event, empty decision queue", name)
			_ = e.Reject(id, "unexpected prompt")
			return
		}
		d := queue[0]
		queue = queue[1:]
		dmu.Unlock()
		go func() {
			if d.approve {
				_ = e.Approve(id, d.scope)
			} else {
				_ = e.Reject(id, d.reason)
			}
		}()
	}
	return e, store, sess.ID, probe, log
}

func toolRound(name, args string) []llm.Event {
	return []llm.Event{
		llm.ToolCallStart{ID: "t", Name: name},
		llm.ToolCallDelta{ID: "t", ArgsFragment: args},
		llm.Stop{Reason: llm.StopToolUse},
	}
}

func endRound(text string) []llm.Event {
	return []llm.Event{llm.TextDelta{Text: text}, llm.Stop{Reason: llm.StopEndTurn}}
}

func lastToolResult(t *testing.T, store *storage.Store, sessID string) storedResult {
	t.Helper()
	msgs, _ := store.ListAgentMessages(context.Background(), sessID)
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "tool" {
			var c msgContent
			if err := jsonUnmarshal(msgs[i].Content, &c); err != nil || c.Result == nil {
				t.Fatalf("bad tool message: %v %s", err, msgs[i].Content)
			}
			return *c.Result
		}
	}
	t.Fatal("no tool message found")
	return storedResult{}
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }

// --- golden flows -------------------------------------------------------------

func TestRunSQLReadNoApproval(t *testing.T) {
	p := llmtest.New("fake",
		toolRound("run_sql", `{"db":"shop","sql":"SELECT id, name FROM users"}`),
		endRound("两行数据"),
	)
	e, store, sessID, probe, log := newAgentEngine(t, p, "dev", []string{"select"}, nil)
	if err := e.Send(context.Background(), sessID, "查用户", nil); err != nil {
		t.Fatal(err)
	}
	if len(probe.execs) != 1 || !strings.Contains(probe.execs[0], "SELECT") {
		t.Fatalf("execs = %v", probe.execs)
	}
	if log.count("agent:approval") != 0 {
		t.Fatal("reads must not require approval")
	}
	if log.count("agent:result") != 1 {
		t.Fatal("user-path result event missing")
	}
	// The result carries its tool-call ID so the panel can dock the table under
	// the matching run_sql card ("t" is the call ID toolRound emits).
	if got := log.first("agent:result")["callId"]; got != "t" {
		t.Fatalf("agent:result callId = %v, want \"t\"", got)
	}
	r := lastToolResult(t, store, sessID)
	if r.IsError || !strings.Contains(r.Content, `"id"`) {
		t.Fatalf("tool result = %+v", r)
	}
	if r.Table == nil || len(r.Table.Columns) != 2 || r.Table.Columns[0] != "id" ||
		len(r.Table.Rows) != 2 || r.Table.Truncated {
		t.Fatalf("persisted table = %+v", r.Table)
	}
	audits, _ := store.ListAgentAudit(context.Background(), storage.AgentAuditFilter{SessionID: sessID})
	if len(audits) != 1 || audits[0].Status != "ok" || audits[0].Class != "read" {
		t.Fatalf("audit = %+v", audits)
	}
}

func TestWriteWithoutPlanRejected(t *testing.T) {
	p := llmtest.New("fake",
		toolRound("run_sql", `{"db":"shop","sql":"INSERT INTO t (a) VALUES (1)"}`),
		endRound("ok"),
	)
	e, store, sessID, probe, _ := newAgentEngine(t, p, "dev", []string{"select", "insert"}, nil)
	if err := e.Send(context.Background(), sessID, "插入", nil); err != nil {
		t.Fatal(err)
	}
	r := lastToolResult(t, store, sessID)
	if !r.IsError || !strings.Contains(r.Content, slugPlanRequired) {
		t.Fatalf("want plan-required error, got %+v", r)
	}
	if len(probe.execs)+len(probe.txExecs) != 0 {
		t.Fatal("nothing must execute without a plan")
	}
}

func TestProdHardReadonly(t *testing.T) {
	p := llmtest.New("fake",
		toolRound("run_sql", `{"db":"shop","sql":"DELETE FROM t WHERE id=1"}`),
		endRound("ok"),
	)
	// All grants on — prod must still refuse.
	e, store, sessID, probe, _ := newAgentEngine(t, p, "prod", []string{"select", "insert", "update", "delete", "ddl"}, nil)
	if err := e.Send(context.Background(), sessID, "删一行", nil); err != nil {
		t.Fatal(err)
	}
	r := lastToolResult(t, store, sessID)
	if !r.IsError || !strings.Contains(r.Content, slugEnvReadonly) {
		t.Fatalf("want env-readonly, got %+v", r)
	}
	if len(probe.execs)+len(probe.txExecs) != 0 {
		t.Fatal("prod write must never execute")
	}
	audits, _ := store.ListAgentAudit(context.Background(), storage.AgentAuditFilter{SessionID: sessID})
	if len(audits) != 1 || audits[0].Status != "rejected" {
		t.Fatalf("rejected statement must be audited: %+v", audits)
	}
}

func TestRecordedPlanExecuteCommit(t *testing.T) {
	p := llmtest.New("fake",
		toolRound("submit_plan", `{"goal":"插入一行","statements":["INSERT INTO t (a) VALUES (1)"],"impact":"1 行"}`),
		toolRound("run_sql", `{"db":"shop","sql":"INSERT INTO t (a) VALUES (1)"}`),
		endRound("已执行，等待提交"),
	)
	e, store, sessID, probe, log := newAgentEngine(t, p, "dev", []string{"select", "insert"},
		nil)
	if err := e.Send(context.Background(), sessID, "插入一行", nil); err != nil {
		t.Fatal(err)
	}
	if log.count("agent:plan") != 0 || log.count("agent:approval") != 0 {
		t.Fatalf("plan/approval events: %v", log.names())
	}
	if len(probe.txExecs) != 1 {
		t.Fatalf("txExecs = %v", probe.txExecs)
	}
	if log.count("agent:tx-pending") != 1 {
		t.Fatal("tx-pending must be announced at turn end")
	}
	// No audit before the commit decision.
	audits, _ := store.ListAgentAudit(context.Background(), storage.AgentAuditFilter{SessionID: sessID})
	if len(audits) != 0 {
		t.Fatalf("tx audit must be buffered until commit, got %+v", audits)
	}
	// New turns are blocked while the tx is pending.
	if err := e.Send(context.Background(), sessID, "再来", nil); err == nil || !strings.Contains(err.Error(), slugTxPending) {
		t.Fatalf("want tx-pending block, got %v", err)
	}
	if err := e.CommitTx(context.Background(), sessID); err != nil {
		t.Fatal(err)
	}
	if !probe.committed || !probe.closed {
		t.Fatalf("commit=%v closed=%v", probe.committed, probe.closed)
	}
	audits, _ = store.ListAgentAudit(context.Background(), storage.AgentAuditFilter{SessionID: sessID})
	if len(audits) != 1 || audits[0].Status != "ok" || audits[0].Class != "insert" || audits[0].Approval != "auto" {
		t.Fatalf("audit after commit = %+v", audits)
	}
}

// nsDialect simulates MySQL-style drivers: a USE-style session-default
// statement exists (fakeDialect returns none).
type nsDialect struct{ fakeDialect }

func (nsDialect) DefaultNamespaceSQL(name string) string { return "USE `" + name + "`" }

type nsDriver struct{ agentDriver }

func (nsDriver) Dialect() dbdriver.Dialect { return nsDialect{} }

// TestRunSQLDefaultsToSessionDB: run_sql without a db falls back to the
// session's current database, and the task tx pins it with the dialect's
// USE-equivalent before the first statement — no "no database selected".
func TestRunSQLDefaultsToSessionDB(t *testing.T) {
	p := llmtest.New("fake",
		toolRound("submit_plan", `{"goal":"g","statements":["INSERT INTO t (a) VALUES (1)"],"impact":"1"}`),
		toolRound("run_sql", `{"sql":"INSERT INTO t (a) VALUES (1)"}`),
		endRound("done"),
	)
	e, store, sessID, probe, _ := newAgentEngine(t, p, "dev", []string{"select", "insert"},
		nil)
	e.connect = func(ctx context.Context, id string) (dbdriver.Connection, dbdriver.Driver, error) {
		return agentConn{probe: probe}, nsDriver{}, nil
	}
	base, err := store.GetAgentSession(context.Background(), sessID)
	if err != nil {
		t.Fatal(err)
	}
	sess, err := store.CreateAgentSession(context.Background(), storage.AgentSession{
		ConnID: base.ConnID, Mode: "agent", ProviderID: "p1", Model: "m1",
		Grants: []string{"select", "insert"}, CurrentDB: "shop",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Send(context.Background(), sess.ID, "插入一行", nil); err != nil {
		t.Fatal(err)
	}
	if len(probe.txExecs) != 2 || probe.txExecs[0] != "USE `shop`" || probe.txExecs[1] != "INSERT INTO t (a) VALUES (1)" {
		t.Fatalf("txExecs = %v", probe.txExecs)
	}
	if err := e.RollbackTx(context.Background(), sess.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRejectionFedBackToModel(t *testing.T) {
	p := llmtest.New("fake",
		toolRound("submit_plan", `{"goal":"g","statements":["DELETE FROM t"]}`),
		toolRound("run_sql", `{"sql":"DELETE FROM t"}`),
		endRound("好的，不执行"),
	)
	e, store, sessID, _, _ := newAgentEngine(t, p, "dev", []string{"select", "delete"},
		[]decision{{approve: false, reason: "太危险"}})
	if err := e.Send(context.Background(), sessID, "清空表", nil); err != nil {
		t.Fatal(err)
	}
	r := lastToolResult(t, store, sessID)
	if !r.IsError || !strings.Contains(r.Content, "太危险") {
		t.Fatalf("rejection reason must reach the model, got %+v", r)
	}
}

func TestSessionGrantCoversFirstAndRepeatedWrites(t *testing.T) {
	p := llmtest.New("fake",
		toolRound("submit_plan", `{"goal":"两次插入","statements":["INSERT ...","INSERT ..."]}`),
		toolRound("run_sql", `{"db":"d","sql":"INSERT INTO t (a) VALUES (1)"}`),
		toolRound("run_sql", `{"db":"d","sql":"INSERT INTO t (a) VALUES (2)"}`),
		endRound("done"),
	)
	e, _, sessID, probe, log := newAgentEngine(t, p, "", []string{"select", "insert"},
		nil)
	if err := e.Send(context.Background(), sessID, "插两行", nil); err != nil {
		t.Fatal(err)
	}
	if got := log.count("agent:approval"); got != 0 {
		t.Fatalf("want no statement approval events, got %d", got)
	}
	if len(probe.txExecs) != 2 {
		t.Fatalf("txExecs = %v", probe.txExecs)
	}
	_ = e.RollbackTx(context.Background(), sessID)
}

func TestHistoryTableSanitizes(t *testing.T) {
	long := strings.Repeat("x", historyCellChars+10)
	rows := [][]any{{long, []byte("raw"), int64(7)}}
	kept, omitted := historyTable(rows)
	if omitted || len(kept) != 1 {
		t.Fatalf("kept = %+v omitted=%v", kept, omitted)
	}
	if s, _ := kept[0][0].(string); !strings.HasSuffix(s, "…") || len(s) != historyCellChars+len("…") {
		t.Fatalf("long cell = %q", kept[0][0])
	}
	if kept[0][1] != "bytes(3)" {
		t.Fatalf("bytes cell = %v", kept[0][1])
	}
	if kept[0][2] != int64(7) {
		t.Fatalf("int cell = %v", kept[0][2])
	}

	many := make([][]any, historyTableRows+5)
	for i := range many {
		many[i] = []any{i}
	}
	kept, omitted = historyTable(many)
	if !omitted || len(kept) != historyTableRows {
		t.Fatalf("rows kept = %d omitted=%v", len(kept), omitted)
	}
}

func TestSessionGrantDoesNotApproveUnboundedWrites(t *testing.T) {
	p := llmtest.New("fake",
		toolRound("submit_plan", `{"goal":"cleanup","statements":["DELETE FROM t"]}`),
		toolRound("run_sql", `{"sql":"DELETE FROM t"}`),
		toolRound("run_sql", `{"sql":"DELETE FROM t"}`), endRound("done"))
	e, _, sid, probe, log := newAgentEngine(t, p, "dev", []string{"select", "delete"}, []decision{{approve: true, scope: scopeTaskVerb}, {approve: false, reason: "stop"}})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.Send(ctx, sid, "cleanup", nil); err != nil {
		t.Fatal(err)
	}
	if log.count("agent:approval") != 2 || len(probe.txExecs) != 1 {
		t.Fatalf("events %v, statements %v", log.names(), probe.txExecs)
	}
	_ = e.RollbackTx(ctx, sid)
}

func TestSessionGrantRevokedBetweenTurns(t *testing.T) {
	plan := toolRound("submit_plan", `{"goal":"insert","statements":["INSERT INTO t VALUES (1)"]}`)
	write := toolRound("run_sql", `{"sql":"INSERT INTO t VALUES (1)"}`)
	p := llmtest.New("fake", plan, write, endRound("done"), plan, write, endRound("stopped"))
	e, store, id, probe, log := newAgentEngine(t, p, "dev", []string{"select", "insert"}, nil)
	ctx := context.Background()
	if err := e.Send(ctx, id, "first", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.CommitTx(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateAgentSessionMeta(ctx, id, storage.AgentSessionMeta{Mode: "agent", ProviderID: "p1", Model: "m1", Grants: []string{"select"}}); err != nil {
		t.Fatal(err)
	}
	if err := e.Send(ctx, id, "second", nil); err != nil {
		t.Fatal(err)
	}
	result := lastToolResult(t, store, id)
	if !result.IsError || !strings.Contains(result.Content, slugNotGranted) || len(probe.txExecs) != 1 || log.count("agent:approval") != 0 {
		t.Fatalf("revoked grant: result=%+v executed=%v events=%v", result, probe.txExecs, log.names())
	}
}

func TestUpdateDeleteApprovalByWhereAndGrant(t *testing.T) {
	for _, tc := range []struct{ verb, sql string }{
		{"update", "UPDATE t SET a=1"}, {"delete", "DELETE FROM t"},
	} {
		for _, checked := range []bool{false, true} {
			label := "unchecked"
			grants := []string{"select"}
			if checked {
				label = "checked"
				grants = append(grants, tc.verb)
			}
			t.Run(tc.verb+"/"+label, func(t *testing.T) {
				filtered := tc.sql + " WHERE id=7"
				next := tc.sql + " WHERE id=8"
				p := llmtest.New("fake",
					toolRound("submit_plan", `{"goal":"change","statements":["`+tc.sql+`","`+filtered+`","`+next+`"]}`),
					toolRound("run_sql", `{"sql":"`+tc.sql+`"}`),
					toolRound("run_sql", `{"sql":"`+filtered+`"}`),
					toolRound("run_sql", `{"sql":"`+next+`"}`), endRound("done"))
				once := decision{approve: true, scope: scopeOnce}
				decisions := []decision{once} // unbounded statement
				if !checked {
					// Approve the first filtered write, then reject the second.
					decisions = append(decisions, once, decision{reason: "stop here"})
				}
				e, store, id, probe, log := newAgentEngine(t, p, "dev", grants, decisions)
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if err := e.Send(ctx, id, "change", nil); err != nil {
					t.Fatal(err)
				}
				defer e.RollbackTx(ctx, id)
				card := log.first("agent:approval")
				if card["sql"] != tc.sql || card["warning"] != warnNoWhere || card["autoOffered"] != false {
					t.Fatalf("unexpected approval: %v events=%v", card, log.names())
				}
				result := lastToolResult(t, store, id)
				if checked {
					if result.IsError || log.count("agent:approval") != 1 || len(probe.txExecs) != 3 || probe.txExecs[1] != filtered || probe.txExecs[2] != next {
						t.Fatalf("granted: %+v, executed %v", result, probe.txExecs)
					}
				} else if !result.IsError || !strings.Contains(result.Content, "stop here") || log.count("agent:approval") != 3 || len(probe.txExecs) != 2 || probe.txExecs[0] != tc.sql || probe.txExecs[1] != filtered {
					t.Fatalf("ungranted: %+v, executed %v", result, probe.txExecs)
				}
			})
		}
	}
}

func TestCRUDPlanOnlyPromptsForUncheckedDelete(t *testing.T) {
	p := llmtest.New("fake",
		toolRound("submit_plan", `{"goal":"CRUD","statements":["SELECT id FROM t","INSERT INTO t VALUES (7)","UPDATE t SET a=1 WHERE id=7","DELETE FROM t WHERE id=7"]}`),
		toolRound("run_sql", `{"sql":"SELECT id FROM t"}`),
		toolRound("run_sql", `{"sql":"INSERT INTO t VALUES (7)"}`),
		toolRound("run_sql", `{"sql":"UPDATE t SET a=1 WHERE id=7"}`),
		toolRound("run_sql", `{"sql":"DELETE FROM t WHERE id=7"}`),
		endRound("done"), endRound("follow-up answer"))
	e, store, id, probe, log := newAgentEngine(t, p, "dev", []string{"select", "insert", "update"}, []decision{{approve: true, scope: scopeOnce}})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := e.Send(ctx, id, "CRUD", nil); err != nil {
		t.Fatal(err)
	}

	if log.count("agent:plan") != 0 || log.count("agent:approval") != 1 || log.first("agent:approval")["sql"] != "DELETE FROM t WHERE id=7" {
		t.Fatalf("unexpected confirmations: %v, %v", log.names(), log.first("agent:approval"))
	}
	if len(probe.txExecs) != 3 || log.count("agent:result") != 1 || log.count("agent:tx-pending") != 1 {
		t.Fatalf("CRUD execution: %v, events %v", probe.txExecs, log.names())
	}

	pending := e.PendingTx(id)
	if len(pending) != 3 || pending[2].SQL != "DELETE FROM t WHERE id=7" || pending[2].Rows != 3 {
		t.Fatalf("pending=%+v", pending)
	}
	if err := e.CommitTx(ctx, id); err != nil {
		t.Fatal(err)
	}
	if e.PendingTx(id) != nil {
		t.Fatal("finished transaction still pending")
	}
	if err := e.Send(ctx, id, "follow-up", nil); err != nil {
		t.Fatal(err)
	}
	msgs, err := store.ListAgentMessages(ctx, id)
	if err != nil || len(msgs) < 2 || msgs[len(msgs)-2].Role != "user" || !strings.Contains(msgs[len(msgs)-2].Content, "follow-up") {
		t.Fatalf("follow-up not persisted: %v %v", err, msgs)
	}
}

func TestCRUDPlanCannotAuthorizeDDL(t *testing.T) {
	for _, tc := range []struct {
		name, plan     string
		grant, confirm bool
	}{
		{"changed after submission", "UPDATE t SET a=1 WHERE id=7", true, false},
		{"ungranted schema change", "DROP TABLE t", false, false},
		{"mixed script", "SELECT 1; DROP TABLE t", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := llmtest.New("fake", toolRound("submit_plan", `{"goal":"change","statements":["`+tc.plan+`"]}`),
				toolRound("run_sql", `{"sql":"DROP TABLE t"}`), endRound("done"))
			grants := []string{"select", "update"}
			if tc.grant {
				grants = append(grants, "ddl")
			}
			var decisions []decision
			if tc.confirm {
				decisions = []decision{{approve: true, scope: scopeOnce}}
			}
			e, _, id, probe, log := newAgentEngine(t, p, "dev", grants, decisions)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := e.Send(ctx, id, "change", nil); err != nil {
				t.Fatal(err)
			}
			if log.count("agent:plan") != len(decisions) || len(probe.execs) != len(decisions) {
				t.Fatalf("statements %v, events %v", probe.execs, log.names())
			}
		})
	}
}
