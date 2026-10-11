//go:build !unix

package apply

import "fmt"

// sameFilesystem always reports false on non-unix platforms so Move uses the
// verified copy path (safe default without Stat_t.Dev).
func sameFilesystem(src, dst string) (bool, error) {
	if src == "" || dst == "" {
		return false, fmt.Errorf("empty path")
	}
	return false, nil
}
