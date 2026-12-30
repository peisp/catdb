package archive

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestGoldenRow(t *testing.T) {
	cols := []Column{{Type: "int"}, {Type: "uint"}, {Type: "text"}, {Type: "binary"}}
	row := [][]byte{[]byte("-1"), []byte("18446744073709551615"), {}, nil}
	b, e := encode(cols, row)
	if e != nil {
		t.Fatal(e)
	}
	const golden = "4344425201000000010000000000000004000000190000000000000008ffffffffffffffffffffffffffffffff0000000000000000"
	if hex.EncodeToString(append(header(1, 4), b...)) != golden {
		t.Fatal("wire format changed")
	}
	got, e := decode(bytes.NewReader(b), cols)
	if e != nil || !reflect.DeepEqual(got, row) {
		t.Fatal(got, e)
	}
	for i := 0; i < len(b); i++ {
		if _, e = decode(bytes.NewReader(b[:i]), cols); e == nil {
			t.Fatal("accepted truncation")
		}
	}
	for _, i := range []int{0, 8, len(b) - 1} {
		bad := bytes.Clone(b)
		bad[i] = 255
		if _, e = decode(bytes.NewReader(bad), cols); e == nil {
			t.Fatal("accepted malformed length or bitmap")
		}
	}
}
func TestTypes(t *testing.T) {
	cols := []Column{{Type: "float"}, {Type: "double"}, {Type: "decimal"}, {Type: "geometry"}, {Type: "json"}, {Type: "temporal"}, {Type: "bit"}}
	row := [][]byte{[]byte("3.14"), []byte("-1.23456789012345"), []byte("12345678901234567890.120"), {1, 2, 3, 4, 0, 1, 2}, []byte("[1]"), []byte("-36:30:00.123456"), {0, 1}}
	b, e := encode(cols, row)
	if e != nil {
		t.Fatal(e)
	}
	got, e := decode(bytes.NewReader(b), cols)
	if e != nil || !reflect.DeepEqual(got, row) {
		t.Fatalf("%q %v", got, e)
	}
}

func TestContainer(t *testing.T) {
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	f, e := os.CreateTemp(t.TempDir(), "archive")
	must(e)
	defer f.Close()
	w := New(f, "11223344-5566-4788-8012-123456789abc", "sample", false)
	w.Manifest.Source.Database = "test"
	w.Manifest.Source.Driver = "test"
	w.Database = map[string]string{"name": "test"}
	o := Object{Kind: "table", Name: "../数据库", DDL: "DDL", Meta: Metadata{Columns: []Column{{Name: "id", Type: "int"}}}}
	must(w.Add(o, func(push func([][]byte) error) error { return push([][]byte{[]byte("42")}) }))
	must(w.Close())
	r, e := Open(t.Context(), f)
	must(e)
	if r.Manifest.Statistics.Rows != 1 || r.Objects[0].Name != o.Name {
		t.Fatal("catalog mismatch")
	}
	for _, attack := range []string{"control", "duplicate", "path", "hash", "version", "undeclared", "missing", "symlink"} {
		t.Run(attack, func(t *testing.T) {
			out, e := os.CreateTemp(t.TempDir(), "corrupt")
			must(e)
			defer out.Close()
			z := zip.NewWriter(out)
			for name, entry := range r.files {
				in, e := entry.Open()
				must(e)
				b, e := io.ReadAll(in)
				must(e)
				must(in.Close())
				h := &zip.FileHeader{Name: name, Method: entry.Method}
				if name == "database.json" {
					switch attack {
					case "path":
						h.Name = "../database.json"
					case "hash":
						b = []byte("{}")
					case "missing":
						continue
					case "symlink":
						h.SetMode(os.ModeSymlink)
					}
				}
				if name == "manifest.json" && attack == "version" {
					b = bytes.ReplaceAll(b, []byte(`"formatVersion":1`), []byte(`"formatVersion":2`))
				}
				dest, e := z.CreateHeader(h)
				must(e)
				_, e = dest.Write(b)
				must(e)
			}
			if attack == "duplicate" {
				_, e = z.Create("database.json")
				must(e)
			}
			if attack == "undeclared" {
				_, e = z.Create("extra")
				must(e)
			}
			must(z.Close())
			_, e = Open(t.Context(), out)
			if attack == "control" {
				must(e)
				return
			}
			if attack == "version" && !errors.Is(e, ErrUnsupported) {
				t.Fatal(e)
			}
			if e == nil {
				t.Fatal("accepted " + attack)
			}
		})
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte{1, 0, 0, 0, 0, 0, 0, 0, 3})
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = decode(bytes.NewReader(b), []Column{{Type: "binary"}, {Type: "geometry"}})
	})
}

