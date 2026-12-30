// Package archive implements the database-independent CatDB V1 container.
package archive

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"regexp"
	"strconv"
)

const MaxRow = 64 << 20

var le = binary.LittleEndian
var invalid = errors.New("invalid CatDB backup")
var decimal = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

type Column struct {
	Name       string  `json:"name"`
	Type       string  `json:"logicalType"`
	Native     string  `json:"nativeType"`
	Charset    string  `json:"charset"`
	Collation  string  `json:"collation"`
	Extra      string  `json:"extra"`
	Expression string  `json:"generationExpression"`
	Nullable   bool    `json:"nullable"`
	Default    *string `json:"default"`
}

func header(id uint64, n int) []byte {
	b := le.AppendUint16([]byte("CDBR"), 1)
	b = le.AppendUint16(b, 0)
	return le.AppendUint32(le.AppendUint64(b, id), uint32(n))
}

func validType(t string) bool {
	switch t {
	case "int", "uint", "float", "double", "decimal", "text", "binary", "temporal", "json", "bit", "geometry":
		return true
	}
	return false
}

// Rows use nil for SQL NULL. Numeric inputs are lossless decimal strings.
func encode(cols []Column, row [][]byte) ([]byte, error) {
	if len(row) != len(cols) {
		return nil, invalid
	}
	b := make([]byte, 8+(len(cols)+7)/8)
	for i, v := range row {
		if v == nil {
			b[8+i/8] |= 1 << (i % 8)
			continue
		}
		if len(v) > MaxRow {
			return nil, invalid
		}
		switch t := cols[i].Type; t {
		case "int":
			n, e := strconv.ParseInt(string(v), 10, 64)
			if e != nil {
				return nil, invalid
			}
			b = le.AppendUint64(b, uint64(n))
		case "uint":
			n, e := strconv.ParseUint(string(v), 10, 64)
			if e != nil {
				return nil, invalid
			}
			b = le.AppendUint64(b, n)
		case "float", "double":
			bits := 64
			if t == "float" {
				bits = 32
			}
			n, e := strconv.ParseFloat(string(v), bits)
			if e != nil || math.IsNaN(n) || math.IsInf(n, 0) {
				return nil, invalid
			}
			if bits == 32 {
				b = le.AppendUint32(b, math.Float32bits(float32(n)))
			} else {
				b = le.AppendUint64(b, math.Float64bits(n))
			}
		default:
			if !validType(t) || t == "decimal" && !decimal.Match(v) || t == "json" && !json.Valid(v) {
				return nil, invalid
			}
			if t == "geometry" {
				if len(v) < 5 {
					return nil, invalid
				}
				b = append(b, v[:4]...)
				v = v[4:]
			}
			b = le.AppendUint64(b, uint64(len(v)))
			b = append(b, v...)
		}
		if len(b)-8 > MaxRow {
			return nil, invalid
		}
	}
	le.PutUint64(b, uint64(len(b)-8))
	return b, nil
}

func decode(r *bytes.Reader, cols []Column) ([][]byte, error) {
	return decodeLimited(r, cols, MaxRow)
}
func decodeLimited(r *bytes.Reader, cols []Column, limit int) ([][]byte, error) {
	var size uint64
	if binary.Read(r, le, &size) != nil || size > uint64(r.Len()) {
		return nil, invalid
	}
	if size > uint64(limit) {
		return nil, ErrLimit
	}
	b := make([]byte, int(size))
	if _, e := io.ReadFull(r, b); e != nil {
		return nil, invalid
	}
	n := (len(cols) + 7) / 8
	if len(b) < n || n > 0 && len(cols)%8 != 0 && b[n-1]>>(len(cols)%8) != 0 {
		return nil, invalid
	}
	bitmap, b := b[:n], b[n:]
	row := make([][]byte, len(cols))
	for i, c := range cols {
		if bitmap[i/8]&(1<<(i%8)) != 0 {
			continue
		}
		width := 8
		if c.Type == "float" {
			width = 4
		}
		if len(b) < width {
			return nil, invalid
		}
		switch c.Type {
		case "int":
			row[i] = strconv.AppendInt(nil, int64(le.Uint64(b)), 10)
		case "uint":
			row[i] = strconv.AppendUint(nil, le.Uint64(b), 10)
		case "float", "double":
			var f float64
			if width == 4 {
				f = float64(math.Float32frombits(le.Uint32(b)))
			} else {
				f = math.Float64frombits(le.Uint64(b))
			}
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return nil, invalid
			}
			row[i] = strconv.AppendFloat(nil, f, 'g', -1, width*8)
		default:
			var prefix []byte
			if c.Type == "geometry" {
				if len(b) < 13 {
					return nil, invalid
				}
				prefix = b[:4]
				b = b[4:]
			}
			l := le.Uint64(b)
			b = b[8:]
			if l > uint64(len(b)) || prefix != nil && l == 0 {
				return nil, invalid
			}
			v := b[:int(l)]
			b = b[int(l):]
			if !validType(c.Type) || c.Type == "decimal" && !decimal.Match(v) || c.Type == "json" && !json.Valid(v) {
				return nil, invalid
			}
			if prefix != nil {
				v = append(prefix, v...)
			}
			row[i] = v
			continue
		}
		b = b[width:]
	}
	if len(b) != 0 {
		return nil, invalid
	}
	return row, nil
}
