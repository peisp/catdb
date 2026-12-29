package datatools

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func TestFilteredTablePicker(t *testing.T) {
	st := &DataToolState{
		TablePick: ui.NewSignal(true), Tables: ui.NewSignal(""), tableSearch: ui.NewSignal(""),
		tableLoading: ui.NewSignal(false), tableErr: ui.NewSignal(""),
		TableOpts:   ui.NewSignalFunc([]string{"users", "user_logs", "orders"}, core.EqualSlices[string]),
		TableChecks: map[string]*ui.Signal[bool]{"users": ui.NewSignal(false), "user_logs": ui.NewSignal(false), "orders": ui.NewSignal(true)},
	}
	tt := ui.NewTester(st.tableDialog, 800, 600)
	tt.Frame()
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
	if err := tt.Click(locales.CommonApply()); err != nil {
		t.Fatal(err)
	}
	if st.Tables.Peek() != "user_logs, orders" {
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
	if st.Tables.Peek() != "users" || st.sourceSchema != "custom" {
		t.Fatal("target change cleared source prefill")
	}
	st.Tables.Set("")
	st.RunTransfer()
	if got := st.Status.Peek(); got != locales.ToolsNeedTables() {
		t.Fatalf("empty table selection: %q", got)
	}
	st.Tables.Set("users")
	st.Source.DB.Set("other")
	tt.Frame()
	if st.Tables.Peek() != "" || st.sourceSchema != "" {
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
	}
	st.Target.DB.Set("another")
	tt.Frame()
	if len(st.Diffs.Peek()) != 0 {
		t.Fatal("target change retained comparison")
	}
}
