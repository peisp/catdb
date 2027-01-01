package nativeapp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/agent"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/datatools"
	"catdb/internal/nativeapp/query"
	"catdb/internal/services"
	"catdb/locales"
)

func TestCompactWorkspaceControls(t *testing.T) {
	for _, locale := range []string{"en", "zh-CN"} {
		t.Run(locale, func(t *testing.T) {
			a := liveApp(t)
			tab := query.NewQueryTab(a, "1", "SELECT 1", strings.Repeat("Query ", 20), "", "", "", "")
			query.ApplyRunResult(a, tab, services.QueryRunResult{Columns: []dbdriver.ColumnMeta{{Name: strings.Repeat("long_alias", 50)}, {Name: "after_alias"}}, Rows: [][]any{{1, 2}}, RowsTotal: 1, Done: true, IsResultSet: true})
			tab.Status.Set(int(query.QueryDone))
			tab.LastSQL.Set(strings.Repeat("SELECT 1; ", 100))
			tt := tester(a)
			defer tt.Close()
			tt.SetLocale(locale)
			defer tt.SetLocale("")
			tt.SetTitleBar(ui.TitleBar{Right: 138, Bottom: 36})
			tt.Resize(600, 500)
			tt.Frame()
			tt.Frame()
			var end float32
			for _, label := range []string{locales.ToolbarNewConnection(), locales.ToolbarNewQuery(), locales.ToolbarDataTransfer(), locales.ToolbarStructureSync(), locales.ToolbarDataSync(), locales.ToolbarAgent(), locales.ToolbarSettings()} {
				btn, ok := tt.AccessByRole(ui.RoleButton, label)
				b := btn.Bounds
				if !ok || b.W < 23 || b.X < end || b.X+b.W > 600-138 {
					t.Fatalf("toolbar control %q outside usable area: %+v", label, btn)
				}
				end = b.X + b.W
			}
			for _, label := range []string{locales.CommonCopySql(), locales.ExportButton(), locales.StatusCheckUpdates()} {
				item, ok := tt.AccessNamed(label)
				if !ok || item.Bounds.W < 16 || item.Bounds.X+item.UnclippedBounds.W > 600 {
					t.Fatalf("clipped action %q: %+v", label, item)
				}
			}
			if col, found := tt.AccessByRole(ui.RoleColumnHeader, "after_alias"); !found || col.Bounds.W <= 0 {
				t.Fatalf("long alias consumed viewport: %+v", col)
			}
			before, found := tt.Find(locales.CommonClose())
			if !found || before.W < 18 {
				t.Fatal("close action is not visible")
			}
			tab.Buffer.Edit(editor.Edit{Text: "-- draft\n"})
			tt.Frame()
			if after, _ := tt.Find(locales.CommonClose()); after != before {
				t.Fatalf("editing shifted close target from %v to %v", before, after)
			}
			tt.Resize(1600, 900)
			tt.Frame()
			if action, _ := tt.AccessByRole(ui.RoleButton, locales.ToolbarDataSync()); action.Bounds.W < 45 {
				t.Fatal("wide toolbar did not restore labels")
			}
			if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
				t.Fatalf("untracked %v, static effects %v", tt.Untracked(), tt.StaticEffects())
			}
		})
	}
}

func TestDrawerPreservesEditorAndScopesShortcuts(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "Draft", "", "", "", "")
	tt := tester(a)
	defer tt.Close()
	run, _ := tt.AccessByRole(ui.RoleButton, locales.WorkspaceRun())
	agent.ToggleAgent(a)
	defer a.Agent.Unsubscribe()
	tt.Frame()
	for _, w := range []float32{1200, 600, 1200} {
		tt.Resize(w, 650)
		tt.Frame()
		tt.Frame()
		if !tt.Focused(locales.AgentMessageInput()) {
			t.Fatalf("composer not focused at %v", w)
		}
		if w == 600 && tt.HasText(locales.WorkspaceRun()) {
			t.Fatal("editor should be hidden in compact chat")
		}
		tt.Key(ui.Cmd, ui.KeyEnter)
		tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
		tt.Frame()
		if tab.RunSeq != 0 || tab.LastSQL.Peek() != "" {
			t.Fatal("chat shortcut started a query")
		}
	}
	agent.ToggleAgent(a)
	tt.Frame()
	after, ok := tt.AccessByRole(ui.RoleButton, locales.WorkspaceRun())
	if !ok || run.ID != after.ID || !tab.State.Focused() {
		t.Fatal("editor was rebuilt or failed to regain focus")
	}
}

