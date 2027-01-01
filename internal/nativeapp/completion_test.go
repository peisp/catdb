package nativeapp

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/query"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/internal/storage"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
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
	a.Deps.Metadata = nil
	tab := query.NewQueryTab(a, "1", "", "", "db", "", "", "")
	scope := tab.Completion.Scope("db", "")
	scope.TablesLoaded = true
	scope.Tables = []wtab.CompletionTable{{Name: "users"}}
	scope.Columns["users"] = []dbdriver.ColumnMeta{{Name: "id", IsPrimaryKey: true}, {Name: "name"}}

	sql := "SELECT * FROM users u WHERE u."
	table := query.QualifiedTableFor(sql, len(sql))
	if table != "users" {
		t.Fatalf("qualified table = %q", table)
	}
	labels := map[string]bool{}
	for _, it := range query.CompletionItems(a, tab, sql, len(sql)) {
		labels[it.Label] = true
	}
	if !labels["id"] || !labels["name"] {
		t.Fatalf("completion items = %+v", labels)
	}
	if labels["SELECT"] || labels["users"] {
		t.Fatalf("a qualified position should offer only its columns: %+v", labels)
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
		if scope := tab.Completion.LookupScope("db", ""); scope != nil && len(scope.Tables) > 0 {
			break
		}
	}
	scope := tab.Completion.LookupScope("db", "")
	if scope == nil || len(scope.Tables) != 2 {
		t.Fatalf("completion tables = %+v", scope)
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
	a.Deps.Metadata = nil
	tab := query.NewQueryTab(a, "1", "", "", "db", "", "", "")
	scope := tab.Completion.Scope("db", "")
	scope.TablesLoaded = true
	scope.Tables = []wtab.CompletionTable{{Name: "users"}, {Name: "orders"}}
	scope.Columns["users"] = []dbdriver.ColumnMeta{{Name: "id", IsPrimaryKey: true}, {Name: "name"}}
	scope.Columns["orders"] = []dbdriver.ColumnMeta{{Name: "id", IsPrimaryKey: true}, {Name: "total"}}
	driver := a.Drivers["mysql"]
	driver.UI.Keywords = []string{"AUTO_INCREMENT", "ON DUPLICATE KEY UPDATE"}
	driver.UI.Functions = []dbdriver.UIFunction{{Name: "JSON_EXTRACT", Category: "json"}}
	a.Drivers["mysql"] = driver

	sql := "SELECT  FROM users u JOIN orders o WHERE "
	labels := map[string]string{}
	for _, it := range query.CompletionItems(a, tab, sql, len(sql)) {
		labels[it.Label] = it.Detail
	}
	for _, want := range []string{"u.id", "o.id", "name", "total", "JSON_EXTRACT", "AUTO_INCREMENT"} {
		if _, ok := labels[want]; !ok {
			t.Fatalf("missing %q in %+v", want, labels)
		}
	}
	if !strings.Contains(labels["u.id"], "users") {
		t.Fatalf("u.id detail = %q", labels["u.id"])
	}
}

func TestReferencedTables(t *testing.T) {
	sql := "SELECT * FROM users u JOIN orders o ON u.id = o.id JOIN users x ON x.id = o.id"
	got := query.ReferencedTables(sql, len(sql))
	if len(got) != 2 || got[0] != "users" || got[1] != "orders" {
		t.Fatalf("referenced = %+v", got)
	}
}

func TestCompletionAutoAliasAndAliasSlot(t *testing.T) {
	a := liveApp(t)
	a.Deps.Metadata = nil
	tab := query.NewQueryTab(a, "1", "", "", "db", "", "", "")
	scope := tab.Completion.Scope("db", "")
	scope.TablesLoaded = true
	scope.Tables = []wtab.CompletionTable{{Name: "users"}, {Name: "orders"}}

	items := query.CompletionItems(a, tab, "SELECT * FROM ", len("SELECT * FROM "))
	var users *editor.Completion
	for i := range items {
		if items[i].Label == "users" {
			users = &items[i]
		}
	}
	if users == nil {
		t.Fatalf("no users completion: %+v", items)
	}
	if users.Insert != "users u" {
		t.Fatalf("auto alias insert = %q", users.Insert)
	}

	items = query.CompletionItems(a, tab, "SELECT * FROM users u JOIN ", len("SELECT * FROM users u JOIN "))
	var orders *editor.Completion
	for i := range items {
		if items[i].Label == "orders" {
			orders = &items[i]
		}
	}
	if orders == nil || orders.Insert != "orders o" {
		t.Fatalf("join auto alias = %+v", orders)
	}

	items = query.CompletionItems(a, tab, "SELECT * FROM users ", len("SELECT * FROM users "))
	var alias *editor.Completion
	for i := range items {
		if items[i].Kind == editor.CompletionVariable && items[i].Label == "u" {
			alias = &items[i]
		}
	}
	if alias == nil || alias.Insert != "u " || !strings.Contains(alias.Detail, "users") {
		t.Fatalf("alias slot = %+v", alias)
	}
}

