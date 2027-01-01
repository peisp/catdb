package query

import (
	"regexp"
	"strings"
	"sync"
	"unicode"

	"catdb/internal/dbdriver"
)

// The SQL context analysis behind completion and hovers: where the caret is
// in the statement, which identifiers are in scope and what is being typed.
// It is a regex/scan engine (no parser), matching the behavior the Wails
// editor's completion engine had.

type sqlClause int

const (
	clauseGeneric sqlClause = iota
	clauseTable
	clauseUse
	clauseInsertColumns
	clauseValues
	clauseSet
	clauseOn
	clauseSelectList
	clauseOrderGroup
	clauseColumn
)

type refTable struct {
	Name         string
	DB           string
	Alias        string
	Columns      []string // columns known without a catalog lookup (CTE / subquery)
	KnownColumns bool     // Columns is authoritative, even when empty
}

type completionTarget struct {
	DB     string
	Table  string
	Listed []string
}

type sqlContext struct {
	Suppressed bool
	Prefix     string
	From       int // absolute byte offset where the typed prefix starts
	Quoted     bool
	QuoteClose bool // a closing identifier quote is already after the caret
	Qualifier  []string
	Clause     sqlClause
	LastWord   string
	AutoAlias  bool
	AliasSlot  string
	Insert     *completionTarget
	Update     *completionTarget
	Comparison string
	Refs       []refTable
	SelectAs   []string
	Statement  string
	StmtStart  int
	TokenStart int // absolute byte offset of the whole dotted token
}

var aliasBlocklist = map[string]bool{
	"where": true, "group": true, "order": true, "having": true, "limit": true,
	"offset": true, "join": true, "inner": true, "left": true, "right": true,
	"outer": true, "cross": true, "natural": true, "straight_join": true, "on": true,
	"using": true, "set": true, "values": true, "as": true, "union": true, "select": true,
	"and": true, "or": true, "not": true, "when": true, "then": true, "else": true,
	"end": true, "is": true, "in": true, "like": true, "between": true, "asc": true,
	"desc": true, "for": true, "into": true, "from": true, "with": true, "partition": true,
	"window": true, "force": true, "use": true, "ignore": true,
}

var columnKeywords = map[string]bool{
	"where": true, "and": true, "or": true, "on": true, "not": true, "in": true,
	"like": true, "between": true, "having": true, "then": true, "when": true,
	"else": true, "by": true, "select": true, "distinct": true, "is": true,
	"case": true, "coalesce": true, "set": true,
}

type sqlSyntax struct {
	open         string
	close        string
	backslashes  bool
	hashComments bool
}

func syntaxFor(ui dbdriver.UIDialect) sqlSyntax {
	open := ui.IdentQuote
	if open == "" {
		open = "`"
	}
	closeQuote := open
	if open == "[" {
		closeQuote = "]"
	}
	return sqlSyntax{open: open, close: closeQuote, backslashes: ui.StringBackslashEscapes, hashComments: ui.HashComments}
}

type sqlPatterns struct {
	ident        string
	ref          *regexp.Regexp
	insert       *regexp.Regexp
	values       *regexp.Regexp
	update       *regexp.Regexp
	aliasSlot    *regexp.Regexp
	comparison   *regexp.Regexp
	plainColumn  *regexp.Regexp
	asAlias      *regexp.Regexp
	implicitAs   *regexp.Regexp
	simpleColumn *regexp.Regexp
}

var sqlPatternCache sync.Map // string → *sqlPatterns