func TestGoldenContainer(t *testing.T) {
	fixture := func(w io.Writer) error {
		a := New(w, "c1252023-0d14-450a-a38d-d640b21c7c71", "demo", true)
		a.Manifest.Created = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		a.Manifest.Source.Driver = "mysql"
		a.Manifest.Source.Flavor = "mysql"
		a.Manifest.Source.Version = "8.4.4"
		a.Manifest.Source.Database = "demo"
		a.Manifest.Consistency.Mode = "snapshot"
		a.Manifest.Consistency.Schema = "conditional"
		a.Manifest.Consistency.Data = "transactional_snapshot"
		a.Database = map[string]string{"name": "demo", "charset": "utf8mb4", "collation": "utf8mb4_0900_ai_ci"}
		o := Object{Kind: "table", Name: "items", DDL: "CREATE TABLE `items` (`id` int NOT NULL) ENGINE=InnoDB", Meta: Metadata{Engine: "InnoDB", Columns: []Column{{Name: "id", Type: "int", Native: "int"}}}}
		if e := a.Add(o, func(emit func([][]byte) error) error { return emit([][]byte{[]byte("7")}) }); e != nil {
			return e
		}
		return a.Close()
	}
	var buf bytes.Buffer
	if e := fixture(&buf); e != nil {
		t.Fatal(e)
	}
	path := "testdata/v1.catdbbackup"
	if os.Getenv("CATDB_REGENERATE_GOLDEN") == "1" {
		if e := os.WriteFile(path, buf.Bytes(), 0600); e != nil {
			t.Fatal(e)
		}
	}
	original, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(original, buf.Bytes()) {
		t.Fatal("V1 archive bytes changed")
	}
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	r, e := Open(t.Context(), f)
	if e != nil || r.Manifest.Statistics.Rows != 1 {
		t.Fatal(e)
	}
	for _, l := range []Limits{{RowBytes: 3}, {Entries: 2}, {EntryBytes: 12}, {MetadataBytes: 128}, {TotalBytes: 200}} {
		if _, e = OpenWithLimits(t.Context(), f, l); !errors.Is(e, ErrLimit) {
			t.Fatal(l, e)
		}
	}
}

func TestDigest(t *testing.T) {
	cols := []Column{{Type: "binary"}}
	var a, b RowDigest
	for _, v := range [][]byte{nil, {}, nil} {
		if e := a.Add(cols, [][]byte{v}); e != nil {
			t.Fatal(e)
		}
	}
	for _, v := range [][]byte{nil, nil, {}} {
		if e := b.Add(cols, [][]byte{v}); e != nil {
			t.Fatal(e)
		}
	}
	if a != b {
		t.Fatal("order should not matter")
	}
	if e := b.Add(cols, [][]byte{nil}); e != nil || a == b {
		t.Fatal("duplicates should matter")
	}
}

func TestCorruptGolden(t *testing.T) {
	original, e := os.ReadFile("testdata/v1.catdbbackup")
	if e != nil {
		t.Fatal(e)
	}
	for _, attack := range []string{"truncated", "crc", "mixed"} {
		t.Run(attack, func(t *testing.T) {
			b := bytes.Clone(original)
			switch attack {
			case "truncated":
				b = b[:len(b)-1]
			case "crc":
				i := bytes.LastIndex(b, []byte("PK\x01\x02"))
				b[i+16] ^= 1
			case "mixed":
				f, e := os.CreateTemp(t.TempDir(), "mixed")
				if e != nil {
					t.Fatal(e)
				}
				defer f.Close()
				w := New(f, "c1252023-0d14-450a-a38d-d640b21c7c71", "demo", true)
				w.Manifest.Source.Driver = "mysql"
				w.Manifest.Source.Flavor = "mysql"
				w.Manifest.Source.Version = "8.4.4"
				w.Manifest.Source.Database = "demo"
				w.Database = map[string]string{"name": "demo"}
				w.Manifest.Consistency.Mode = "snapshot"
				w.Manifest.Consistency.Schema = "conditional"
				w.Manifest.Consistency.Data = "transactional_snapshot"
				if e = w.Add(Object{Kind: "table", Name: "t", DDL: "DDL", Meta: Metadata{Engine: "MyISAM", Columns: []Column{{Name: "i", Type: "int"}}}}, func(func([][]byte) error) error { return nil }); e != nil {
					t.Fatal(e)
				}
				if e = w.Close(); e != nil {
					t.Fatal(e)
				}
				if _, e = Open(t.Context(), f); e == nil {
					t.Fatal("false snapshot")
				}
				return
			}
			f, e := os.CreateTemp(t.TempDir(), "corrupt")
			if e != nil {
				t.Fatal(e)
			}
			defer f.Close()
			if _, e = f.Write(b); e != nil {
				t.Fatal(e)
			}
			if _, e = Open(t.Context(), f); e == nil {
				t.Fatal(attack)
			}
		})
	}
}

func TestEmptyGeometryPayload(t *testing.T) {
	cols := []Column{{Type: "geometry"}, {Type: "int"}}
	b, e := encode(cols, [][]byte{{0, 0, 0, 0, 1}, []byte("1")})
	if e != nil {
		t.Fatal(e)
	}
	b = append(b[:21], b[22:]...)
	le.PutUint64(b, uint64(len(b)-8))
	le.PutUint64(b[13:], 0)
	if _, e = decode(bytes.NewReader(b), cols); e == nil {
		t.Fatal("empty WKB accepted before another column")
	}
}
