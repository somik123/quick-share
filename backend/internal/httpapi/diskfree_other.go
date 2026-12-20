//go:build !linux

package httpapi

// DiskFree is unknown (-1) outside Linux; the app only runs in a Linux container.
func DiskFree(path string) int64 { return -1 }
