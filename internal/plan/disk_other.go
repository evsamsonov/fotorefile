//go:build !unix

package plan

import "fmt"

// FreeBytes is unavailable on this platform.
func FreeBytes(path string) (int64, error) {
	return 0, fmt.Errorf("free disk space check is not supported on this platform (path %q)", path)
}

func sameVolume(src, dst string) (bool, error) {
	return false, fmt.Errorf("same-volume check is not supported on this platform (%q → %q)", src, dst)
}
