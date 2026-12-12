package query

import (
	"context"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
)

// sqlKeywords is the editor's static completion vocabulary. Schema objects
// (tables, columns) come from the tab's database and are cached per tab.
var sqlKeywords = []string{
	"SELECT", "FROM", "WHERE", "GROUP BY", "ORDER BY", "HAVING", "LIMIT", "OFFSET",
	"INSERT INTO", "VALUES", "UPDATE", "SET", "DELETE FROM", "REPLACE INTO",
	"CREATE TABLE", "CREATE INDEX", "CREATE VIEW", "ALTER TABLE", "DROP TABLE",
	"DROP INDEX", "DROP VIEW", "TRUNCATE TABLE", "RENAME TABLE",
	"JOIN", "INNER JOIN", "LEFT JOIN", "RIGHT JOIN", "FULL JOIN", "CROSS JOIN", "ON",
	"AS", "AND", "OR", "NOT", "NULL", "IS NULL", "IS NOT NULL", "IN", "EXISTS",
	"BETWEEN", "LIKE", "ILIKE", "CASE", "WHEN", "THEN", "ELSE", "END", "DISTINCT",
	"UNION", "UNION ALL", "INTERSECT", "EXCEPT", "WITH", "RECURSIVE",
	"ASC", "DESC", "TRUE", "FALSE", "DEFAULT", "PRIMARY KEY", "FOREIGN KEY",
	"REFERENCES", "UNIQUE", "INDEX", "CONSTRAINT", "AUTO_INCREMENT",
	"BEGIN", "COMMIT", "ROLLBACK", "EXPLAIN", "ANALYZE", "DESCRIBE",
	"COUNT", "SUM", "AVG", "MIN", "MAX", "COALESCE", "IFNULL", "NULLIF",
	"CAST", "CONVERT", "CONCAT", "LOWER", "UPPER", "TRIM", "SUBSTRING",
	"NOW", "CURRENT_DATE", "CURRENT_TIMESTAMP", "DATE_FORMAT", "ROUND", "ABS",
}

// SQLCompletionItems returns the static keyword and function candidates.
func SQLCompletionItems() []editor.Completion {
	out := make([]editor.Completion, 0, len(sqlKeywords))
	for _, kw := range sqlKeywords {
		out = append(out, editor.Completion{Label: kw, Kind: editor.CompletionKeyword})
	}
	return out
}

var fromAliasRe = regexp.MustCompile(`(?i)\b(?:FROM|JOIN)\s+([A-Za-z_][A-Za-z0-9_$]*)(?:\s+(?:AS\s+)?([A-Za-z_][A-Za-z0-9_$]*))?`)

// tableForQualifier resolves `qualifier.` to a table named earlier in the
// statement, through an alias when one was given ("FROM users u" → u).
func tableForQualifier(sql string, caret int, qualifier string) string {
	if caret > len(sql) {
		caret = len(sql)
	}
	for _, m := range fromAliasRe.FindAllStringSubmatch(sql[:caret], -1) {
		table, alias := m[1], m[2]
		if alias == "" {
			alias = table
		}
		if strings.EqualFold(qualifier, alias) || strings.EqualFold(qualifier, table) {
			return table
		}
	}
	return ""
}

var qualifierRe = regexp.MustCompile(`([A-Za-z_][A-Za-z0-9_$]*)\.$`)

// QualifierBefore returns the identifier before the dot ending at caret.
func QualifierBefore(sql string, caret int) string {
	if caret > len(sql) {
		caret = len(sql)
	}
	if caret < 0 {
		return ""
	}
	m := qualifierRe.FindStringSubmatch(sql[:caret])
	if m == nil {
		return ""
	}
	return m[1]
}

// installCompletion wires schema-aware completion into a query tab.
func installCompletion(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || t.State == nil {
		return
	}
	loadCompletionTables(a, t)
	t.State.OnCompletion = func(r editor.CompletionRequest) { complete(a, t, r) }
}

// loadCompletionTables caches the tab database's table names.
func loadCompletionTables(a *core.App, t *wtab.WorkspaceTab) {
	if a.Deps.Metadata == nil || t.ConnID == "" {
		return
	}
	meta := a.Deps.Metadata
	connID, db, schema := t.ConnID, t.Db, t.Schema
	go func() {
		tables, err := meta.ListTables(context.Background(), connID, db, schema)
		if err != nil {
			return
		}
		names := make([]string, 0, len(tables))
		for _, tb := range tables {
			names = append(names, tb.Name)
		}
		core.Post(a, func() { t.CompletionTables = names })
	}()
}