func patternsFor(syn sqlSyntax) *sqlPatterns {
	key := syn.open + "\x00" + syn.close + "\x00" + boolKey(syn.backslashes) + boolKey(syn.hashComments)
	if p, ok := sqlPatternCache.Load(key); ok {
		return p.(*sqlPatterns)
	}
	ident := identPattern(syn)
	p := &sqlPatterns{
		ident:        ident,
		ref:          regexp.MustCompile(`(?i)\b(?:from|join|update|into)\s+(` + ident + `)(?:\s*\.\s*(` + ident + `))?(?:\s+(?:as\s+)?(` + ident + `))?`),
		insert:       regexp.MustCompile(`(?i)\binsert\s+(?:ignore\s+)?into\s+(` + ident + `)(?:\s*\.\s*(` + ident + `))?\s*\(([^)]*)$`),
		values:       regexp.MustCompile(`(?i)\bvalues\s*\([^)]*$`),
		update:       regexp.MustCompile(`(?i)\bupdate\s+(` + ident + `)(?:\s*\.\s*(` + ident + `))?(?:\s+(?:as\s+)?[A-Za-z_][\w$]*)?\s+set\b`),
		aliasSlot:    regexp.MustCompile(`(?i)\b(?:from|join)\s+(` + ident + `)(?:\s*\.\s*(` + ident + `))?\s+$`),
		comparison:   regexp.MustCompile(`(` + ident + `(?:\s*\.\s*(?:` + ident + `))?)\s*(?:=|!=|<>|<=|>=|<|>)\s*$`),
		plainColumn:  regexp.MustCompile(`(?i)^(?:(?:` + ident + `)\s*\.\s*)?(` + ident + `)$`),
		asAlias:      regexp.MustCompile(`(?i)\bas\s+(` + ident + `)\s*$`),
		implicitAs:   regexp.MustCompile(`(?i)(?:^|[\s)])(` + ident + `)\s*$`),
		simpleColumn: regexp.MustCompile(`(?i)^[A-Za-z_][\w$]*(\s*\.\s*[A-Za-z_][\w$]*)?$`),
	}
	actual, _ := sqlPatternCache.LoadOrStore(key, p)
	return actual.(*sqlPatterns)
}

func boolKey(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func identPattern(syn sqlSyntax) string {
	open := regexp.QuoteMeta(syn.open)
	closeQuote := regexp.QuoteMeta(syn.close)
	return open + `[^` + closeQuote + `]+` + closeQuote + `|[A-Za-z_][\w$]*`
}

func isIdentChar(b byte) bool {
	return b == '_' || b == '$' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func unquoteIdent(s string, syn sqlSyntax) string {
	if len(s) >= len(syn.open)+len(syn.close) && strings.HasPrefix(s, syn.open) && strings.HasSuffix(s, syn.close) {
		return s[len(syn.open) : len(s)-len(syn.close)]
	}
	return s
}

// lexAt scans the document up to pos for strings, comments and the start of
// the statement, then forward to the statement's semicolon.
func lexAt(doc string, pos int, syn sqlSyntax) (suppressed bool, stmtStart, stmtEnd int) {
	if pos < 0 {
		pos = 0
	}
	if pos > len(doc) {
		pos = len(doc)
	}
	stmtStart = 0
	var inS, inD, inB, inLine, inBlock bool
	openByte := syn.open[0]
	closeByte := syn.close[0]
	for i := 0; i < pos; i++ {
		ch := doc[i]
		var next byte
		if i+1 < len(doc) {
			next = doc[i+1]
		}
		if inLine {
			if ch == '\n' {
				inLine = false
			}
			continue
		}
		if inBlock {
			if ch == '*' && next == '/' {
				inBlock = false
				i++
			}
			continue
		}
		if inS {
			if syn.backslashes && ch == '\\' {
				i++
			} else if ch == '\'' {
				inS = false
			}
			continue
		}
		if inD {
			if syn.backslashes && ch == '\\' {
				i++
			} else if ch == '"' {
				inD = false
			}
			continue
		}
		if inB {
			if ch == closeByte {
				inB = false
			}
			continue
		}
		switch {
		case ch == '-' && next == '-':
			inLine = true
			i++
		case ch == '#' && syn.hashComments:
			inLine = true
		case ch == '/' && next == '*':
			inBlock = true
			i++
		case ch == '\'':
			inS = true
		case ch == openByte:
			inB = true
		case ch == '"':
			inD = true
		case ch == ';':
			stmtStart = i + 1
		}
	}
	stmtEnd = len(doc)
	var quote byte
	for i := pos; i < len(doc); i++ {
		ch := doc[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == openByte {
			quote = ch
			if ch == openByte {
				quote = closeByte
			}
			continue
		}
		if ch == ';' {
			stmtEnd = i
			break
		}
	}
	return inS || inD || inLine || inBlock, stmtStart, stmtEnd
}

type trailingToken struct {
	prefix      string
	quoted      bool
	start       int
	prefixStart int
	tokenStart  int
	qualifier   []string
}

func readPartBack(s string, end int, syn sqlSyntax) (text string, quoted bool, start int, ok bool) {
	if end <= 0 || end > len(s) {
		return "", false, 0, false
	}
	if strings.HasSuffix(s[:end], syn.close) {
		open := strings.LastIndex(s[:end-len(syn.close)], syn.open)
		if open < 0 {
			return "", false, 0, false
		}
		return s[open+len(syn.open) : end-len(syn.close)], true, open, true
	}
	j := end
	for j > 0 && isIdentChar(s[j-1]) {
		j--
	}
	if j == end {
		return "", false, 0, false
	}
	return s[j:end], false, j, true
}

func parseTrailingToken(before string, syn sqlSyntax) trailingToken {
	tok := trailingToken{start: len(before), prefixStart: len(before), tokenStart: len(before)}
	if len(before) > 0 && before[len(before)-1] != '.' {
		if text, quoted, start, ok := readPartBack(before, len(before), syn); ok {
			tok.prefix, tok.quoted, tok.start = text, quoted, start
			tok.prefixStart = start
			if quoted {
				tok.prefixStart = start + len(syn.open)
			} else if start > 0 && before[start-1] == syn.open[0] {
				// An open identifier quote before a plain word: `us|
				tok.quoted = true
				tok.start = start - 1
				tok.prefixStart = start
			}
		}
	}
	end := tok.start
	for end > 0 && before[end-1] == '.' {
		text, _, start, ok := readPartBack(before, end-1, syn)
		if !ok {
			break
		}
		tok.qualifier = append([]string{text}, tok.qualifier...)
		end = start
	}
	tok.tokenStart = end
	return tok
}

func findMatchingParen(s string, open int, syn sqlSyntax) int {
	depth := 0
	var quote byte
	closeQuote := byte(0)
	for i := open; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == closeQuote {
				quote, closeQuote = 0, 0
			}
			continue
		}
		switch ch {
		case '\'':
			quote, closeQuote = ch, ch
		case '"':
			quote, closeQuote = ch, ch
		case syn.open[0]:
			quote, closeQuote = ch, syn.close[0]
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitTopLevel(s string, syn sqlSyntax) []string {
	var out []string
	depth := 0
	var quote byte
	closeQuote := byte(0)
	last := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == closeQuote {
				quote, closeQuote = 0, 0
			}
			continue
		}
		switch ch {
		case '\'':
			quote, closeQuote = ch, ch
		case '"':
			quote, closeQuote = ch, ch
		case syn.open[0]:
			quote, closeQuote = ch, syn.close[0]
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, s[last:i])
				last = i + 1
			}
		}
	}
	out = append(out, s[last:])
	return out
}

