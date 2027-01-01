package nativeapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/query"
	"catdb/internal/storage"
	"catdb/locales"
)

func TestSwitchConnectionFromKeyboard(t *testing.T) {
	a := newTestApp(t, &fakeConnections{
		conns:  []storage.ConnectionProfile{testConn("1", "Local", ""), testConn("2", "Reporting", "g")},
		groups: []storage.Group{{ID: "g", Name: "Work"}},
	})
	tt := tester(a)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !tt.Focused(locales.StatusSearchConnections()) {
		t.Fatal("connection picker did not take keyboard focus")
	}
	tt.Type("WORK")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.M.Sel.Peek() != "2" || a.M.Connecting.Peek() || a.M.Live.PeekHas("2") {
		t.Fatal("choosing a profile should select its workspace without connecting")
	}
	if err := tt.Click(locales.StatusSwitchConnection()); err != nil {
		t.Fatal(err)
	}
	tt.Type("Local")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.M.Sel.Peek() != "2" || tt.Focused(locales.StatusSearchConnections()) {
		t.Fatal("Escape should dismiss the picker without switching")
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("untracked %v, static effects %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestConnectionListKeyboardFocus(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{testConn("1", "First", ""), testConn("2", "Second", "")}, live: []string{"2"}})
	tt := tester(a)
	if err := tt.Click("First"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("Second") || a.M.Sel.Peek() != "1" {
		t.Fatal("arrows should move focus without switching workspaces")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.M.Sel.Peek() != "2" || a.M.Connecting.Peek() {
		t.Fatal("Enter should select the focused live profile")
	}
}

func TestOverviewSearchAndRecovery(t *testing.T) {
	a := liveApp(t)
	tt := tester(a)
	tab := core.ActiveTab(a)
	ts := tab.Tables
	ts.Rows.Set([]dbdriver.TableInfo{{Name: "customers"}})
	tt.Frame()
	if err := tt.Click(locales.TablesFilter()); err != nil {
		t.Fatal(err)
	}
	tt.Type("zzz")
	tt.Frame()
	if !tt.HasText(locales.CommonNoMatches()) || tt.HasText(locales.TablesEmpty()) {
		t.Fatal("an empty search should be distinct from an empty database")
	}
	if err := tt.Click(locales.TableFilterClear()); err != nil {
		t.Fatal(err)
	}
	tt.Type("abc")
	tt.Frame()
	if ts.Filter.Peek() != "abc" {
		t.Fatal("clear lost the search field's focus")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ts.Filter.Peek() != "" || !tt.HasText("customers") {
		t.Fatal("Escape did not restore the table list")
	}
	ts.Err.Set("offline")
	tt.Frame()
	if err := tt.Click(locales.CommonCopy()); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != locales.TablesFailed("offline") {
		t.Fatal("the error card should copy its full message")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	query.ExplainQuery(a, tab)
	if core.ActiveTab(a) != tab || a.ConnectRun.Peek() != nil {
		t.Fatal("SQL actions should ignore the overview")
	}
}
