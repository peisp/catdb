package query

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/locales"
)

// genericKeywords is the static ANSI keyword catalog. Dialect-specific
// keywords, functions and snippets come from the driver's UIDialect.
var genericKeywords = []string{
	"SELECT", "FROM", "WHERE", "JOIN", "INNER JOIN", "LEFT JOIN", "RIGHT JOIN",
	"FULL JOIN", "CROSS JOIN", "ON", "AS", "AND", "OR", "NOT", "NULL", "IS", "IN",
	"BETWEEN", "LIKE", "ILIKE", "EXISTS", "ORDER BY", "GROUP BY", "HAVING", "LIMIT",
	"OFFSET", "UNION", "UNION ALL", "INTERSECT", "EXCEPT", "DISTINCT", "INSERT INTO",
	"VALUES", "UPDATE", "SET", "DELETE FROM", "CREATE TABLE", "CREATE INDEX",
	"CREATE VIEW", "CREATE DATABASE", "ALTER TABLE", "DROP TABLE", "DROP INDEX",
	"DROP VIEW", "DROP DATABASE", "TRUNCATE TABLE", "RENAME TABLE", "PRIMARY KEY",
	"FOREIGN KEY", "REFERENCES", "UNIQUE", "DEFAULT", "EXPLAIN", "CASE", "WHEN",
	"THEN", "ELSE", "END", "WITH", "RECURSIVE", "ASC", "DESC", "INTERVAL",
	"ADD COLUMN", "DROP COLUMN", "RENAME TO", "IF NOT EXISTS", "IF EXISTS",
	"START TRANSACTION", "COMMIT", "ROLLBACK", "FOR UPDATE", "PARTITION BY", "OVER",
	"INT", "BIGINT", "SMALLINT", "VARCHAR", "CHAR", "TEXT", "DATETIME", "TIMESTAMP",
	"DATE", "TIME", "DECIMAL", "FLOAT", "DOUBLE", "BOOLEAN", "JSON", "BINARY",
	"VARBINARY", "NOT NULL", "TRUE", "FALSE", "CONSTRAINT", "INDEX", "REPLACE INTO",
	"AUTO_INCREMENT", "ANALYZE", "DESCRIBE",
}

var highFrequencyKeywords = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "JOIN": true, "LEFT JOIN": true,
	"ORDER BY": true, "GROUP BY": true, "LIMIT": true, "AND": true, "OR": true,
	"AS": true, "ON": true, "INSERT INTO": true, "UPDATE": true, "DELETE FROM": true,
	"SET": true, "VALUES": true, "DISTINCT": true, "NOT": true, "NULL": true,
	"IN": true, "LIKE": true, "BETWEEN": true, "HAVING": true,
}

var preferredAfter = map[string][]string{
	"order":  {"BY"},
	"group":  {"BY"},
	"insert": {"INTO", "IGNORE"},
	"delete": {"FROM"},
	"inner":  {"JOIN"},
	"left":   {"JOIN", "OUTER JOIN"},
	"right":  {"JOIN", "OUTER JOIN"},
	"full":   {"JOIN"},
	"cross":  {"JOIN"},
	"is":     {"NULL", "NOT NULL"},
	"not":    {"NULL", "IN", "EXISTS", "LIKE", "BETWEEN"},
	"union":  {"ALL", "SELECT"},
	"create": {"TABLE", "INDEX", "VIEW", "DATABASE"},
	"drop":   {"TABLE", "INDEX", "VIEW", "DATABASE"},
	"alter":  {"TABLE"},
	"show":   {"TABLES", "DATABASES", "CREATE TABLE", "COLUMNS FROM", "INDEX FROM", "PROCESSLIST", "VARIABLES", "STATUS"},
	"select": {"DISTINCT"},
}

type snippetTemplate struct {
	label  string
	detail string
	body   string
}

var genericSnippets = []snippetTemplate{
	{"select", "SELECT … FROM …", "SELECT ${columns} FROM ${table}$0"},
	{"selectw", "SELECT … FROM … WHERE", "SELECT ${columns}\nFROM ${table}\nWHERE ${condition}$0"},
	{"count", "SELECT COUNT(*) FROM …", "SELECT COUNT(*) FROM ${table}$0"},
	{"insert", "INSERT INTO …", "INSERT INTO ${table} (${columns})\nVALUES (${values})$0"},
	{"update", "UPDATE … SET … WHERE", "UPDATE ${table}\nSET ${col} = ${value}\nWHERE ${condition}$0"},
	{"delete", "DELETE FROM … WHERE", "DELETE FROM ${table}\nWHERE ${condition}$0"},
	{"join", "JOIN … ON …", "JOIN ${table} ON ${left} = ${right}$0"},
	{"leftjoin", "LEFT JOIN … ON …", "LEFT JOIN ${table} ON ${left} = ${right}$0"},
	{"cte", "WITH … AS ( … )", "WITH ${name} AS (\n  SELECT ${columns}\n  FROM ${table}\n)\nSELECT *\nFROM ${name}$0"},
	{"groupby", "GROUP BY …", "GROUP BY ${columns}$0"},
	{"orderby", "ORDER BY … ASC|DESC", "ORDER BY ${columns} ${direction}$0"},
	{"case", "CASE WHEN … THEN … ELSE … END", "CASE WHEN ${cond} THEN ${value} ELSE ${other} END$0"},
	{"exists", "EXISTS ( SELECT 1 … )", "EXISTS (\n  SELECT 1 FROM ${table} WHERE ${condition}\n)$0"},
}

const (
	prioColumn   = 180
	prioTable    = 160
	prioDatabase = 120
	prioFunction = 90
	prioAlias    = 60
)

