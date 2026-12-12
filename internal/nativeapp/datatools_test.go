package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/services"
	"catdb/internal/storage"
	"catdb/locales"
)

func dataToolApp(t *testing.T) (*core.App, *ui.Tester) {
	t.Helper()
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{
			testConn("1", "One", ""),
			testConn("2", "Two", ""),
		},
		live: []string{"1"},
	})
	selectConn(a, "1")
	tt := tester(a)
	return a, tt
}

func TestDataToolDialogOpens(t *testing.T) {
	a, tt := dataToolApp(t)
	openDataTool(a, toolDataSync)
	tt.Frame()
	for _, want := range []string{locales.ToolsTitle(), locales.ToolsDataSync(),
		locales.ToolsSource(), locales.ToolsTarget(), locales.ToolsCompare(), locales.ToolsApply()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in data tools dialog: %q", want, tt.Texts())
		}
	}
}

func TestDataToolTransfer(t *testing.T) {
	a, tt := dataToolApp(t)
	st := newDataToolState(a, &core.DataToolRequest{Mode: toolTransfer, SourceConnID: "1", SourceDB: "db", Table: "t"})
	st.tgtDB.Set("db2")
	ft := a.Deps.Transfer.(*fakeTransfer)
	ft.transferRes = services.DataTransferResult{TableResults: map[string]*services.TableTransferResult{
		"t": {Rows: 3},
	}}
	st.runTransfer()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if ft.transferReq.SourceConnID != "" && !st.busy.Peek() && len(st.transferRows.Peek()) > 0 {
			break
		}
	}
	req := ft.transferReq
	if req.SourceConnID != "1" || req.TargetConnID != "1" || req.SourceDB != "db" || req.TargetDB != "db2" {
		t.Fatalf("request = %+v", req)
	}
	if len(req.Tables) != 1 || req.Tables[0] != "t" || !req.CreateTable || req.TransferMode != "append" {
		t.Fatalf("request = %+v", req)
	}
	if len(st.transferRows.Peek()) != 1 || st.transferRows.Peek()[0].rows != 3 {
		t.Fatalf("rows = %+v", st.transferRows.Peek())
	}
}

func TestDataToolStructureCompareAndApply(t *testing.T) {
	a, tt := dataToolApp(t)
	st := newDataToolState(a, &core.DataToolRequest{Mode: toolStructureSync, SourceConnID: "1", SourceDB: "db"})
	fs := a.Deps.Sync.(*fakeSync)
	fs.schemaRes = services.SchemaCompareResult{Objects: []services.SchemaObjectDiff{
		{Name: "t", Kind: "table", Status: "alter", Statements: []string{"ALTER TABLE t ADD c int"}},
		{Name: "old", Kind: "table", Status: "drop", Destructive: true, Statements: []string{"DROP TABLE old"}},
	}}
	st.compare(toolStructureSync)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(st.objects.Peek()) > 0 {
			break
		}
	}
	if len(st.objects.Peek()) != 2 || st.preview.Peek() == "" {
		t.Fatalf("objects = %+v preview=%q", st.objects.Peek(), st.preview.Peek())
	}
	st.apply(toolStructureSync)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fs.execSchemaReq.Statements) > 0 {
			break
		}
	}
	if len(fs.execSchemaReq.Statements) != 1 || fs.execSchemaReq.Statements[0] != "ALTER TABLE t ADD c int" {
		t.Fatalf("statements = %+v", fs.execSchemaReq.Statements)
	}
	if fs.execSchemaReq.TargetConnID != "1" || fs.execSchemaReq.TargetDB != "db" {
		t.Fatalf("exec request = %+v", fs.execSchemaReq)
	}
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if !st.busy.Peek() {
			break
		}
	}

	st.destructive.Set(true)
	for _, o := range st.objects.Peek() {
		if o.Destructive {
			st.objChecks[objectKey(o)].Set(true)
		}
	}
	st.apply(toolStructureSync)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fs.execSchemaReq.Statements) == 2 {
			break
		}
	}
	if len(fs.execSchemaReq.Statements) != 2 {
		t.Fatalf("destructive apply = %+v", fs.execSchemaReq.Statements)
	}
}

func TestDataToolDataCompareAndApply(t *testing.T) {
	a, tt := dataToolApp(t)
	st := newDataToolState(a, &core.DataToolRequest{Mode: toolDataSync, SourceConnID: "1", SourceDB: "db"})
	fs := a.Deps.Sync.(*fakeSync)
	fs.dataRes = services.DataCompareResult{Tables: []services.DataTableDiff{
		{Table: "t", Inserts: 2, Updates: 1},
		{Table: "same"},
	}}
	st.compare(toolDataSync)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(st.diffs.Peek()) > 0 {
			break
		}
	}
	st.apply(toolDataSync)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fs.execDataReq.Tables) > 0 {
			break
		}
	}
	if len(fs.execDataReq.Tables) != 1 || fs.execDataReq.Tables[0] != "t" {
		t.Fatalf("tables = %+v", fs.execDataReq.Tables)
	}
	if fs.execDataReq.AllowDelete {
		t.Fatal("allowDelete should default false")
	}
}

