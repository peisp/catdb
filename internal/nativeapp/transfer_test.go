package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/bridge"
	"catdb/internal/services"
)

func TestExportTable(t *testing.T) {
	a, _, tt, tab := loadTable(t, editableBrowse())
	ft := a.deps.Transfer.(*fakeTransfer)
	ft.exportRes = services.ExportResult{RowsTotal: 2}
	a.runExport(&exportRequest{tab: tab}, services.FormatCSV, "csv", "/tmp/out.csv", true, false)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if ft.exportTable > 0 {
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
	a, _, tt, _ := loadTable(t, editableBrowse())
	a.newQueryTab("1", "SELECT 1", "Query 1", "db", "", "", "")
	qtab := a.activeTab()
	a.openQueryExport(qtab)
	req := a.exportReq.Peek()
	if req == nil || req.sql != "SELECT 1" {
		t.Fatalf("request = %+v", req)
	}
	ft := a.deps.Transfer.(*fakeTransfer)
	a.runExport(req, services.FormatJSON, "json", "/tmp/out.json", false, false)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if ft.exportQuery > 0 {
			break
		}
	}
	if ft.exportQuery != 1 || ft.exportOpts.DB != "db" || ft.exportOpts.Format != services.FormatJSON {
		t.Fatalf("query export = %d opts=%+v", ft.exportQuery, ft.exportOpts)
	}
}

func TestImportCSV(t *testing.T) {
	a, _, tt, tab := loadTable(t, editableBrowse())
	ft := a.deps.Transfer.(*fakeTransfer)
	ft.importRes = services.ImportResult{RowsAffected: 3, StatementsRun: 3}
	doneCalled := false
	a.runImport(tab, services.ImportCSV, "/tmp/in.csv", true, func(err error) {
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
	a, _, tt, tab := loadTable(t, editableBrowse())
	a.openTableExport(tab)
	tt.Frame()
	for _, want := range []string{bridge.Tr("export.title"), "CSV", "Excel", "JSON", "SQL"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in export dialog: %q", want, tt.Texts())
		}
	}
	if err := tt.Click(bridge.Tr("common.cancel")); err != nil {
		t.Fatal(err)
	}
	if a.exportReq.Peek() != nil {
		t.Fatal("cancel should close the export dialog")
	}
}

func TestImportDialogOpens(t *testing.T) {
	a, _, tt, tab := loadTable(t, editableBrowse())
	a.importReq.Set(tab)
	tt.Frame()
	for _, want := range []string{bridge.Tr("import.title"), bridge.Tr("import.choose"), bridge.Tr("import.hasHeader")} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in import dialog: %q", want, tt.Texts())
		}
	}
	if err := tt.Click(bridge.Tr("common.cancel")); err != nil {
		t.Fatal(err)
	}
	if a.importReq.Peek() != nil {
		t.Fatal("cancel should close the import dialog")
	}
}

var _ = ui.NewSignal(0)

func TestImportExcelAndJSONOptions(t *testing.T) {
	a, _, tt, tab := loadTable(t, editableBrowse())
	ft := a.deps.Transfer.(*fakeTransfer)
	ft.importRes = services.ImportResult{RowsAffected: 1}
	for _, tc := range []struct {
		format    services.ImportFormat
		hasHeader bool
	}{
		{services.ImportXLSX, true},
		{services.ImportJSON, false},
	} {
		done := false
		a.runImport(tab, tc.format, "/tmp/in."+string(tc.format), tc.hasHeader, func(err error) {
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
