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

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tt.HasText(locales.ExportDone("2", "/tmp/out.csv")) {
			break
		}
	}
	if ft.exportTable != 1 {
		t.Fatalf("export calls = %d", ft.exportTable)
	}
	if ft.exportOpts.Path != "/tmp/out.csv" || ft.exportOpts.Format != services.FormatCSV ||
		!ft.exportOpts.IncludeHeader || ft.exportOpts.TableName != "t" || ft.exportOpts.DB != "db" {
		t.Fatalf("opts = %+v", ft.exportOpts)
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
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if tt.HasText(locales.ExportDone("0", "/tmp/out.json")) {
			break
		}
	}
	if ft.exportQuery != 1 || ft.exportOpts.DB != "db" || ft.exportOpts.Format != services.FormatJSON {
		t.Fatalf("query export = %d opts=%+v", ft.exportQuery, ft.exportOpts)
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
	if ft.imports != 1 {
		t.Fatalf("import calls = %d", ft.imports)
	}
	if ft.importOpts.Table != "t" || ft.importOpts.DB != "db" || !ft.importOpts.HasHeader ||
		ft.importOpts.Format != services.ImportCSV {
		t.Fatalf("opts = %+v", ft.importOpts)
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
	for _, tc := range []struct {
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
		if !done || ft.importOpts.Format != tc.format || ft.importOpts.Table != "t" {
			t.Fatalf("%s: done=%v opts=%+v", tc.format, done, ft.importOpts)
		}
		if tc.format == services.ImportJSON && ft.importOpts.HasHeader {
			t.Fatalf("JSON must not send a header flag")
		}
	}
}
