package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/nativeapp/core"
	"catdb/internal/nativeapp/datatools"
	"catdb/internal/nativeapp/query"
	"catdb/internal/services"
	"catdb/locales"
)

func TestExportTable(t *testing.T) {
	a, _, tt, tab := loadTableFor(t, editableBrowse())
	ft := a.Deps.Transfer.(*fakeTransfer)
	ft.exportRes = services.ExportResult{RowsTotal: 2}
	datatools.RunExport(a, &core.ExportRequest{Tab: tab}, services.FormatCSV, "csv", "/tmp/out.csv", true, false)

	calls := ft.tableExports.waitFor(t, tt, 1)
	if len(calls) != 1 {
		t.Fatalf("export calls = %d", len(calls))
	}
	if calls[0].Path != "/tmp/out.csv" || calls[0].Format != services.FormatCSV ||
		!calls[0].IncludeHeader || calls[0].TableName != "t" || calls[0].DB != "db" {
		t.Fatalf("opts = %+v", calls[0])
	}
}

func TestExportQuery(t *testing.T) {
	a, _, tt, _ := loadTableFor(t, editableBrowse())
	query.NewQueryTab(a, "1", "SELECT 1", "Query 1", "db", "", "", "")
	qtab := core.ActiveTab(a)
	datatools.OpenQueryExport(a, qtab)
	req := a.ExportReq.Peek()
	if req == nil || req.Sql != "SELECT 1" {
		t.Fatalf("request = %+v", req)
	}
	ft := a.Deps.Transfer.(*fakeTransfer)
	datatools.RunExport(a, req, services.FormatJSON, "json", "/tmp/out.json", false, false)
	calls := ft.queryExports.waitFor(t, tt, 1)
	if len(calls) != 1 || calls[0].DB != "db" || calls[0].Format != services.FormatJSON {
		t.Fatalf("query export = %d opts=%+v", len(calls), calls[0])
	}
}

func TestImportCSV(t *testing.T) {
	a, _, tt, tab := loadTableFor(t, editableBrowse())
	ft := a.Deps.Transfer.(*fakeTransfer)
	ft.importRes = services.ImportResult{RowsAffected: 3, StatementsRun: 3}
	doneCalled := false
	datatools.RunImport(a, tab, services.ImportCSV, "/tmp/in.csv", true, func(err error) {
		doneCalled = err == nil
	})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if doneCalled {
			break
		}
	}
	calls := ft.imports.snapshot()
	if len(calls) != 1 {
		t.Fatalf("import calls = %d", len(calls))
	}
	if calls[0].Table != "t" || calls[0].DB != "db" || !calls[0].HasHeader ||
		calls[0].Format != services.ImportCSV {
		t.Fatalf("opts = %+v", calls[0])
	}
	if !doneCalled {
		t.Fatal("done was not called")
	}
}

func TestExportDialogOpens(t *testing.T) {
	a, _, tt, tab := loadTableFor(t, editableBrowse())
	datatools.OpenTableExport(a, tab)
	tt.Frame()
	for _, want := range []string{locales.ExportTitle(), "CSV", "Excel", "JSON", "SQL"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in export dialog: %q", want, tt.Texts())
		}
	}
	if err := tt.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	if a.ExportReq.Peek() != nil {
		t.Fatal("cancel should close the export dialog")
	}
}

func TestTableExportMenuOffersFormats(t *testing.T) {
	_, _, tt, _ := loadTableFor(t, editableBrowse())
	tt.Frame()
	if err := tt.Click(locales.ExportButton()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	menu := tt.Menu()
	for _, want := range []string{"CSV", "Excel", "JSON", "SQL"} {
		found := false
		for _, item := range menu {
			if item == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("export menu %q lacks %q", menu, want)
		}
	}
}

func TestImportDialogOpens(t *testing.T) {
	a, _, tt, tab := loadTableFor(t, editableBrowse())
	a.ImportReq.Set(tab)
	tt.Frame()
	for _, want := range []string{locales.ImportTitle(), locales.ImportChoose(), locales.ImportHasHeader()} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in import dialog: %q", want, tt.Texts())
		}
	}
	if err := tt.Click(locales.CommonCancel()); err != nil {
		t.Fatal(err)
	}
	if a.ImportReq.Peek() != nil {
		t.Fatal("cancel should close the import dialog")
	}
}

var _ = ui.NewSignal(0)

func TestImportExcelAndJSONOptions(t *testing.T) {
	a, _, tt, tab := loadTableFor(t, editableBrowse())
	ft := a.Deps.Transfer.(*fakeTransfer)
	ft.importRes = services.ImportResult{RowsAffected: 1}
	for i, tc := range []struct {
		format    services.ImportFormat
		hasHeader bool
	}{
		{services.ImportXLSX, true},
		{services.ImportJSON, false},
	} {
		done := false
		datatools.RunImport(a, tab, tc.format, "/tmp/in."+string(tc.format), tc.hasHeader, func(err error) {
			done = err == nil
		})
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			tt.Advance(2 * time.Millisecond)
			if done {
				break
			}
		}
		opts := ft.imports.waitFor(t, tt, i+1)[i]
		if !done || opts.Format != tc.format || opts.Table != "t" {
			t.Fatalf("%s: done=%v opts=%+v", tc.format, done, opts)
		}
		if tc.format == services.ImportJSON && opts.HasHeader {
			t.Fatalf("JSON must not send a header flag")
		}
	}
}
