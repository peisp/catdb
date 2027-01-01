package nativeapp

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/agent"
	"catdb/locales"
)

// The previous fixed-height approval scroll view took over the transcript
// on a small drawer and placed the final action beyond the right edge.
func TestAgentCompactApprovalLayout(t *testing.T) {
	for _, locale := range []string{"en", "zh-CN"} {
		t.Run(locale, func(t *testing.T) {
			_, fa, w, tt := agentTestWindow(t)
			tt.SetLocale(locale)
			defer tt.SetLocale("")
			tt.Resize(300, 462)
			w.Mode.Set(1)
			w.Running.Set(true)

			w.Cards.Set([]agent.AgentCard{
				{Id: "past", Kind: "approval", Sql: "SELECT 1", Status: "approved"},
				{Id: "pending", Kind: "approval", Sql: "UPDATE orders SET status = 'closed'\n" + strings.Repeat("AND created_at < '2024-01-01'\n", 16), Class: "write_dml", Verb: "update", Warning: "no-where-clause"},
			})
			tt.Frame()
			composer, ok := tt.Find(locales.AgentMessageInput())
			if !ok || composer.Y+composer.H > 462 {
				t.Fatalf("composer outside drawer: %+v, found=%v", composer, ok)
			}
			for _, label := range []string{locales.AgentReject(), locales.AgentApproveOnce()} {
				box, found := tt.Find(label)
				if !found || box.X < 0 || box.X+box.W > 300 || box.Y < 79 || box.Y+box.H > composer.Y {
					t.Fatalf("approval action %q clipped: %+v; composer=%+v", label, box, composer)
				}
			}
			if err := tt.Click(locales.AgentDetails()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			tt.Scroll(ui.Point{X: 150, Y: 160}, 0, -400)
			tt.Frame()
			scrolled, ok := tt.Find(locales.AgentMessageInput())
			if !ok || scrolled != composer {
				t.Fatalf("scroll moved composer: before=%+v after=%+v", composer, scrolled)
			}
			if err := tt.Click(locales.AgentJumpLatest()); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Second)
			if _, found := tt.Find(locales.AgentJumpLatest()); found {
				t.Fatal("jump did not reach end")
			}
			if err := tt.Click(locales.AgentApproveOnce()); err != nil {
				t.Fatalf("approval unreachable after returning to end: %v", err)
			}
			if len(fa.approved) != 1 || fa.approved[0] != "pending:once" {
				t.Fatalf("approved=%v", fa.approved)
			}
		})
	}
}

func TestAgentCompactTransactionLayout(t *testing.T) {
	_, _, w, tt := agentTestWindow(t)
	tt.Resize(300, 462)
	w.Mode.Set(1)
	w.TxStmts.Set([]agent.AgentTxStmt{{SQL: "UPDATE t SET x = 1", Rows: 3}})
	tt.Frame()
	if err := tt.Click(locales.AgentTxDetails()); err != nil {
		t.Fatal(err)
	}
	var statements []agent.AgentTxStmt
	for i := 0; i < 10; i++ {
		statements = append(statements, agent.AgentTxStmt{SQL: fmt.Sprintf("UPDATE t SET x = %d", i), Rows: 2})
	}
	w.TxStmts.Set(statements)
	tt.Frame()
	composer, ok := tt.Find(locales.AgentMessageInput())
	if !ok || composer.Y+composer.H > 462 {
		t.Fatalf("composer clipped: %+v", composer)
	}
	for _, label := range []string{locales.AgentRollback(), locales.AgentCommit()} {
		box, found := tt.Find(label)
		if !found || box.X < 0 || box.X+box.W > 300 || box.Y < 79 || box.Y+box.H > composer.Y {
			t.Fatalf("transaction action %q clipped: %+v", label, box)
		}
	}
	tt.Scroll(ui.Point{X: 150, Y: 160}, 0, -2000)
	if !tt.HasText(locales.AgentTxPending("10", "20")) {
		t.Fatal("transaction row count did not refresh")
	}
}

func TestAgentApprovalDisclosure(t *testing.T) {
	_, fa, w, tt := agentTestWindow(t)
	tt.Resize(300, 462)
	w.Mode.Set(1)
	w.Cards.Set([]agent.AgentCard{{Id: "q", Kind: "approval", Sql: "DELETE FROM orders\n" + strings.Repeat("-- review\n", 40), Class: "write_dml", Verb: "delete", Warning: "no-where-clause"}})
	tt.Frame()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if tt.HasText("write_dml") || !tt.HasText(locales.AgentWarnNoWhere()) {
		t.Fatal("expected compact SQL and visible warning")
	}
	click(locales.AgentDetails())
	if !tt.HasText("write_dml") {
		t.Fatal("missing SQL details")
	}
	click(locales.AgentDetails())
	if tt.HasText("write_dml") || len(fa.approved)+len(fa.rejected) != 0 {
		t.Fatal("toggling details changed the decision")
	}
	click(locales.AgentAddReason())
	tt.Type("check filters")
	click(locales.AgentReject())
	if len(fa.rejected) != 1 || !tt.HasText(locales.AgentRejectedReason("check filters")) || tt.HasText(locales.AgentApproval()) {
		t.Fatalf("unexpected rejected state %q", tt.Texts())
	}
}