func topLevelWordIndex(s, word string, syn sqlSyntax) int {
	depth := 0
	var quote byte
	closeQuote := byte(0)
	i := 0
	for i < len(s) {
		ch := s[i]
		if quote != 0 {
			if ch == closeQuote {
				quote, closeQuote = 0, 0
			}
			i++
			continue
		}
		switch {
		case ch == '\'' || ch == '"':
			quote, closeQuote = ch, ch
			i++
		case ch == syn.open[0]:
			quote, closeQuote = ch, syn.close[0]
			i++
		case ch == '(':
			depth++
			i++
		case ch == ')':
			depth--
			i++
		case isIdentChar(ch):
			start := i
			for i < len(s) && isIdentChar(s[i]) {
				i++
			}
			if depth == 0 && strings.EqualFold(s[start:i], word) {
				return start
			}
		default:
			i++
		}
	}
	return -1
}

type indexedRef struct {
	ref   refTable
	index int
}

func extractRefsWithIndex(stmt string, pats *sqlPatterns, syn sqlSyntax) []indexedRef {
	ms := pats.ref.FindAllStringSubmatchIndex(stmt, -1)
	out := make([]indexedRef, 0, len(ms))
	for _, m := range ms {
		first := unquoteIdent(stmt[m[2]:m[3]], syn)
		ref := refTable{Name: first}
		if m[4] >= 0 {
			ref.DB = first
			ref.Name = unquoteIdent(stmt[m[4]:m[5]], syn)
		}
		if m[6] >= 0 {
			alias := unquoteIdent(stmt[m[6]:m[7]], syn)
			if alias != "" && !aliasBlocklist[strings.ToLower(alias)] {
				ref.Alias = alias
			}
		}
		out = append(out, indexedRef{ref: ref, index: m[0]})
	}
	return out
}

