package archive

import (
	"context"
	"errors"
	"os"
)

var ErrUnsupported = errors.New("unsupported backup format, codec or algorithm")
var ErrLimit = errors.New("archive exceeds configured resource limit")

// Limits bounds untrusted input before decoding. Zero fields select defaults.
// Single rows and entries cannot exceed the V1 implementation's memory bound.
type Limits struct {
	Entries                               int
	EntryBytes, MetadataBytes, TotalBytes uint64
	RowBytes                              int
}

func (l Limits) normalize() (Limits, error) {
	if l.Entries == 0 {
		l.Entries = maxEntries
	}
	if l.EntryBytes == 0 {
		l.EntryBytes = MaxRow + 28
	}
	if l.MetadataBytes == 0 {
		l.MetadataBytes = 128 << 20
	}
	if l.TotalBytes == 0 {
		l.TotalBytes = 1 << 40
	}
	if l.RowBytes == 0 {
		l.RowBytes = MaxRow
	}
	if l.Entries < 1 || l.Entries > 1000000 || l.EntryBytes > MaxRow+28 || l.RowBytes < 1 || l.RowBytes > MaxRow {
		return l, ErrLimit
	}
	return l, nil
}
func Open(ctx context.Context, f *os.File) (*Reader, error) { return OpenWithLimits(ctx, f, Limits{}) }
