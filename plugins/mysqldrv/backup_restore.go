package mysqldrv

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"catdb/internal/core/backup/archive"
	"catdb/internal/dbdriver"
)

func (s *backupSession) plan(ctx context.Context, r *archive.Reader, opt dbdriver.RestoreOptions, defs []definition) (dbdriver.RestorePlan, error) {
	p := dbdriver.RestorePlan{Server: s.server, Version: s.version, Database: s.db, Hash: r.Hash}
	src := r.Manifest.Source
	a, e := series(src.Version, "MySQL")
	b, _ := series(s.version, "MySQL")
	if e != nil || a != b || src.Flavor != "mysql" || src.Driver != driverName || s.charset != r.Database["charset"] || s.collation != r.Database["collation"] {
		return p, errors.New("incompatible MySQL version or database defaults")
	}
	if opt.ReplaceDatabase && (!opt.All || !opt.Overwrite || opt.Mode != "full") {
		return p, errors.New("database replacement requires full restore")
	}
	if src.Version != s.version {
		if e = s.patchCheck(ctx, defs); e != nil {
			return p, e
		}
	}
	if e = s.checkVisibility(ctx); e != nil {
		return p, e
	}
	if e = s.checkModes(ctx, r, defs); e != nil {
		return p, e
	}
	if opt.External && opt.Mode != "data" {
		if e = s.checkImported(ctx, defs); e != nil {
			return p, e
		}
	}
	existing, e := s.catalog(ctx)
	if e != nil {
		return p, e
	}
	objects := map[string]archive.Object{}
	key := func(o archive.Object) string {
		k := o.Kind
		if k == "view" {
			k = "table"
		}
		return k + " " + strings.ToLower(o.Name)
	}
	for _, o := range existing {
		if _, duplicate := objects[key(o)]; duplicate {
			return p, errors.New("ambiguous target object names")
		}
		objects[key(o)] = o
	}
	selected := map[string]bool{}
	for _, d := range defs {
		o := d.object
		if selected[key(o)] {
			return p, errors.New("ambiguous source object names")
		}
		selected[key(o)] = true
		label := o.Kind + " " + o.Name
		if o.Kind != "table" && (r.Database["account"] != s.account || !sameDefiner(o.DDL, s.account)) {
			return p, unsafeDDL
		}
		old, exists := objects[key(o)]
		if !opt.ReplaceDatabase && exists && (old.Kind != o.Kind || old.Name != o.Name) {
			return p, unsafeDDL
		}
		if opt.Mode != "schema" && o.Kind == "table" {
			// Preflight oversize rows before dropping or clearing the first object.
			if e = checkPackets(ctx, r, o, s.packet); e != nil {
				return p, e
			}
		}
		if opt.Mode == "data" {
			if !exists || !reflect.DeepEqual(old.Meta.Columns, o.Meta.Columns) || stable(old.DDL) != stable(o.DDL) || old.Meta.Engine != "InnoDB" {
				return p, errors.New("data restore needs compatible InnoDB tables")
			}
			var n int
			if e = s.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM "+ident(o.Name)+" LIMIT 1)").Scan(&n); e != nil {
				return p, e
			}
			exists = n != 0
		}
		if exists && !opt.ReplaceDatabase {
			if !opt.Overwrite {
				return p, fmt.Errorf("object conflict: %s", label)
			}
			p.Remove = append(p.Remove, label)
		}
		if opt.Mode == "data" {
			var hasTrigger bool
			if e = s.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM information_schema.TRIGGERS WHERE EVENT_OBJECT_SCHEMA=? AND EVENT_OBJECT_TABLE=?)", s.db, o.Name).Scan(&hasTrigger); e != nil {
				return p, e
			}
			if hasTrigger {
				return p, errors.New("data restore would fire existing triggers")
			}
		}
		p.Create = append(p.Create, label)
	}
	if opt.Mode == "data" {
		if _, e = s.dataChecks(ctx, defs); e != nil {
			return p, e
		}
	} else if e = s.removalOrder(ctx, &p, existing, opt.ReplaceDatabase); e != nil {
		return p, e
	}
	if opt.Mode != "data" {
		removed := map[string]bool{}
		for _, label := range p.Remove {
			removed[label] = true
		}
		keys := map[string]bool{}
		for _, o := range existing {
			if !removed["table "+o.Name] {
				for _, fk := range o.Meta.Constraints {
					if fk["referenced_table_name"] != "" {
						keys[strings.ToLower(fk["constraint_name"])] = true
					}
				}
			}
		}
		for _, d := range defs {
			for _, fk := range d.object.Meta.Constraints {
				if fk["referenced_table_name"] != "" && keys[strings.ToLower(fk["constraint_name"])] {
					return p, errors.New("foreign key name conflicts with retained table")
				}
			}
		}
	}
	if e = s.checkWritePrivileges(ctx, p, opt); e != nil {
		return p, e
	}
	contents, e := s.targetContents(ctx, existing, p.Remove)
	if e != nil {
		return p, e
	}
	raw, _ := json.Marshal([]any{p, opt, fingerprint(existing), s.account, s.mode, s.packet, contents})
	p.Token = fmt.Sprintf("%x", sha256.Sum256(raw))
	return p, nil
}
func (Driver) PreflightRestore(ctx context.Context, c dbdriver.Connection, r *archive.Reader, opt dbdriver.RestoreOptions) (dbdriver.RestorePlan, error) {
	defs, e := prepare(r, opt)
	if e != nil {
		return dbdriver.RestorePlan{}, e
	}
	s, e := openBackup(ctx, c, opt.Database)
	if e != nil {
		return dbdriver.RestorePlan{}, e
	}
	defer s.Close()
	return s.plan(ctx, r, opt, defs)
}

