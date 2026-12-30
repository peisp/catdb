package mysqldrv

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"catdb/internal/core/backup/archive"
	"catdb/internal/dbdriver"
)

func (Driver) BackupDriver() string { return driverName }

var _ dbdriver.BackupProvider = Driver{}
var mysqlSeries = regexp.MustCompile(`^(5\.7|8\.0|8\.4)\.[0-9]+(-[a-zA-Z0-9._-]+)?$`)

func series(version, comment string) (string, error) {
	match := mysqlSeries.FindStringSubmatch(version)
	official := comment == "MySQL" || strings.HasPrefix(comment, "MySQL Community Server") || strings.HasPrefix(comment, "MySQL Enterprise Server")
	distribution := strings.ToLower(version + " " + comment)
	if match == nil || !official || strings.Contains(distribution, "mariadb") || strings.Contains(distribution, "percona") || strings.Contains(distribution, "tidb") {
		return "", errors.New("unsupported MySQL distribution or version")
	}
	return match[1], nil
}
func ident(name string) string { return dialect{}.QuoteIdentifier(name) }

type backupSession struct {
	*sql.Conn
	db, version, server, mode, charset, collation, account string
	packet                                                 int
}

// USE, sql_mode, time zone and transaction settings outlive sql.Conn.Close.
// Discard this physical session even when cleanup SQL failed or was canceled.
func (s *backupSession) Close() {
	_ = s.Conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = s.Conn.Close()
}

func openBackup(ctx context.Context, conn dbdriver.Connection, db string) (*backupSession, error) {
	switch strings.ToLower(db) {
	case "", "mysql", "sys", "performance_schema", "information_schema":
		return nil, errors.New("expected user database")
	}
	c, ok := conn.(*connection)
	if !ok || c.mariadb {
		return nil, errors.New("expected MySQL")
	}
	raw, e := c.db.Conn(ctx)
	if e != nil {
		return nil, e
	}
	s := &backupSession{Conn: raw, db: db}
	var comment string
	e = s.QueryRowContext(ctx, "SELECT VERSION(),@@version_comment,@@server_uuid,@@sql_mode,@@max_allowed_packet,CURRENT_USER()").Scan(&s.version, &comment, &s.server, &s.mode, &s.packet, &s.account)
	if e == nil {
		_, e = series(s.version, comment)
	}
	if e == nil {
		e = s.QueryRowContext(ctx, "SELECT DEFAULT_CHARACTER_SET_NAME,DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME=?", db).Scan(&s.charset, &s.collation)
	}
	if e == nil {
		for _, q := range []string{"SET NAMES utf8mb4", "SET SESSION time_zone='+00:00',lock_wait_timeout=10,sql_quote_show_create=1", "USE " + ident(db)} {
			if _, e = s.ExecContext(ctx, q); e != nil {
				break
			}
		}
	}
	if e != nil {
		s.Close()
		return nil, e
	}
	return s, nil
}

