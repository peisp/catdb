package datatools

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/core/datasync"
	"catdb/internal/nativeapp/core"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func TestFilteredTablePicker(t *testing.T) {
	st := &DataToolState{
		Source: newEndpoint("1", "db"), allTables: ui.NewSignal(false), Tables: ui.NewSignalFunc([]string{"orders"}, slices.Equal[[]string]), tableSearch: ui.NewSignal(""),
		tableLoading: ui.NewSignal(false), tableErr: ui.NewSignal(""),
		TableOpts:   ui.NewSignalFunc([]string{"users", "user_logs", "orders"}, core.EqualSlices[string]),
		TableChecks: map[string]*ui.Signal[bool]{"users": ui.NewSignal(false), "user_logs": ui.NewSignal(false), "orders": ui.NewSignal(true)},
	}
	tt := ui.NewTester(func() { st.tableGrid(ui.NewSignal(ToolTransfer)) }, 800, 600)
	tt.Frame()
	if err := tt.Click(locales.ToolsSearchTables()); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.AccessByRole(ui.RoleColumnHeader, ""); ok {
		t.Fatal("table picker has a column header")
	}
	tt.Type("user")
	tt.Frame()
	if err := tt.Click(locales.ObjectTreeSelectMatches()); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.ToolsSelectedOf("3", "3")) {
		t.Fatalf("missing selection count: %v", tt.Texts())
	}
	if err := tt.Click(locales.ObjectTreeClearMatches()); err != nil {
		t.Fatal(err)
	}
	if !st.TableChecks["orders"].Peek() || st.TableChecks["users"].Peek() {
		t.Fatal("filtered actions must leave hidden choices unchanged")
	}
	if err := tt.Click("user_logs"); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(st.Tables.Peek(), []string{"user_logs", "orders"}) {
		t.Fatalf("selected %q", st.Tables.Peek())
	}
}

