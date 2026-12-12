package nativeapp

import (
	"testing"
	"time"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/query"
	"catdb/internal/storage"
)

func TestSQLCompletionKeywords(t *testing.T) {
	items := query.SQLCompletionItems()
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
	tab := query.NewQueryTab(a, "1", "SELECT * FROM users u WHERE u.", "", "db", "", "", "")
	tab.CompletionTables = []string{"users", "orders"}
	tab.CompletionCols = map[string][]string{"users": {"id", "name"}}

	sql := "SELECT * FROM users u WHERE u."
	table := query.QualifiedTableFor(sql, len(sql))
	if table != "users" {
		t.Fatalf("qualified table = %q", table)
	}
	labels := map[string]bool{}
	for _, it := range query.CompletionItems(a, tab, sql, len(sql)) {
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
	a.Deps.Metadata = meta
	selectConn(a, "1")
	tt := tester(a)
	tab := query.NewQueryTab(a, "1", "SELECT 1", "", "db", "", "", "")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Advance(2 * time.Millisecond)
		if len(tab.CompletionTables) > 0 {
			break
		}
	}
	if len(tab.CompletionTables) != 2 {
		t.Fatalf("completion tables = %+v", tab.CompletionTables)
	}
}

func TestQualifierBefore(t *testing.T) {
	if got := query.QualifierBefore("SELECT a.", 9); got != "a" {
		t.Fatalf("qualifier = %q", got)
	}
	if got := query.QualifierBefore("SELECT ", 7); got != "" {
		t.Fatalf("qualifier = %q", got)
	}
}

func TestCompletionUnqualifiedColumnsAndDialect(t *testing.T) {
	a := liveApp(t)
	tab := query.NewQueryTab(a, "1", "", "", "db", "", "", "")
	tab.CompletionTables = []string{"users", "orders"}
	tab.CompletionCols = map[string][]string{
		"users":  {"id", "name"},
		"orders": {"id", "total"},
	}
	driver := a.Drivers["mysql"]
	driver.UI.Keywords = []string{"AUTO_INCREMENT", "ON DUPLICATE KEY UPDATE"}
	driver.UI.Functions = []dbdriver.UIFunction{{Name: "JSON_EXTRACT", Category: "json"}}
	a.Drivers["mysql"] = driver

	sql := "SELECT  FROM users u JOIN orders o ON u.id = o.id"
	labels := map[string]string{}
	for _, it := range query.CompletionItems(a, tab, sql, len(sql)) {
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
	got := query.ReferencedTables(sql, len(sql))
	if len(got) != 2 || got[0] != "users" || got[1] != "orders" {
		t.Fatalf("referenced = %+v", got)
	}
}