func (s *backupSession) maps(ctx context.Context, q string, args ...any) ([]map[string]string, error) {
	rows, e := s.QueryContext(ctx, q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	names, e := rows.Columns()
	if e != nil {
		return nil, e
	}
	var result []map[string]string
	for rows.Next() {
		values := make([]sql.NullString, len(names))
		dest := make([]any, len(names))
		for i := range values {
			dest[i] = &values[i]
		}
		if e = rows.Scan(dest...); e != nil {
			return nil, e
		}
		m := map[string]string{}
		for i, v := range values {
			if v.Valid {
				m[strings.ToLower(names[i])] = v.String
			}
		}
		result = append(result, m)
	}
	return result, rows.Err()
}

func logical(native string) (string, error) {
	t, _, _ := strings.Cut(native, "(")
	t, _, _ = strings.Cut(t, " ")
	switch t {
	case "tinyint", "smallint", "mediumint", "int", "bigint", "year":
		if strings.Contains(native, "unsigned") {
			return "uint", nil
		}
		return "int", nil
	case "enum", "set":
		return "uint", nil
	case "float", "double", "decimal", "json", "bit":
		return t, nil
	case "binary", "varbinary", "tinyblob", "blob", "mediumblob", "longblob":
		return "binary", nil
	case "char", "varchar", "tinytext", "text", "mediumtext", "longtext":
		return "text", nil
	case "date", "datetime", "timestamp", "time":
		return "temporal", nil
	case "geometry", "point", "linestring", "polygon", "multipoint", "multilinestring", "multipolygon", "geometrycollection", "geomcollection":
		return "geometry", nil
	}
	return "", errors.New("unsupported column type")
}
func (s *backupSession) tableMeta(ctx context.Context, o *archive.Object) error {
	cols, e := s.maps(ctx, `SELECT COLUMN_NAME,COLUMN_TYPE,IS_NULLABLE,COLUMN_DEFAULT,CHARACTER_SET_NAME,COLLATION_NAME,EXTRA,GENERATION_EXPRESSION FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=? AND TABLE_NAME=? ORDER BY ORDINAL_POSITION`, s.db, o.Name)
	if e != nil {
		return e
	}
	if len(cols) == 0 {
		return errors.New("missing columns")
	}
	for _, m := range cols {
		t, e := logical(m["column_type"])
		if e != nil {
			return e
		}
		c := archive.Column{Name: m["column_name"], Type: t, Native: m["column_type"], Nullable: m["is_nullable"] == "YES", Charset: m["character_set_name"], Collation: m["collation_name"], Extra: m["extra"], Expression: m["generation_expression"]}
		if d, ok := m["column_default"]; ok {
			c.Default = &d
		}
		o.Meta.Columns = append(o.Meta.Columns, c)
	}
	o.Meta.Indexes, e = s.maps(ctx, `SELECT INDEX_NAME,NON_UNIQUE,SEQ_IN_INDEX,COLUMN_NAME,COLLATION,SUB_PART,INDEX_TYPE FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=? AND TABLE_NAME=? ORDER BY INDEX_NAME,SEQ_IN_INDEX`, s.db, o.Name)
	if e != nil {
		return e
	}
	o.Meta.Constraints, e = s.maps(ctx, `SELECT CONSTRAINT_NAME,COLUMN_NAME,REFERENCED_TABLE_SCHEMA,REFERENCED_TABLE_NAME,REFERENCED_COLUMN_NAME FROM information_schema.KEY_COLUMN_USAGE WHERE TABLE_SCHEMA=? AND TABLE_NAME=? ORDER BY CONSTRAINT_NAME,ORDINAL_POSITION`, s.db, o.Name)
	for _, v := range o.Meta.Constraints {
		if name := v["referenced_table_name"]; name != "" {
			if v["referenced_table_schema"] != s.db {
				o.Unknown = true
			}
			o.Dependencies = append(o.Dependencies, name)
		}
	}
	return e
}
func (s *backupSession) catalog(ctx context.Context) ([]archive.Object, error) {
	list, e := s.maps(ctx, `SELECT IF(TABLE_TYPE='VIEW','view','table') AS kind,TABLE_NAME AS obj,ENGINE AS engine,0 AS action_order FROM information_schema.TABLES WHERE TABLE_SCHEMA=?
 UNION ALL SELECT LOWER(ROUTINE_TYPE),ROUTINE_NAME,NULL,0 FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA=?
 UNION ALL SELECT 'trigger',TRIGGER_NAME,NULL,ACTION_ORDER FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA=?
 UNION ALL SELECT 'event',EVENT_NAME,NULL,0 FROM information_schema.EVENTS WHERE EVENT_SCHEMA=? ORDER BY kind,action_order,obj`, s.db, s.db, s.db, s.db)
	if e != nil {
		return nil, e
	}
	var objects []archive.Object
	for _, v := range list {
		o := archive.Object{Name: v["obj"], Kind: v["kind"]}
		o.Meta.Engine = v["engine"]
		defs, e := s.maps(ctx, "SHOW CREATE "+strings.ToUpper(o.Kind)+" "+ident(s.db)+"."+ident(o.Name))
		if e != nil {
			return nil, e
		}
		if len(defs) != 1 {
			return nil, errors.New("missing definition")
		}
		key := "create " + o.Kind
		if o.Kind == "trigger" {
			key = "sql original statement"
		}
		o.DDL = defs[0][key]
		if o.DDL == "" {
			return nil, errors.New("incomplete definition")
		}
		delete(defs[0], key)
		o.Meta.Attributes = defs[0]
		if o.Kind == "table" {
			if e = s.tableMeta(ctx, &o); e != nil {
				return nil, e
			}
		} else if o.Kind == "view" {
			if e = viewDependencies(&o, s.db); e != nil {
				o.Unknown = true
			}
		} else {
			o.Unknown = true
			if o.Kind == "trigger" {
				o.Meta.Attributes["action_order"] = v["action_order"]
				var table string
				if e = s.QueryRowContext(ctx, "SELECT EVENT_OBJECT_TABLE FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA=? AND TRIGGER_NAME=?", s.db, o.Name).Scan(&table); e != nil {
					return nil, e
				}
				o.Dependencies = []string{table}
			}
		}
		objects = append(objects, o)
	}
	for i := range objects {
		o := &objects[i]
		if o.Kind == "trigger" || o.Kind == "event" || o.Kind == "procedure" || o.Kind == "function" {
			o.Unknown = !programDependencies(o, s.db, objects)
		}
	}
	return objects, nil
}

func projection(cols []archive.Column) string {
	var expr []string
	for _, c := range cols {
		v := ident(c.Name)
		switch {
		case strings.HasPrefix(c.Native, "enum(") || strings.HasPrefix(c.Native, "set("):
			v += " + 0"
		case c.Type == "text":
			v = "CAST(" + v + " AS BINARY)"
		case c.Type == "geometry":
			v = "CONCAT(REVERSE(UNHEX(LPAD(HEX(ST_SRID(" + v + ")),8,'0'))),ST_AsWKB(" + v + "))"
		}
		expr = append(expr, v)
	}
	if len(expr) == 0 {
		return "1"
	}
	return strings.Join(expr, ",")
}
func (s *backupSession) scan(ctx context.Context, o archive.Object, emit func([][]byte) error, p dbdriver.BackupProgress) error {
	cols := o.Writable()
	rows, e := s.QueryContext(ctx, "SELECT "+projection(cols)+" FROM "+ident(s.db)+"."+ident(o.Name))
	if e != nil {
		return e
	}
	defer rows.Close()
	data := make([][]byte, max(1, len(cols)))
	dest := make([]any, len(data))
	for i := range data {
		dest[i] = &data[i]
	}
	for rows.Next() {
		if e = rows.Scan(dest...); e != nil {
			return e
		}
		var size int64
		for _, b := range data {
			size += int64(len(b))
		}
		if e = emit(data[:len(cols)]); e != nil {
			return e
		}
		if e = p("snapshot", 0, 1, size); e != nil {
			return e
		}
	}
	return rows.Err()
}

func (Driver) Backup(ctx context.Context, conn dbdriver.Connection, db string, mixed bool, w *archive.Writer, p dbdriver.BackupProgress) error {
	s, e := openBackup(ctx, conn, db)
	if e != nil {
		return e
	}
	defer s.Close()
	if e = s.checkVisibility(ctx); e != nil {
		return e
	}
	objects, e := s.catalog(ctx)
	if e != nil {
		return e
	}
	m := &w.Manifest
	m.Source.Database = db
	m.Source.Driver = driverName
	m.Source.Flavor = "mysql"
	m.Source.Version = s.version
	m.Consistency.Mode = "snapshot"
	m.Consistency.Data = "transactional_snapshot"
	m.Consistency.Schema = "conditional"
	for _, o := range objects {
		if o.Kind == "table" && o.Meta.Engine != "InnoDB" {
			if !mixed {
				return fmt.Errorf("non-transactional table %s (%s)", o.Name, o.Meta.Engine)
			}
			m.Consistency.Mixed = append(m.Consistency.Mixed, o.Name+" ("+o.Meta.Engine+")")
			m.Consistency.Mode = "mixed"
			m.Consistency.Data = "inconsistent"
			m.Consistency.Warnings = []string{"No common snapshot across all tables"}
		}
	}
	defs, e := s.maps(ctx, "SHOW CREATE DATABASE "+ident(db))
	if e != nil {
		return e
	}
	if len(defs) != 1 {
		return errors.New("missing database definition")
	}
	w.Database = map[string]string{"name": db, "ddl": defs[0]["create database"], "charset": s.charset, "collation": s.collation, "sqlMode": s.mode, "timeZone": "+00:00", "account": s.account}
	if _, e = s.ExecContext(ctx, "SET SESSION TRANSACTION ISOLATION LEVEL REPEATABLE READ"); e != nil {
		return e
	}
	if _, e = s.ExecContext(ctx, "START TRANSACTION WITH CONSISTENT SNAPSHOT, READ ONLY"); e != nil {
		return e
	}
	committed := false
	defer func() {
		if !committed {
			rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, _ = s.ExecContext(rollback, "ROLLBACK")
		}
	}()
	for _, o := range objects {
		e = w.Add(o, func(emit func([][]byte) error) error { return s.scan(ctx, o, emit, p) })
		if e != nil {
			return e
		}
		if e = p("snapshot", 1, 0, 0); e != nil {
			return e
		}
	}
	// Read the final dictionary outside the repeatable-read snapshot.
	// Concurrent CREATE can otherwise be invisible to information_schema.
	if _, e = s.ExecContext(ctx, "COMMIT"); e != nil {
		return e
	}
	committed = true
	after, e := s.catalog(ctx)
	if e != nil {
		return e
	}
	if fingerprint(objects) != fingerprint(after) {
		e = errors.New("schema changed during backup")
		return e
	}
	return nil
}

// Require explicit visibility instead of treating filtered metadata as an empty database.
func (s *backupSession) checkVisibility(ctx context.Context) error {
	rows, e := s.maps(ctx, "SHOW GRANTS")
	if e != nil {
		return e
	}
	for _, row := range rows {
		for _, grant := range row {
			if strings.HasPrefix(grant, "GRANT ALL PRIVILEGES ON *.* TO ") {
				return nil
			}
		}
	}
	// A schema grant alone can hide routine bodies and reverse dependencies.
	var n int
	e = s.QueryRowContext(ctx, `SELECT COUNT(DISTINCT PRIVILEGE_TYPE) FROM information_schema.USER_PRIVILEGES WHERE REPLACE(GRANTEE,CHAR(39),'')=CURRENT_USER() AND PRIVILEGE_TYPE IN ('SELECT','SHOW VIEW','EVENT','TRIGGER')`).Scan(&n)
	if e != nil {
		return e
	}
	if n != 4 {
		return errors.New("cannot verify metadata visibility (SELECT, SHOW VIEW, EVENT, TRIGGER)")
	}
	return nil
}

func (Driver) BackupIdentity(ctx context.Context, conn dbdriver.Connection) (string, error) {
	c, ok := conn.(*connection)
	if !ok || c.mariadb {
		return "", errors.New("expected MySQL")
	}
	var id string
	e := c.db.QueryRowContext(ctx, "SELECT @@server_uuid").Scan(&id)
	return id, e
}