func insertPrefix(o archive.Object) string {
	var names []string
	for _, c := range o.Writable() {
		names = append(names, ident(c.Name))
	}
	return "INSERT INTO " + ident(o.Name) + " (" + strings.Join(names, ",") + ") VALUES "
}
func value(c archive.Column, v []byte, offline bool) (string, []any) {
	if v == nil {
		return "NULL", nil
	}
	numeric := c.Type == "uint" || c.Type == "int" || c.Type == "float" || c.Type == "double" || c.Type == "decimal"
	if c.Type == "geometry" {
		srid := binary.LittleEndian.Uint32(v)
		v = v[4:]
		if offline {
			return fmt.Sprintf("ST_GeomFromWKB(X'%x',%d)", v, srid), nil
		}
		return "ST_GeomFromWKB(UNHEX(?),?)", []any{hex.EncodeToString(v), srid}
	}
	if numeric {
		if offline {
			return string(v), nil
		}
		if c.Type == "uint" {
			n, _ := strconv.ParseUint(string(v), 10, 64)
			return "?", []any{n}
		}
		return "?", []any{string(v)}
	}
	if offline {
		lit := "X'" + hex.EncodeToString(v) + "'"
		if c.Type == "json" {
			lit = "CONVERT(" + lit + " USING utf8mb4)"
		}
		return lit, nil
	}
	if c.Type == "text" || c.Type == "binary" || c.Type == "bit" {
		// Prepared byte parameters can be interpreted as connection-charset
		// strings. Transfer ASCII hex and convert from binary on the server.
		return "UNHEX(?)", []any{hex.EncodeToString(v)}
	}
	if c.Type == "json" {
		return "CONVERT(? USING utf8mb4)", []any{v}
	}
	return "?", []any{v}
}
func writeRows(ctx context.Context, r *archive.Reader, o archive.Object, s *backupSession, w io.Writer, p dbdriver.BackupProgress) error {
	cols := o.Writable()
	prefix := insertPrefix(o)
	limit := 4 << 20
	if s != nil {
		limit = min(limit, s.packet-1024)
	}
	var args []any
	var tuples []string
	size := len(prefix)
	flush := func() error {
		if len(tuples) == 0 {
			return nil
		}
		if _, e := s.ExecContext(ctx, prefix+strings.Join(tuples, ","), args...); e != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("insert failed for table %s", o.Name)
		}
		n := len(tuples)
		tuples = nil
		args = nil
		size = len(prefix)
		return p("insert", 0, int64(n), 0)
	}
	var expected archive.RowDigest
	e := r.Rows(ctx, o, func(row [][]byte) error {
		if s != nil {
			if e := expected.Add(cols, row); e != nil {
				return e
			}
		}
		var parts []string
		var params []any
		count, wire := 0, 0
		for i, v := range row {
			q, a := value(cols[i], v, s == nil)
			parts = append(parts, q)
			params = append(params, a...)
			count += len(v)
			wire += len(v) + 16
			if strings.Contains(q, "UNHEX") {
				wire += len(v)
			}
		}
		tuple := "(" + strings.Join(parts, ",") + ")"
		if s == nil {
			if _, e := fmt.Fprintln(w, prefix+tuple+";"); e != nil {
				return e
			}
			return p("export", 0, 1, int64(count))
		}
		if wire+len(tuple)+len(prefix) > s.packet-1024 {
			return errors.New("row exceeds packet budget")
		}
		if len(tuples) >= 1000 || size+wire+len(tuple) > limit || len(args)+len(params) > 65535 {
			if e := flush(); e != nil {
				return e
			}
		}
		tuples = append(tuples, tuple)
		args = append(args, params...)
		size += wire + len(tuple)
		return p("insert", 0, 0, int64(count))
	})
	if e != nil {
		return e
	}
	if s != nil {
		if e = flush(); e != nil {
			return e
		}
		var got archive.RowDigest
		if e = p("checking "+o.Name, 0, 0, 0); e != nil {
			return e
		}
		if e = s.scan(ctx, o, func(row [][]byte) error { return got.Add(cols, row) }, func(string, int64, int64, int64) error { return ctx.Err() }); e != nil {
			return e
		}
		if got != expected {
			return fmt.Errorf("restored row content mismatch in %s", o.Name)
		}
	}
	return nil
}