func TestDataToolRejectsSameSourceAndTarget(t *testing.T) {
	a, _ := dataToolApp(t)
	st := newDataToolState(a, &core.DataToolRequest{Mode: toolTransfer, SourceConnID: "1", SourceDB: "db", Table: "t"})
	if !st.sameEndpoint() {
		t.Fatal("the prefilled target names the source")
	}
	st.tgtDB.Set("db2")
	if st.sameEndpoint() {
		t.Fatal("a different database is a different endpoint")
	}
	st.tgtDB.Set("db")
	if !st.sameEndpoint() {
		t.Fatal("the same connection and database must be refused")
	}
	st.tgtName.Set(a.M.Rows()[1].Label)
	if st.sameEndpoint() {
		t.Fatal("another connection is a different endpoint")
	}
}

func TestDataToolCancel(t *testing.T) {
	a, _ := dataToolApp(t)
	st := newDataToolState(a, &core.DataToolRequest{Mode: toolTransfer, SourceConnID: "1", SourceDB: "db", Table: "t"})
	ctx := st.begin()
	if !st.busy.Peek() || ctx.Err() != nil {
		t.Fatal("begin did not start the operation")
	}
	st.stop()
	if ctx.Err() == nil {
		t.Fatal("stop did not cancel the context")
	}
	if got := st.status.Peek(); got != locales.ToolsCanceled() {
		t.Fatalf("status = %q", got)
	}
}

func TestDataToolPerObjectSelection(t *testing.T) {
	a, tt := dataToolApp(t)
	st := newDataToolState(a, &core.DataToolRequest{Mode: toolStructureSync, SourceConnID: "1", SourceDB: "db"})
	st.tgtDB.Set("db2")
	objs := []services.SchemaObjectDiff{
		{Name: "t", Kind: "table", Status: "alter", Statements: []string{"ALTER TABLE t ADD c int"}},
		{Name: "old", Kind: "table", Status: "drop", Destructive: true, Statements: []string{"DROP TABLE old"}},
	}
	st.setObjects(objs)
	if !st.objectChecked(objs[0]) || st.objectChecked(objs[1]) {
		t.Fatalf("default selection = %+v", st.objChecks)
	}
	st.objChecks[objectKey(objs[1])].Set(false)
	fs := a.Deps.Sync.(*fakeSync)
	st.apply(toolStructureSync)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(fs.execSchemaReq.Statements) > 0 {
			break
		}
	}
	if got := fs.execSchemaReq.Statements; len(got) != 1 || got[0] != "ALTER TABLE t ADD c int" {
		t.Fatalf("statements = %+v", got)
	}
	if selected, total := st.checkedCount(toolStructureSync); selected != 1 || total != 2 {
		t.Fatalf("checked = %d/%d", selected, total)
	}
}

func TestDataToolSelectsChangedTables(t *testing.T) {
	a, _ := dataToolApp(t)
	st := newDataToolState(a, &core.DataToolRequest{Mode: toolDataSync, SourceConnID: "1", SourceDB: "db"})
	diffs := []services.DataTableDiff{
		{Table: "a", Inserts: 2},
		{Table: "b", Skipped: "no key"},
		{Table: "c"},
	}
	st.setDiffs(diffs)
	if !st.diffChecked(diffs[0]) || st.diffChecked(diffs[1]) || st.diffChecked(diffs[2]) {
		t.Fatalf("default diff selection = %+v", st.diffChecks)
	}
}

func TestDataToolDatabaseAndTablePickers(t *testing.T) {
	a, tt := dataToolApp(t)
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.dbs = []string{"db", "db2"}
	meta.tables = map[string][]dbdriver.TableInfo{"db": {{Name: "users"}, {Name: "orders"}}}
	st := newDataToolState(a, &core.DataToolRequest{Mode: toolTransfer, SourceConnID: "1", SourceDB: "db", Table: "users"})

	st.loadDatabases(st.srcDBs, st.names[0])
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(st.srcDBs.Peek()) == 2 {
			break
		}
	}
	if got := st.srcDBs.Peek(); len(got) != 2 || got[1] != "db2" {
		t.Fatalf("databases = %+v", got)
	}

	st.openTablePicker()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(st.tableOpts.Peek()) == 2 {
			break
		}
	}
	if !st.tableChecks["users"].Peek() || st.tableChecks["orders"].Peek() {
		t.Fatalf("initial checks wrong")
	}
	st.checkAllTables(true)
	st.applyTableChoices()
	if got := st.tables.Peek(); got != "users, orders" {
		t.Fatalf("tables = %q", got)
	}
	if st.tablePick.Peek() {
		t.Fatal("picker did not close")
	}
}