func extractExprAlias(expr string, pats *sqlPatterns, syn sqlSyntax) string {
	if m := pats.asAlias.FindStringSubmatchIndex(expr); m != nil {
		return unquoteIdent(expr[m[2]:m[3]], syn)
	}
	m := pats.implicitAs.FindStringSubmatchIndex(expr)
	if m == nil {
		return ""
	}
	alias := unquoteIdent(expr[m[2]:m[3]], syn)
	if alias == "" || aliasBlocklist[strings.ToLower(alias)] {
		return ""
	}
	trimmed := strings.TrimSpace(expr)
	rest := strings.TrimSpace(expr[:m[2]])
	if rest == "" || pats.simpleColumn.MatchString(trimmed) {
		return ""
	}
	return alias
}

func extractSelectColumnNames(body string, pats *sqlPatterns, syn sqlSyntax) []string {
	selIdx := topLevelWordIndex(body, "select", syn)
	if selIdx < 0 {
		return nil
	}
	list := body[selIdx+6:]
	if fromIdx := topLevelWordIndex(list, "from", syn); fromIdx >= 0 {
		list = list[:fromIdx]
	}
	var out []string
	for _, expr := range splitTopLevel(list, syn) {
		expr = strings.TrimSpace(expr)
		if len(expr) >= 9 && strings.EqualFold(expr[:8], "distinct") && unicode.IsSpace(rune(expr[8])) {
			expr = strings.TrimSpace(expr[8:])
		}
		if expr == "" || expr == "*" || strings.HasSuffix(expr, "*") {
			continue
		}
		if alias := extractExprAlias(expr, pats, syn); alias != "" {
			out = append(out, alias)
			continue
		}
		if m := pats.plainColumn.FindStringSubmatchIndex(expr); m != nil {
			out = append(out, unquoteIdent(expr[m[2]:m[3]], syn))
		}
	}
	return out
}

func extractSelectAliases(stmt string, pats *sqlPatterns, syn sqlSyntax) []string {
	selIdx := topLevelWordIndex(stmt, "select", syn)
	if selIdx < 0 {
		return nil
	}
	list := stmt[selIdx+6:]
	if fromIdx := topLevelWordIndex(list, "from", syn); fromIdx >= 0 {
		list = list[:fromIdx]
	}
	var out []string
	for _, expr := range splitTopLevel(list, syn) {
		if alias := extractExprAlias(strings.TrimSpace(expr), pats, syn); alias != "" {
			out = append(out, alias)
		}
	}
	return out
}

type namedRef struct {
	ref       refTable
	bodyStart int
	bodyEnd   int
}

func cteDefsWithSpans(stmt string, pats *sqlPatterns, syn sqlSyntax) []namedRef {
	withM := regexp.MustCompile(`(?i)\bwith\b`).FindStringIndex(stmt)
	if withM == nil {
		return nil
	}
	i := withM[1]
	if rec := regexp.MustCompile(`(?i)^\s*recursive\b`).FindString(stmt[i:]); rec != "" {
		i += len(rec)
	}
	var out []namedRef
	for {
		for i < len(stmt) && (stmt[i] == ' ' || stmt[i] == '\t' || stmt[i] == '\n' || stmt[i] == '\r' || stmt[i] == ',' || stmt[i] == ';') {
			i++
		}
		nameM := regexp.MustCompile(`^[A-Za-z_][\w$]*`).FindString(stmt[i:])
		if nameM == "" || aliasBlocklist[strings.ToLower(nameM)] {
			break
		}
		i += len(nameM)
		for i < len(stmt) && unicode.IsSpace(rune(stmt[i])) {
			i++
		}
		var columns []string
		if i < len(stmt) && stmt[i] == '(' {
			closeIdx := findMatchingParen(stmt, i, syn)
			if closeIdx < 0 {
				break
			}
			inner := stmt[i+1 : closeIdx]
			if !regexp.MustCompile(`(?i)\bselect\b`).MatchString(inner) {
				for _, c := range splitTopLevel(inner, syn) {
					if c = strings.TrimSpace(unquoteIdent(strings.TrimSpace(c), syn)); c != "" {
						columns = append(columns, c)
					}
				}
				i = closeIdx + 1
				for i < len(stmt) && unicode.IsSpace(rune(stmt[i])) {
					i++
				}
			}
		}
		if i+2 <= len(stmt) && strings.EqualFold(stmt[i:i+2], "as") && (i+2 == len(stmt) || !isIdentChar(stmt[i+2])) {
			i += 2
			for i < len(stmt) && unicode.IsSpace(rune(stmt[i])) {
				i++
			}
		}
		if i >= len(stmt) || stmt[i] != '(' {
			break
		}
		closeIdx := findMatchingParen(stmt, i, syn)
		if closeIdx < 0 {
			break
		}
		if columns == nil {
			columns = extractSelectColumnNames(stmt[i+1:closeIdx], pats, syn)
		}
		out = append(out, namedRef{ref: refTable{Name: nameM, Alias: nameM, Columns: columns}, bodyStart: i, bodyEnd: closeIdx})
		i = closeIdx + 1
		if !regexp.MustCompile(`^\s*,`).MatchString(stmt[i:]) {
			break
		}
	}
	return out
}

