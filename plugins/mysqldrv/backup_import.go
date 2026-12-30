package mysqldrv

import (
	"context"
	"errors"
	"strings"

	"catdb/internal/core/backup/archive"
)

// Imported SQL must pass a narrower grammar than local SHOW CREATE.
// Only declarative tables are portable. No executable comments, qualified
// writes, arbitrary expressions, stored code or SELECT-based creation.
func portableTable(d definition, selected map[string]bool) error {
	o := d.object
	if d.mode != strings.ToUpper(d.mode) || o.Kind != "table" || strings.ContainsRune(o.DDL, 0) || strings.Contains(d.mode, "ANSI") || strings.Contains(d.mode, "NO_BACKSLASH_ESCAPES") {
		return unsafeDDL
	}
	ts, e := tokens(o.DDL, false)
	if e != nil || len(ts) < 8 || ts[0].value != "CREATE" || ts[1].value != "TABLE" || ts[2].value != ident(o.Name) || ts[3].value != "(" {
		return unsafeDDL
	}
	depth, columns, end := 1, 0, 0
	first := true
	for i := 4; i < len(ts); i++ {
		v := ts[i].value
		if first {
			first = false
			switch v {
			case "KEY", "PRIMARY", "UNIQUE", "CONSTRAINT", "FULLTEXT", "SPATIAL":
			default:
				if columns >= len(o.Meta.Columns) || v != ident(o.Meta.Columns[columns].Name) {
					return unsafeDDL
				}
				c := o.Meta.Columns[columns]
				kind, e := logical(c.Native)
				if e != nil || kind != c.Type || c.Expression != "" {
					return unsafeDDL
				}
				columns++
			}
		}
		switch v {
		case "(":
			if depth != 1 || ts[i-1].value == "DEFAULT" {
				return unsafeDDL
			}
			depth++
		case ")":
			depth--
		case ",":
			first = depth == 1
		case "REFERENCES":
			if i+2 >= len(ts) || !selected[ts[i+1].value] || ts[i+2].value != "(" {
				return unsafeDDL
			}
		case "AS", "SELECT", "VALUES", "LIKE", "WITH", "CONNECTION", "UNION", "ENGINE", "CHECK", "GENERATED", "PARTITION", "INTO", "TABLE", "TABLESPACE", "DIRECTORY", "PROCEDURE", "FUNCTION", "TRIGGER", "EVENT", "GLOBAL", "INSERT", "UPDATE_XML", "LOAD", "SET_VAR", "@", ";", "?", "=", ".", ":":
			return unsafeDDL
		default:
			if strings.HasPrefix(v, "/*") || strings.HasPrefix(v, "\"") {
				return unsafeDDL
			}
		}
		if depth == 0 {
			end = i + 1
			break
		}
	}
	if columns != len(o.Meta.Columns) || end == 0 {
		return unsafeDDL
	}
	engine := false
	for i := end; i < len(ts); {
		if ts[i].value == "DEFAULT" {
			i++
		}
		if i+2 >= len(ts) || ts[i+1].value != "=" {
			return unsafeDDL
		}
		v := ts[i+2].value
		switch ts[i].value {
		case "ENGINE":
			if engine || v != strings.ToUpper(o.Meta.Engine) || v != "INNODB" && v != "MYISAM" && v != "MEMORY" {
				return unsafeDDL
			}
			engine = true
		case "CHARSET", "COLLATE", "ROW_FORMAT":
			if !plainName(v) {
				return unsafeDDL
			}
		case "AUTO_INCREMENT":
			if !isDigits(v) {
				return unsafeDDL
			}
		case "COMMENT":
			if !strings.HasPrefix(v, "'") {
				return unsafeDDL
			}
		default:
			return unsafeDDL
		}
		i += 3
	}
	if !engine {
		return unsafeDDL
	}
	return nil
}

func plainName(v string) bool {
	if v == "" {
		return false
	}
	for _, c := range []byte(v) {
		if !word(c) || c >= 128 || c == '$' {
			return false
		}
	}
	return true
}

// Ask the target parser to validate the admitted statements without executing
// any of them. No user-supplied metadata is interpolated into session SQL.
func (s *backupSession) checkImported(ctx context.Context, defs []definition) error {
	selected := map[string]bool{}
	for _, d := range defs {
		selected[ident(d.object.Name)] = true
	}
	for _, d := range defs {
		if e := portableTable(d, selected); e != nil {
			return errors.New("external definition requires offline review")
		}
		if _, e := s.ExecContext(ctx, "SET SESSION sql_mode=?", d.mode); e != nil {
			return e
		}
		for _, stmt := range append([]string{d.sql}, d.foreign...) {
			prepared, e := s.PrepareContext(ctx, stmt)
			if e != nil {
				return e
			}
			if e = prepared.Close(); e != nil {
				return e
			}
		}
	}
	_, e := s.ExecContext(ctx, "SET SESSION sql_mode=?", s.mode)
	return e
}

// Compare columns after creation, before interpreting any row bytes.
func (s *backupSession) verifyShape(ctx context.Context, o archive.Object) error {
	actual := archive.Object{Name: o.Name}
	if e := s.tableMeta(ctx, &actual); e != nil {
		return e
	}
	if len(actual.Meta.Columns) != len(o.Meta.Columns) {
		return unsafeDDL
	}
	for i, a := range actual.Meta.Columns {
		b := o.Meta.Columns[i]
		if a.Name != b.Name || a.Type != b.Type || a.Native != b.Native || a.Charset != b.Charset || a.Collation != b.Collation || a.Nullable != b.Nullable || a.Expression != b.Expression || a.Extra != b.Extra {
			return errors.New("target column metadata changed")
		}
	}
	return nil
}
