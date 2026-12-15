package query

import (
	"slices"
	"testing"

	"catdb/internal/dbdriver"
)

func TestSQLContextClauses(t *testing.T) {
	ui := dbdriver.UIDialect{IdentQuote: "`"}
	cases := []struct {
		name   string
		sql    string
		clause sqlClause
	}{
		{"table", "SELECT * FROM ", clauseTable},
		{"use", "USE ", clauseUse},
		{"insert columns", "INSERT INTO users (", clauseInsertColumns},
		{"update set", "UPDATE users SET ", clauseSet},
		{"join on", "SELECT * FROM users u JOIN orders o ON ", clauseOn},
		{"where", "SELECT * FROM users u WHERE ", clauseColumn},
		{"order by", "SELECT * FROM users u ORDER BY ", clauseOrderGroup},
		{"select list", "SELECT ", clauseSelectList},
		{"values", "INSERT INTO users (id) VALUES (", clauseValues},
	}
	for _, c := range cases {
		ctx := analyzeSQL(c.sql, len(c.sql), ui)
		if ctx.Clause != c.clause {
			t.Errorf("%s: clause = %v, want %v", c.name, ctx.Clause, c.clause)
		}
	}
}

func TestSQLContextAliasSlotAndAutoAlias(t *testing.T) {
	ui := dbdriver.UIDialect{IdentQuote: "`"}
	ctx := analyzeSQL("SELECT * FROM users ", len("SELECT * FROM users "), ui)
	if ctx.AliasSlot != "users" {
		t.Fatalf("alias slot = %q", ctx.AliasSlot)
	}
	ctx = analyzeSQL("SELECT * FROM ", len("SELECT * FROM "), ui)
	if !ctx.AutoAlias || ctx.Clause != clauseTable {
		t.Fatalf("auto alias = %v, clause = %v", ctx.AutoAlias, ctx.Clause)
	}
}

func TestSQLContextCTEAndSubqueryScope(t *testing.T) {
	ui := dbdriver.UIDialect{IdentQuote: "`"}
	sql := "WITH active AS (SELECT id, name FROM users) SELECT * FROM active WHERE "
	ctx := analyzeSQL(sql, len(sql), ui)
	if len(ctx.Refs) != 1 || ctx.Refs[0].Name != "active" {
		t.Fatalf("refs = %+v", ctx.Refs)
	}
	if !ctx.Refs[0].KnownColumns || !slices.Equal(ctx.Refs[0].Columns, []string{"id", "name"}) {
		t.Fatalf("cte columns = %+v", ctx.Refs[0])
	}

	sql = "SELECT * FROM (SELECT id FROM users) t WHERE "
	ctx = analyzeSQL(sql, len(sql), ui)
	if len(ctx.Refs) != 1 || ctx.Refs[0].Name != "t" {
		t.Fatalf("subquery refs = %+v", ctx.Refs)
	}
	if !slices.Equal(ctx.Refs[0].Columns, []string{"id"}) {
		t.Fatalf("subquery columns = %+v", ctx.Refs[0])
	}
}

func TestSQLContextSuppressionAndQuotes(t *testing.T) {
	ui := dbdriver.UIDialect{IdentQuote: "`", StringBackslashEscapes: true, HashComments: true}
	ctx := analyzeSQL("SELECT 'us", len("SELECT 'us"), ui)
	if !ctx.Suppressed {
		t.Fatal("a string literal should suppress completion")
	}
	ctx = analyzeSQL("SELECT 1 -- note", len("SELECT 1 -- note"), ui)
	if !ctx.Suppressed {
		t.Fatal("a line comment should suppress completion")
	}
	ctx = analyzeSQL("SELECT 1 # note", len("SELECT 1 # note"), ui)
	if !ctx.Suppressed {
		t.Fatal("a MySQL hash comment should suppress completion")
	}
	// Postgres treats # as an operator, not a comment.
	pg := dbdriver.UIDialect{IdentQuote: `"`}
	ctx = analyzeSQL("SELECT 1 # note", len("SELECT 1 # note"), pg)
	if ctx.Suppressed {
		t.Fatal("Postgres # should not start a comment")
	}
	ctx = analyzeSQL("SELECT * FROM `us", len("SELECT * FROM `us"), ui)
	if !ctx.Quoted || ctx.Prefix != "us" {
		t.Fatalf("quoted prefix = %q quoted=%v", ctx.Prefix, ctx.Quoted)
	}
	if ctx.From != len("SELECT * FROM `") {
		t.Fatalf("quoted prefix starts at %d", ctx.From)
	}
}

