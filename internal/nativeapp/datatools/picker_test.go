package datatools

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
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
