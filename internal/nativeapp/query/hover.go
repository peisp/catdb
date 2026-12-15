package query

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui/editor"

	"catdb/internal/dbdriver"
	"catdb/internal/nativeapp/core"
	wtab "catdb/internal/nativeapp/tab"
	"catdb/locales"
)

// installHover wires hover hints into a query tab.
func installHover(a *core.App, t *wtab.WorkspaceTab) {
	if t == nil || t.State == nil {
		return
	}
	t.State.OnHover = func(r editor.HoverRequest) { showHover(a, t, r) }
}

// wordAt returns the identifier under off, and its byte span. It also finds
// quoted identifiers, whose word is the text inside the quotes.
func wordAt(sql string, off int, syn sqlSyntax) (start, end int, word string, ok bool) {
	if off < 0 {
		off = 0
	}
	if off > len(sql) {
		off = len(sql)
	}
	pos := off
	if pos >= len(sql) || !isIdentChar(sql[pos]) {
		if pos > 0 && isIdentChar(sql[pos-1]) {
			pos--
		} else {
			return quotedWordAt(sql, off, syn)
		}
	}
	start = pos
	for start > 0 && isIdentChar(sql[start-1]) {
		start--
	}
	end = pos
	for end < len(sql) && isIdentChar(sql[end]) {
		end++
	}
	if start < end && sql[start] >= '0' && sql[start] <= '9' {
		return 0, 0, "", false
	}
	return start, end, sql[start:end], true
}

func quotedWordAt(sql string, off int, syn sqlSyntax) (start, end int, word string, ok bool) {
	for i := 0; i < len(sql); {
		if strings.HasPrefix(sql[i:], syn.open) {
			inner := i + len(syn.open)
			rel := strings.Index(sql[inner:], syn.close)
			if rel < 0 {
				return 0, 0, "", false
			}
			innerEnd := inner + rel
			if off >= inner && off < innerEnd {
				word = sql[inner:innerEnd]
				if word != "" {
					return inner, innerEnd, word, true
				}
			}
			i = innerEnd + len(syn.close)
			continue
		}
		i++
	}
	return 0, 0, "", false
}

func showHover(a *core.App, t *wtab.WorkspaceTab, r editor.HoverRequest) {
	if t == nil || t.Buffer == nil {
		return
	}
	sql := t.Buffer.String()
	ui := core.UIDialect(a, t.ConnID)
	syn := syntaxFor(ui)
	start, end, word, ok := wordAt(sql, r.Offset, syn)
	if !ok {
		return
	}
	ctx := analyzeSQL(sql, r.Offset, ui)
	if ctx.Suppressed {
		return
	}
	c := newCompleter(a, t, sql, ctx, nil)
	text := hoverText(c, sql, start, word, syn)
	if text == "" {
		return
	}
	t.State.ShowHover(start, end, text, nil)
}

func hoverText(c *completer, sql string, start int, word string, syn sqlSyntax) string {
	qualPos := start
	if prefix := syn.open; qualPos >= len(prefix) && strings.HasSuffix(sql[:qualPos], prefix) {
		qualPos -= len(prefix)
	}
	qualifier := parseTrailingToken(sql[:qualPos], syn).qualifier
	if len(qualifier) > 0 {
		return qualifiedHover(c, qualifier, word)
	}
	if fn, ok := functionNamed(c.ui.Functions, word); ok {
		return functionHover(fn)
	}
	for _, ref := range c.ctx.Refs {
		if ref.Alias != "" && strings.EqualFold(ref.Alias, word) {
			return aliasHover(word, ref)
		}
	}
	for _, r := range c.resolvedRefs() {
		for _, col := range r.cols {
			if strings.EqualFold(col.Name, word) {
				return columnHover(col, qualifierOf(r.ref))
			}
		}
	}
	db, schema := c.currentScope()
	if tables, loaded := c.scopeTables(db, schema); loaded {
		if tb, ok := tableNamed(tables, word); ok {
			return tableHover(tb)
		}
	}
	if _, ok := c.findDatabase(word); ok {
		return word + "\n" + locales.WorkspaceNamespace()
	}
	return ""
}

func qualifiedHover(c *completer, qualifier []string, word string) string {
	q := qualifier[len(qualifier)-1]
	if len(qualifier) == 1 {
		for _, ref := range c.ctx.Refs {
			if ref.Alias != "" && strings.EqualFold(ref.Alias, q) || ref.Alias == "" && strings.EqualFold(ref.Name, q) {
				if cols, ok := c.columnsForRef(ref); ok {
					if col, ok := columnNamed(cols, word); ok {
						return columnHover(col, qualifierOf(ref))
					}
				}
			}
		}
		db, schema := c.currentScope()
		if cols, ok := c.tableColumns(db, schema, q); ok {
			if col, ok := columnNamed(cols, word); ok {
				return columnHover(col, q)
			}
		}
		if dbName, schemaName, ok := c.scopeForQualifier(q); ok {
			if tables, loaded := c.scopeTables(dbName, schemaName); loaded {
				if tb, ok := tableNamed(tables, word); ok {
					return tableHover(tb)
				}
			}
		}
		return ""
	}
	dbPart := qualifier[len(qualifier)-2]
	db, schema, ok := c.scopeForQualifier(dbPart)
	if !ok {
		return ""
	}
	if cols, ok := c.tableColumns(db, schema, q); ok {
		if col, ok := columnNamed(cols, word); ok {
			return columnHover(col, q)
		}
	}
	return ""
}