// installCompletion wires schema-aware completion into a query tab.
func installCompletion(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || t.State == nil {
		return
	}
	if t.Completion == nil {
		t.Completion = wtab.NewCompletionCatalog()
	}
	installCompletionTriggers(a, t)
	installHover(a, t)
	loadCompletionTables(a, t)
	t.State.OnCompletion = func(r editor.CompletionRequest) { complete(a, t, r) }
}

// Dismiss the menu and forget its request together. Metadata arriving
// after Run or Explain must not reopen suggestions over the results.
func dismissCompletion(t *wtab.WorkspaceTab) {
	if t.Completion != nil {
		t.Completion.Pending = nil
	}
	t.State.ShowCompletions(-1, nil)
}

// installCompletionTriggers opens completions after separators the editor
// does not trigger on by itself (space, comma, parenthesis, equals), and
// after Enter/Tab accepts a completion or a keyword, when the new context
// strongly implies the next token.
func installCompletionTriggers(a *core.App, t *wtab.WorkspaceTab) {
	prev := t.State.OnInput
	t.State.OnInput = func(ev editor.InputEvent) bool {
		if prev != nil && prev(ev) {
			return true
		}
		trigger := false
		switch ev.Kind {
		case editor.InputText:
			if strings.ContainsFunc(ev.Text, func(r rune) bool {
				return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$'
			}) {
				// Ask again when the word grows: the context and the
				// matching catalog are rebuilt for the new prefix, as
				// the editor only re-filters the list it already has.
				t.State.ShowCompletions(-1, nil)
			}
			trigger = strings.ContainsFunc(ev.Text, func(r rune) bool {
				return unicode.IsSpace(r) || r == '(' || r == ',' || r == '='
			})
		case editor.InputKeyDown:
			if ev.Key == ui.KeyEscape && t.Completion != nil {
				t.Completion.Pending = nil
			}
			trigger = ev.Mods == 0 && (ev.Key == ui.KeyEnter || ev.Key == ui.KeyTab)
		}
		if trigger {
			seq := t.RunSeq
			core.Post(a, func() {
				if seq == t.RunSeq {
					autoOpenCompletion(a, t)
				}
			})
		}
		return false
	}
}

func autoOpenCompletion(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || t.State == nil || t.Buffer == nil || !t.State.Focused() {
		return
	}
	if t.State.SelectedText() != "" {
		return
	}
	sql := t.Buffer.String()
	caret := t.State.Cursor()
	ctx := analyzeSQL(sql, caret, core.UIDialect(a, t.ConnID))
	if !sqlAutoOpen(ctx) || ctx.Prefix != "" {
		return
	}
	complete(a, t, editor.CompletionRequest{
		Offset:  caret,
		Prefix:  ctx.Prefix,
		Version: t.State.Version(),
	})
}

// loadCompletionTables caches the tab database's tables and views.
func loadCompletionTables(a *core.App, t *wtab.WorkspaceTab) {
	loadCompletionScope(a, t, t.Db, t.Schema)
}

// loadCompletionScope reads a scope's tables and views once, then asks for
// completion again when a request is still waiting for them.
func loadCompletionScope(a *core.App, t *wtab.WorkspaceTab, db, schema string) {
	if a.Deps.Metadata == nil || t == nil || t.ConnID == "" || a.Ctx.Load() == nil || !a.M.Live.PeekHas(t.ConnID) {
		return
	}
	if t.Completion == nil {
		t.Completion = wtab.NewCompletionCatalog()
	}
	key := wtab.ScopeKey(db, schema)
	scope := t.Completion.Scope(db, schema)
	if scope.TablesLoaded || t.Completion.Loads[key] {
		return
	}
	t.Completion.Loads[key] = true
	meta := a.Deps.Metadata
	connID, tabID := t.ConnID, t.Id
	go func() {
		tables, _ := meta.ListTables(context.Background(), connID, db, schema)
		views, _ := meta.ListViews(context.Background(), connID, db, schema)
		combined := make([]wtab.CompletionTable, 0, len(tables)+len(views))
		seen := map[string]bool{}
		for _, tb := range tables {
			lower := strings.ToLower(tb.Name)
			if seen[lower] {
				continue
			}
			seen[lower] = true
			combined = append(combined, wtab.CompletionTable{Name: tb.Name, Comment: tb.Comment})
		}
		for _, v := range views {
			lower := strings.ToLower(v.Name)
			if seen[lower] {
				continue
			}
			seen[lower] = true
			combined = append(combined, wtab.CompletionTable{Name: v.Name, View: true, Comment: v.Comment})
		}
		core.Post(a, func() {
			if core.TabByID(a, tabID) == nil {
				return
			}
			delete(t.Completion.Loads, key)
			scope.Tables = combined
			scope.TablesLoaded = true
			if pending := latestCompletionRequest(t); completionRequestCurrent(a, t, pending) {
				complete(a, t, *pending)
			}
		})
	}()
}

// loadCompletionColumns reads one table's columns once.
func loadCompletionColumns(a *core.App, t *wtab.WorkspaceTab, db, schema, table string) {
	if a.Deps.Metadata == nil || t == nil || t.ConnID == "" || a.Ctx.Load() == nil || !a.M.Live.PeekHas(t.ConnID) {
		return
	}
	if t.Completion == nil {
		t.Completion = wtab.NewCompletionCatalog()
	}
	scope := t.Completion.Scope(db, schema)
	lower := strings.ToLower(table)
	if _, ok := scope.Columns[lower]; ok || scope.ColumnLoads[lower] {
		return
	}
	scope.ColumnLoads[lower] = true
	meta := a.Deps.Metadata
	connID, tabID := t.ConnID, t.Id
	go func() {
		cols, _ := meta.ListColumns(context.Background(), connID, db, schema, table)
		core.Post(a, func() {
			if core.TabByID(a, tabID) == nil {
				return
			}
			delete(scope.ColumnLoads, lower)
			scope.Columns[lower] = cols
			if pending := latestCompletionRequest(t); completionRequestCurrent(a, t, pending) {
				complete(a, t, *pending)
			}
		})
	}()
}

