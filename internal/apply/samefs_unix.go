//go:build unix

package apply

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// sameFilesystem reports whether src and the filesystem that would hold dst
// share the same device id (Stat_t.Dev).
func sameFilesystem(src, dst string) (bool, error) {
	srcSt, err := statSys(src)
	if err != nil {
		return false, err
	}
	// The destination directory may not exist yet; compare against its
	// nearest existing ancestor.
	probe, err := existingAncestor(filepath.Dir(dst))
	if err != nil {
		return false, err
	}
	dstSt, err := statSys(probe)
	if err != nil {
		return false, err
	}
	return srcSt.Dev == dstSt.Dev, nil
}

func statSys(path string) (*syscall.Stat_t, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat path: %w", err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil, fmt.Errorf("stat %q: unexpected Sys type %T", path, info.Sys())
	}
	return st, nil
}

func existingAncestor(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("empty path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("abs path: %w", err)
	}
	cur := abs
	for {
		if _, err := os.Stat(cur); err == nil {
			return cur, nil
		} else if !os.IsNotExist(err) {
			return "", fmt.Errorf("stat path: %w", err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("no existing ancestor for %q", abs)
		}
		cur = parent
	}
}
