package services

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"catdb/internal/dbdriver"
)

type importTestConn struct{ dbdriver.Connection }

func (importTestConn) Editor() dbdriver.Editor { return nil }

type importTestEditor struct {
	dbdriver.Editor
	rows []map[string]any
}

func (e *importTestEditor) BuildInsert(_, _, _ string, row map[string]any) (string, []any, error) {
	e.rows = append(e.rows, row)
	return "INSERT", nil, nil
}

type importTestQuerier struct {
	dbdriver.Querier
	execs int
}

func (q *importTestQuerier) Exec(context.Context, string, ...any) (dbdriver.ExecResult, error) {
	q.execs++
	return dbdriver.ExecResult{RowsAffected: 1}, nil
}

func newImportTest() (*TransferService, dbdriver.Connection, *importTestEditor, *importTestQuerier) {
	ed := &importTestEditor{}
	conn := &importTestConn{}
	// importXLSX/importJSON call conn.Editor(); the embedded methods other than
	// Editor are never reached.
	connType := &importTestConnWithEditor{importTestConn: conn, ed: ed}
	return &TransferService{}, connType, ed, &importTestQuerier{}
}

type importTestConnWithEditor struct {
	*importTestConn
	ed dbdriver.Editor
}

func (c *importTestConnWithEditor) Editor() dbdriver.Editor { return c.ed }

func TestImportXLSXStreamsHeaderAndRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "in.xlsx")
	f := excelize.NewFile()
	sheet := f.GetSheetName(0)
	_ = f.SetSheetRow(sheet, "A1", &[]any{"id", "name"})
	_ = f.SetSheetRow(sheet, "A2", &[]any{"1", "Ada"})
	_ = f.SetSheetRow(sheet, "A3", &[]any{"2", "Bob"})
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	svc, conn, ed, q := newImportTest()
	res, err := svc.importXLSX(context.Background(), conn, q, ImportOptions{
		Path: path, Table: "t", HasHeader: true, BatchSize: 100,
	}, "i-test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if res.RowsAffected != 2 || q.execs != 2 || len(ed.rows) != 2 {
		t.Fatalf("result=%+v execs=%d rows=%v", res, q.execs, ed.rows)
	}
	if ed.rows[0]["id"] != "1" || ed.rows[0]["name"] != "Ada" {
		t.Fatalf("first row = %v", ed.rows[0])
	}
}

func TestImportJSONStreamsArrayOfObjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "in.json")
	data := `[{"id":1,"name":"Ada"},{"id":2,"name":null}]`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	svc, conn, ed, q := newImportTest()
	res, err := svc.importJSON(context.Background(), conn, q, ImportOptions{
		Path: path, Table: "t", BatchSize: 100,
	}, "i-test", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if res.RowsAffected != 2 || q.execs != 2 || len(ed.rows) != 2 {
		t.Fatalf("result=%+v execs=%d rows=%v", res, q.execs, ed.rows)
	}
	if ed.rows[0]["id"] != float64(1) || ed.rows[0]["name"] != "Ada" {
		t.Fatalf("first row = %v", ed.rows[0])
	}
	if ed.rows[1]["name"] != nil {
		t.Fatalf("null name = %v", ed.rows[1]["name"])
	}
}