// completionRequestCurrent reports whether the request may still show its
// completions: the same tab, the same text version, the same caret, focused.
func completionRequestCurrent(a *core.App, t *wtab.WorkspaceTab, req *editor.CompletionRequest) bool {
	if req == nil || core.TabByID(a, t.Id) == nil {
		return false
	}
	return t.State.Version() == req.Version && t.State.Cursor() == req.Offset && t.State.Focused()
}

// latestCompletionRequest prefers the tab's newest request when a metadata
// load was started by an older one (the user kept typing while it ran).
func latestCompletionRequest(t *wtab.WorkspaceTab) *editor.CompletionRequest {
	if t.Completion == nil {
		return nil
	}
	return t.Completion.Pending
}

// complete answers the editor's completion request.
func complete(a *core.App, t *wtab.WorkspaceTab, r editor.CompletionRequest) {
	if t == nil || t.State == nil || t.Buffer == nil {
		return
	}
	if t.Completion == nil {
		t.Completion = wtab.NewCompletionCatalog()
	}
	t.Completion.Pending = &r
	sql := t.Buffer.String()
	ctx := analyzeSQL(sql, r.Offset, core.UIDialect(a, t.ConnID))
	start := r.Offset - len(r.Prefix)
	if start < 0 {
		start = 0
	}
	if ctx.Suppressed {
		t.State.ShowCompletions(start, nil)
		return
	}
	c := newCompleter(a, t, sql, ctx, &r)
	t.State.ShowCompletions(start, c.build())
}

// CompletionItems builds the candidates for sql at offset. It is the
// synchronous view of the completion engine, used by tests and callers
// that need the list without an editor request.
func CompletionItems(a *core.App, t *wtab.WorkspaceTab, sql string, offset int) []editor.Completion {
	if t == nil {
		return nil
	}
	if t.Completion == nil {
		t.Completion = wtab.NewCompletionCatalog()
	}
	ctx := analyzeSQL(sql, offset, core.UIDialect(a, t.ConnID))
	if ctx.Suppressed {
		return nil
	}
	return newCompleter(a, t, sql, ctx, nil).build()
}

// SQLCompletionItems returns the static keyword candidates.
func SQLCompletionItems() []editor.Completion {
	out := make([]editor.Completion, 0, len(genericKeywords))
	for _, kw := range genericKeywords {
		out = append(out, editor.Completion{Label: kw, Kind: editor.CompletionKeyword, Insert: kw + " "})
	}
	return out
}

// QualifierBefore returns the identifier before the dot ending at caret.
func QualifierBefore(sql string, caret int) string {
	ctx := analyzeSQL(sql, caret, dbdriver.UIDialect{})
	if len(ctx.Qualifier) == 0 {
		return ""
	}
	return ctx.Qualifier[len(ctx.Qualifier)-1]
}

// tableForQualifier resolves `qualifier.` to a table named earlier in the
// statement, through an alias when one was given ("FROM users u" → u).
func tableForQualifier(sql string, caret int, qualifier string) string {
	ctx := analyzeSQL(sql, caret, dbdriver.UIDialect{})
	for _, ref := range ctx.Refs {
		if strings.EqualFold(qualifier, ref.Alias) && ref.Alias != "" || strings.EqualFold(qualifier, ref.Name) {
			return ref.Name
		}
	}
	return ""
}

// QualifiedTableFor returns the table a `qualifier.` at offset refers to.
func QualifiedTableFor(sql string, offset int) string {
	qualifier := QualifierBefore(sql, offset)
	if qualifier == "" {
		return ""
	}
	return tableForQualifier(sql, offset, qualifier)
}

// ReferencedTables lists the tables the statement names in FROM / JOIN before
// caret, in order and without duplicates.
func ReferencedTables(sql string, caret int) []string {
	ctx := analyzeSQL(sql, caret, dbdriver.UIDialect{})
	var out []string
	seen := map[string]bool{}
	for _, ref := range ctx.Refs {
		key := strings.ToLower(ref.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ref.Name)
	}
	return out
}

// --- the completion engine -------------------------------------------------

type scoredCompletion struct {
	item  editor.Completion
	score int
}

type completer struct {
	a      *core.App
	t      *wtab.WorkspaceTab
	sql    string
	ctx    *sqlContext
	ui     dbdriver.UIDialect
	syntax sqlSyntax
	prefix string
	items  []scoredCompletion
}

func newCompleter(a *core.App, t *wtab.WorkspaceTab, sql string, ctx *sqlContext, req *editor.CompletionRequest) *completer {
	uiDialect := core.UIDialect(a, t.ConnID)
	prefix := ctx.Prefix
	if req != nil {
		prefix = req.Prefix
	}
	return &completer{a: a, t: t, sql: sql, ctx: ctx, ui: uiDialect, syntax: syntaxFor(uiDialect), prefix: prefix}
}

func (c *completer) add(item editor.Completion, base int) {
	c.items = append(c.items, scoredCompletion{item: item, score: base})
}

func (c *completer) addScore(item editor.Completion, score int) {
	c.items = append(c.items, scoredCompletion{item: item, score: score})
}

