package nativeapp

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/query"
	"catdb/internal/services"
	"catdb/locales"
)

// The query footer follows the legacy Wails result footer: compact pager,
// loaded row total, the executed SQL with Copy, the page size and an Export
// menu, all sharing the table footer's chrome.
func TestResultFooterMatchesTableFooter(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, name FROM t", "Query 1", "", "", "", "")
	if tab.PageSize.Peek() != 500 || tab.SizeName.Peek() != "500" {
		t.Fatalf("default page size = %d/%q, want 500", tab.PageSize.Peek(), tab.SizeName.Peek())
	}
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        [][]any{{int64(1)}, {int64(2)}, {int64(3)}},
		RowsTotal:   3,
		Done:        true,
		IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	const sqlText = "SELECT id, name FROM t"
	tab.LastSQL.Set(sqlText)
	tt := tester(a)
	tt.Frame()
	tt.Frame()

	if !tt.HasText(locales.ResultFooterTotalRows("3")) {
		t.Fatalf("footer lacks the row total: %q", tt.Texts())
	}
	if !tt.HasText("/ 1") {
		t.Fatalf("footer lacks the page total: %q", tt.Texts())
	}
	if tt.HasText(locales.ResultFooterLoadTotal()) || tt.HasText(locales.WorkspaceLoadMore()) {
		t.Fatalf("the legacy query footer has no count/load-more actions: %q", tt.Texts())
	}
	sql, ok := tt.Find(sqlText)
	if !ok {
		t.Fatalf("the footer does not show the executed SQL: %q", tt.Texts())
	}

	prev, ok := tt.AccessByRole(ui.RoleButton, locales.ResultFooterPrevPage())
	if !ok {
		t.Fatal("no previous page button")
	}
	page, ok := tt.AccessByRole(ui.RoleTextField, locales.TablePageLabel())
	if !ok {
		t.Fatal("no page field")
	}
	next, ok := tt.AccessByRole(ui.RoleButton, locales.ResultFooterNextPage())
	if !ok {
		t.Fatal("no next page button")
	}
	size, ok := tt.AccessByRole(ui.RolePopUpButton, "500")
	if !ok {
		t.Fatal("no page-size select")
	}
	export, ok := tt.Find(locales.ExportButton())
	if !ok {
		t.Fatal("no export menu")
	}
	if prev.Bounds.H != 18 || page.Bounds.H != 18 || next.Bounds.H != 18 {
		t.Fatalf("pager heights = %v %v %v, want 18", prev.Bounds.H, page.Bounds.H, next.Bounds.H)
	}
	if page.Bounds.W > 34 {
		t.Fatalf("page field is %v wide, want compact", page.Bounds)
	}
	if size.Bounds.W != 80 {
		t.Fatalf("page-size select is %v wide, want 80", size.Bounds)
	}
	if !(prev.Bounds.X < page.Bounds.X && page.Bounds.X < next.Bounds.X &&
		next.Bounds.X < sql.X && sql.X < size.Bounds.X && size.Bounds.X < export.X) {
		t.Fatalf("footer order: prev=%v page=%v next=%v sql=%v size=%v export=%v",
			prev.Bounds, page.Bounds, next.Bounds, sql, size.Bounds, export)
	}

	if err := tt.Click(locales.CommonCopy()); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != sqlText {
		t.Fatalf("clipboard = %q, want the executed SQL", got)
	}
}

// The query footer's Export menu offers the legacy formats directly.
func TestQueryFooterExportMenuOffersFormats(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        [][]any{{int64(1)}},
		RowsTotal:   1,
		Done:        true,
		IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	tab.LastSQL.Set("SELECT 1")
	tt := tester(a)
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

// A multi-line statement reads whole in the one-line preview; Copy still
// carries the statement as written.
func TestQueryFooterFoldsMultilineSQLPreview(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT id, name\nFROM t\nWHERE active = 1", "Query 1", "", "", "", "")
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "id"}, {Name: "name"}},
		Rows:        [][]any{{int64(1), "Ada"}},
		RowsTotal:   1,
		Done:        true,
		IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	const rawSQL = "SELECT id, name\nFROM t\nWHERE active = 1"
	tab.LastSQL.Set(rawSQL)
	tt := tester(a)
	tt.Frame()
	tt.Frame()

	const preview = "SELECT id, name FROM t WHERE active = 1"
	if !tt.HasText(preview) {
		t.Fatalf("the footer cut the multi-line SQL at its first line: %q", tt.Texts())
	}
	if err := tt.Click(locales.CommonCopy()); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != rawSQL {
		t.Fatalf("clipboard = %q, want the statement as written", got)
	}
}

// While the result drains the footer shows the loaded count with "+" and
// pages over the loaded rows; once drained it shows the exact total.
func TestQueryFooterPaginationTracksLoadedRows(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "SELECT n FROM t", "Query 1", "", "", "", "")
	rows := make([][]any, 500)
	for i := range rows {
		rows[i] = []any{int64(i)}
	}
	query.ApplyRunResult(a, tab, services.QueryRunResult{
		Columns:     []dbdriver.ColumnMeta{{Name: "n"}},
		Rows:        rows,
		RowsTotal:   500,
		Done:        false,
		Handle:      "h",
		IsResultSet: true,
	})
	tab.Status.Set(int(query.QueryDone))
	tab.LastSQL.Set("SELECT n FROM t")
	tab.Fetching.Set(true)
	tab.PageSize.Set(200)
	tab.SizeName.Set("200")
	tt := tester(a)
	tt.Frame()
	tt.Frame()

	if !tt.HasText(locales.ResultFooterTotalRowsPartial("500")) {
		t.Fatalf("loading footer lacks the partial total: %q", tt.Texts())
	}
	if !tt.HasText("/ 3") {
		t.Fatalf("loading footer lacks pages over loaded rows: %q", tt.Texts())
	}
	next, ok := tt.AccessByRole(ui.RoleButton, locales.ResultFooterNextPage())
	if !ok {
		t.Fatal("no next page button")
	}
	if next.Disabled {
		t.Fatal("the next page should be available once rows fill page two")
	}

	tab.Fetching.Set(false)
	tab.More.Set(false)
	tt.Frame()
	if !tt.HasText(locales.ResultFooterTotalRows("500")) {
		t.Fatalf("drained footer lacks the final total: %q", tt.Texts())
	}
}