func TestSourcePrefillAndReactiveSelection(t *testing.T) {
	a := &core.App{M: core.NewModel()}
	a.M.Conns.Set([]storage.ConnectionProfile{{ID: "1"}, {ID: "2"}})
	st := NewDataToolState(a, &core.DataToolRequest{Mode: ToolTransfer, SourceConnID: "1", SourceDB: "db", SourceSchema: "custom", Table: "users"})
	tt := ui.NewTester(func() { st.view(ui.Box()) }, 980, 760)
	tt.Frame()
	st.Target.ConnID.Set("2")
	tt.Frame()
	st.Target.DB.Set("dest")
	tt.Frame()
	if !slices.Equal(st.Tables.Peek(), []string{"users"}) || st.sourceSchema != "custom" {
		t.Fatal("target change cleared source prefill")
	}
	st.Tables.Set(nil)
	st.RunTransfer()
	if got := st.Status.Peek(); got != locales.ToolsNeedTables() {
		t.Fatalf("empty table selection: %q", got)
	}
	st.Tables.Set([]string{"users"})
	st.Source.DB.Set("other")
	tt.Frame()
	if len(st.Tables.Peek()) != 0 || st.sourceSchema != "" {
		t.Fatal("source change retained table or schema")
	}
	for _, mode := range []int{ToolStructureSync, ToolDataSync} {
		label := locales.ToolsStructSync()
		if mode == ToolDataSync {
			label = locales.ToolsDataSync()
		}
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if mode == ToolStructureSync {
			st.SetObjects([]services.SchemaObjectDiff{{Name: "t", Statements: []string{"DDL"}}})
		} else {
			st.SetDiffs([]services.DataTableDiff{{Table: "t", Inserts: 1}})
		}
		tt.Frame()
		if !tt.HasText(locales.ToolsSelectedOf("1", "1")) {
			t.Fatal("missing initial count")
		}
		if err := tt.Click(locales.ObjectTreeSelectNone()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText(locales.ToolsSelectedOf("0", "1")) {
			t.Fatal("selection count did not update")
		}
		if err := tt.Click(locales.ToolsBackToTables()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if _, ok := tt.AccessByRole(ui.RoleButton, locales.ToolsCompare()); !ok {
			t.Fatal("missing compare action after returning to tables")
		}
	}
	st.Target.DB.Set("another")
	tt.Frame()
	if len(st.Diffs.Peek()) != 0 {
		t.Fatal("target change retained comparison")
	}
}

func TestSyncReviewBeforeApply(t *testing.T) {
	a := &core.App{M: core.NewModel()}
	a.M.Conns.Set([]storage.ConnectionProfile{{ID: "1", Name: "Dev"}})
	st := NewDataToolState(a, &core.DataToolRequest{Mode: ToolStructureSync, SourceConnID: "1", SourceDB: "src"})
	tt := ui.NewTester(func() { st.view(ui.Box()) }, 800, 720)
	tt.Frame()
	st.Target.DB.Set("dst")
	tt.Frame()
	st.SetObjects([]services.SchemaObjectDiff{
		{Name: "orders", Statements: []string{"ALTER TABLE orders ADD amount INT"}},
		{Name: "old", Destructive: true, Statements: []string{"DROP TABLE old"}},
	})
	tt.Frame()
	if strings.Contains(st.SelectedPreview(), "DROP") {
		t.Fatal("preview contains an excluded statement")
	}
	st.Destructive.Set(true)
	st.selectObjects(true)
	tt.Frame()
	if !strings.Contains(st.SelectedPreview(), "DROP") {
		t.Fatal("preview omitted selected statement")
	}
	if err := tt.Click(locales.ToolsApply()); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(locales.ToolsConfirmDestructive("Dev / dst")) {
		t.Fatal("missing confirmation for target")
	}
	if err := tt.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click(locales.ToolsDataSync()); err != nil {
		t.Fatal(err)
	}
	st.SetDiffs([]services.DataTableDiff{
		{Table: "orders", Deletes: 3, Samples: []datasync.DiffSample{{Kind: "delete", Key: []any{42}}}},
		{Table: "same"}, {Table: "skipped", Skipped: "no-primary-key"},
	})
	tt.Frame()
	st.selectDiffs(true)
	if n, _ := st.CheckedCount(ToolDataSync); n != 0 {
		t.Fatalf("selected %d ineligible tables", n)
	}
	st.allowDelete.Set(true)
	st.selectDiffs(true)
	if msg := st.confirmApply(ToolDataSync); msg != locales.ToolsConfirmDeletes("3", "Dev / dst") {
		t.Fatalf("confirmation %q", msg)
	}
	if err := tt.Click("orders · " + locales.ToolsSamples()); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("DELETE  [42]") {
		t.Fatalf("sample missing: %v", tt.Texts())
	}
}

func TestBatchControlsFitCompactWindow(t *testing.T) {
	for _, mode := range []int{ToolTransfer, ToolDataSync} {
		a := &core.App{M: core.NewModel()}
		a.M.Conns.Set([]storage.ConnectionProfile{{ID: "1", Name: "Dev"}})
		st := NewDataToolState(a, &core.DataToolRequest{Mode: mode, SourceConnID: "1", SourceDB: "src"})
		st.Target.DB.Set("dst")
		st.batchSize.Set(10000)
		tt := ui.NewTester(func() { st.view(ui.Box()) }, 480, 480)
		tt.Frame()
		var input ui.Rect
		for _, a := range tt.AccessAll() {
			if a.Value == "10000" {
				input = a.Bounds
			}
		}
		if input.W < 60 || input.X < 0 {
			t.Fatalf("batch input = %+v; controls: %v", input, tt.Texts())
		}
		step, ok := tt.Find("+")
		if !ok || step.X < input.X+input.W-1 || step.X+step.W > 480 {
			t.Fatalf("step button = %+v, input = %+v", step, input)
		}
		action := locales.ToolsStart()
		if mode == ToolDataSync {
			action = locales.ToolsCompare()
		}
		footer, ok := tt.Find(action)
		if !ok || footer.Y+footer.H > 480 || footer.H == 0 {
			t.Fatalf("footer = %+v", footer)
		}
	}
}