func (c *completer) finish() []editor.Completion {
	matched := c.items[:0]
	for _, sc := range c.items {
		text := sc.item.FilterText
		if text == "" {
			text = sc.item.Label
		}
		m := matchScore(text, c.prefix)
		if m < 0 {
			continue
		}
		sc.score += m
		matched = append(matched, sc)
	}
	c.items = matched
	sort.SliceStable(c.items, func(i, j int) bool { return c.items[i].score > c.items[j].score })
	seen := map[string]bool{}
	out := make([]editor.Completion, 0, len(c.items))
	for _, sc := range c.items {
		key := strconv.Itoa(int(sc.item.Kind)) + ":" + sc.item.Label
		if seen[key] {
			continue
		}
		seen[key] = true
		item := sc.item
		if c.prefix != "" {
			// The candidates were already matched and ranked here. Give the
			// editor the typed prefix as the filter text so its own fuzzy
			// ranking scores every item alike and keeps this order, instead
			// of re-scoring labels (lowercase snippets would otherwise
			// outrank exact keywords such as IN).
			item.FilterText = c.prefix
		}
		out = append(out, item)
		if len(out) >= 300 {
			break
		}
	}
	return out
}

func (c *completer) build() []editor.Completion {
	ctx := c.ctx
	if ctx == nil || ctx.Suppressed {
		return nil
	}
	if len(ctx.Qualifier) > 0 {
		c.buildQualified()
		return c.finish()
	}
	if ctx.AliasSlot != "" {
		c.addAliasSlot()
	}
	switch ctx.Clause {
	case clauseUse:
		c.addDatabases(1000)
	case clauseTable:
		c.addCurrentTables(0)
		c.addDatabases(0)
		c.addCTENames()
	case clauseInsertColumns:
		c.addInsertColumns()
	case clauseValues:
		c.addFunctions()
		c.addLiteralValues()
	case clauseSet:
		c.addSetColumns()
	case clauseOn:
		c.addJoinConditions()
		c.addScopeColumns(1500)
		c.addKeywords()
	case clauseOrderGroup:
		c.addSelectAliases()
		c.addScopeColumns(2000)
		c.addKeywords()
	case clauseSelectList:
		c.addScopeColumns(2000)
		c.addStarExpansions()
		c.addComparisonValues()
		c.addFunctions()
		c.addKeywords()
		c.addSnippets()
	case clauseColumn:
		c.addScopeColumns(2000)
		c.addComparisonValues()
		c.addFunctions()
		c.addKeywords()
		c.addSnippets()
	default:
		c.addKeywords()
		c.addSnippets()
		c.addFunctions()
		c.addScopeColumns(0)
	}
	return c.finish()
}

// --- metadata resolution ---------------------------------------------------

func (c *completer) currentScope() (string, string) {
	return c.t.Db, c.t.Schema
}

func (c *completer) allDatabases() []string {
	seen := map[string]bool{}
	var out []string
	add := func(db string) {
		if db == "" {
			return
		}
		key := strings.ToLower(db)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, db)
	}
	add(c.t.Db)
	for _, db := range c.t.NsOptions.Peek() {
		add(db)
	}
	if c.a.Tree != nil && c.a.Tree.ConnID == c.t.ConnID {
		for _, n := range c.a.Tree.Roots.Get() {
			if n.Kind == core.TreeDatabase {
				add(n.Db)
			}
		}
	}
	return out
}

// visibleDatabases applies the object tree's database filter to suggestions,
// keeping the tab's current database visible.
func (c *completer) visibleDatabases() []string {
	return NamespaceOptions(c.a, c.t)
}

func (c *completer) findDatabase(name string) (string, bool) {
	for _, db := range c.allDatabases() {
		if strings.EqualFold(db, name) {
			return db, true
		}
	}
	return "", false
}

func (c *completer) findSchema(name string) (string, bool) {
	for _, schema := range c.t.NsSchemas.Peek() {
		if strings.EqualFold(schema, name) {
			return schema, true
		}
	}
	return "", false
}

// scopeForQualifier maps a qualifier part to a database/schema scope. With a
// schema level the schema is tried first, as `public.users` is a schema table
// there; otherwise the name is a database.
func (c *completer) scopeForQualifier(name string) (string, string, bool) {
	if core.DriverCaps(c.a, c.t.ConnID).Schemas {
		if schema, ok := c.findSchema(name); ok {
			return c.t.Db, schema, true
		}
	}
	if db, ok := c.findDatabase(name); ok {
		return db, "", true
	}
	if schema, ok := c.findSchema(name); ok {
		return c.t.Db, schema, true
	}
	return "", "", false
}

func (c *completer) scopeForTarget(db string) (string, string, bool) {
	if db == "" {
		db, schema := c.currentScope()
		return db, schema, true
	}
	return c.scopeForQualifier(db)
}

func (c *completer) ensureScope(db, schema string) {
	loadCompletionScope(c.a, c.t, db, schema)
}

func (c *completer) ensureColumns(db, schema, table string) {
	loadCompletionColumns(c.a, c.t, db, schema, table)
}

func (c *completer) scopeTables(db, schema string) ([]wtab.CompletionTable, bool) {
	scope := c.t.Completion.LookupScope(db, schema)
	if scope == nil || !scope.TablesLoaded {
		c.ensureScope(db, schema)
		return nil, false
	}
	return scope.Tables, true
}

func (c *completer) tableColumns(db, schema, table string) ([]dbdriver.ColumnMeta, bool) {
	scope := c.t.Completion.LookupScope(db, schema)
	if scope == nil || !scope.TablesLoaded {
		c.ensureScope(db, schema)
		return nil, false
	}
	tb, ok := scope.LookupTable(table)
	if !ok {
		return nil, false
	}
	cols, loaded := scope.ColumnsOf(tb.Name)
	if !loaded {
		c.ensureColumns(db, schema, tb.Name)
		return nil, false
	}
	return cols, true
}

