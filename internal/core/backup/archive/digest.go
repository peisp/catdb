package archive

import (
	"crypto/sha256"
	"math/bits"
)

// RowDigest compares the multiset of writable rows without depending on a
// query's physical row order or retaining keys. Repeated rows contribute
// separately. This is a consistency check, not archive authentication.
type RowDigest struct {
	Rows int64
	Sum  [4]uint64
}

func (d *RowDigest) Add(cols []Column, row [][]byte) error {
	b, e := encode(cols, row)
	if e != nil {
		return e
	}
	h := sha256.Sum256(b)
	var carry uint64
	for i := range d.Sum {
		d.Sum[i], carry = bits.Add64(d.Sum[i], le.Uint64(h[8*i:]), carry)
	}
	d.Rows++
	return nil
}