func TestGenerateAlias(t *testing.T) {
	if got := generateAlias("version_daily_stats", map[string]bool{}); got != "vds" {
		t.Fatalf("alias = %q", got)
	}
	if got := generateAlias("version_daily_stats_awaw", map[string]bool{}); got != "vdsa" {
		t.Fatalf("alias = %q", got)
	}
	if got := generateAlias("users", map[string]bool{}); got != "u" {
		t.Fatalf("alias = %q", got)
	}
	if got := generateAlias("users", map[string]bool{"u": true}); got != "us" {
		t.Fatalf("alias = %q", got)
	}
	if got := generateAlias("users", map[string]bool{"u": true, "us": true, "use": true, "user": true}); got != "u2" {
		t.Fatalf("alias fallback = %q", got)
	}
}

func TestSignatureHint(t *testing.T) {
	ui := dbdriver.UIDialect{Functions: []dbdriver.UIFunction{
		{Name: "CONCAT", Params: []string{"str", "str", "…"}},
		{Name: "NOW", NoArgs: true},
	}}
	if got := signatureHint("SELECT CONCAT(id, ", len("SELECT CONCAT(id, "), ui); got != "CONCAT(str, [str], …)" {
		t.Fatalf("signature = %q", got)
	}
	if got := signatureHint("SELECT NOW(", len("SELECT NOW("), ui); got != "" {
		t.Fatalf("no-arg signature = %q", got)
	}
	if got := signatureHint("SELECT CONCAT(id) ", len("SELECT CONCAT(id) "), ui); got != "" {
		t.Fatalf("closed call signature = %q", got)
	}
}

func TestSQLContextPostgresQuotedIdentifier(t *testing.T) {
	ui := dbdriver.UIDialect{IdentQuote: `"`}
	ctx := analyzeSQL(`SELECT * FROM "users`, len(`SELECT * FROM "users`), ui)
	if !ctx.Quoted || ctx.Prefix != "users" {
		t.Fatalf("quoted prefix = %q quoted=%v", ctx.Prefix, ctx.Quoted)
	}
}

func TestSQLContextBracketQuotedIdentifier(t *testing.T) {
	ui := dbdriver.UIDialect{IdentQuote: "["}
	ctx := analyzeSQL("SELECT * FROM [users", len("SELECT * FROM [users"), ui)
	if !ctx.Quoted || ctx.Prefix != "users" {
		t.Fatalf("quoted prefix = %q quoted=%v", ctx.Prefix, ctx.Quoted)
	}
	if tables := referencedTables("SELECT * FROM [users] u", len("SELECT * FROM [users] u"), patternsFor(syntaxFor(ui)), syntaxFor(ui)); len(tables) != 1 || tables[0].Name != "users" || tables[0].Alias != "u" {
		t.Fatalf("referenced = %+v", tables)
	}
}

func TestMatchScoreTiers(t *testing.T) {
	if matchScore("users", "users") <= matchScore("users", "use") || matchScore("users", "use") <= matchScore("users", "ers") {
		t.Fatal("exact > prefix > substring")
	}
	if matchScore("version_daily_stats", "vds") <= matchScore("version_daily_stats", "v") {
		t.Fatal("initials should outrank a plain prefix")
	}
	if matchScore("users", "sr") < 0 || matchScore("users", "zz") >= 0 {
		t.Fatal("subsequence match tiers")
	}
}

func TestRawNamedSnippet(t *testing.T) {
	got := rawNamedSnippet("SELECT ${columns} FROM ${table} WHERE ${columns} = $0")
	want := "SELECT ${1:columns} FROM ${2:table} WHERE ${1:columns} = $0"
	if got != want {
		t.Fatalf("snippet = %q, want %q", got, want)
	}
	if got := rawNamedSnippet("INSERT ${}"); got != "INSERT $0" {
		t.Fatalf("final stop = %q", got)
	}
}
