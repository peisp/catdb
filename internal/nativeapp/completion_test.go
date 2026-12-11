package nativeapp

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"catdb/internal/dbdriver"
	"catdb/internal/storage"
)

func TestSQLCompletionKeywords(t *testing.T) {
	items := sqlCompletionItems()
	var selectItem, joinItem bool
	for _, it := range items {
		switch it.Label {
		case "SELECT":
			selectItem = true
		case "LEFT JOIN":
			joinItem = true
		}
	}
	if !selectItem || !joinItem {
		t.Fatalf("keywords missing: select=%v join=%v", selectItem, joinItem)
	}
}

func TestCompletionForAliasedTable(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "SELECT * FROM users u WHERE u.", "", "db", "", "", "")
	tab.completionTables = []string{"users", "orders"}
	tab.completionCols = map[string][]string{"users": {"id", "name"}}

	sql := "SELECT * FROM users u WHERE u."
	table := qualifiedTableFor(sql, len(sql))
	if table != "users" {
		t.Fatalf("qualified table = %q", table)
	}
	labels := map[string]bool{}
	for _, it := range a.completionItems(tab, sql, len(sql)) {
		labels[it.Label] = true
	}
	if !labels["id"] || !labels["name"] || !labels["users"] || !labels["SELECT"] {
		t.Fatalf("completion items = %+v", labels)
	}
}

func TestCompletionLoadsTables(t *testing.T) {
	meta := &fakeMetadata{
		tables: map[string][]dbdriver.TableInfo{
			"db": {{Name: "users"}, {Name: "orders"}},
		},
	}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local", "")},
		live:  []string{"1"},
	})
	a.deps.Metadata = meta
	a.selectConn("1")
	tt := ui.NewTester(a.view, 1200, 760)
	tab := a.newQueryTab("1", "SELECT 1", "", "db", "", "", "")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.completionTables) > 0 {
			break
		}
	}
	if len(tab.completionTables) != 2 {
		t.Fatalf("completion tables = %+v", tab.completionTables)
	}
}

func TestQualifierBefore(t *testing.T) {
	if got := qualifierBefore("SELECT a.", 9); got != "a" {
		t.Fatalf("qualifier = %q", got)
	}
	if got := qualifierBefore("SELECT ", 7); got != "" {
		t.Fatalf("qualifier = %q", got)
	}
}

func TestCompletionUnqualifiedColumnsAndDialect(t *testing.T) {
	a := liveApp(t)
	tab := a.newQueryTab("1", "", "", "db", "", "", "")
	tab.completionTables = []string{"users", "orders"}
	tab.completionCols = map[string][]string{
		"users":  {"id", "name"},
		"orders": {"id", "total"},
	}
	driver := a.drivers["mysql"]
	driver.UI.Keywords = []string{"AUTO_INCREMENT", "ON DUPLICATE KEY UPDATE"}
	driver.UI.Functions = []dbdriver.UIFunction{{Name: "JSON_EXTRACT", Category: "json"}}
	a.drivers["mysql"] = driver

	sql := "SELECT  FROM users u JOIN orders o ON u.id = o.id"
	labels := map[string]string{}
	for _, it := range a.completionItems(tab, sql, len(sql)) {
		labels[it.Label] = it.Detail
	}
	for _, want := range []string{"id", "name", "total", "JSON_EXTRACT", "AUTO_INCREMENT", "users"} {
		if _, ok := labels[want]; !ok {
			t.Fatalf("missing %q in %+v", want, labels)
		}
	}
	if labels["id"] != "users" {
		t.Fatalf("id detail = %q", labels["id"])
	}
}

func TestReferencedTables(t *testing.T) {
	sql := "SELECT * FROM users u JOIN orders o ON u.id = o.id JOIN users x ON x.id = o.id"
	got := referencedTables(sql, len(sql))
	if len(got) != 2 || got[0] != "users" || got[1] != "orders" {
		t.Fatalf("referenced = %+v", got)
	}
}
