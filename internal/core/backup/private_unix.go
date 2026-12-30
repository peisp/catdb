//go:build !windows

package backup

import "os"

func privateFile(f *os.File) error { return f.Chmod(0600) }
