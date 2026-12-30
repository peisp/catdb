package backup

import (
	"golang.org/x/sys/unix"
	"os"
)

func publishExclusive(src, dst string) error {
	e := unix.Renameat2(unix.AT_FDCWD, src, unix.AT_FDCWD, dst, unix.RENAME_NOREPLACE)
	if e == unix.ENOSYS || e == unix.EINVAL || e == unix.EOPNOTSUPP {
		return os.Link(src, dst)
	}
	return e
}
func freeSpace(path string) (uint64, error) {
	var st unix.Statfs_t
	err := unix.Statfs(path, &st)
	return uint64(st.Bavail) * uint64(st.Bsize), err
}