func TestCompletionJoinInsertSetAndValues(t *testing.T) {
	a := liveApp(t)
	a.Deps.Metadata = nil
	tab := query.NewQueryTab(a, "1", "", "", "db", "", "", "")
	scope := tab.Completion.Scope("db", "")
	scope.TablesLoaded = true
	scope.Tables = []wtab.CompletionTable{{Name: "users"}, {Name: "orders"}, {Name: "events"}}
	scope.Columns["users"] = []dbdriver.ColumnMeta{{Name: "id", IsPrimaryKey: true}, {Name: "name"}}
	scope.Columns["orders"] = []dbdriver.ColumnMeta{{Name: "id", IsPrimaryKey: true}, {Name: "user_id"}, {Name: "created_at", NativeType: "DATETIME"}}
	scope.Columns["events"] = []dbdriver.ColumnMeta{{Name: "id", IsPrimaryKey: true}, {Name: "created_at", NativeType: "DATETIME"}}

	labels := func(sql string) map[string]editor.Completion {
		out := map[string]editor.Completion{}
		for _, it := range query.CompletionItems(a, tab, sql, len(sql)) {
			out[it.Label] = it
		}
		return out
	}

	join := labels("SELECT * FROM users u JOIN orders o ON ")
	if _, ok := join["o.user_id = u.id"]; !ok {
		t.Fatalf("join condition missing: %+v", join)
	}

	insert := labels("INSERT INTO users (id, ")
	if _, ok := insert["name"]; !ok {
		t.Fatalf("remaining insert column missing: %+v", insert)
	}
	if _, ok := insert["id"]; ok {
		t.Fatalf("listed insert column offered again: %+v", insert)
	}

	set := labels("UPDATE users SET ")
	if set["name"].Insert != "name = " {
		t.Fatalf("set column insert = %q", set["name"].Insert)
	}

	order := labels("SELECT u.name AS n FROM users u ORDER BY ")
	if got, ok := order["n"]; !ok || got.Kind != editor.CompletionVariable {
		t.Fatalf("select alias missing: %+v", order)
	}

	values := labels("SELECT * FROM orders o WHERE o.created_at = ")
	for _, want := range []string{"NOW()", "CURRENT_TIMESTAMP", "CURRENT_DATE"} {
		if _, ok := values[want]; !ok {
			t.Fatalf("value hint %q missing: %+v", want, values)
		}
	}
}

func TestCompletionCTEAndQuotedTable(t *testing.T) {
	a := liveApp(t)
	a.Deps.Metadata = nil
	tab := query.NewQueryTab(a, "1", "", "", "db", "", "", "")

	cteSQL := "WITH active AS (SELECT id, name FROM hidden) SELECT * FROM active WHERE "
	labels := map[string]bool{}
	for _, it := range query.CompletionItems(a, tab, cteSQL, len(cteSQL)) {
		labels[it.Label] = true
	}
	if !labels["id"] || !labels["name"] {
		t.Fatalf("cte columns missing: %+v", labels)
	}
	if labels["hidden"] {
		t.Fatalf("unexpected items: %+v", labels)
	}

	scope := tab.Completion.Scope("db", "")
	scope.TablesLoaded = true
	scope.Tables = []wtab.CompletionTable{{Name: "users"}}
	quotedSQL := "SELECT * FROM `us"
	quoted := map[string]editor.Completion{}
	for _, it := range query.CompletionItems(a, tab, quotedSQL, len(quotedSQL)) {
		quoted[it.Label] = it
	}
	users, ok := quoted["users"]
	if !ok {
		t.Fatalf("quoted table missing: %+v", quoted)
	}
	if !strings.HasPrefix(users.Insert, "users") {
		t.Fatalf("quoted insert = %q", users.Insert)
	}

	if items := query.CompletionItems(a, tab, "SELECT 'us", len("SELECT 'us")); len(items) != 0 {
		t.Fatalf("completion inside a string = %+v", items)
	}
}

