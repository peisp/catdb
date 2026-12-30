package mysqldrv

import (
	"strings"
	"testing"

	"catdb/internal/core/backup/archive"
	"catdb/internal/dbdriver"
)

func TestBackupVersionGate(t *testing.T) {
	for _, v := range []string{"8.1.0", "5.6.1", "8.0", "10.5.1-MariaDB", "8.0.1-MariaDB", "8.0.1-TiDB-v7.0", "8.0.1-Percona"} {
		if _, e := series(v, "MySQL"); e == nil {
			t.Fatal(v)
		}
	}
	for _, comment := range []string{"MariaDB Server", "Percona Server", "unknown", "NotMySQL", "Unknown MySQL compatible"} {
		if _, e := series("8.0.38", comment); e == nil {
			t.Fatal(comment)
		}
	}
}
func TestDefinitionGuard(t *testing.T) {
	obj := archive.Object{ID: 1, Kind: "table", Name: "child", Meta: archive.Metadata{Engine: "InnoDB"}}
	for _, sql := range []string{"CREATE TABLE `child` (a int); DROP TABLE x", "CREATE TABLE `child` (a int) DATA DIRECTORY='/tmp'", "CREATE TABLE `child` (a int, CONSTRAINT `k` FOREIGN KEY(a) REFERENCES `other`.`t`(a))", "CREATE TABLE `other` (a int)", "CREATE TABLE `child` (a int"} {
		d := definition{object: obj, sql: sql}
		if e := d.guard("src", "dst"); e == nil {
			t.Fatal(sql)
		}
	}
	d := definition{object: obj, sql: "CREATE TABLE `child` (`a` enum('a,b','src'), `b` decimal(10,2), CONSTRAINT `fk` FOREIGN KEY (`b`) REFERENCES `src`.`parent` (`b`)) ENGINE=InnoDB"}
	if e := d.guard("src", "dst"); e != nil || len(d.foreign) != 1 || d.foreign[0] != "ALTER TABLE `child` ADD CONSTRAINT `fk` FOREIGN KEY (`b`) REFERENCES `dst`.`parent` (`b`)" {
		t.Fatal(d, e)
	}
	if stable("CREATE TABLE `t` (a int) AUTO_INCREMENT=123") != stable("CREATE TABLE `t` (a int) AUTO_INCREMENT=45") {
		t.Fatal("auto counter")
	}
}
func TestBackupSelection(t *testing.T) {
	r := &archive.Reader{}
	r.Objects = []archive.Object{{ID: 1, Kind: "table", Name: "t", Dependencies: []string{"missing"}}}
	for _, opt := range []dbdriver.RestoreOptions{{Mode: "data"}, {Mode: "data", IDs: []uint64{1}}, {Mode: "data", All: true, IDs: []uint64{1}}, {Mode: "data", IDs: []uint64{2}}} {
		if _, e := prepare(r, opt); e == nil {
			t.Fatal(opt)
		}
	}
}

func TestImportedDefinitionBoundary(t *testing.T) {
	o := archive.Object{Name: "items", Kind: "table", Meta: archive.Metadata{Engine: "InnoDB", Columns: []archive.Column{{Name: "id", Native: "int", Type: "int"}}}}
	base := "CREATE TABLE `items` (`id` int) ENGINE=InnoDB"
	for _, sql := range []string{base + " AS SELECT 1", base + ";", base + " /*!50000 DATA DIRECTORY='/tmp' */", base + " CONNECTION='invalid'", base + " ENGINE=MEMORY", "CREATE TABLE `items` (`id` int DEFAULT (42)) ENGINE=InnoDB"} {
		o.DDL = sql
		if portableTable(definition{object: o}, nil) == nil {
			t.Fatal("unsafe external statement accepted")
		}
	}
	o.DDL = base
	if e := portableTable(definition{object: o}, nil); e != nil {
		t.Fatal(e)
	}
}

func TestBackupOfflineQualifiers(t *testing.T) {
	for _, kind := range []string{"procedure", "trigger"} {
		header := "CREATE PROCEDURE p() "
		if kind == "trigger" {
			header = "CREATE TRIGGER src.p AFTER INSERT ON src.orders FOR EACH ROW "
		}
		d := definition{object: archive.Object{Kind: kind, Name: "p"}, sql: header + "UPDATE `src`.`stock` SET n=n-1"}
		if err := d.guard("src", ""); err != nil || strings.Contains(d.sql, "src") {
			t.Fatal(d.sql, err)
		}
		d.sql = header + "UPDATE other.stock SET n=n-1"
		if err := d.guard("src", "dst"); err == nil {
			t.Fatal("cross-database update accepted")
		}
	}
}
