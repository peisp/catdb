// Package sqlformat is a conservative SQL pretty-printer: it uppercases
// reserved words, breaks lines before top-level clauses, and normalizes
// operator/comma spacing while leaving string literals, quoted identifiers
// and comments byte-for-byte intact. It is deliberately not a parser, so it
// never rejects a statement.
package sqlformat

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type kind uint8

const (
	tWord kind = iota
	tString
	tAtSuffix
	tLineComment
	tBlockComment
	tPunct
)

type token struct {
	kind kind
	text string
}

// breakBefore are the words that start a new line when they appear outside
// the current line's start.
var breakBefore = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "GROUP": true, "ORDER": true,
	"HAVING": true, "LIMIT": true, "OFFSET": true, "UNION": true, "EXCEPT": true,
	"INTERSECT": true, "JOIN": true, "INNER": true, "LEFT": true, "RIGHT": true,
	"FULL": true, "CROSS": true, "NATURAL": true, "ON": true, "VALUES": true, "SET": true,
	"UPDATE": true, "INSERT": true, "DELETE": true, "REPLACE": true,
	"CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true, "WITH": true,
	"RETURNING": true, "EXPLAIN": true,
}

// joinLeads are the words before JOIN that make one join phrase, as in LEFT
// JOIN and LEFT OUTER JOIN. The JOIN must stay on their line.
var joinLeads = map[string]bool{
	"INNER": true, "LEFT": true, "RIGHT": true, "FULL": true, "CROSS": true,
	"OUTER": true, "NATURAL": true,
}

// joinsPhrase says whether up continues the phrase prev ends, so it must not
// start a new line: JOIN after a join modifier, FROM after DELETE, REPLACE
// after OR and UPDATE after KEY or FOR.
func joinsPhrase(up string, prev token) bool {
	if prev.kind != tWord {
		return false
	}
	prevUp := strings.ToUpper(prev.text)
	switch {
	case up == "JOIN" && joinLeads[prevUp]:
		return true
	case prevUp == "DELETE":
		return up == "FROM"
	case prevUp == "OR":
		return up == "REPLACE"
	case prevUp == "KEY" || prevUp == "FOR":
		return up == "UPDATE"
	}
	return false
}

// keywords are uppercased outside literals. Types are included because SQL
// convention writes them uppercase in DDL.
var keywords = map[string]bool{
	"SELECT": true, "FROM": true, "WHERE": true, "GROUP": true, "BY": true, "ORDER": true,
	"HAVING": true, "LIMIT": true, "OFFSET": true, "UNION": true, "ALL": true, "DISTINCT": true,
	"EXCEPT": true, "INTERSECT": true, "JOIN": true, "INNER": true, "LEFT": true, "RIGHT": true,
	"FULL": true, "CROSS": true, "OUTER": true, "NATURAL": true, "ON": true, "USING": true, "AS": true,
	"AND": true, "OR": true, "NOT": true, "NULL": true, "IS": true, "IN": true, "EXISTS": true,
	"BETWEEN": true, "LIKE": true, "ILIKE": true, "CASE": true, "WHEN": true, "THEN": true,
	"ELSE": true, "END": true, "ASC": true, "DESC": true, "TRUE": true, "FALSE": true,
	"DEFAULT": true, "PRIMARY": true, "FOREIGN": true, "KEY": true, "REFERENCES": true,
	"UNIQUE": true, "INDEX": true, "CONSTRAINT": true, "AUTO_INCREMENT": true, "DUPLICATE": true,
	"INSERT": true, "INTO": true, "VALUES": true, "UPDATE": true, "SET": true,
	"DELETE": true, "REPLACE": true, "CREATE": true, "ALTER": true, "DROP": true,
	"TRUNCATE": true, "TABLE": true, "VIEW": true, "DATABASE": true, "SCHEMA": true,
	"WITH": true, "RECURSIVE": true, "RETURNING": true, "EXPLAIN": true, "ANALYZE": true,
	"FOR": true, "BEGIN": true, "COMMIT": true, "ROLLBACK": true, "GRANT": true, "REVOKE": true,
	"INT": true, "INTEGER": true, "BIGINT": true, "SMALLINT": true, "TINYINT": true,
	"VARCHAR": true, "CHAR": true, "TEXT": true, "BOOLEAN": true, "BOOL": true,
	"DATE": true, "DATETIME": true, "TIMESTAMP": true, "TIME": true, "JSON": true,
	"DECIMAL": true, "NUMERIC": true, "FLOAT": true, "DOUBLE": true, "REAL": true,
	"BLOB": true, "BYTEA": true, "UUID": true, "SERIAL": true, "BIGSERIAL": true,
	"UNSIGNED": true, "ZEROFILL": true, "CHARSET": true, "COLLATE": true,
	"IF": true, "CASCADE": true, "RESTRICT": true, "TEMPORARY": true,
	"ADD": true, "COLUMN": true, "MODIFY": true, "CHANGE": true, "RENAME": true,
	"TO": true, "ENGINE": true, "COMMENT": true,
}

