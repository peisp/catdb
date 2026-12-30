//go:build integration

package mysqldrv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"catdb/internal/core/backup/archive"
	"catdb/internal/dbdriver"
	"github.com/google/uuid"
	maria "github.com/testcontainers/testcontainers-go/modules/mariadb"
	mysql "github.com/testcontainers/testcontainers-go/modules/mysql"
)

func mustBackup(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func isolated(t *testing.T, image string) *connection {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	var host string
	var port int
	if image == "mariadb:11" {
		c, e := maria.Run(ctx, image, maria.WithDatabase("src"), maria.WithUsername("root"), maria.WithPassword("secret"))
		mustBackup(t, e)
		t.Cleanup(func() { _ = c.Terminate(context.Background()) })
		host, e = c.Host(ctx)
		mustBackup(t, e)
		p, e := c.MappedPort(ctx, "3306/tcp")
		mustBackup(t, e)
		port = int(p.Num())
	} else {
		c, e := mysql.Run(ctx, image, mysql.WithDatabase("src"), mysql.WithUsername("root"), mysql.WithPassword("secret"))
		mustBackup(t, e)
		t.Cleanup(func() { _ = c.Terminate(context.Background()) })
		host, e = c.Host(ctx)
		mustBackup(t, e)
		p, e := c.MappedPort(ctx, "3306/tcp")
		mustBackup(t, e)
		port = int(p.Num())
	}
	raw, e := (Driver{}).Open(ctx, dbdriver.ConnConfig{Host: host, Port: port, User: "root", Password: "secret", Database: "src"})
	mustBackup(t, e)
	t.Cleanup(func() { _ = raw.Close() })
	c := raw.(*connection)
	var ver, mode, cs, tz string
	mustBackup(t, c.db.QueryRowContext(ctx, "SELECT VERSION(),@@sql_mode,@@character_set_database,@@time_zone").Scan(&ver, &mode, &cs, &tz))
	t.Log(image, ver, mode, cs, tz)
	return c
}
func ignoreProgress(string, int64, int64, int64) error { return nil }
func capture(t *testing.T, c *connection, mixed bool) *archive.Reader {
	t.Helper()
	f, e := os.CreateTemp(t.TempDir(), "capture")
	mustBackup(t, e)
	t.Cleanup(func() { f.Close() })
	w := archive.New(f, uuid.NewString(), "fixture", false)
	mustBackup(t, (Driver{}).Backup(t.Context(), c, "src", mixed, w, ignoreProgress))
	mustBackup(t, w.Close())
	r, e := archive.Open(t.Context(), f)
	mustBackup(t, e)
	t.Log("archive SHA-256", r.Hash)
	return r
}
func TestBackupMatrix(t *testing.T) {
	ctx := t.Context()
	drv := Driver{}
	old := isolated(t, "mysql:8.4.4")
	latest := isolated(t, "mysql:8.4")
	_, e := old.db.ExecContext(ctx, "CREATE TABLE src.a(id INT PRIMARY KEY)")
	mustBackup(t, e)
	_, e = old.db.ExecContext(ctx, "INSERT INTO src.a VALUES (42)")
	mustBackup(t, e)
	r := capture(t, old, false)
	opt := dbdriver.RestoreOptions{Database: "src", All: true, Mode: "full"}
	plan, e := drv.PreflightRestore(ctx, latest, r, opt)
	mustBackup(t, e)
	mustBackup(t, drv.Restore(ctx, latest, r, opt, plan, ignoreProgress))
	var id int
	mustBackup(t, latest.db.QueryRowContext(ctx, "SELECT id FROM src.a").Scan(&id))
	if id != 42 {
		t.Fatal("patch restore")
	}
	_, e = latest.db.ExecContext(ctx, "CREATE TABLE src.b(id INT, x INT INVISIBLE)")
	mustBackup(t, e)
	newer := capture(t, latest, false)
	opt.Overwrite = true
	if _, e = drv.PreflightRestore(ctx, old, newer, opt); e == nil {
		t.Fatal("unverified downgrade")
	}
	for _, image := range []string{"mysql:8.0", "mysql:5.7", "mariadb:11"} {
		t.Run(image, func(t *testing.T) {
			other := isolated(t, image)
			if _, e := drv.PreflightRestore(ctx, other, r, opt); e == nil {
				t.Fatal("different series accepted")
			}
			if image != "mariadb:11" {
				_, e := other.db.ExecContext(ctx, "CREATE TABLE src.c(id INT)")
				mustBackup(t, e)
				if _, e = drv.PreflightRestore(ctx, latest, capture(t, other, false), opt); e == nil {
					t.Fatal("cross series restore accepted")
				}
			}
		})
	}
}

func TestBackupRelatedData(t *testing.T) {
	ctx := t.Context()
	c := isolated(t, "mysql:8.4")
	run := func(q string) { t.Helper(); _, e := c.db.ExecContext(ctx, q); mustBackup(t, e) }
	run("CREATE DATABASE dst")
	run("CREATE TABLE src.a (i INT PRIMARY KEY, b INT)")
	run("CREATE TABLE src.b (i INT PRIMARY KEY, a INT REFERENCES a(i),CONSTRAINT ref_a FOREIGN KEY(a) REFERENCES a(i))")
	run("ALTER TABLE src.a ADD CONSTRAINT ref_b FOREIGN KEY(b) REFERENCES b(i)")
	run("INSERT INTO src.a VALUES (1,NULL)")
	run("INSERT INTO src.b VALUES (2,1)")
	run("UPDATE src.a SET b=2")
	r := capture(t, c, false)
	drv := Driver{}
	opt := dbdriver.RestoreOptions{Mode: "schema", All: true, Database: "dst", External: true}
	restore := func(r *archive.Reader, p dbdriver.BackupProgress) error {
		plan, e := drv.PreflightRestore(ctx, c, r, opt)
		if e != nil {
			return e
		}
		return drv.Restore(ctx, c, r, opt, plan, p)
	}
	mustBackup(t, restore(r, ignoreProgress))
	opt.Overwrite = true
	run("CREATE TABLE dst.untouched(id INT)")
	run("INSERT INTO dst.untouched VALUES(9)")
	mustBackup(t, restore(r, ignoreProgress))
	var preserved int
	mustBackup(t, c.db.QueryRowContext(ctx, "SELECT id FROM dst.untouched").Scan(&preserved))
	if preserved != 9 {
		t.Fatal("unselected table changed")
	}
	opt.Mode = "full"
	mode := r.Database["sqlMode"]
	r.Database["sqlMode"] = "INVALID_CATDB_MODE"
	if _, err := drv.PreflightRestore(ctx, c, r, opt); err == nil {
		t.Fatal("unsupported mode before overwrite")
	}
	r.Database["sqlMode"] = mode
	mustBackup(t, restore(r, ignoreProgress))
	opt.Mode = "data"
	run("UPDATE dst.a SET b=NULL")
	run("DELETE FROM dst.b")
	run("DELETE FROM dst.a")
	opt.Overwrite = false
	mustBackup(t, restore(r, ignoreProgress))
	opt.Overwrite = true
	stale, e := drv.PreflightRestore(ctx, c, r, opt)
	mustBackup(t, e)
	run("UPDATE dst.a SET b=NULL")
	if e = drv.Restore(ctx, c, r, opt, stale, ignoreProgress); e == nil || !strings.Contains(e.Error(), "plan changed") {
		t.Fatalf("target DML did not invalidate plan: %v", e)
	}
	if e := restore(r, func(_ string, _, _, size int64) error {
		if size > 0 {
			return context.Canceled
		}
		return nil
	}); !errors.Is(e, context.Canceled) {
		t.Fatalf("cancel: %v", e)
	}
	assertOld := func() {
		var n int
		mustBackup(t, c.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM dst.a WHERE b IS NULL").Scan(&n))
		if n != 1 {
			t.Fatal("previous rows changed")
		}
	}
	assertOld()
	raw, e := c.db.Conn(ctx)
	mustBackup(t, e)
	for _, q := range []string{"SET foreign_key_checks=0", "UPDATE src.a SET b=777", "SET foreign_key_checks=1"} {
		_, e = raw.ExecContext(ctx, q)
		mustBackup(t, e)
	}
	mustBackup(t, raw.Close())
	bad := capture(t, c, false)
	if e = restore(bad, ignoreProgress); e == nil || !strings.Contains(e.Error(), "validation failed") {
		t.Fatalf("invalid data %v", e)
	}
	assertOld()
	run("CREATE DATABASE invalid_fk")
	opt.Mode = "full"
	opt.Database = "invalid_fk"
	if e = restore(bad, ignoreProgress); e == nil {
		t.Fatal("invalid circular references restored")
	}
	opt.Mode = "data"
	opt.Database = "dst"
	run("CREATE TRIGGER dst.tr BEFORE INSERT ON dst.a FOR EACH ROW SET @a=1")
	if _, e = drv.PreflightRestore(ctx, c, r, opt); e == nil {
		t.Fatal("trigger accepted")
	}
	run("DROP TRIGGER dst.tr")
	run("CREATE TABLE dst.reverse_ref(i INT, FOREIGN KEY(i) REFERENCES dst.a(i) ON DELETE CASCADE)")
	if _, e = drv.PreflightRestore(ctx, c, r, opt); e == nil {
		t.Fatal("unselected inbound reference accepted")
	}
	assertOld()
}

func TestBackupTypeEnvironment(t *testing.T) {
	ctx := t.Context()
	c := isolated(t, "mysql:8.4")
	run := func(q string) { t.Helper(); _, e := c.db.ExecContext(ctx, q); mustBackup(t, e) }
	run("CREATE DATABASE dst")
	run("CREATE TABLE src.`t``名` (id INT PRIMARY KEY AUTO_INCREMENT, word VARCHAR(60) CHARACTER SET latin1, labels SET('a','b','c'), z DATE, f DATETIME(6),amount DECIMAL(30,10), hidden INT INVISIBLE, other INT DEFAULT (2+2), n INT GENERATED ALWAYS AS (hidden*2) STORED, CHECK(hidden>0), KEY ix (word) INVISIBLE) PARTITION BY HASH(id) PARTITIONS 2")
	raw, e := c.db.Conn(ctx)
	mustBackup(t, e)
	_, e = raw.ExecContext(ctx, "SET sql_mode='NO_AUTO_VALUE_ON_ZERO',time_zone='+08:00'")
	mustBackup(t, e)
	_, e = raw.ExecContext(ctx, "INSERT INTO src.`t``名`(id,word,labels,z,f,amount,hidden) VALUES (0,_latin1 X'E9',5,'0000-00-00','2021-02-03 04:05:06.123456',123456.9999999999,77)")
	mustBackup(t, e)
	_, e = raw.ExecContext(ctx, "SET sql_mode=DEFAULT")
	mustBackup(t, e)
	mustBackup(t, raw.Close())
	r := capture(t, c, false)
	drv := Driver{}
	opt := dbdriver.RestoreOptions{All: true, Database: "dst", Mode: "full"}
	plan, e := drv.PreflightRestore(ctx, c, r, opt)
	mustBackup(t, e)
	mustBackup(t, drv.Restore(ctx, c, r, opt, plan, ignoreProgress))
	var n int
	mustBackup(t, c.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM dst.`t``名` WHERE id=0 AND HEX(word)='E9' AND labels+0=5 AND CAST(z AS CHAR)='0000-00-00' AND MICROSECOND(f)=123456 AND amount=123456.9999999999 AND hidden=77 AND other=4 AND n=154").Scan(&n))
	if n != 1 {
		for _, name := range []string{"src", "dst"} {
			var values string
			mustBackup(t, c.db.QueryRowContext(ctx, "SELECT CONCAT_WS('|',HEX(word),labels+0,z,f,amount,hidden,other,n) FROM "+name+".`t``名`").Scan(&values))
			t.Log(name, values)
		}
		t.Fatal("type round trip")
	}
}

func TestBackupSnapshotBoundaries(t *testing.T) {
	ctx := t.Context()
	c := isolated(t, "mysql:8.4")
	run := func(q string) { t.Helper(); _, e := c.db.ExecContext(ctx, q); mustBackup(t, e) }
	run("CREATE TABLE src.a_orders(id INT PRIMARY KEY)")
	run("CREATE TABLE src.z_stock(n INT)")
	run("INSERT INTO src.z_stock VALUES(100)")
	run("INSERT INTO src.a_orders VALUES(1)")
	run("CREATE TRIGGER src.deduct AFTER INSERT ON src.a_orders FOR EACH ROW UPDATE src.z_stock SET n=n-1")
	// Alphabetical replay would multiply before adding.
	run("CREATE TABLE src.trace(n INT)")
	run("INSERT INTO src.trace VALUES(1)")
	run("CREATE TRIGGER z_add BEFORE INSERT ON a_orders FOR EACH ROW UPDATE trace SET n=n+1")
	run("CREATE TRIGGER a_double BEFORE INSERT ON a_orders FOR EACH ROW UPDATE trace SET n=n*2")
	drv := Driver{}
	snapshot := func(ctx context.Context, action func() error) (*archive.Writer, error) {
		w := archive.New(io.Discard, uuid.NewString(), "boundary", false)
		done := false
		err := drv.Backup(ctx, c, "src", false, w, func(_ string, _, rows, _ int64) error {
			if rows > 0 && !done {
				done = true
				return action()
			}
			return nil
		})
		if !done {
			t.Fatalf("snapshot not reached: %v", err)
		}
		return w, err
	}
	f, e := os.CreateTemp(t.TempDir(), "snapshot")
	mustBackup(t, e)
	defer f.Close()
	w := archive.New(f, uuid.NewString(), "trigger", false)
	changed := false
	mustBackup(t, drv.Backup(ctx, c, "src", false, w, func(_ string, objects, _, _ int64) error {
		if objects > 0 && !changed {
			changed = true
			run("INSERT INTO src.a_orders VALUES(2)")
		}
		return nil
	}))
	mustBackup(t, w.Close())
	r, e := archive.Open(ctx, f)
	mustBackup(t, e)
	run("CREATE DATABASE dst")
	opt := dbdriver.RestoreOptions{Database: "dst", Mode: "full", All: true}
	plan, e := drv.PreflightRestore(ctx, c, r, opt)
	if e != nil {
		for _, o := range r.Objects {
			t.Log(o.DDL)
		}
	}
	mustBackup(t, e)
	mustBackup(t, drv.Restore(ctx, c, r, opt, plan, ignoreProgress))
	assert := func(db string, orders, stock int) {
		var a, b int
		mustBackup(t, c.db.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM "+db+".a_orders), n FROM "+db+".z_stock").Scan(&a, &b))
		if a != orders || b != stock {
			t.Fatal(db, a, b)
		}
	}
	assert("src", 2, 99)
	assert("dst", 1, 100)
	run("INSERT INTO dst.a_orders VALUES(3)")
	assert("dst", 2, 99)
	var trace int
	mustBackup(t, c.db.QueryRowContext(ctx, "SELECT n FROM dst.trace").Scan(&trace))
	if trace != 4 {
		t.Fatal("trigger order changed", trace)
	}
	assert("src", 2, 99)
	_, e = snapshot(ctx, func() error { run("CREATE TABLE src.new_table(id INT)"); return nil })
	if e == nil {
		t.Fatal("concurrent CREATE went undetected")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	_, e = snapshot(cancelCtx, func() error { cancel(); return cancelCtx.Err() })
	if !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	killer, e := c.db.Conn(ctx)
	mustBackup(t, e)
	defer killer.Close()
	_, e = snapshot(ctx, func() error {
		var id int
		mustBackup(t, killer.QueryRowContext(ctx, "SELECT ID FROM information_schema.PROCESSLIST WHERE ID<>CONNECTION_ID() AND DB='src' AND USER='root' AND COMMAND='Sleep' LIMIT 1").Scan(&id))
		_, err := killer.ExecContext(ctx, fmt.Sprintf("KILL CONNECTION %d", id))
		mustBackup(t, err)
		return nil
	})
	if e == nil {
		t.Fatal("snapshot survived disconnect")
	}
	run("CREATE TABLE src.legacy(id INT) ENGINE=MyISAM")
	mixed := capture(t, c, true).Manifest.Consistency
	if mixed.Data != "inconsistent" || len(mixed.Mixed) != 1 || mixed.Mixed[0] != "legacy (MyISAM)" {
		t.Fatal(mixed)
	}
}