// CompletionItems builds the candidates for sql at offset: keywords and the
// dialect's functions, tables from the cached list, the columns of the tables
// the statement names, and a qualified table's cached columns.
func CompletionItems(a *core.App, t *wtab.WorkspaceTab, sql string, offset int) []editor.Completion {
	items := SQLCompletionItems()
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		seen[it.Label] = true
	}
	ui := core.UIDialect(a, t.ConnID)
	for _, kw := range ui.Keywords {
		if !seen[kw] {
			seen[kw] = true
			items = append(items, editor.Completion{Label: kw, Kind: editor.CompletionKeyword})
		}
	}
	for _, fn := range ui.Functions {
		if seen[fn.Name] {
			continue
		}
		seen[fn.Name] = true
		detail := fn.Category
		if fn.Info != "" {
			detail = fn.Info
		}
		items = append(items, editor.Completion{Label: fn.Name, Kind: editor.CompletionFunction, Detail: detail})
	}
	for _, name := range t.CompletionTables {
		if seen[name] {
			continue
		}
		seen[name] = true
		items = append(items, editor.Completion{Label: name, Kind: editor.CompletionType})
	}
	if qualifier := QualifierBefore(sql, offset); qualifier != "" {
		if table := tableForQualifier(sql, offset, qualifier); table != "" {
			for _, c := range t.CompletionCols[table] {
				items = append(items, editor.Completion{Label: c, Kind: editor.CompletionField, Detail: table})
			}
		}
		return items
	}
	for _, table := range ReferencedTables(sql, offset) {
		for _, c := range t.CompletionCols[table] {
			if seen[c] {
				continue
			}
			seen[c] = true
			items = append(items, editor.Completion{Label: c, Kind: editor.CompletionField, Detail: table})
		}
	}
	return items
}

// ReferencedTables lists the tables the statement names in FROM / JOIN before
// caret, in order and without duplicates.
func ReferencedTables(sql string, caret int) []string {
	if caret > len(sql) {
		caret = len(sql)
	}
	var out []string
	seen := map[string]bool{}
	for _, m := range fromAliasRe.FindAllStringSubmatch(sql[:caret], -1) {
		name := m[1]
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// QualifiedTableFor returns the table a `qualifier.` at offset refers to.
func QualifiedTableFor(sql string, offset int) string {
	qualifier := QualifierBefore(sql, offset)
	if qualifier == "" {
		return ""
	}
	return tableForQualifier(sql, offset, qualifier)
}

// complete answers the editor's completion request: keywords always, tables
// from the cached list, and a qualified table's columns (loaded on demand).
func complete(a *core.App, t *wtab.WorkspaceTab, r editor.CompletionRequest) {
	sql := t.Buffer.String()
	if table := QualifiedTableFor(sql, r.Offset); table != "" {
		if _, ok := t.CompletionCols[table]; !ok {
			loadCompletionColumns(a, t, table, r)
		}
	}
	for _, table := range ReferencedTables(sql, r.Offset) {
		if _, ok := t.CompletionCols[table]; !ok {
			loadCompletionColumns(a, t, table, r)
		}
	}
	t.State.ShowCompletions(r.Offset-len(r.Prefix), CompletionItems(a, t, sql, r.Offset))
}

// loadCompletionColumns fetches one table's columns, then reopens the
// completion list if the caret has not moved meanwhile.
func loadCompletionColumns(a *core.App, t *wtab.WorkspaceTab, table string, r editor.CompletionRequest) {
	if a.Deps.Metadata == nil || t.CompletionLoading[table] {
		return
	}
	if t.CompletionCols == nil {
		t.CompletionCols = map[string][]string{}
	}
	if t.CompletionLoading == nil {
		t.CompletionLoading = map[string]bool{}
	}
	t.CompletionLoading[table] = true
	meta := a.Deps.Metadata
	connID, db, schema, version := t.ConnID, t.Db, t.Schema, r.Version
	go func() {
		cols, err := meta.ListColumns(context.Background(), connID, db, schema, table)
		if err != nil {
			core.Post(a, func() { delete(t.CompletionLoading, table) })
			return
		}
		names := make([]string, 0, len(cols))
		for _, c := range cols {
			names = append(names, c.Name)
		}
		core.Post(a, func() {
			delete(t.CompletionLoading, table)
			if core.TabByID(a, t.Id) == nil {
				return
			}
			t.CompletionCols[table] = names
			if t.State.Version() != version {
				return
			}
			complete(a, t, r)
		})
	}()
}