// Format pretty-prints sql. Non-ASCII text stays whole and the result is valid
// UTF-8, so the editor and clipboard can carry it; the result always contains
// the same tokens as the input, and an empty or whitespace-only input returns
// "".
func Format(sql string) string {
	// The result is stored in the editor and copied to the system clipboard,
	// so it must be valid UTF-8 even if the input held invalid bytes.
	sql = strings.ToValidUTF8(sql, "\uFFFD")
	toks := lex(sql)
	if len(toks) == 0 {
		return ""
	}
	var out []byte
	lineStart := true
	depth := 0

	write := func(s string) {
		if lineStart {
			out = append(out, strings.Repeat("  ", depth)...)
			lineStart = false
		}
		out = append(out, s...)
	}
	space := func() {
		if lineStart || len(out) == 0 {
			return
		}
		switch out[len(out)-1] {
		case ' ', '\n', '(', '.':
			return
		}
		out = append(out, ' ')
	}
	newline := func() {
		for len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t') {
			out = out[:len(out)-1]
		}
		if len(out) == 0 || out[len(out)-1] != '\n' {
			out = append(out, '\n')
		}
		lineStart = true
	}
	var prev token
	havePrev := false
	for _, tk := range toks {
		up := strings.ToUpper(tk.text)
		switch tk.kind {
		case tLineComment:
			space()
			write(tk.text)
			newline()
		case tBlockComment:
			space()
			write(tk.text)
		case tString:
			space()
			write(tk.text)
		case tAtSuffix:
			write(tk.text)
		case tWord:
			// A word after a dot names a member of the object before it,
			// whatever keyword it spells: it starts no clause and keeps
			// its case. A type after :: starts no clause either.
			member := havePrev && prev.kind == tPunct && prev.text == "."
			if breakBefore[up] && !member && !joinsPhrase(up, prev) &&
				!(havePrev && prev.kind == tPunct && prev.text == "::") && !lineStart {
				newline()
			}
			if keywords[up] && !member {
				if !lineStart && !(prev.kind == tPunct && (prev.text == "(" || prev.text == "." || prev.text == "::")) {
					space()
				}
				write(up)
			} else {
				if !lineStart && (prev.kind == tWord || prev.kind == tString || prev.kind == tAtSuffix ||
					(prev.kind == tPunct && prev.text == ")")) {
					space()
				}
				write(tk.text)
			}
		case tPunct:
			switch tk.text {
			case "(":
				if prev.kind == tWord && keywords[strings.ToUpper(prev.text)] {
					space()
				}
				write("(")
				depth++
			case ")":
				for len(out) > 0 && out[len(out)-1] == ' ' {
					out = out[:len(out)-1]
				}
				write(")")
				if depth > 0 {
					depth--
				}
			case ",":
				write(",")
				space()
			case ".":
				write(".")
			case "::":
				write("::")
			case ";":
				write(";")
				newline()
			default:
				if tk.text == "*" && havePrev && prev.kind == tPunct && prev.text == "(" {
					write("*")
					break
				}
				unary := (tk.text == "-" || tk.text == "+") && isUnaryContext(prev, havePrev)
				if unary {
					write(tk.text)
					break
				}
				space()
				write(tk.text)
				space()
			}
		}
		prev = tk
		havePrev = true
	}
	// Trim trailing blanks, keep a final newline off.
	for len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\n') {
		out = out[:len(out)-1]
	}
	return string(out)
}

func isUnaryContext(prev token, have bool) bool {
	if !have {
		return true
	}
	switch prev.kind {
	case tPunct:
		switch prev.text {
		case "(", ",", "=":
			return true
		}
		return prev.text != ")"
	case tWord:
		up := strings.ToUpper(prev.text)
		return breakBefore[up] || up == "AND" || up == "OR" || up == "ON"
	}
	return false
}