func (c *completer) columnsForRef(ref refTable) ([]dbdriver.ColumnMeta, bool) {
	if ref.KnownColumns {
		cols := make([]dbdriver.ColumnMeta, 0, len(ref.Columns))
		for _, name := range ref.Columns {
			cols = append(cols, dbdriver.ColumnMeta{Name: name, Nullable: true})
		}
		return cols, true
	}
	var db, schema string
	var ok bool
	if ref.DB == "" {
		db, schema = c.currentScope()
		ok = true
	} else {
		db, schema, ok = c.scopeForQualifier(ref.DB)
	}
	if !ok {
		return nil, false
	}
	return c.tableColumns(db, schema, ref.Name)
}

type resolvedRef struct {
	ref  refTable
	cols []dbdriver.ColumnMeta
}

func (c *completer) resolvedRefs() []resolvedRef {
	var out []resolvedRef
	seen := map[string]bool{}
	for _, ref := range c.ctx.Refs {
		cols, ok := c.columnsForRef(ref)
		if !ok {
			continue
		}
		key := strings.ToLower(strings.Join([]string{ref.DB, ref.Name, ref.Alias}, "\x00"))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, resolvedRef{ref: ref, cols: cols})
	}
	return out
}

// --- identifiers, aliases and snippets --------------------------------------

func (c *completer) quoteIdentifier(name string) string {
	if c.ctx.Quoted {
		if !c.ctx.QuoteClose {
			return name + c.syntax.close
		}
		return name
	}
	if isSimpleIdentifier(name) {
		return name
	}
	closeQuote := c.syntax.close
	inner := strings.ReplaceAll(name, closeQuote, closeQuote+closeQuote)
	return c.syntax.open + inner + closeQuote
}

func isSimpleIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		switch {
		case r == '_' || r == '$':
		case unicode.IsLetter(r):
		case unicode.IsDigit(r) && i > 0:
		default:
			return false
		}
	}
	return true
}

func splitWords(s string) []string {
	var words []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			words = append(words, strings.ToLower(cur.String()))
			cur.Reset()
		}
	}
	runes := []rune(s)
	for i, r := range runes {
		if r == '_' || unicode.IsSpace(r) {
			flush()
			continue
		}
		if i > 0 && unicode.IsUpper(r) && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1])) {
			flush()
		}
		cur.WriteRune(r)
	}
	flush()
	return words
}

// matchScore ranks how well label matches the typed prefix, with the legacy
// completion engine's tiers: exact > initials > prefix > substring >
// subsequence. A negative score means no match.
func matchScore(label, prefix string) int {
	if prefix == "" {
		return 0
	}
	l := strings.ToLower(label)
	p := strings.ToLower(prefix)
	n := len([]rune(label))
	if l == p {
		return 3000 - n
	}
	words := splitWords(label)
	if len(words) > 1 {
		var b strings.Builder
		for _, w := range words {
			for _, r := range w {
				b.WriteRune(r)
				break
			}
		}
		initials := b.String()
		if initials == p {
			return 2800 - n
		}
		if strings.HasPrefix(initials, p) {
			return 2400 - n
		}
	}
	if strings.HasPrefix(l, p) {
		return 2000 - n
	}
	if idx := strings.Index(l, p); idx > 0 {
		boundary := 0
		if l[idx-1] == ' ' || l[idx-1] == '_' || l[idx-1] == '.' {
			boundary = 100
		}
		return 900 + boundary - n
	}
	ti, gaps, first := 0, 0, -1
	for i := 0; i < len(l) && ti < len(p); i++ {
		if l[i] == p[ti] {
			if first < 0 {
				first = i
			}
			ti++
		} else if ti > 0 {
			gaps++
		}
	}
	if ti < len(p) {
		return -1
	}
	if gaps < len(p) {
		return 1200 - gaps*10 - first*2 - n
	}
	score := 400 - gaps*20 - n
	if score < 1 {
		score = 1
	}
	return score
}

func aliasCandidates(name string) []string {
	words := splitWords(name)
	var out []string
	add := func(s string) {
		if s == "" {
			return
		}
		for _, x := range out {
			if x == s {
				return
			}
		}
		out = append(out, s)
	}
	if len(words) > 1 {
		var b strings.Builder
		for _, w := range words {
			for _, r := range w {
				b.WriteRune(r)
				break
			}
		}
		initials := b.String()
		if len(initials) >= 2 {
			add(initials)
			if len(initials) >= 3 {
				add(initials[:3])
			}
			add(initials[:2])
		}
	}
	if len(words) > 0 {
		w0 := words[0]
		for n := 1; n <= 3 && n <= len(w0); n++ {
			add(w0[:n])
		}
	}
	return out
}

// generateAlias picks the next free alias for a table, preferring its word
// initials (version_daily_stats → vds) and falling back to shorter prefixes
// and numbered suffixes.
func generateAlias(name string, existing map[string]bool) string {
	cands := aliasCandidates(name)
	for _, c := range cands {
		if !aliasBlocklist[c] && !existing[strings.ToLower(c)] {
			return c
		}
	}
	base := "t"
	if len(cands) > 0 {
		base = cands[0]
	}
	for i := 2; i < 100; i++ {
		c := base + strconv.Itoa(i)
		if !existing[strings.ToLower(c)] {
			return c
		}
	}
	return base
}

func (c *completer) existingAliases() map[string]bool {
	out := map[string]bool{}
	for _, ref := range c.ctx.Refs {
		if ref.Alias != "" {
			out[strings.ToLower(ref.Alias)] = true
		}
	}
	return out
}

func (c *completer) addAliasSlot() {
	existing := c.existingAliases()
	if p := strings.ToLower(c.prefix); p != "" {
		delete(existing, p)
	}
	alias := generateAlias(c.ctx.AliasSlot, existing)
	c.add(editor.Completion{
		Label:  alias,
		Kind:   editor.CompletionVariable,
		Detail: locales.WorkspaceAliasFor(c.ctx.AliasSlot),
		Insert: alias + " ",
	}, 1700+prioAlias)
}