func subqueryRefsWithSpans(stmt string, pats *sqlPatterns, syn sqlSyntax) []namedRef {
	var out []namedRef
	re := regexp.MustCompile(`(?i)\(\s*select\b`)
	for _, m := range re.FindAllStringIndex(stmt, -1) {
		open := m[0]
		closeIdx := findMatchingParen(stmt, open, syn)
		if closeIdx < 0 {
			continue
		}
		after := stmt[closeIdx+1:]
		am := regexp.MustCompile(`(?i)^\s*(?:as\s+)?(` + pats.ident + `)`).FindStringSubmatchIndex(after)
		if am == nil {
			continue
		}
		alias := unquoteIdent(after[am[2]:am[3]], syn)
		if alias == "" || aliasBlocklist[strings.ToLower(alias)] {
			continue
		}
		cols := extractSelectColumnNames(stmt[open+1:closeIdx], pats, syn)
		out = append(out, namedRef{ref: refTable{Name: alias, Alias: alias, Columns: cols}, bodyStart: open, bodyEnd: closeIdx})
	}
	return out
}

func referencedTables(stmt string, cursor int, pats *sqlPatterns, syn sqlSyntax) []refTable {
	named := append(cteDefsWithSpans(stmt, pats, syn), subqueryRefsWithSpans(stmt, pats, syn)...)
	outOfScope := func(i int) bool {
		for _, n := range named {
			if i > n.bodyStart && i < n.bodyEnd && !(cursor > n.bodyStart && cursor < n.bodyEnd) {
				return true
			}
		}
		return false
	}
	var refs []refTable
	for _, r := range extractRefsWithIndex(stmt, pats, syn) {
		if outOfScope(r.index) {
			continue
		}
		refs = append(refs, r.ref)
	}
	for _, n := range named {
		found := -1
		for i := range refs {
			if refs[i].DB == "" && strings.EqualFold(refs[i].Name, n.ref.Name) {
				found = i
				break
			}
		}
		if found >= 0 {
			refs[found].Columns = n.ref.Columns
			refs[found].KnownColumns = true
		} else {
			n.ref.KnownColumns = true
			refs = append(refs, n.ref)
		}
	}
	return refs
}