// lex splits sql into words, literals, comments and punctuation. Quoted
// literals include their quotes; a doubled quote is kept inside the literal.
func lex(sql string) []token {
	var out []token
	i := 0
	for i < len(sql) {
		// Read whole runes below: taking a multi-byte character's bytes for
		// characters would split and garble non-ASCII text.
		c := sql[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			j := strings.IndexByte(sql[i:], '\n')
			if j < 0 {
				j = len(sql) - i
			}
			out = append(out, token{tLineComment, strings.TrimRight(sql[i:i+j], " \t\r")})
			i += j
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			j := strings.Index(sql[i+2:], "*/")
			if j < 0 {
				out = append(out, token{tBlockComment, sql[i:]})
				i = len(sql)
			} else {
				j += i + 2
				out = append(out, token{tBlockComment, sql[i : j+2]})
				i = j + 2
			}
		case c == '\'' || c == '"' || c == '`':
			j := quotedEnd(sql, i, false)
			out = append(out, token{tString, sql[i:j]})
			i = j
		case c == '@':
			var prev token
			if len(out) > 0 {
				prev = out[len(out)-1]
			}
			tk := lexAt(sql, i, prev)
			out = append(out, tk)
			i += len(tk.text)
		case c == '$':
			// PostgreSQL dollar-quoted string: $tag$ … $tag$.
			end := i + 1
			for end < len(sql) {
				r, n := utf8.DecodeRuneInString(sql[end:])
				if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
					break
				}
				end += n
			}
			if end < len(sql) && sql[end] == '$' {
				tag := sql[i : end+1]
				close := strings.Index(sql[end+1:], tag)
				if close >= 0 {
					j := end + 1 + close + len(tag)
					out = append(out, token{tString, sql[i:j]})
					i = j
					continue
				}
			}
			out = append(out, token{tPunct, "$"})
			i++
		default:
			r, n := utf8.DecodeRuneInString(sql[i:])
			if isWordRune(r) {
				j := i + n
				for j < len(sql) {
					r2, n2 := utf8.DecodeRuneInString(sql[j:])
					if !isWordRune(r2) {
						break
					}
					j += n2
				}
				out = append(out, token{tWord, sql[i:j]})
				i = j
				continue
			}
			// Two-character operators stay one token.
			if c < utf8.RuneSelf && i+1 < len(sql) {
				two := sql[i : i+2]
				switch two {
				case "<=", ">=", "<>", "!=", "||", "::", ":=", "<@":
					out = append(out, token{tPunct, two})
					i += 2
					continue
				}
			}
			out = append(out, token{tPunct, string(r)})
			i += n
		}
	}
	return out
}

// lexAt keeps variable and parameter names opaque so a name such as @order
// cannot be mistaken for a clause. PostgreSQL's at-sign operators also stay whole.
func lexAt(sql string, start int, prev token) token {
	tail := sql[start:]
	if strings.HasPrefix(tail, "@-@") {
		return token{tPunct, tail[:3]}
	}
	if strings.HasPrefix(tail, "@>") || strings.HasPrefix(tail, "@?") {
		return token{tPunct, tail[:2]}
	}
	prefix := 1
	if strings.HasPrefix(tail, "@@") {
		prefix++
	}
	end := prefix
	if end < len(tail) && strings.ContainsRune("'\"`", rune(tail[end])) {
		end = quotedEnd(tail, end, true)
	} else {
		for end < len(tail) {
			r, n := utf8.DecodeRuneInString(tail[end:])
			if !isWordRune(r) && r != '.' && r != '$' {
				break
			}
			end += n
		}
	}
	if end == prefix {
		return token{tPunct, tail[:prefix]}
	}
	// Keep an attached database link (table@link) or account host
	// ('user'@'host') adjacent to the preceding name.
	if prefix == 1 && (prev.kind == tString || prev.kind == tWord && !keywords[strings.ToUpper(prev.text)]) &&
		strings.HasSuffix(sql[:start], prev.text) {
		return token{tAtSuffix, tail[:end]}
	}
	return token{tString, tail[:end]}
}

func quotedEnd(sql string, start int, backslashEscapes bool) int {
	quote := sql[start]
	for i := start + 1; i < len(sql); i++ {
		switch {
		case backslashEscapes && quote != '`' && sql[i] == '\\':
			i++
		case sql[i] == quote:
			if i+1 == len(sql) || sql[i+1] != quote {
				return i + 1
			}
			i++ // doubled quote
		}
	}
	return len(sql)
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
