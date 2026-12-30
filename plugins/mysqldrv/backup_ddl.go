package mysqldrv

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"catdb/internal/core/backup/archive"
	"catdb/internal/dbdriver"
)

var unsafeDDL = errors.New("unsupported or unsafe definition or dependency")

type token struct {
	value      string
	start, end int
}

// Tokenize SHOW CREATE output under the captured sql_mode. Executable
// comments are kept opaque and allowed only in locally captured table options.
func tokens(q string, noEscape bool) ([]token, error) {
	var out []token
	for i := 0; i < len(q); {
		start := i
		c := q[i]
		i++
		switch c {
		case ' ', '\n', '\r', '\t':
			continue
		case 39, 34, 96:
			closed := false
			for i < len(q) {
				b := q[i]
				i++
				if b == 92 && c != 96 && !noEscape {
					i++
					continue
				}
				if b == c {
					if i < len(q) && q[i] == c {
						i++
						continue
					}
					closed = true
					break
				}
			}
			if !closed {
				return nil, unsafeDDL
			}
		case '/':
			if i < len(q) && q[i] == '*' {
				j := strings.Index(q[i+1:], "*/")
				if j < 0 {
					return nil, unsafeDDL
				}
				i += j + 3
			}
		case '#':
			return nil, unsafeDDL
		case '-':
			if i < len(q) && q[i] == '-' {
				return nil, unsafeDDL
			}
		default:
			if word(c) {
				for i < len(q) && word(q[i]) {
					i++
				}
			}
		}
		v := q[start:i]
		if word(c) {
			v = strings.ToUpper(v)
		}
		out = append(out, token{v, start, i})
	}
	return out, nil
}
func word(b byte) bool {
	return b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '_' || b == '$' || b >= 128
}