func TestNewQueryRevealsCompactWorkspace(t *testing.T) {
	a := liveApp(t)
	tt := tester(a)
	defer tt.Close()
	tt.Resize(600, 500)
	agent.ToggleAgent(a)
	defer a.Agent.Unsubscribe()
	tt.Frame()
	if !tt.Focused(locales.AgentMessageInput()) {
		t.Fatal("compact composer not focused")
	}
	if err := tt.Click(locales.ToolbarNewQuery()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.AgentOpen.Peek() || !tt.HasText(locales.WorkspaceRun()) {
		t.Fatal("new query hidden behind chat")
	}
}

func TestSidebarErrorKeepsTreeAndCopiesFullMessage(t *testing.T) {
	a := liveApp(t)
	tt := tester(a)
	defer tt.Close()
	tt.Resize(600, 500)
	message := strings.Repeat("driver message ", 120)
	a.M.ConnErr.Set(message)
	tt.Frame()
	tree, ok := tt.Find(locales.ObjectTreeTitle())
	if !ok || tree.Y > 380 {
		t.Fatalf("error pushed the tree away: %v", tree)
	}
	if err := tt.Click(locales.CommonCopy()); err != nil || tt.Clipboard() != locales.DetailFailed(message) {
		t.Fatalf("copy full diagnostic: %v", err)
	}
	if err := tt.Click(locales.CommonClose()); err != nil || a.M.ConnErr.Peek() != "" {
		t.Fatalf("dismiss: %v", err)
	}
}

func TestEditorFocusesInvalidFieldAcrossTabs(t *testing.T) {
	a := newTestApp(t, &fakeConnections{})
	ed := newTestEditor(t, a, "mysql", nil)
	tt := ui.NewTester(ed.View, 620, 520)
	defer tt.Close()
	name, _ := tt.AccessByRole(ui.RoleTextField, "Name *")
	port, _ := tt.AccessByRole(ui.RoleTextField, "Port *")
	if name.Bounds.W == 0 || name.Bounds.X != port.Bounds.X {
		t.Fatalf("profile and connection fields misaligned: %v %v", name.Bounds, port.Bounds)
	}
	if err := tt.Click(locales.CommonSave()); err != nil || !tt.Focused("Name *") {
		t.Fatalf("missing name: %v", err)
	}
	tt.Type("Local")
	if tt.HasText(locales.ConnectionFormNameRequired()) {
		t.Fatal("stale name error")
	}
	ed.Field("port").Text.Set("bad")
	if err := tt.Click("SSL"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.CommonSave()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Focused("Port *") || !tt.HasText(locales.ConnectionFormNumberInvalid()) {
		t.Fatalf("invalid port was left hidden: %v", tt.Texts())
	}
}

type waitingTransfer struct{ *fakeTransfer }

func (f waitingTransfer) StartTransfer(ctx context.Context, _ services.DataTransferRequest) (services.DataTransferResult, error) {
	<-ctx.Done()
	return services.DataTransferResult{}, ctx.Err()
}

func TestTransferKeepsCancellationReachable(t *testing.T) {
	a, tt := dataToolApp(t)
	defer tt.Close()
	a.Deps.Metadata = &fakeMetadata{dbs: []string{"src", "target"}}
	a.Deps.Transfer = waitingTransfer{&fakeTransfer{}}
	tt.Resize(600, 500)
	req := &core.DataToolRequest{Mode: datatools.ToolTransfer, SourceConnID: "1", SourceDB: "src", Table: "orders"}
	a.DataTool.Set(req)
	tt.Frame()
	var target ui.AccessInfo
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleComboBox {
			target = n
		}
	}
	if target.Bounds.W < 60 {
		t.Fatalf("target database field clipped: %v", target.Bounds)
	}
	tt.ClickAt(target.Bounds.Center())
	deadline := time.Now().Add(2 * time.Second)
	for !tt.HasText("target") && time.Now().Before(deadline) {
		tt.Advance(time.Millisecond)
	}
	if err := tt.Click("target"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(locales.ToolsStart()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.ToolsRunning()) {
		t.Fatalf("transfer did not start: %v", tt.Texts())
	}
	tt.Click(locales.ToolsDataSync())
	tt.Frame()
	if !tt.HasText(locales.ToolsStart()) {
		t.Fatal("switched modes during transfer")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.DataTool.Peek() != req || !tt.HasText(locales.ToolsRunning()) {
		t.Fatal("Escape orphaned the active transfer")
	}
	if err := tt.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for !tt.HasText(locales.CommonClose()) && time.Now().Before(deadline) {
		tt.Advance(time.Millisecond)
	}
	if !tt.HasText(locales.ToolsCanceled()) || !tt.HasText(locales.CommonClose()) {
		t.Fatal("cancel did not stop the worker")
	}
}