func (Driver) Restore(ctx context.Context, c dbdriver.Connection, r *archive.Reader, opt dbdriver.RestoreOptions, plan dbdriver.RestorePlan, p dbdriver.BackupProgress) error {
	defs, e := prepare(r, opt)
	if e != nil {
		return e
	}
	s, e := openBackup(ctx, c, opt.Database)
	if e != nil {
		return e
	}
	defer s.Close()
	current, e := s.plan(ctx, r, opt, defs)
	if e != nil {
		return e
	}
	if plan.Token != current.Token {
		return errors.New("restore plan changed")
	}
	if _, e = s.ExecContext(ctx, "SET SESSION autocommit=1,foreign_key_checks=1,unique_checks=1"); e != nil {
		return e
	}
	if opt.Mode == "data" {
		return s.restoreData(ctx, r, defs, current, p)
	}
	for _, fk := range current.ForeignKeys {
		if _, e = s.ExecContext(ctx, "ALTER TABLE "+ident(fk[0])+" DROP FOREIGN KEY "+ident(fk[1])); e != nil {
			return e
		}
		if e = p("removed foreign key "+fk[0]+"."+fk[1], 0, 0, 0); e != nil {
			return e
		}
	}
	for _, label := range current.Remove {
		kind, name, _ := strings.Cut(label, " ")
		q := "DROP " + strings.ToUpper(kind) + " " + ident(name)

		if _, e = s.ExecContext(ctx, q); e != nil {
			return e
		}
		if e = p("removed "+label, 0, 0, 0); e != nil {
			return e
		}
	}
	if e = replay(ctx, r, opt, defs, s, nil, p); e != nil {
		return e
	}
	return s.verifyRestored(ctx, defs)
}
func (Driver) ExportSQL(ctx context.Context, r *archive.Reader, opt dbdriver.RestoreOptions, w io.Writer, p dbdriver.BackupProgress) error {
	opt.Database = ""
	defs, e := prepare(r, opt)
	if e != nil {
		return e
	}
	if _, e = fmt.Fprintf(w, "-- CatDB MySQL %q consistency %q. Review before execution. Data-only requires empty compatible tables without triggers.\nSET @catdb_old_mode=@@SESSION.sql_mode, @catdb_old_zone=@@SESSION.time_zone, @catdb_old_client=@@SESSION.character_set_client, @catdb_old_results=@@SESSION.character_set_results, @catdb_old_collation=@@SESSION.collation_connection;\nSET NAMES utf8mb4;\nSET time_zone='+00:00';\n", r.Manifest.Source.Version, r.Manifest.Consistency.Data); e != nil {
		return e
	}
	if e = replay(ctx, r, opt, defs, nil, w, p); e != nil {
		return e
	}
	_, e = fmt.Fprintln(w, "SET SESSION sql_mode=@catdb_old_mode, time_zone=@catdb_old_zone, character_set_client=@catdb_old_client, character_set_results=@catdb_old_results, collation_connection=@catdb_old_collation;")
	return e
}
func replay(ctx context.Context, r *archive.Reader, opt dbdriver.RestoreOptions, defs []definition, s *backupSession, w io.Writer, p dbdriver.BackupProgress) error {
	exec := func(q string) error {
		if s != nil {
			_, e := s.ExecContext(ctx, q)
			return e
		}
		if strings.Contains(q, ";") {
			if strings.Contains(q, "$$") {
				return unsafeDDL
			}
			_, e := fmt.Fprintf(w, "DELIMITER $$\n%s$$\nDELIMITER ;\n", q)
			return e
		}
		_, e := fmt.Fprintln(w, q+";")
		return e
	}
	setMode := func(mode string) error {
		if s != nil {
			_, e := s.ExecContext(ctx, "SET SESSION sql_mode=?", mode)
			return e
		}
		return exec(fmt.Sprintf("SET SESSION sql_mode=X'%x'", mode))
	}
	if e := setMode(r.Database["sqlMode"]); e != nil {
		return e
	}
	if opt.Mode != "data" {
		for _, d := range defs {
			if d.object.Kind == "table" {
				if e := exec(d.sql); e != nil {
					return e
				}
				if e := p("created table "+d.object.Name, 0, 0, 0); e != nil {
					return e
				}
				if s != nil {
					if e := s.verifyShape(ctx, d.object); e != nil {
						return e
					}
				}
			}
		}
	}
	if opt.Mode != "schema" {
		if e := exec(dataMode); e != nil {
			return e
		}
		for _, d := range defs {
			if d.object.Kind == "table" {
				if e := writeRows(ctx, r, d.object, s, w, p); e != nil {
					return e
				}
			}
		}
	}
	for _, d := range defs {
		if opt.Mode != "data" {
			if e := setMode(d.mode); e != nil {
				return e
			}
			for _, q := range d.foreign {
				if e := exec(q); e != nil {
					return e
				}
				if e := p("created foreign key "+d.object.Name, 0, 0, 0); e != nil {
					return e
				}
			}
			if d.object.Kind != "table" {
				attrs := d.object.Meta.Attributes
				if coll := attrs["collation_connection"]; coll != "" {
					if !plainName(coll) {
						return unsafeDDL
					}
					if e := exec(fmt.Sprintf("SET SESSION collation_connection=X'%x'", coll)); e != nil {
						return e
					}
				}
				if d.object.Kind == "event" {
					if tz := attrs["time_zone"]; tz != "" {
						if e := exec(fmt.Sprintf("SET SESSION time_zone=X'%x'", tz)); e != nil {
							return e
						}
					}
				}
				if e := exec(d.sql); e != nil {
					return e
				}
			}
		}
		if e := p("completed "+d.object.Kind+" "+d.object.Name, 1, 0, 0); e != nil {
			return e
		}
	}
	return nil
}