func rawNamedSnippet(body string) string {
	var b strings.Builder
	ids := map[string]int{}
	next := 1
	for i := 0; i < len(body); {
		if body[i] == '$' && i+1 < len(body) && body[i+1] == '{' {
			end := strings.IndexByte(body[i+2:], '}')
			if end >= 0 {
				name := body[i+2 : i+2+end]
				if name == "" {
					b.WriteString("$0")
					i += 3
					continue
				}
				if _, ok := ids[name]; !ok {
					ids[name] = next
					next++
				}
				b.WriteString("${")
				b.WriteString(strconv.Itoa(ids[name]))
				b.WriteString(":")
				b.WriteString(name)
				b.WriteString("}")
				i += 2 + end + 1
				continue
			}
		}
		b.WriteByte(body[i])
		i++
	}
	return b.String()
}

func (c *completer) addSnippets() {
	if c.prefix == "" {
		return
	}
	exact := strings.ToLower(c.prefix)
	addSnippet := func(label, detail, body string) {
		parsed, err := editor.ParseSnippet(rawNamedSnippet(body))
		if err != nil {
			return
		}
		score := -50
		if strings.ToLower(label) == exact {
			score = 1500
		}
		c.add(editor.Completion{
			Label:   label,
			Kind:    editor.CompletionSnippet,
			Detail:  detail,
			Snippet: parsed,
		}, score)
	}
	for _, s := range genericSnippets {
		addSnippet(s.label, s.detail, s.body)
	}
	for _, s := range c.ui.Snippets {
		addSnippet(s.Label, s.Detail, s.Body)
	}
}

// --- candidate builders ----------------------------------------------------

func (c *completer) addTables(tables []wtab.CompletionTable, base int) {
	existing := c.existingAliases()
	n := 0
	for _, tb := range tables {
		if n >= 200 {
			break
		}
		if matchScore(tb.Name, c.prefix) < 0 {
			continue
		}
		n++
		item := editor.Completion{Label: tb.Name, Kind: editor.CompletionType, Documentation: tb.Comment}
		if tb.View {
			item.Detail = locales.WorkspaceTableKindView()
		}
		apply := c.quoteIdentifier(tb.Name)
		if c.ctx.AutoAlias && !c.ctx.Quoted {
			apply += " " + generateAlias(tb.Name, existing)
		}
		item.Insert = apply
		c.add(item, base+prioTable)
	}
}

func (c *completer) addCurrentTables(base int) {
	db, schema := c.currentScope()
	tables, ok := c.scopeTables(db, schema)
	if !ok {
		return
	}
	c.addTables(tables, base)
}

func (c *completer) addCTENames() {
	for _, ref := range c.ctx.Refs {
		if !ref.KnownColumns {
			continue
		}
		c.add(editor.Completion{
			Label:  ref.Name,
			Kind:   editor.CompletionType,
			Insert: c.quoteIdentifier(ref.Name),
		}, 1000+prioTable)
	}
}

func (c *completer) addDatabases(base int) {
	system := map[string]bool{}
	for _, name := range c.ui.SystemSchemas {
		system[strings.ToLower(name)] = true
	}
	for _, db := range c.visibleDatabases() {
		if c.prefix == "" && system[strings.ToLower(db)] {
			continue
		}
		c.add(editor.Completion{
			Label:  db,
			Kind:   editor.CompletionModule,
			Insert: c.quoteIdentifier(db),
		}, base+prioDatabase)
	}
}

func (c *completer) addKeywords() {
	if preferred := preferredAfter[c.ctx.LastWord]; len(preferred) > 0 {
		for i, kw := range preferred {
			c.add(editor.Completion{Label: kw, Kind: editor.CompletionKeyword, Insert: kw + " "}, 1800-i*10)
		}
	}
	add := func(kw string) {
		base := 0
		if highFrequencyKeywords[strings.ToUpper(kw)] {
			base = 100
		}
		c.add(editor.Completion{Label: kw, Kind: editor.CompletionKeyword, Insert: kw + " "}, base)
	}
	for _, kw := range genericKeywords {
		add(kw)
	}
	for _, kw := range c.ui.Keywords {
		add(kw)
	}
}

func (c *completer) addFunctions() {
	for _, fn := range c.ui.Functions {
		item := editor.Completion{
			Label:         fn.Name,
			Kind:          editor.CompletionFunction,
			Detail:        fn.Category,
			Documentation: fn.Info,
		}
		if fn.NoArgs {
			item.Insert = fn.Name + "()"
		} else {
			var params []string
			for _, p := range fn.Params {
				if p == "" || p == "…" {
					continue
				}
				params = append(params, p)
			}
			var source string
			if len(params) == 0 {
				source = fn.Name + "(${1})"
			} else {
				var b strings.Builder
				b.WriteString(fn.Name)
				b.WriteString("(")
				for i, p := range params {
					if i > 0 {
						b.WriteString(", ")
					}
					b.WriteString("${")
					b.WriteString(strconv.Itoa(i + 1))
					b.WriteString(":")
					b.WriteString(p)
					b.WriteString("}")
				}
				b.WriteString(")")
				source = b.String()
			}
			if parsed, err := editor.ParseSnippet(source); err == nil {
				item.Snippet = parsed
			} else {
				item.Insert = fn.Name + "()"
			}
		}
		c.add(item, prioFunction)
	}
}

func (c *completer) addLiteralValues() {
	for _, kw := range []string{"NULL", "DEFAULT", "TRUE", "FALSE"} {
		c.add(editor.Completion{Label: kw, Kind: editor.CompletionKeyword, Insert: kw}, 100)
	}
}

