//go:build !linux && !darwin && !windows

package backup

import "os"

func publishExclusive(src, dst string) error { return os.Link(src, dst) }
func freeSpace(string) (uint64, error)       { return 0, os.ErrInvalid }