func stable(q string) string {
	ts, e := tokens(q, false)
	if e != nil {
		return q
	}
	depth := 0
	for i, t := range ts {
		switch t.value {
		case "(":
			depth++
		case ")":
			depth--
		case "AUTO_INCREMENT":
			if depth == 0 && i+2 < len(ts) && ts[i+1].value == "=" {
				return strings.TrimRight(q[:t.start], " ") + q[ts[i+2].end:]
			}
		}
	}
	return q
}
func fingerprint(objects []archive.Object) string {
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, o := range objects {
		_ = enc.Encode([]any{o.Kind, o.Name, stable(o.DDL), o.Meta})
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

type definition struct {
	object  archive.Object
	sql     string
	foreign []string
	mode    string
}

func prepare(r *archive.Reader, opt dbdriver.RestoreOptions) ([]definition, error) {
	if opt.Mode != "full" && opt.Mode != "schema" && opt.Mode != "data" || opt.All == (len(opt.IDs) > 0) {
		return nil, errors.New("invalid restore selection")
	}
	ids := map[uint64]bool{}
	for _, id := range opt.IDs {
		if id == 0 || id > uint64(len(r.Objects)) || ids[id] {
			return nil, unsafeDDL
		}
		ids[id] = true
	}
	var defs []definition
	relations := map[string]bool{}
	for _, o := range r.Objects {
		if !opt.All && !ids[o.ID] {
			continue
		}
		if opt.Mode == "data" && o.Kind != "table" {
			if opt.All {
				continue
			}
			return nil, unsafeDDL
		}
		if o.Kind == "table" || o.Kind == "view" {
			relations[o.Name] = true
		}
		mode := r.Database["sqlMode"]
		if v, ok := o.Meta.Attributes["sql_mode"]; ok && o.Kind != "table" {
			mode = v
		}
		d := definition{object: o, mode: mode, sql: o.DDL}
		if o.Unknown && (o.Kind == "table" || o.Kind == "view" || !opt.All) {
			return nil, unsafeDDL
		}
		if opt.Mode != "data" {
			if e := d.guard(r.Manifest.Source.Database, opt.Database); e != nil {
				return nil, e
			}
		}
		defs = append(defs, d)
	}
	if len(defs) == 0 {
		return nil, errors.New("no objects selected")
	}
	for _, d := range defs {
		for _, dep := range d.object.Dependencies {
			if !relations[dep] {
				return nil, fmt.Errorf("missing dependency %s", dep)
			}
		}
	}
	priority := map[string]int{"table": 0, "function": 1, "procedure": 2, "view": 3, "trigger": 4, "event": 5}
	sort.SliceStable(defs, func(i, j int) bool { return priority[defs[i].object.Kind] < priority[defs[j].object.Kind] })
	return orderViews(defs)
}

// Only locally generated, hash-bound SHOW CREATE is eligible for execution.
// Reject ambiguous qualifiers, dynamic SQL and filesystem options.
func (d *definition) guard(src, dst string) error {
	ts, e := tokens(d.sql, strings.Contains(d.mode, "NO_BACKSLASH_ESCAPES"))
	if e != nil || len(ts) < 4 || ts[0].value != "CREATE" {
		return unsafeDDL
	}
	o := d.object
	source := func(t token) bool { return t.value == ident(src) || d.sql[t.start:t.end] == src }
	found := false
	disabled := false
	var b strings.Builder
	last := 0
	for i, t := range ts {
		v := t.value
		if strings.HasPrefix(v, "/*") && o.Kind != "table" {
			return unsafeDDL
		}
		if v == strings.ToUpper(o.Kind) && i+1 < len(ts) {
			j := i + 1
			if j+2 < len(ts) && source(ts[j]) && ts[j+1].value == "." {
				j += 2
			}
			if ts[j].value == ident(o.Name) || ts[j].value == strings.ToUpper(o.Name) {
				found = true
			}
		}
		switch v {
		case "USE", "HANDLER", "LOAD", "SHUTDOWN", "RESET", "FLUSH", "LOCK", "UNLOCK", "KILL", "OUTFILE", "DUMPFILE", "DIRECTORY", "PREPARE", "EXECUTE", "LOAD_FILE", "FEDERATED", "MRG_MYISAM", "TABLESPACE", "SONAME", "INSTALL", "GRANT", "REVOKE", "GLOBAL", "CALL", "DROP", "TRUNCATE", "ALTER":
			return unsafeDDL
		case "CREATE":
			if i != 0 {
				return unsafeDDL
			}
		case ";":
			if o.Kind == "table" || o.Kind == "view" {
				return unsafeDDL
			}
		case ".":
			if i == 0 {
				return unsafeDDL
			}
			prev := ts[i-1]
			// SHOW CREATE TRIGGER preserves the original, possibly unquoted,
			// schema prefix. Bind it to the active database, also in SQL exports.
			if o.Kind == "trigger" && source(prev) && prev.value != "NEW" && prev.value != "OLD" {
				b.WriteString(d.sql[last:prev.start])
				last = t.end
			} else if prev.value == ident(src) && !(o.Kind == "view" && i >= 2 && ts[i-2].value != "FROM" && ts[i-2].value != "JOIN" && ts[i-2].value != "(" && (i+2 >= len(ts) || ts[i+2].value != ".")) {
				b.WriteString(d.sql[last:prev.start])
				if dst == "" {
					// SQL scripts execute in the database chosen by the user.
					last = t.end
				} else {
					b.WriteString(ident(dst))
					last = prev.end
				}
			} else if !isDigits(prev.value) && o.Kind != "view" && !(o.Kind == "trigger" && (prev.value == "NEW" || prev.value == "OLD") && i >= 2 && ts[i-2].value != "UPDATE" && ts[i-2].value != "INTO" && ts[i-2].value != "FROM" && ts[i-2].value != "JOIN") {
				return unsafeDDL
			}
		case "ENABLE", "DISABLE":
			if o.Kind == "event" && !disabled {
				b.WriteString(d.sql[last:t.start])
				b.WriteString("DISABLE")
				last = t.end
				disabled = true
			}
		}
	}
	if !found || o.Kind == "event" && !disabled {
		return unsafeDDL
	}
	b.WriteString(d.sql[last:])
	d.sql = b.String()
	if o.Kind != "table" {
		return nil
	}
	if ts[1].value != "TABLE" || ts[2].value != ident(o.Name) || ts[3].value != "(" || o.Meta.Engine != "InnoDB" && o.Meta.Engine != "MyISAM" && o.Meta.Engine != "MEMORY" {
		return unsafeDDL
	}
	// Split only top-level table elements. Commas in expressions, enum
	// literals and composite keys never separate definitions.
	ts, e = tokens(d.sql, strings.Contains(d.mode, "NO_BACKSLASH_ESCAPES"))
	if e != nil {
		return e
	}
	start, depth := 4, 1
	var fields []string
	for i := 4; i < len(ts); i++ {
		switch ts[i].value {
		case "(":
			depth++
		case ")":
			depth--
		}
		if depth == 0 || depth == 1 && ts[i].value == "," {
			if start >= i {
				return unsafeDDL
			}
			field := d.sql[ts[start].start:ts[i-1].end]
			if ts[start].value == "CONSTRAINT" && start+2 < i && ts[start+2].value == "FOREIGN" {
				d.foreign = append(d.foreign, "ALTER TABLE "+ident(o.Name)+" ADD "+field)
			} else {
				fields = append(fields, field)
			}
			if depth == 0 {
				d.sql = d.sql[:ts[3].end] + strings.Join(fields, ", ") + d.sql[ts[i].start:]
				return nil
			}
			start = i + 1
		}
	}
	return unsafeDDL
}
func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