func isInSelectList(before string, syn sqlSyntax) bool {
	stack := []bool{false}
	var word strings.Builder
	var quote byte
	closeQuote := byte(0)
	feed := func(w string) {
		lw := strings.ToLower(w)
		if lw == "select" {
			stack[len(stack)-1] = true
		} else if lw == "from" || lw == "where" || lw == "group" || lw == "order" || lw == "having" || lw == "limit" || lw == "set" || lw == "values" || lw == "on" || lw == "union" {
			stack[len(stack)-1] = false
		}
	}
	for i := 0; i < len(before); i++ {
		ch := before[i]
		if quote != 0 {
			if ch == closeQuote {
				quote, closeQuote = 0, 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == syn.open[0] {
			quote, closeQuote = ch, ch
			if ch == syn.open[0] {
				closeQuote = syn.close[0]
			}
			word.Reset()
			continue
		}
		if isIdentChar(ch) {
			word.WriteByte(ch)
			continue
		}
		if word.Len() > 0 {
			feed(word.String())
			word.Reset()
		}
		if ch == '(' {
			stack = append(stack, false)
		} else if ch == ')' && len(stack) > 1 {
			stack = stack[:len(stack)-1]
		}
	}
	if word.Len() > 0 {
		feed(word.String())
	}
	return stack[len(stack)-1]
}

func trailingWord(s string) string {
	j := len(s)
	for j > 0 && unicode.IsSpace(rune(s[j-1])) {
		j--
	}
	if j == 0 || !isIdentChar(s[j-1]) {
		return ""
	}
	end := j
	for j > 0 && isIdentChar(s[j-1]) {
		j--
	}
	word := s[j:end]
	if len(word) > 0 && (word[0] >= '0' && word[0] <= '9') {
		return ""
	}
	return strings.ToLower(word)
}

func lastIndexOfWord(lower, word string) int {
	return strings.LastIndex(lower, word)
}

func maxInt(vals ...int) int {
	m := vals[0]
	for _, v := range vals[1:] {
		if v > m {
			m = v
		}
	}
	return m
}

// analyzeSQL returns the completion context at pos. It never panics on a
// caret outside the document.
func analyzeSQL(doc string, pos int, ui dbdriver.UIDialect) *sqlContext {
	syn := syntaxFor(ui)
	pats := patternsFor(syn)
	if pos < 0 {
		pos = 0
	}
	if pos > len(doc) {
		pos = len(doc)
	}
	suppressed, stmtStart, stmtEnd := lexAt(doc, pos, syn)
	if stmtEnd < stmtStart {
		stmtEnd = stmtStart
	}
	statement := doc[stmtStart:stmtEnd]
	beforeCursor := doc[stmtStart:pos]
	tok := parseTrailingToken(beforeCursor, syn)
	beforeToken := beforeCursor[:tok.tokenStart]
	lastWord := trailingWord(beforeToken)

	ctx := &sqlContext{
		Suppressed: suppressed,
		Prefix:     tok.prefix,
		From:       stmtStart + tok.prefixStart,
		Quoted:     tok.quoted,
		Qualifier:  tok.qualifier,
		LastWord:   lastWord,
		Statement:  statement,
		StmtStart:  stmtStart,
		TokenStart: stmtStart + tok.tokenStart,
	}
	if tok.quoted && pos+len(syn.close) <= len(doc) && strings.HasPrefix(doc[pos:], syn.close) {
		ctx.QuoteClose = true
	}
	if suppressed {
		return ctx
	}
	ctx.Refs = referencedTables(statement, pos-stmtStart, pats, syn)

	insertM := pats.insert.FindStringSubmatchIndex(beforeToken)
	inValues := pats.values.MatchString(beforeToken)

	var updateTarget *completionTarget
	if updM := pats.update.FindStringSubmatchIndex(beforeToken); updM != nil {
		tail := beforeToken[updM[1]:]
		if !regexp.MustCompile(`(?i)\bwhere\b`).MatchString(tail) {
			assigned := assignedColumns(tail, pats, syn)
			updateTarget = &completionTarget{Table: unquoteIdent(beforeToken[updM[2]:updM[3]], syn), Listed: assigned}
			if updM[4] >= 0 {
				updateTarget.DB = unquoteIdent(beforeToken[updM[2]:updM[3]], syn)
				updateTarget.Table = unquoteIdent(beforeToken[updM[4]:updM[5]], syn)
			}
		}
	}

	onCtx := false
	joinIdx := strings.LastIndex(strings.ToLower(beforeToken), "join ")
	if joinIdx >= 0 {
		tail := beforeToken[joinIdx:]
		onCtx = regexp.MustCompile(`(?i)\bon\b`).MatchString(tail) &&
			regexp.MustCompile(`(?i)\b(on|and|or)\s*$`).MatchString(beforeToken)
	}

	orderGroup := false
	lower := strings.ToLower(beforeToken)
	obIdx := maxInt(strings.LastIndex(lower, "order by"), strings.LastIndex(lower, "group by"))
	if obIdx >= 0 && obIdx+8 <= len(lower) {
		tail := lower[obIdx+8:]
		orderGroup = !regexp.MustCompile(`\b(where|having|limit|offset|from|join|union|select|set)\b`).MatchString(tail)
	}

	tableTrigger := lastWord == "from" || lastWord == "join" || lastWord == "into" || lastWord == "update" || lastWord == "table" || lastWord == "describe"
	tableList := false
	if !tableTrigger && regexp.MustCompile(`,\s*$`).MatchString(beforeToken) {
		kwIdx := maxInt(lastIndexOfWord(lower, "from "), lastIndexOfWord(lower, "join "), lastIndexOfWord(lower, "update "), lastIndexOfWord(lower, "into "))
		stopIdx := maxInt(lastIndexOfWord(lower, "where"), lastIndexOfWord(lower, "set"), lastIndexOfWord(lower, "on"), lastIndexOfWord(lower, "having"), lastIndexOfWord(lower, "group"), lastIndexOfWord(lower, "order"), lastIndexOfWord(lower, "select"), lastIndexOfWord(lower, "values"), lastIndexOfWord(lower, "("))
		tableList = kwIdx >= 0 && kwIdx > stopIdx
		tableTrigger = tableList
	}
	ctx.AutoAlias = lastWord == "from" || lastWord == "join" || tableList

	if slotM := pats.aliasSlot.FindStringSubmatchIndex(beforeToken); slotM != nil {
		table := unquoteIdent(beforeToken[slotM[2]:slotM[3]], syn)
		if slotM[4] >= 0 {
			table = unquoteIdent(beforeToken[slotM[4]:slotM[5]], syn)
		}
		if table != "" && !aliasBlocklist[strings.ToLower(table)] {
			ctx.AliasSlot = table
		}
	}

	if cmpM := pats.comparison.FindStringSubmatchIndex(beforeToken); cmpM != nil {
		ctx.Comparison = strings.NewReplacer(syn.open, "", syn.close, "").Replace(beforeToken[cmpM[2]:cmpM[3]])
	}

	switch {
	case lastWord == "use":
		ctx.Clause = clauseUse
	case insertM != nil:
		ctx.Clause = clauseInsertColumns
		target := &completionTarget{Table: unquoteIdent(beforeToken[insertM[2]:insertM[3]], syn)}
		if insertM[4] >= 0 {
			target.DB = target.Table
			target.Table = unquoteIdent(beforeToken[insertM[4]:insertM[5]], syn)
		}
		for _, s := range strings.Split(beforeToken[insertM[6]:insertM[7]], ",") {
			if c := strings.TrimSpace(unquoteIdent(strings.TrimSpace(s), syn)); c != "" {
				target.Listed = append(target.Listed, c)
			}
		}
		ctx.Insert = target
	case inValues:
		ctx.Clause = clauseValues
	case updateTarget != nil && lastWord != "update":
		ctx.Clause = clauseSet
		ctx.Update = updateTarget
	case onCtx:
		ctx.Clause = clauseOn
	case tableTrigger:
		ctx.Clause = clauseTable
	case orderGroup:
		ctx.Clause = clauseOrderGroup
		ctx.SelectAs = extractSelectAliases(statement, pats, syn)
	case isInSelectList(beforeToken, syn):
		ctx.Clause = clauseSelectList
	case columnKeywords[lastWord] || regexp.MustCompile(`[=<>!+\-*/%(,]\s*$`).MatchString(beforeToken):
		ctx.Clause = clauseColumn
	}
	return ctx
}

func assignedColumns(tail string, pats *sqlPatterns, syn sqlSyntax) []string {
	re := regexp.MustCompile(`(` + pats.ident + `)\s*=`)
	var out []string
	for _, m := range re.FindAllStringSubmatch(tail, -1) {
		if c := unquoteIdent(m[1], syn); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// sqlAutoOpen says whether the editor should open completions at an empty
// prefix, where the next token is strongly implied (after FROM/JOIN/USE,
// in an INSERT column list, in SET/ON, or the alias slot).
func sqlAutoOpen(ctx *sqlContext) bool {
	if ctx == nil || ctx.Suppressed {
		return false
	}
	if ctx.AliasSlot != "" {
		return true
	}
	switch ctx.Clause {
	case clauseTable, clauseUse, clauseInsertColumns, clauseSet, clauseOn:
		return true
	}
	return false
}