func columnDetail(col dbdriver.ColumnMeta, tableHint string) string {
	var parts []string
	typ := col.NativeType
	if typ == "" {
		typ = string(col.LogicalType)
	}
	if typ != "" {
		parts = append(parts, typ)
	}
	if col.IsPrimaryKey {
		parts = append(parts, "PK")
	} else if !col.Nullable {
		parts = append(parts, "NOT NULL")
	}
	if tableHint != "" {
		parts = append(parts, tableHint)
	}
	return strings.Join(parts, " · ")
}

func (c *completer) columnCompletion(col dbdriver.ColumnMeta, label, insert, tableHint string) editor.Completion {
	return editor.Completion{
		Label:         label,
		Kind:          editor.CompletionField,
		Detail:        columnDetail(col, tableHint),
		Documentation: col.Comment,
		Insert:        insert,
	}
}

func (c *completer) addScopeColumns(base int) {
	resolved := c.resolvedRefs()
	if len(resolved) == 0 {
		return
	}
	freq := map[string]int{}
	for _, r := range resolved {
		for _, col := range r.cols {
			freq[strings.ToLower(col.Name)]++
		}
	}
	multi := len(resolved) > 1
	for _, r := range resolved {
		qual := r.ref.Alias
		if qual == "" {
			qual = r.ref.Name
		}
		for _, col := range r.cols {
			ambiguous := freq[strings.ToLower(col.Name)] > 1
			keyBoost := 0
			lower := strings.ToLower(col.Name)
			if col.IsPrimaryKey || lower == "id" || strings.HasSuffix(lower, "_id") {
				keyBoost = 300
			}
			hint := ""
			if multi {
				hint = r.ref.Name
			}
			if ambiguous && multi {
				label := qual + "." + col.Name
				item := c.columnCompletion(col, label, c.quoteIdentifier(qual)+"."+c.quoteIdentifier(col.Name), r.ref.Name)
				c.add(item, base+prioColumn+keyBoost)
			} else {
				item := c.columnCompletion(col, col.Name, c.quoteIdentifier(col.Name), hint)
				c.add(item, base+prioColumn+keyBoost)
			}
		}
	}
}

func (c *completer) addQualifiedColumns(cols []dbdriver.ColumnMeta) {
	for _, col := range cols {
		c.add(c.columnCompletion(col, col.Name, c.quoteIdentifier(col.Name), ""), 2000+prioColumn)
	}
}

func (c *completer) addStarExpansions() {
	if c.prefix != "" {
		return
	}
	resolved := c.resolvedRefs()
	if len(resolved) == 0 {
		return
	}
	multi := len(resolved) > 1
	for _, r := range resolved {
		if len(r.cols) == 0 {
			continue
		}
		qual := r.ref.Alias
		if qual == "" {
			qual = r.ref.Name
		}
		parts := make([]string, 0, len(r.cols))
		for _, col := range r.cols {
			if multi {
				parts = append(parts, c.quoteIdentifier(qual)+"."+c.quoteIdentifier(col.Name))
			} else {
				parts = append(parts, c.quoteIdentifier(col.Name))
			}
		}
		expansion := strings.Join(parts, ", ")
		preview := expansion
		if len([]rune(preview)) > 60 {
			preview = string([]rune(preview)[:57]) + "…"
		}
		c.addScore(editor.Completion{
			Label:  qual + ".*",
			Kind:   editor.CompletionText,
			Detail: locales.WorkspaceCompletionColumns(strconv.Itoa(len(r.cols))) + ": " + preview,
			Insert: expansion,
		}, 1900)
	}
}

func (c *completer) addJoinConditions() {
	resolved := c.resolvedRefs()
	if len(resolved) < 2 {
		return
	}
	target := resolved[len(resolved)-1]
	targetQual := c.quoteIdentifier(qualifierOf(target.ref))
	var conds []string
	add := func(cond string) {
		for _, x := range conds {
			if x == cond {
				return
			}
		}
		conds = append(conds, cond)
	}
	singular := func(n string) string {
		n = strings.ToLower(n)
		return strings.TrimSuffix(n, "s")
	}
	for _, other := range resolved[:len(resolved)-1] {
		otherQual := c.quoteIdentifier(qualifierOf(other.ref))
		otherCols := map[string]bool{}
		for _, col := range other.cols {
			otherCols[strings.ToLower(col.Name)] = true
		}
		for _, col := range target.cols {
			n := strings.ToLower(col.Name)
			if strings.HasSuffix(n, "_id") && otherCols["id"] && strings.HasSuffix(singular(other.ref.Name), strings.TrimSuffix(n, "_id")) {
				add(targetQual + "." + c.quoteIdentifier(col.Name) + " = " + otherQual + ".id")
			}
		}
		for _, col := range other.cols {
			n := strings.ToLower(col.Name)
			if strings.HasSuffix(n, "_id") && strings.HasSuffix(singular(target.ref.Name), strings.TrimSuffix(n, "_id")) {
				add(targetQual + ".id = " + otherQual + "." + c.quoteIdentifier(col.Name))
			}
		}
		for _, col := range target.cols {
			n := strings.ToLower(col.Name)
			if n != "id" && !strings.HasSuffix(n, "_id") && otherCols[n] {
				add(targetQual + "." + c.quoteIdentifier(col.Name) + " = " + otherQual + "." + c.quoteIdentifier(col.Name))
			}
		}
	}
	if len(conds) > 5 {
		conds = conds[:5]
	}
	for i, cond := range conds {
		c.addScore(editor.Completion{
			Label:  cond,
			Kind:   editor.CompletionText,
			Detail: locales.WorkspaceCompletionJoinCondition(),
			Insert: cond,
		}, 2600-i)
	}
}

