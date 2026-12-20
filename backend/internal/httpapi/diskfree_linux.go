//go:build linux

package httpapi

import "syscall"

// DiskFree returns the free bytes on the file system holding path (-1 if unknown).
func DiskFree(path string) int64 {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}
