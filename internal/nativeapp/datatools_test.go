package nativeapp

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/datatools"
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
	datatools.OpenDataTool(a, datatools.ToolDataSync)
	tt.Frame()
	for _, want := range []string{locales.ToolsTitle(), locales.ToolsDataSync(),
		locales.ToolsSource(), locales.ToolsTarget(), locales.ToolsCompare(), locales.ToolsApply()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in data tools dialog: %q", want, tt.Texts())
		}
	}
}

type dataToolMetadata struct{ *fakeMetadata }

func (dataToolMetadata) ListDatabases(_ context.Context, connID string) ([]string, error) {
	return []string{"db-" + connID}, nil
}

func TestDataToolSwitchSameNamedConnections(t *testing.T) {
	a := newTestApp(t, &fakeConnections{conns: []storage.ConnectionProfile{
		testConn("1", "Dev", ""), testConn("2", "Dev", ""),
	}})
	a.Deps.Metadata = dataToolMetadata{&fakeMetadata{}}
	tt := tester(a)
	a.DataTool.Set(&core.DataToolRequest{SourceConnID: "1", SourceDB: "db-1"})
	tt.Frame()
	if !tt.HasText(locales.ToolsSameSourceTarget()) {
		t.Fatal("expected warning for the prefilled source and target")
	}
	for _, label := range []string{"Dev · mysql (1)", "Dev · mysql (2)"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if tt.HasText(locales.ToolsSameSourceTarget()) {
		t.Fatal("warning remained after switching connections")
	}
	// The changed database field is now empty and shows its placeholder.
	if err := tt.Click(locales.ToolsDatabase()); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !tt.HasText("db-2") && time.Now().Before(deadline) {
		tt.Advance(time.Millisecond)
	}
	if !tt.HasText("db-2") {
		t.Fatalf("missing database for connection 2: %v", tt.Texts())
	}
}

func TestDataToolTransfer(t *testing.T) {
	a, tt := dataToolApp(t)
	st := datatools.NewDataToolState(a, &core.DataToolRequest{Mode: datatools.ToolTransfer, SourceConnID: "1", SourceDB: "db", Table: "t"})
	st.Target.DB.Set("db2")
	ft := a.Deps.Transfer.(*fakeTransfer)
	ft.transferRes = services.DataTransferResult{TableResults: map[string]*services.TableTransferResult{
		"t": {Rows: 3},
	}}
	st.RunTransfer()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if ft.transferReq.SourceConnID != "" && !st.Busy.Peek() && len(st.TransferRows.Peek()) > 0 {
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
	if len(st.TransferRows.Peek()) != 1 || st.TransferRows.Peek()[0].Rows != 3 {
		t.Fatalf("rows = %+v", st.TransferRows.Peek())
	}
}

func TestDataToolStructureCompareAndApply(t *testing.T) {
	a, tt := dataToolApp(t)
	st := datatools.NewDataToolState(a, &core.DataToolRequest{Mode: datatools.ToolStructureSync, SourceConnID: "1", SourceDB: "db"})
	fs := a.Deps.Sync.(*fakeSync)
	fs.schemaRes = services.SchemaCompareResult{Objects: []services.SchemaObjectDiff{
		{Name: "t", Kind: "table", Status: "alter", Statements: []string{"ALTER TABLE t ADD c int"}},
		{Name: "old", Kind: "table", Status: "drop", Destructive: true, Statements: []string{"DROP TABLE old"}},
	}}
	st.Compare(datatools.ToolStructureSync)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(st.Objects.Peek()) > 0 {
			break
		}
	}
	if len(st.Objects.Peek()) != 2 || st.Preview.Peek() == "" {
		t.Fatalf("objects = %+v preview=%q", st.Objects.Peek(), st.Preview.Peek())
	}
	st.Apply(datatools.ToolStructureSync)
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
		if !st.Busy.Peek() {
			break
		}
	}

	st.Destructive.Set(true)
	for _, o := range st.Objects.Peek() {
		if o.Destructive {
			st.ObjChecks[datatools.ObjectKey(o)].Set(true)
		}
	}
	st.Apply(datatools.ToolStructureSync)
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
	st := datatools.NewDataToolState(a, &core.DataToolRequest{Mode: datatools.ToolDataSync, SourceConnID: "1", SourceDB: "db"})
	fs := a.Deps.Sync.(*fakeSync)
	fs.dataRes = services.DataCompareResult{Tables: []services.DataTableDiff{
		{Table: "t", Inserts: 2, Updates: 1},
		{Table: "same"},
	}}
	st.Compare(datatools.ToolDataSync)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(st.Diffs.Peek()) > 0 {
			break
		}
	}
	st.Apply(datatools.ToolDataSync)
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
	st := datatools.NewDataToolState(a, &core.DataToolRequest{Mode: datatools.ToolTransfer, SourceConnID: "1", SourceDB: "db", Table: "t"})
	if !st.SameEndpoint() {
		t.Fatal("the prefilled target names the source")
	}
	st.Target.DB.Set("db2")
	if st.SameEndpoint() {
		t.Fatal("a different database is a different endpoint")
	}
	st.Target.DB.Set("db")
	if !st.SameEndpoint() {
		t.Fatal("the same connection and database must be refused")
	}
	st.Target.ConnID.Set("2")
	if st.SameEndpoint() {
		t.Fatal("another connection is a different endpoint")
	}
}