func columnNamed(cols []dbdriver.ColumnMeta, name string) (dbdriver.ColumnMeta, bool) {
	for _, col := range cols {
		if strings.EqualFold(col.Name, name) {
			return col, true
		}
	}
	return dbdriver.ColumnMeta{}, false
}

func tableNamed(tables []wtab.CompletionTable, name string) (wtab.CompletionTable, bool) {
	for _, tb := range tables {
		if strings.EqualFold(tb.Name, name) {
			return tb, true
		}
	}
	return wtab.CompletionTable{}, false
}

func functionNamed(fns []dbdriver.UIFunction, name string) (dbdriver.UIFunction, bool) {
	for _, fn := range fns {
		if strings.EqualFold(fn.Name, name) {
			return fn, true
		}
	}
	return dbdriver.UIFunction{}, false
}

func columnHover(col dbdriver.ColumnMeta, table string) string {
	title := col.Name
	if table != "" {
		title = table + "." + col.Name
	}
	lines := []string{title}
	if detail := columnDetail(col, ""); detail != "" {
		lines = append(lines, detail)
	}
	if col.Comment != "" {
		lines = append(lines, col.Comment)
	}
	return strings.Join(lines, "\n")
}

func tableHover(tb wtab.CompletionTable) string {
	kind := locales.WorkspaceTableKindTable()
	if tb.View {
		kind = locales.WorkspaceTableKindView()
	}
	text := tb.Name + "\n" + kind
	if tb.Comment != "" {
		text += "\n" + tb.Comment
	}
	return text
}

func aliasHover(alias string, ref refTable) string {
	table := ref.Name
	if ref.DB != "" {
		table = ref.DB + "." + table
	}
	return alias + "\n" + locales.WorkspaceAliasFor(table)
}

func functionHover(fn dbdriver.UIFunction) string {
	signature := functionSignature(fn)
	if fn.Info != "" {
		if signature != "" && !strings.Contains(fn.Info, "(") {
			return signature + "\n" + fn.Info
		}
		return fn.Info
	}
	return signature
}

func functionSignature(fn dbdriver.UIFunction) string {
	if fn.NoArgs {
		return fn.Name + "()"
	}
	if len(fn.Params) == 0 {
		return fn.Name + "(…)"
	}
	return fn.Name + "(" + strings.Join(fn.Params, ", ") + ")"
}

// signatureHint returns the function call the caret is inside, with its
// active parameter, or "" outside a known function call.
func signatureHint(sql string, caret int, ui dbdriver.UIDialect) string {
	if caret < 0 || caret > len(sql) {
		return ""
	}
	suppressed, _, _ := lexAt(sql, caret, syntaxFor(ui))
	if suppressed {
		return ""
	}
	signatures := map[string][]string{}
	for _, fn := range ui.Functions {
		if !fn.NoArgs && len(fn.Params) > 0 {
			signatures[strings.ToUpper(fn.Name)] = fn.Params
		}
	}
	if len(signatures) == 0 {
		return ""
	}
	from := caret - 4000
	if from < 0 {
		from = 0
	}
	before := sql[from:caret]
	open := -1
	depth := 0
	var quote byte
	for i := len(before) - 1; i >= 0; i-- {
		ch := before[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			quote = ch
			continue
		}
		if ch == ')' {
			depth++
		} else if ch == '(' {
			if depth == 0 {
				open = i
				break
			}
			depth--
		}
	}
	if open < 0 {
		return ""
	}
	nameMatch := regexp.MustCompile(`([A-Za-z_][\w$]*)\s*$`).FindStringSubmatch(before[:open])
	if nameMatch == nil {
		return ""
	}
	name := strings.ToUpper(nameMatch[1])
	params, ok := signatures[name]
	if !ok {
		return ""
	}
	active := 0
	depth = 0
	quote = 0
	for i := open + 1; i < len(before); i++ {
		ch := before[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '\'', '"', '`':
			quote = ch
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				active++
			}
		}
	}
	if active >= len(params) {
		active = len(params) - 1
	}
	parts := make([]string, len(params))
	for i, p := range params {
		if i == active {
			parts[i] = "[" + p + "]"
		} else {
			parts[i] = p
		}
	}
	return name + "(" + strings.Join(parts, ", ") + ")"
}

// signatureInlays is the parameter hint shown at the end of the caret's line.
func signatureInlays(a *core.App, t *wtab.WorkspaceTab) []editor.Inlay {
	if t == nil || t.State == nil || t.Buffer == nil {
		return nil
	}
	sql := t.Buffer.String()
	caret := t.State.Cursor()
	hint := signatureHint(sql, caret, core.UIDialect(a, t.ConnID))
	if hint == "" {
		return nil
	}
	lineEnd := strings.IndexByte(sql[caret:], '\n')
	if lineEnd < 0 {
		lineEnd = len(sql)
	} else {
		lineEnd = caret + lineEnd
	}
	return []editor.Inlay{{Offset: lineEnd, Text: "  " + hint, Trailing: true, Ellipsis: "…"}}
}
