package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/services"
	"catdb/internal/storage"
)

func dataToolApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{
			testConn("1", "One", ""),
			testConn("2", "Two", ""),
		},
		live: []string{"1"},
	})
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	return a, tt
}

func TestDataToolDialogOpens(t *testing.T) {
	a, tt := dataToolApp(t)
	a.openDataTool(toolDataSync)
	tt.Frame()
	for _, want := range []string{bridge.Tr("tools.title"), bridge.Tr("tools.dataSync"),
		bridge.Tr("tools.source"), bridge.Tr("tools.target"), bridge.Tr("tools.compare"), bridge.Tr("tools.apply")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in data tools dialog: %q", want, tt.Texts())
		}
	}
}

func TestDataToolTransfer(t *testing.T) {
	a, tt := dataToolApp(t)
	st := newDataToolState(a, &dataToolRequest{mode: toolTransfer, sourceConnID: "1", sourceDB: "db", table: "t"})
	st.tgtDB.Set("db2")
	ft := a.deps.Transfer.(*fakeTransfer)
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
	st := newDataToolState(a, &dataToolRequest{mode: toolStructureSync, sourceConnID: "1", sourceDB: "db"})
	fs := a.deps.Sync.(*fakeSync)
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
	st := newDataToolState(a, &dataToolRequest{mode: toolDataSync, sourceConnID: "1", sourceDB: "db"})
	fs := a.deps.Sync.(*fakeSync)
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
	st := newDataToolState(a, &dataToolRequest{mode: toolTransfer, sourceConnID: "1", sourceDB: "db", table: "t"})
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
	st.tgtName.Set(a.m.rows()[1].label)
	if st.sameEndpoint() {
		t.Fatal("another connection is a different endpoint")
	}
}

func TestDataToolCancel(t *testing.T) {
	a, _ := dataToolApp(t)
	st := newDataToolState(a, &dataToolRequest{mode: toolTransfer, sourceConnID: "1", sourceDB: "db", table: "t"})
	ctx := st.begin()
	if !st.busy.Peek() || ctx.Err() != nil {
		t.Fatal("begin did not start the operation")
	}
	st.stop()
	if ctx.Err() == nil {
		t.Fatal("stop did not cancel the context")
	}
	if got := st.status.Peek(); got != bridge.Tr("tools.canceled") {
		t.Fatalf("status = %q", got)
	}
}
