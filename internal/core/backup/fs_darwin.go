package backup

import "golang.org/x/sys/unix"

func publishExclusive(src, dst string) error { return unix.RenamexNp(src, dst, unix.RENAME_EXCL) }
func freeSpace(path string) (uint64, error) {
	var st unix.Statfs_t
	err := unix.Statfs(path, &st)
	return uint64(st.Bavail) * uint64(st.Bsize), err
}