func TestDataToolCancel(t *testing.T) {
	a, _ := dataToolApp(t)
	st := datatools.NewDataToolState(a, &core.DataToolRequest{Mode: datatools.ToolTransfer, SourceConnID: "1", SourceDB: "db", Table: "t"})
	ctx := st.Begin()
	if !st.Busy.Peek() || ctx.Err() != nil {
		t.Fatal("begin did not start the operation")
	}
	st.Stop()
	if ctx.Err() == nil {
		t.Fatal("stop did not cancel the context")
	}
	if got := st.Status.Peek(); got != locales.ToolsCanceled() {
		t.Fatalf("status = %q", got)
	}
}

func TestDataToolPerObjectSelection(t *testing.T) {
	a, tt := dataToolApp(t)
	st := datatools.NewDataToolState(a, &core.DataToolRequest{Mode: datatools.ToolStructureSync, SourceConnID: "1", SourceDB: "db"})
	st.Target.DB.Set("db2")
	objs := []services.SchemaObjectDiff{
		{Name: "t", Kind: "table", Status: "alter", Statements: []string{"ALTER TABLE t ADD c int"}},
		{Name: "old", Kind: "table", Status: "drop", Destructive: true, Statements: []string{"DROP TABLE old"}},
	}
	st.SetObjects(objs)
	if !st.ObjectChecked(objs[0]) || st.ObjectChecked(objs[1]) {
		t.Fatalf("default selection = %+v", st.ObjChecks)
	}
	st.ObjChecks[datatools.ObjectKey(objs[1])].Set(false)
	fs := a.Deps.Sync.(*fakeSync)
	st.Apply(datatools.ToolStructureSync)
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
	if selected, total := st.CheckedCount(datatools.ToolStructureSync); selected != 1 || total != 2 {
		t.Fatalf("checked = %d/%d", selected, total)
	}
}

func TestDataToolSelectsChangedTables(t *testing.T) {
	a, _ := dataToolApp(t)
	st := datatools.NewDataToolState(a, &core.DataToolRequest{Mode: datatools.ToolDataSync, SourceConnID: "1", SourceDB: "db"})
	diffs := []services.DataTableDiff{
		{Table: "a", Inserts: 2},
		{Table: "b", Skipped: "no key"},
		{Table: "c"},
	}
	st.SetDiffs(diffs)
	if !st.DiffChecked(diffs[0]) || st.DiffChecked(diffs[1]) || st.DiffChecked(diffs[2]) {
		t.Fatalf("default diff selection = %+v", st.DiffChecks)
	}
}

func TestDataToolDatabaseAndTablePickers(t *testing.T) {
	a, tt := dataToolApp(t)
	meta := a.Deps.Metadata.(*fakeMetadata)
	meta.dbs = []string{"db", "db2"}
	meta.tables = map[string][]dbdriver.TableInfo{"db": {{Name: "users"}, {Name: "orders"}}}
	st := datatools.NewDataToolState(a, &core.DataToolRequest{Mode: datatools.ToolTransfer, SourceConnID: "1", SourceDB: "db", Table: "users"})

	st.LoadDatabases(&st.Source)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(st.Source.Databases.Peek()) == 2 {
			break
		}
	}
	if got := st.Source.Databases.Peek(); len(got) != 2 || got[1] != "db2" {
		t.Fatalf("databases = %+v", got)
	}

	st.OpenTablePicker()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(st.TableOpts.Peek()) == 2 {
			break
		}
	}
	if !st.TableChecks["users"].Peek() || st.TableChecks["orders"].Peek() {
		t.Fatalf("initial checks wrong")
	}
	st.CheckAllTables(true)
	st.ApplyTableChoices()
	if got := st.Tables.Peek(); got != "users, orders" {
		t.Fatalf("tables = %q", got)
	}
	if st.TablePick.Peek() {
		t.Fatal("picker did not close")
	}
}

func TestDataToolRejectsObsoleteComparison(t *testing.T) {
	for _, mode := range []int{datatools.ToolStructureSync, datatools.ToolDataSync} {
		a, tt := dataToolApp(t)
		st := datatools.NewDataToolState(a, &core.DataToolRequest{Mode: mode, SourceConnID: "1", SourceDB: "src"})
		st.Target.DB.Set("first")
		fs := a.Deps.Sync.(*fakeSync)
		fs.schemaRes.Objects = []services.SchemaObjectDiff{{Name: "t", Statements: []string{"ALTER TABLE t ADD c int"}}}
		fs.dataRes.Tables = []services.DataTableDiff{{Table: "t", Inserts: 1}}
		st.Compare(mode)
		st.Target.DB.Set("second")
		deadline := time.Now().Add(2 * time.Second)
		for st.Busy.Peek() && time.Now().Before(deadline) {
			tt.Advance(time.Millisecond)
		}
		if st.Busy.Peek() || len(st.Objects.Peek())+len(st.Diffs.Peek()) != 0 {
			t.Fatalf("mode %d accepted obsolete comparison", mode)
		}
		st.Compare(mode)
		deadline = time.Now().Add(2 * time.Second)
		for st.Busy.Peek() && time.Now().Before(deadline) {
			tt.Advance(time.Millisecond)
		}
		if st.Busy.Peek() || len(st.Objects.Peek())+len(st.Diffs.Peek()) != 1 {
			t.Fatal("missing fresh comparison")
		}
		st.Target.DB.Set("third")
		st.Apply(mode)
		if st.Busy.Peek() || len(st.Objects.Peek())+len(st.Diffs.Peek()) != 0 {
			t.Fatalf("mode %d allowed stale results at apply", mode)
		}
	}
}
