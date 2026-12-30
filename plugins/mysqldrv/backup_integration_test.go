//go:build integration

package mysqldrv

import (
	"bytes"
	"catdb/internal/core/backup"
	"catdb/internal/core/session"
	"catdb/internal/storage"
	"context"
	"github.com/zalando/go-keyring"
	"os"
	"path/filepath"
	"testing"
	"time"

	"catdb/internal/core/backup/archive"
	"catdb/internal/core/sqlscript"
	"catdb/internal/dbdriver"
	"github.com/google/uuid"
	tcmysql "github.com/testcontainers/testcontainers-go/modules/mysql"
)

func TestBackupRoundTrip(t *testing.T) {
	for _, version := range []string{"8.4", "8.0", "5.7"} {
		t.Run(version, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
			defer cancel()
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			container, e := tcmysql.Run(ctx, "mysql:"+version, tcmysql.WithDatabase("src"), tcmysql.WithUsername("root"), tcmysql.WithPassword("secret"))
			must(e)
			defer container.Terminate(context.Background())
			host, e := container.Host(ctx)
			must(e)
			port, e := container.MappedPort(ctx, "3306/tcp")
			must(e)
			drv := Driver{}
			raw, e := drv.Open(ctx, dbdriver.ConnConfig{Host: host, Port: int(port.Num()), User: "root", Password: "secret", Database: "src"})
			must(e)
			defer raw.Close()
			db := raw.(*connection).db
			run := func(q string) { t.Helper(); _, e := db.ExecContext(ctx, q); must(e) }
			run("CREATE DATABASE dst")
			run("CREATE TABLE parent (id BIGINT UNSIGNED PRIMARY KEY, n DECIMAL(30,9), a VARCHAR(64) CHARACTER SET utf8mb4, b BLOB, c JSON, d BIT(5), e ENUM('a','b'), f TIME(6), g INT AS (length(a)))")
			run("CREATE TABLE child (pid BIGINT UNSIGNED, FOREIGN KEY(pid) REFERENCES parent(id))")
			run("INSERT INTO parent(id,n,a,b,c,d,e,f) VALUES(18446744073709551615,123456789012345678.123456789,_utf8mb4 X'f09f9880',X'0001FF',JSON_ARRAY(1),b'10101',2,'-32:03:04.123456')")
			run("INSERT INTO child SELECT id FROM parent")
			run("CREATE TABLE extra (id INT PRIMARY KEY, geom POINT, raw VARBINARY(32), blank VARCHAR(8), x DOUBLE, y FLOAT, z TIMESTAMP(6))")
			run("INSERT INTO extra VALUES (1,ST_GeomFromText('POINT(2 3)'),X'',NULL,1.25,-2.5,'2021-02-01 04:05:06.123456')")
			run("CREATE VIEW vv AS SELECT id FROM parent")
			run("CREATE VIEW aa AS SELECT id FROM vv")
			run("CREATE TRIGGER tr BEFORE INSERT ON child FOR EACH ROW SET @called=1")
			run("CREATE PROCEDURE pp() SELECT 1")
			run("CREATE EVENT ev ON SCHEDULE EVERY 1 DAY ENABLE DO SELECT 1")
			f, e := os.CreateTemp(t.TempDir(), "backup")
			must(e)
			defer f.Close()
			w := archive.New(f, uuid.NewString(), "test", false)
			changed := false
			p := func(phase string, objects, rows, size int64) error {
				if !changed && phase == "snapshot" && rows > 0 {
					changed = true
					run("UPDATE parent SET n=1")
				}
				return nil
			}
			must(drv.Backup(ctx, raw, "src", false, w, p))
			must(w.Close())
			r, e := archive.Open(ctx, f)
			must(e)
			t.Log(r.Manifest.Source.Version)
			opt := dbdriver.RestoreOptions{Database: "dst", Mode: "full", All: true}
			plan, e := drv.PreflightRestore(ctx, raw, r, opt)
			must(e)
			must(drv.Restore(ctx, raw, r, opt, plan, p))
			var count int
			must(db.QueryRowContext(ctx, `SELECT COUNT(*) FROM dst.parent JOIN dst.child ON id=pid WHERE id=18446744073709551615 AND n=123456789012345678.123456789 AND HEX(a)='F09F9880' AND b=X'0001ff' AND JSON_LENGTH(c)=1 AND d+0=21 AND e='b' AND f='-32:03:04.123456' AND g=4`).Scan(&count))
			if count != 1 {
				t.Fatal("values changed")
			}
			if _, e = drv.PreflightRestore(ctx, raw, r, opt); e == nil {
				t.Fatal("conflict accepted")
			}
			opt.Overwrite = true
			opt.ReplaceDatabase = true
			plan, e = drv.PreflightRestore(ctx, raw, r, opt)
			must(e)
			run("CREATE TABLE dst.unexpected (id INT)")
			if drv.Restore(ctx, raw, r, opt, plan, p) == nil {
				t.Fatal("stale plan accepted")
			}
			plan, e = drv.PreflightRestore(ctx, raw, r, opt)
			must(e)
			must(drv.Restore(ctx, raw, r, opt, plan, p))
			opt.Overwrite = false
			opt.ReplaceDatabase = false
			var sql bytes.Buffer
			must(drv.ExportSQL(ctx, r, opt, &sql, p))
			if !bytes.Contains(sql.Bytes(), []byte("DISABLE")) {
				t.Fatal("event")
			}
			run("CREATE DATABASE offline")
			offline, e := db.Conn(ctx)
			must(e)
			_, e = offline.ExecContext(ctx, "USE offline")
			must(e)
			for _, q := range sqlscript.Split(sql.String(), dialect{}.ScriptRules()) {
				_, e = offline.ExecContext(ctx, q)
				must(e)
			}
			must(offline.Close())
			for _, target := range []string{"dst", "offline"} {
				must(db.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.EVENTS WHERE EVENT_SCHEMA=? AND EVENT_NAME='ev' AND STATUS='DISABLED'", target).Scan(&count))
				if count != 1 {
					t.Fatal("event missing or active", target)
				}
				must(db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+target+".extra WHERE ST_X(geom)=2 AND ST_Y(geom)=3 AND raw=X'' AND blank IS NULL AND x=1.25 AND y=-2.5 AND MICROSECOND(z)=123456").Scan(&count))
				if count != 1 {
					t.Fatal("geometry/empty/null/time", target)
				}
				must(db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+target+".aa").Scan(&count))
				if count != 1 {
					t.Fatal("view")
				}
			}
			run("CREATE DATABASE subset")
			opt = dbdriver.RestoreOptions{Database: "subset", Mode: "schema"}
			for _, o := range r.Objects {
				if o.Name == "extra" {
					opt.IDs = []uint64{o.ID}
				}
			}
			restore := func() {
				plan, e := drv.PreflightRestore(ctx, raw, r, opt)
				must(e)
				must(drv.Restore(ctx, raw, r, opt, plan, p))
			}
			restore()
			opt.Mode = "data"
			restore()
			opt.Overwrite = true
			restore()
			opt.Mode = "full"
			restore()
			keyring.MockInit()
			store, e := storage.Open(filepath.Join(t.TempDir(), "catdb.db"))
			must(e)
			defer store.Close()
			profile, e := store.SaveConnection(ctx, storage.ConnectionProfile{Name: "test", Driver: "mysql", Host: host, Port: int(port.Num()), User: "root", Database: "src"})
			must(e)
			secrets := storage.NewSecrets("test-backup")
			must(secrets.Save(profile.ID, storage.Secret{Password: "secret"}))
			sessions := session.NewManager(store, secrets)
			defer sessions.CloseAll()
			mgr := backup.New(store, sessions)
			defer mgr.Shutdown()
			req := backup.Request{Action: "create", Directory: t.TempDir(), Connection: profile.ID, Name: "local", Options: dbdriver.RestoreOptions{Database: "src", All: true, Mode: "full"}}
			_, e = mgr.Run(ctx, req)
			must(e)
			recs, e := mgr.Records(ctx)
			must(e)
			if len(recs) != 1 || recs[0].Status != "ready" {
				t.Fatal(recs)
			}
			req.ID = recs[0].ID
			req.Action = "sql"
			req.Path = filepath.Join(t.TempDir(), "dump.sql.gz")
			_, e = mgr.Run(ctx, req)
			must(e)
			req.Options.Database = "dst"
			req.Options.Overwrite = true
			req.Options.ReplaceDatabase = true
			run("CREATE TABLE dst.blocker (id INT) ENGINE=MyISAM")
			req.Action = "preflight"
			req.Plan, e = mgr.Run(ctx, req)
			must(e)
			req.Action = "restore"
			if _, e = mgr.Run(ctx, req); e == nil {
				t.Fatal("unsafe overwrite")
			}
			run("INSERT INTO dst.blocker VALUES(1)")
			run("DROP TABLE dst.blocker")
			req.Action = "preflight"
			req.Plan, e = mgr.Run(ctx, req)
			must(e)
			req.Action = "restore"
			_, e = mgr.Run(ctx, req)
			must(e)
			recs, e = mgr.Records(ctx)
			must(e)
			if len(recs) != 2 {
				t.Fatal("safety backup missing")
			}
			run("CREATE TABLE src.legacy(id INT) ENGINE=MyISAM")
			if drv.Backup(ctx, raw, "src", false, archive.New(&sql, uuid.NewString(), "strict", false), p) == nil {
				t.Fatal("mixed engine accepted")
			}
		})
	}
}