// Completing straight after FROM implies the table position: the space
// trigger the editor does not ask for still opens the table list.
func TestCompletionAutoOpensAfterSpace(t *testing.T) {
	a := liveApp(t)
	a.Deps.Metadata = nil
	tab := query.NewQueryTab(a, "1", "SELECT * FROM", "", "db", "", "", "")
	scope := tab.Completion.Scope("db", "")
	scope.TablesLoaded = true
	scope.Tables = []wtab.CompletionTable{{Name: "users"}}
	tt := tester(a)
	tt.Frame()
	tt.Frame()
	if !tab.State.Focused() {
		if err := tt.Focus("Code editor"); err != nil {
			t.Fatalf("focus editor: %v", err)
		}
		tt.Frame()
	}
	end := len("SELECT * FROM")
	tab.State.Select(end, end)
	tt.Frame()
	tt.Type(" ")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("users") {
		t.Fatalf("no users completion after space: %q", tt.Texts())
	}
	tt.Type("u")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("users") {
		t.Fatalf("no users completion after typing the prefix: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if tab.RunSeq == 0 || tab.Completion.Pending != nil || tt.HasText("users") {
		t.Fatal("running SQL left the suggestion menu or a pending request open")
	}
}

// A table past the catalog cap is still found when its prefix narrows the
// huge schema down to it.
func TestCompletionFindsTablePastCatalogCap(t *testing.T) {
	a := liveApp(t)
	a.Deps.Metadata = nil
	tab := query.NewQueryTab(a, "1", "", "", "db", "", "", "")
	scope := tab.Completion.Scope("db", "")
	scope.TablesLoaded = true
	for i := 0; i < 250; i++ {
		scope.Tables = append(scope.Tables, wtab.CompletionTable{Name: "a" + strconv.Itoa(1000+i)})
	}
	scope.Tables = append(scope.Tables, wtab.CompletionTable{Name: "zzz_audit"})
	sql := "SELECT * FROM zz"
	found := false
	for _, it := range query.CompletionItems(a, tab, sql, len(sql)) {
		if it.Label == "zzz_audit" {
			found = true
		}
	}
	if !found {
		t.Fatal("no completion for a table past the catalog cap")
	}
}

// System catalogs stay out of the empty-prefix list and come back once the
// user types a matching prefix.
func TestCompletionHidesSystemSchemasUntilTyped(t *testing.T) {
	a := liveApp(t)
	a.Deps.Metadata = nil
	driver := a.Drivers["mysql"]
	driver.UI.SystemSchemas = []string{"information_schema"}
	a.Drivers["mysql"] = driver
	tab := query.NewQueryTab(a, "1", "", "", "", "", "", "")
	tab.NsOptions.Set([]string{"information_schema", "appdb"})
	labels := func(sql string) map[string]bool {
		out := map[string]bool{}
		for _, it := range query.CompletionItems(a, tab, sql, len(sql)) {
			out[it.Label] = true
		}
		return out
	}
	empty := labels("SELECT * FROM ")
	if empty["information_schema"] || !empty["appdb"] {
		t.Fatalf("empty-prefix databases = %+v", empty)
	}
	typed := labels("SELECT * FROM inf")
	if !typed["information_schema"] {
		t.Fatalf("typed-prefix databases = %+v", typed)
	}
}

// A table load that outlives the request that started it refreshes the list
// for the caret's newest request.
func TestCompletionRefreshesWithLatestRequest(t *testing.T) {
	release := make(chan struct{})
	meta := &fakeMetadata{
		tablesWait: release,
		tables:     map[string][]dbdriver.TableInfo{"db": {{Name: "users"}}},
	}
	a := newTestApp(t, &fakeConnections{
		conns: []storage.ConnectionProfile{testConn("1", "Local", "")},
		live:  []string{"1"},
	})
	a.Deps.Metadata = meta
	selectConn(a, "1")
	tt := tester(a)
	tt.Frame()
	tab := query.NewQueryTab(a, "1", "SELECT * FROM ", "", "db", "", "", "")
	tt.Frame()
	if !tab.State.Focused() {
		if err := tt.Focus("Code editor"); err != nil {
			t.Fatalf("focus editor: %v", err)
		}
		tt.Frame()
	}
	end := len("SELECT * FROM ")
	tab.State.Select(end, end)
	tt.Frame()
	tt.Type("u")
	tt.Frame()
	tt.Type("s")
	tt.Frame()
	close(release)
	for i := 0; i < 50 && !tt.HasText("users"); i++ {
		tt.Advance(2 * time.Millisecond)
	}
	if !tt.HasText("users") {
		t.Fatalf("no users completion after the load: %q", tt.Texts())
	}
}

// An exact keyword outranks a matching snippet, as it did in the legacy
// engine; the editor's own fuzzy re-ranking must not favor "insert".
func TestCompletionOrderPrefersExactKeywordOverSnippet(t *testing.T) {
	a := liveApp(t)
	a.Deps.Metadata = nil
	tab := query.NewQueryTab(a, "1", "SELECT * FROM t WHERE xxx i", "", "db", "", "", "")
	tt := tester(a)
	tt.Frame()
	tt.Frame()
	if !tab.State.Focused() {
		if err := tt.Focus("Code editor"); err != nil {
			t.Fatalf("focus editor: %v", err)
		}
		tt.Frame()
	}
	end := len("SELECT * FROM t WHERE xxx i")
	tab.State.Select(end, end)
	tt.Frame()
	tt.Type("n")
	tt.Frame()
	tt.Frame()
	idxIN, idxInsert := -1, -1
	for i, text := range tt.Texts() {
		if text == "IN" && idxIN < 0 {
			idxIN = i
		}
		if text == "insert" && idxInsert < 0 {
			idxInsert = i
		}
	}
	if idxIN < 0 || idxInsert < 0 || idxIN > idxInsert {
		t.Fatalf("IN at %d, insert at %d: %q", idxIN, idxInsert, tt.Texts())
	}
}