// Patch changes are accepted only for the common InnoDB subset whose
// character sets and storage engine can be checked on the target.
func (s *backupSession) patchCheck(ctx context.Context, defs []definition) error {
	var n int
	if e := s.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.ENGINES WHERE ENGINE='InnoDB' AND SUPPORT IN ('YES','DEFAULT')").Scan(&n); e != nil {
		return e
	}
	if n != 1 {
		return unsafeDDL
	}
	for _, d := range defs {
		o := d.object
		if o.Kind != "table" || o.Meta.Engine != "InnoDB" || len(o.Dependencies) > 0 {
			return errors.New("unverified cross-patch object")
		}
		for _, term := range []string{"CHECK", "INVISIBLE", "PARTITION", "/*!", "SRID", "(("} {
			if strings.Contains(strings.ToUpper(o.DDL), term) {
				return unsafeDDL
			}
		}
		for _, c := range o.Meta.Columns {
			if c.Expression != "" || c.Extra != "" && c.Extra != "auto_increment" || !slices.Contains([]string{"int", "uint", "text", "binary", "decimal", "float", "double", "temporal", "bit"}, c.Type) {
				return unsafeDDL
			}
			if c.Charset != "" {
				if e := s.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.COLLATIONS WHERE CHARACTER_SET_NAME=? AND COLLATION_NAME=?", c.Charset, c.Collation).Scan(&n); e != nil {
					return e
				}
				if n != 1 {
					return unsafeDDL
				}
			}
		}
	}
	return nil
}
func sameDefiner(ddl, account string) bool {
	user, host, ok := strings.Cut(account, "@")
	if !ok {
		return false
	}
	ts, e := tokens(ddl, false)
	if e != nil {
		return false
	}
	for i, t := range ts {
		if t.value == "DEFINER" && i+4 < len(ts) && ts[i+1].value == "=" {
			return ts[i+2].value == ident(user) && ts[i+3].value == "@" && ts[i+4].value == ident(host)
		}
	}
	return false
}
func (s *backupSession) checkWritePrivileges(ctx context.Context, p dbdriver.RestorePlan, opt dbdriver.RestoreOptions) error {
	grants, e := s.maps(ctx, `SELECT PRIVILEGE_TYPE FROM information_schema.USER_PRIVILEGES WHERE REPLACE(GRANTEE,CHAR(39),'')=CURRENT_USER()
 UNION SELECT PRIVILEGE_TYPE FROM information_schema.SCHEMA_PRIVILEGES WHERE REPLACE(GRANTEE,CHAR(39),'')=CURRENT_USER() AND TABLE_SCHEMA=?`, s.db)
	if e != nil {
		return e
	}
	have := map[string]bool{}
	for _, v := range grants {
		have[v["privilege_type"]] = true
	}
	require := map[string]bool{}
	for _, label := range p.Create {
		kind, _, _ := strings.Cut(label, " ")
		switch kind {
		case "table":
			if opt.Mode != "data" {
				require["CREATE"] = true
				require["ALTER"] = true
				require["REFERENCES"] = true
			}
			if opt.Mode != "schema" {
				require["INSERT"] = true
			}
		case "view":
			require["CREATE VIEW"] = true
		case "function", "procedure":
			require["CREATE ROUTINE"] = true
		}
	}
	for _, label := range p.Remove {
		kind, _, _ := strings.Cut(label, " ")
		switch kind {
		case "table", "view":
			if opt.Mode == "data" {
				require["DELETE"] = true
			} else {
				require["DROP"] = true
			}
		case "procedure", "function":
			require["ALTER ROUTINE"] = true
		}
	}
	for k := range require {
		if !have[k] {
			return fmt.Errorf("missing privilege %s", k)
		}
	}
	return nil
}

