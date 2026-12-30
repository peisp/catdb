package archive

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const chunkSize = 32 << 20
const maxMetadata = 32 << 20
const maxEntries = 100000

type Entry struct {
	Path string `json:"path"`
	Size int    `json:"size"`
	Hash string `json:"sha256"`
}
type Algorithm struct {
	Algorithm string `json:"algorithm"`
	Level     int    `json:"level,omitempty"`
}
type Manifest struct {
	Format     string    `json:"format"`
	Version    int       `json:"formatVersion"`
	Codec      int       `json:"rowCodecVersion"`
	ID         string    `json:"backupId"`
	Name       string    `json:"name"`
	Created    time.Time `json:"createdAt"`
	Engine     string    `json:"engine"`
	BackupType string    `json:"backupType"`
	Scope      string    `json:"scope"`
	Content    string    `json:"content"`
	Source     struct {
		Driver   string `json:"driver"`
		Flavor   string `json:"flavor"`
		Version  string `json:"serverVersion"`
		Database string `json:"database"`
	} `json:"source"`
	Consistency struct {
		Mode     string   `json:"mode"`
		Data     string   `json:"dataConsistency"`
		Schema   string   `json:"schemaConsistency"`
		Mixed    []string `json:"nonTransactionalTables"`
		Warnings []string `json:"warnings"`
	} `json:"consistency"`
	Compression Algorithm `json:"compression"`
	Encryption  Algorithm `json:"encryption"`
	Statistics  struct {
		Tables int   `json:"tables"`
		Rows   int64 `json:"rows"`
	} `json:"statistics"`
	Entries []Entry `json:"entries"`
}

type Chunk struct {
	Path string `json:"path"`
	Rows int64  `json:"rows"`
}
type Metadata struct {
	Engine      string              `json:"engine"`
	Columns     []Column            `json:"columns"`
	Attributes  map[string]string   `json:"attributes"`
	Indexes     []map[string]string `json:"indexes,omitempty"`
	Constraints []map[string]string `json:"constraints,omitempty"`
}
type Object struct {
	ID           uint64   `json:"id"`
	Kind         string   `json:"type"`
	Name         string   `json:"name"`
	DDLPath      string   `json:"ddlPath"`
	MetaPath     string   `json:"metadataPath"`
	Dependencies []string `json:"dependencies"`
	Unknown      bool     `json:"unknownDependencies,omitempty"`
	Rows         int64    `json:"rows"`
	Chunks       []Chunk  `json:"chunks"`
	DDL          string   `json:"-"`
	Meta         Metadata `json:"-"`
}

func (o Object) Writable() []Column {
	var out []Column
	for _, c := range o.Meta.Columns {
		if c.Expression == "" {
			out = append(out, c)
		}
	}
	return out
}
func (o Object) base() string       { return fmt.Sprintf("schema/%ss/%06d", o.Kind, o.ID) }
func (o Object) chunk(i int) string { return fmt.Sprintf("data/%06d/chunk-%06d.bin", o.ID, i+1) }

type Catalog struct {
	Manifest Manifest
	Database map[string]string
	Objects  []Object
}
type Writer struct {
	Catalog
	z      *zip.Writer
	method uint16
}

func New(w io.Writer, id, name string, store bool) *Writer {
	a := &Writer{z: zip.NewWriter(w), method: zip.Deflate}
	a.Manifest = Manifest{ID: id, Name: name, Created: time.Now().UTC(), Format: "catdbbackup", Version: 1, Codec: 1, Engine: "native", BackupType: "logical", Scope: "database", Content: "full", Encryption: Algorithm{"none", 0}, Compression: Algorithm{"deflate", 3}}
	if store {
		a.method = zip.Store
		a.Manifest.Compression = Algorithm{"none", 0}
	}
	a.z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) { return flate.NewWriter(w, 3) })
	return a
}
func (a *Writer) put(path string, b []byte) error {
	if len(a.Manifest.Entries) >= maxEntries {
		return invalid
	}
	w, e := a.z.CreateHeader(&zip.FileHeader{Name: path, Method: a.method})
	if e != nil {
		return e
	}
	if _, e = w.Write(b); e != nil {
		return e
	}
	if path != "manifest.json" {
		a.Manifest.Entries = append(a.Manifest.Entries, Entry{path, len(b), fmt.Sprintf("%x", sha256.Sum256(b))})
	}
	return nil
}
func (a *Writer) json(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	if len(b) > maxMetadata {
		return invalid
	}
	return a.put(path, b)
}
func (a *Writer) Add(o Object, read func(func([][]byte) error) error) error {
	o.ID = uint64(len(a.Objects) + 1)
	o.DDLPath = o.base() + ".sql"
	o.MetaPath = o.base() + ".json"
	if !utf8.ValidString(o.DDL) || len(o.DDL) > maxMetadata {
		return invalid
	}
	if e := a.put(o.DDLPath, []byte(o.DDL)); e != nil {
		return e
	}
	if e := a.json(o.MetaPath, o.Meta); e != nil {
		return e
	}
	if o.Kind == "table" {
		a.Manifest.Statistics.Tables++
		cols := o.Writable()
		buf := header(o.ID, len(cols))
		var n int64
		flush := func() error {
			if n == 0 {
				return nil
			}
			path := o.chunk(len(o.Chunks))
			if e := a.put(path, buf); e != nil {
				return e
			}
			o.Chunks = append(o.Chunks, Chunk{path, n})
			o.Rows += n
			a.Manifest.Statistics.Rows += n
			buf = buf[:20]
			n = 0
			return nil
		}
		e := read(func(row [][]byte) error {
			b, e := encode(cols, row)
			if e != nil {
				return e
			}
			if len(buf)+len(b) > chunkSize {
				if e = flush(); e != nil {
					return e
				}
			}
			if cap(buf) == 20 && len(b) >= 1<<20 {
				buf = append(make([]byte, 0, max(chunkSize, len(b)+20)), buf...)
			}
			buf = append(buf, b...)
			n++
			return nil
		})
		if e != nil {
			return e
		}
		if e = flush(); e != nil {
			return e
		}
	}
	a.Objects = append(a.Objects, o)
	return nil
}
func (a *Writer) Close() error {
	if e := a.json("database.json", a.Database); e != nil {
		return e
	}
	if e := a.json("objects.json", a.Objects); e != nil {
		return e
	}
	if e := a.json("manifest.json", a.Manifest); e != nil {
		return e
	}
	return a.z.Close()
}

