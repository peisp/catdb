package services

import (
	"context"
	"path/filepath"
	"testing"

	"catdb/internal/core/session"
	"catdb/internal/dbdriver"
	"catdb/internal/registry"
	"catdb/internal/storage"
)

func TestLooksLikeRowsQuery(t *testing.T) {
	cases := map[string]bool{
		"SELECT * FROM t": true,
		"  select 1":      true,
		"WITH cte AS (SELECT 1) SELECT * FROM cte": true,
		"SHOW TABLES":      true,
		"DESCRIBE t":       true,
		"EXPLAIN SELECT 1": true,
		"TABLE t":          true,
		"VALUES (1)":       true,
		"(SELECT 1)":       true,
		"\n\tSELECT 1":     true,

		"INSERT INTO t VALUES (1)": false,
		"UPDATE t SET x=1":         false,
		"DELETE FROM t":            false,
		"CREATE TABLE t (x INT)":   false,
		"DROP TABLE t":             false,
		"BEGIN":                    false,
		"COMMIT":                   false,
	}
	for in, want := range cases {
		if got := looksLikeRowsQuery(in); got != want {
			t.Errorf("looksLikeRowsQuery(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestIsCountableQuery(t *testing.T) {
	cases := map[string]bool{
		"SELECT * FROM t":                    true,
		"  select id from t limit 5":         true,
		"WITH x AS (SELECT 1) SELECT *":      true,
		"(SELECT 1)":                         true,
		"TABLE t":                            true,
		"VALUES ROW(1)":                      true,
		"-- note\nSELECT 1":                  true,
		"# note\nSELECT 1":                   true,
		"/* c */ SELECT 1":                   true,
		"/* a */\n-- b\nSELECT 1":            true,
		"SELECT for_update FROM t":           true,
		"SHOW TABLES":                        false,
		"EXPLAIN SELECT 1":                   false,
		"DESC t":                             false,
		"UPDATE t SET a=1":                   false,
		"INSERT INTO t VALUES (1)":           false,
		"-- only a comment":                  false,
		"SELECT * FROM t FOR UPDATE":         false,
		"SELECT * FROM t for share":          false,
		"SELECT * FROM t LOCK IN SHARE MODE": false,
		"SELECT 1 FROM t\nFOR\nUPDATE":       false,
	}
	for in, want := range cases {
		if got := isCountableQuery(in); got != want {
			t.Errorf("isCountableQuery(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestScalarToInt64(t *testing.T) {
	for _, c := range []struct {
		in   any
		want int64
		ok   bool
	}{
		{int64(42), 42, true},
		{uint64(7), 7, true},
		{[]byte("123"), 123, true},
		{"9", 9, true},
		{3.14, 0, false},
	} {
		got, err := scalarToInt64(c.in)
		if c.ok && (err != nil || got != c.want) {
			t.Errorf("scalarToInt64(%v) = %d, %v; want %d", c.in, got, err, c.want)
		}
		if !c.ok && err == nil {
			t.Errorf("scalarToInt64(%v) expected error", c.in)
		}
	}
}

// --- session namespace -------------------------------------------------------

type nsFakeQuerier struct{ execs *[]string }

func (q nsFakeQuerier) Exec(_ context.Context, sql string, _ ...any) (dbdriver.ExecResult, error) {
	*q.execs = append(*q.execs, sql)
	return dbdriver.ExecResult{}, nil
}
func (q nsFakeQuerier) Query(_ context.Context, sql string, _ ...any) (dbdriver.ResultSet, error) {
	*q.execs = append(*q.execs, sql)
	return nil, nil
}
func (nsFakeQuerier) Explain(context.Context, string) (dbdriver.ResultSet, error) {
	return nil, nil
}

type nsFakeTx struct {
	nsFakeQuerier
	committed *bool
}

func (t nsFakeTx) Commit() error   { *t.committed = true; return nil }
func (t nsFakeTx) Rollback() error { return nil }

type nsFakeConn struct {
	dbdriver.Connection
	execs     []string
	committed bool
}

func (c *nsFakeConn) Querier() dbdriver.Querier { return nsFakeQuerier{execs: &c.execs} }
func (c *nsFakeConn) Begin(context.Context, *dbdriver.TxOptions) (dbdriver.Tx, error) {
	return nsFakeTx{nsFakeQuerier{execs: &c.execs}, &c.committed}, nil
}

type nsFakeDialect struct {
	dbdriver.Dialect
	stmt string // DefaultNamespaceSQL keyword; "" = the dialect has none
}

func (d nsFakeDialect) DefaultNamespaceSQL(name string) string {
	if d.stmt == "" {
		return ""
	}
	return d.stmt + " " + name
}

type nsFakeDriver struct {
	dbdriver.Driver
	name    string
	caps    dbdriver.Capabilities
	dialect dbdriver.Dialect
}

func (d nsFakeDriver) Name() string                        { return d.name }
func (d nsFakeDriver) Capabilities() dbdriver.Capabilities { return d.caps }
func (d nsFakeDriver) Dialect() dbdriver.Dialect           { return d.dialect }

// namespaceService wires a QueryService whose driver manager resolves the
// registered fake driver for one saved connection profile.
func namespaceService(t *testing.T, driver nsFakeDriver) (*QueryService, string) {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "catdb.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	prof, err := store.SaveConnection(context.Background(), storage.ConnectionProfile{Name: "ns", Driver: driver.Name()})
	if err != nil {
		t.Fatal(err)
	}
	registry.Register(driver)
	return NewQueryService(session.NewManager(store, nil)), prof.ID
}

// A MySQL-style driver (no schema level) must run the picked database as the
// session default before the user's SQL, inside one pinned transaction.
func TestAcquireQuerierAppliesDatabaseAsNamespace(t *testing.T) {
	svc, connID := namespaceService(t, nsFakeDriver{name: "services-ns-mysql", dialect: nsFakeDialect{stmt: "USE"}})
	conn := &nsFakeConn{}
	ctx := context.Background()
	q, tx, err := svc.acquireQuerier(ctx, ctx, conn, connID, "shop", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	releaseTx(tx, nil)
	if len(conn.execs) != 2 || conn.execs[0] != "USE shop" || conn.execs[1] != "SELECT 1" {
		t.Fatalf("execs = %v", conn.execs)
	}
	if !conn.committed {
		t.Fatal("the pinned namespace transaction must be committed")
	}
}

// With neither database nor schema picked the connection default stays in
// effect: no statement, no transaction.
func TestAcquireQuerierDefaultNamespaceStaysPlain(t *testing.T) {
	svc, connID := namespaceService(t, nsFakeDriver{name: "services-ns-plain", dialect: nsFakeDialect{stmt: "USE"}})
	conn := &nsFakeConn{}
	ctx := context.Background()
	q, tx, err := svc.acquireQuerier(ctx, ctx, conn, connID, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if tx != nil {
		t.Fatal("no namespace picked must not pin a transaction")
	}
	if _, err := q.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if len(conn.execs) != 1 || conn.execs[0] != "SELECT 1" {
		t.Fatalf("execs = %v", conn.execs)
	}
}

// Schema-exposing drivers keep the schema as the namespace: a database alone
// is routed, never turned into a namespace statement.
func TestAcquireQuerierSchemaDriverUsesSchema(t *testing.T) {
	driver := nsFakeDriver{name: "services-ns-schema", caps: dbdriver.Capabilities{Schemas: true}, dialect: nsFakeDialect{stmt: "SET search_path TO"}}
	svc, connID := namespaceService(t, driver)
	conn := &nsFakeConn{}
	ctx := context.Background()
	q, tx, err := svc.acquireQuerier(ctx, ctx, conn, connID, "shop", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if tx != nil {
		t.Fatal("a database alone must not pin a namespace transaction on a schema driver")
	}
	if _, err := q.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatal(err)
	}
	if len(conn.execs) != 1 {
		t.Fatalf("execs = %v", conn.execs)
	}

	q, tx, err = svc.acquireQuerier(ctx, ctx, conn, connID, "shop", "public", "")
	if err != nil {
		t.Fatal(err)
	}
	if tx == nil {
		t.Fatal("a chosen schema must pin the session namespace")
	}
	releaseTx(tx, nil)
	if len(conn.execs) != 2 || conn.execs[1] != "SET search_path TO public" {
		t.Fatalf("execs = %v", conn.execs)
	}
}