func qualifierOf(ref refTable) string {
	if ref.Alias != "" {
		return ref.Alias
	}
	return ref.Name
}

func (c *completer) addComparisonValues() {
	if c.ctx.Comparison == "" {
		return
	}
	parts := strings.Split(c.ctx.Comparison, ".")
	colName := parts[len(parts)-1]
	targetLower := strings.ToLower(colName)
	typ := ""
	for _, r := range c.resolvedRefs() {
		for _, col := range r.cols {
			if strings.EqualFold(col.Name, targetLower) {
				typ = col.NativeType
				if typ == "" {
					typ = string(col.LogicalType)
				}
				break
			}
		}
		if typ != "" {
			break
		}
	}
	typ = strings.ToLower(typ)
	if typ == "" {
		return
	}
	if strings.Contains(typ, "date") || strings.Contains(typ, "time") || strings.Contains(typ, "year") {
		for i, f := range []string{"NOW()", "CURRENT_TIMESTAMP", "CURRENT_DATE"} {
			c.addScore(editor.Completion{Label: f, Kind: editor.CompletionFunction, Insert: f}, 2700-i)
		}
		return
	}
	if strings.HasPrefix(typ, "tinyint(1)") || strings.HasPrefix(typ, "bool") || strings.HasPrefix(typ, "boolean") || strings.HasPrefix(typ, "bit") {
		for i, v := range []string{"TRUE", "FALSE", "1", "0"} {
			c.addScore(editor.Completion{Label: v, Kind: editor.CompletionKeyword, Insert: v}, 2700-i)
		}
	}
}

func (c *completer) addSelectAliases() {
	for i, alias := range c.ctx.SelectAs {
		c.add(editor.Completion{
			Label:  alias,
			Kind:   editor.CompletionVariable,
			Insert: c.quoteIdentifier(alias),
		}, 2200-i+prioAlias)
	}
}

func (c *completer) addInsertColumns() {
	target := c.ctx.Insert
	if target == nil {
		return
	}
	db, schema, ok := c.scopeForTarget(target.DB)
	if !ok {
		return
	}
	cols, ok := c.tableColumns(db, schema, target.Table)
	if !ok {
		return
	}
	listed := map[string]bool{}
	for _, name := range target.Listed {
		listed[strings.ToLower(name)] = true
	}
	for _, col := range cols {
		if listed[strings.ToLower(col.Name)] {
			continue
		}
		c.add(c.columnCompletion(col, col.Name, c.quoteIdentifier(col.Name), ""), 2000+prioColumn)
	}
}

func (c *completer) addSetColumns() {
	target := c.ctx.Update
	if target != nil {
		if db, schema, ok := c.scopeForTarget(target.DB); ok {
			cols, loaded := c.tableColumns(db, schema, target.Table)
			if loaded && c.ctx.Comparison == "" {
				assigned := map[string]bool{}
				for _, name := range target.Listed {
					assigned[strings.ToLower(name)] = true
				}
				for _, col := range cols {
					if assigned[strings.ToLower(col.Name)] {
						continue
					}
					item := c.columnCompletion(col, col.Name, c.quoteIdentifier(col.Name)+" = ", "")
					c.add(item, 2000+prioColumn)
				}
			}
		}
	}
	if c.ctx.Comparison != "" {
		c.addComparisonValues()
		c.addFunctions()
	}
	c.add(editor.Completion{Label: "WHERE", Kind: editor.CompletionKeyword, Insert: "WHERE "}, 100)
}

// buildQualified handles completion after a dot: columns of an alias, table
// or CTE, tables of a database/schema, or columns of db.table.
func (c *completer) buildQualified() {
	parts := c.ctx.Qualifier
	if len(parts) == 1 {
		q := parts[0]
		for _, ref := range c.ctx.Refs {
			if ref.Alias != "" && strings.EqualFold(ref.Alias, q) {
				if cols, ok := c.columnsForRef(ref); ok {
					c.addQualifiedColumns(cols)
					c.addQualifiedStar(cols)
				}
				return
			}
		}
		for _, ref := range c.ctx.Refs {
			if strings.EqualFold(ref.Name, q) {
				if cols, ok := c.columnsForRef(ref); ok {
					c.addQualifiedColumns(cols)
					c.addQualifiedStar(cols)
				}
				return
			}
		}
		db, schema := c.currentScope()
		if cols, ok := c.tableColumns(db, schema, q); ok {
			c.addQualifiedColumns(cols)
			c.addQualifiedStar(cols)
			return
		}
		if dbName, schemaName, ok := c.scopeForQualifier(q); ok {
			tables, loaded := c.scopeTables(dbName, schemaName)
			if loaded {
				c.addTables(tables, 0)
			}
		}
		return
	}
	// db.table or schema.table → that table's columns
	dbPart := parts[len(parts)-2]
	tablePart := parts[len(parts)-1]
	db, schema, ok := c.scopeForQualifier(dbPart)
	if !ok {
		return
	}
	if cols, ok := c.tableColumns(db, schema, tablePart); ok {
		c.addQualifiedColumns(cols)
		c.addQualifiedStar(cols)
	}
}

func (c *completer) addQualifiedStar(cols []dbdriver.ColumnMeta) {
	if c.prefix != "" || len(cols) == 0 {
		return
	}
	parts := make([]string, 0, len(cols))
	for _, col := range cols {
		parts = append(parts, c.quoteIdentifier(col.Name))
	}
	c.addScore(editor.Completion{
		Label:  "*",
		Kind:   editor.CompletionText,
		Detail: locales.WorkspaceCompletionColumns(strconv.Itoa(len(cols))),
		Insert: strings.Join(parts, ", "),
	}, 1900)
}