type Reader struct {
	Catalog
	limits  Limits
	files   map[string]*zip.File
	entries map[string]Entry
	Hash    string
	Size    int64
}
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(b []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.r.Read(b)
}

func (r *Reader) read(ctx context.Context, path string, limit int) ([]byte, error) {
	f := r.files[path]
	if f == nil || f.UncompressedSize64 > uint64(limit) {
		return nil, invalid
	}
	entry, ok := r.entries[path]
	if path != "manifest.json" && (!ok || entry.Size != int(f.UncompressedSize64)) {
		return nil, invalid
	}
	s, e := f.Open()
	if e != nil {
		return nil, e
	}
	defer s.Close()
	// Bound allocation by the checked entry limit. Reading past the last
	// byte is required to trigger ZIP CRC and data descriptor validation.
	b := make([]byte, int(f.UncompressedSize64))
	src := contextReader{ctx, s}
	if _, e = io.ReadFull(src, b); e != nil {
		return nil, e
	}
	var tail [1]byte
	if n, e := io.ReadFull(src, tail[:]); n != 0 || e != io.EOF {
		return nil, invalid
	}
	if crc32.ChecksumIEEE(b) != f.CRC32 || ok && fmt.Sprintf("%x", sha256.Sum256(b)) != entry.Hash {
		return nil, invalid
	}
	return b, nil
}
func (r *Reader) Rows(ctx context.Context, o Object, fn func([][]byte) error) error {
	cols := o.Writable()
	h := header(o.ID, len(cols))
	var total int64
	for i, c := range o.Chunks {
		if c.Path != o.chunk(i) || c.Rows <= 0 {
			return invalid
		}
		b, e := r.read(ctx, c.Path, MaxRow+28)
		if e != nil {
			return e
		}
		if !bytes.HasPrefix(b, h) {
			return invalid
		}
		stream := bytes.NewReader(b[len(h):])
		for range c.Rows {
			if e = ctx.Err(); e != nil {
				return e
			}
			row, e := decodeLimited(stream, cols, r.limits.RowBytes)
			if e != nil {
				return e
			}
			if fn != nil {
				if e = fn(row); e != nil {
					return e
				}
			}
			total++
		}
		if stream.Len() != 0 {
			return invalid
		}
	}
	if total != o.Rows {
		return invalid
	}
	return nil
}