func checkPackets(ctx context.Context, r *archive.Reader, o archive.Object, packet int) error {
	cols := o.Writable()
	overhead := len(insertPrefix(o)) + len(cols)*48 + 1024
	if overhead >= packet {
		return errors.New("column list exceeds packet budget")
	}
	// Skip table scans if even an entire chunk fits a single prepared row.
	var need bool
	for _, chunk := range o.Chunks {
		if r.EntrySize(chunk.Path)*2+overhead > packet {
			need = true
			break
		}
	}
	if !need {
		return nil
	}
	return r.Rows(ctx, o, func(row [][]byte) error {
		size := overhead
		for i, b := range row {
			size += len(b)
			switch cols[i].Type {
			case "text", "binary", "geometry", "bit":
				size += len(b)
			}
		}
		if size > packet {
			return fmt.Errorf("row in %s exceeds packet budget", o.Name)
		}
		return nil
	})
}

// Bind destructive plans to actual target contents as well as the catalog.
// The digest is part of the token only. No target row values are persisted.
func (s *backupSession) targetContents(ctx context.Context, existing []archive.Object, remove []string) (map[string]archive.RowDigest, error) {
	targets := map[string]bool{}
	for _, label := range remove {
		targets[label] = true
	}
	out := map[string]archive.RowDigest{}
	for _, o := range existing {
		if o.Kind != "table" || !targets["table "+o.Name] {
			continue
		}
		cols := o.Writable()
		var digest archive.RowDigest
		if e := s.scan(ctx, o, func(row [][]byte) error { return digest.Add(cols, row) }, func(string, int64, int64, int64) error { return ctx.Err() }); e != nil {
			return nil, e
		}
		out[o.Name] = digest
	}
	return out, nil
}