// OpenWithLimits verifies every declared entry. The caller keeps f open for subsequent reads.
func OpenWithLimits(ctx context.Context, f *os.File, limits Limits) (*Reader, error) {
	limits, e := limits.normalize()
	if e != nil {
		return nil, e
	}
	if e = ctx.Err(); e != nil {
		return nil, e
	}
	stat, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !stat.Mode().IsRegular() {
		return nil, invalid
	}
	z, e := zip.NewReader(f, stat.Size())
	if e != nil {
		return nil, e
	}
	if len(z.File) > limits.Entries {
		return nil, ErrLimit
	}
	if len(z.File) < 3 {
		return nil, invalid
	}
	r := &Reader{limits: limits, files: map[string]*zip.File{}, entries: map[string]Entry{}, Size: stat.Size()}
	var total, metadata uint64
	for _, file := range z.File {
		if !fs.ValidPath(file.Name) || strings.ContainsAny(file.Name, "\\:\x00") {
			return nil, invalid
		}
		if file.UncompressedSize64 > limits.EntryBytes {
			return nil, ErrLimit
		}
		if !strings.HasPrefix(file.Name, "data/") {
			metadata += file.UncompressedSize64
			if metadata > limits.MetadataBytes {
				return nil, ErrLimit
			}
		}
		if !file.Mode().IsRegular() || file.Flags&1 != 0 || r.files[file.Name] != nil || file.UncompressedSize64 > MaxRow+28 {
			return nil, invalid
		}
		total += file.UncompressedSize64
		if total > limits.TotalBytes {
			return nil, ErrLimit
		}
		r.files[file.Name] = file
	}
	load := func(path string, v any) error {
		b, e := r.read(ctx, path, maxMetadata)
		if e != nil {
			return e
		}
		if !utf8.Valid(b) || json.Unmarshal(b, v) != nil {
			return invalid
		}
		return nil
	}
	m := &r.Manifest
	if e = load("manifest.json", m); e != nil {
		return nil, e
	}
	if m.Format != "catdbbackup" || m.Version != 1 || m.Codec != 1 || m.Engine != "native" || m.BackupType != "logical" || m.Content != "full" || m.Scope != "database" || m.Encryption.Algorithm != "none" || m.Compression.Algorithm != "none" && m.Compression.Algorithm != "deflate" {
		return nil, ErrUnsupported
	}
	for _, f := range z.File {
		if m.Compression.Algorithm == "none" && f.Method != zip.Store || m.Compression.Algorithm == "deflate" && f.Method != zip.Deflate {
			return nil, invalid
		}
	}
	if uuid.Validate(m.ID) != nil || len(m.ID) != 36 || m.Source.Database == "" || m.Source.Driver == "" || len(m.Entries) != len(z.File)-1 {
		return nil, invalid
	}
	for _, v := range m.Entries {
		if v.Path == "manifest.json" || r.files[v.Path] == nil || r.entries[v.Path].Path != "" {
			return nil, invalid
		}
		r.entries[v.Path] = v
	}
	if e = load("database.json", &r.Database); e != nil {
		return nil, e
	}
	if r.Database["name"] != m.Source.Database {
		return nil, invalid
	}
	if e = load("objects.json", &r.Objects); e != nil {
		return nil, e
	}
	count, tables := 2, 0
	var rows int64
	var mixed []string
	names := map[[2]string]bool{}
	for i := range r.Objects {
		o := &r.Objects[i]
		switch o.Kind {
		case "table":
			tables++
		case "view", "trigger", "procedure", "function", "event":
			if o.Rows != 0 || len(o.Chunks) != 0 {
				return nil, invalid
			}
		default:
			return nil, invalid
		}
		key := [2]string{o.Kind, o.Name}
		if m.Source.Driver == "mysql" && o.Kind == "view" {
			key[0] = "table"
		}
		if strings.ContainsRune(o.Name, 0) || o.ID != uint64(i+1) || o.Name == "" || names[key] || o.DDLPath != o.base()+".sql" || o.MetaPath != o.base()+".json" {
			return nil, invalid
		}
		names[key] = true
		if e = load(o.MetaPath, &o.Meta); e != nil {
			return nil, e
		}
		if len(o.Meta.Columns) > 4096 || o.Kind == "table" && len(o.Meta.Columns) == 0 {
			return nil, invalid
		}
		if m.Source.Driver == "mysql" && o.Kind == "table" {
			if o.Meta.Engine == "" {
				return nil, invalid
			}
			if o.Meta.Engine != "InnoDB" {
				mixed = append(mixed, o.Name+" ("+o.Meta.Engine+")")
			}
		}
		columns := map[string]bool{}
		for _, c := range o.Meta.Columns {
			if columns[c.Name] {
				return nil, invalid
			}
			columns[c.Name] = true
			if !validType(c.Type) || c.Name == "" || strings.ContainsRune(c.Name, 0) {
				return nil, invalid
			}
		}
		ddl, e := r.read(ctx, o.DDLPath, maxMetadata)
		if e != nil || len(ddl) == 0 || !utf8.Valid(ddl) {
			return nil, invalid
		}
		o.DDL = string(ddl)
		if e = r.Rows(ctx, *o, nil); e != nil {
			return nil, e
		}
		count += 2 + len(o.Chunks)
		rows += o.Rows
	}
	if m.Source.Driver == "mysql" {
		c := m.Consistency
		if m.Source.Flavor != "mysql" || m.Source.Version == "" || c.Schema != "conditional" || !slices.Equal(mixed, c.Mixed) {
			return nil, invalid
		}
		if len(mixed) == 0 {
			if c.Mode != "snapshot" || c.Data != "transactional_snapshot" {
				return nil, invalid
			}
		} else if c.Mode != "mixed" || c.Data != "inconsistent" || len(c.Warnings) == 0 {
			return nil, invalid
		}
	}
	if count != len(m.Entries) || tables != m.Statistics.Tables || rows != m.Statistics.Rows {
		return nil, invalid
	}
	h := sha256.New()
	if _, e = io.Copy(h, contextReader{ctx, io.NewSectionReader(f, 0, r.Size)}); e != nil {
		return nil, e
	}
	r.Hash = fmt.Sprintf("%x", h.Sum(nil))
	return r, nil
}

// EntrySize returns the validated uncompressed size, or zero for an absent entry.
func (r *Reader) EntrySize(path string) int { return r.entries[path].Size }