// Validate session modes before any destructive statement. A mode supported
// by the source may be unavailable on a different patch or in an import.
func (s *backupSession) checkModes(ctx context.Context, r *archive.Reader, defs []definition) error {
	modes := map[string]bool{r.Database["sqlMode"]: true}
	for _, d := range defs {
		modes[d.mode] = true
		if coll := d.object.Meta.Attributes["collation_connection"]; coll != "" && !plainName(coll) {
			return unsafeDDL
		}
	}
	for mode := range modes {
		if _, e := s.ExecContext(ctx, "SET SESSION sql_mode=?", mode); e != nil {
			return e
		}
	}
	_, e := s.ExecContext(ctx, "SET SESSION sql_mode=?", s.mode)
	return e
}

// Successful DDL may still produce warnings or omit an expired event.
func (s *backupSession) verifyRestored(ctx context.Context, defs []definition) error {
	actual, e := s.catalog(ctx)
	if e != nil {
		return e
	}
	byName := map[[2]string]archive.Object{}
	for _, o := range actual {
		byName[[2]string{o.Kind, o.Name}] = o
	}
	for _, d := range defs {
		o := d.object
		got, ok := byName[[2]string{o.Kind, o.Name}]
		if !ok {
			return fmt.Errorf("missing restored %s %s", o.Kind, o.Name)
		}
		switch o.Kind {
		case "table":
			if got.Meta.Engine != o.Meta.Engine || !reflect.DeepEqual(got.Meta.Columns, o.Meta.Columns) || !reflect.DeepEqual(got.Meta.Indexes, o.Meta.Indexes) || len(got.Meta.Constraints) != len(o.Meta.Constraints) {
				return fmt.Errorf("restored structure mismatch in %s", o.Name)
			}
			for i, fk := range got.Meta.Constraints {
				if fk["referenced_table_schema"] == s.db {
					fk["referenced_table_schema"] = o.Meta.Constraints[i]["referenced_table_schema"]
				}
				if !reflect.DeepEqual(fk, o.Meta.Constraints[i]) {
					return fmt.Errorf("restored constraint mismatch in %s", o.Name)
				}
			}
		case "event":
			var status string
			if e = s.QueryRowContext(ctx, "SELECT STATUS FROM information_schema.EVENTS WHERE EVENT_SCHEMA=? AND EVENT_NAME=?", s.db, o.Name).Scan(&status); e != nil {
				return e
			}
			if status != "DISABLED" {
				return errors.New("restored event is not disabled")
			}
		}
	}
	return nil
}
