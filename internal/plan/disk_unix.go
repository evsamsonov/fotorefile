//go:build unix

package plan

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// FreeBytes returns available bytes on the filesystem that would hold path.
// If path does not exist, the nearest existing ancestor is used.
func FreeBytes(path string) (int64, error) {
	probe, err := existingAncestor(path)
	if err != nil {
		return 0, err
	}
	var st unix.Statfs_t
	if err := unix.Statfs(probe, &st); err != nil {
		return 0, fmt.Errorf("statfs %q: %w", probe, err)
	}
	// A negative block size would wrap on conversion; Statfs never reports one.
	if st.Bsize <= 0 {
		return 0, nil
	}
	//nolint:gosec // block size is a small positive value reported by the kernel.
	free := st.Bavail * uint64(st.Bsize)
	if free > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(free), nil
}

// sameVolume reports whether src and the filesystem that would hold dst
// share a device id. dst's directory may not exist yet; the nearest
// existing ancestor is used.
func sameVolume(src, dst string) (bool, error) {
	srcDev, err := deviceID(src)
	if err != nil {
		return false, err
	}
	probe, err := existingAncestor(filepath.Dir(dst))
	if err != nil {
		return false, err
	}
	dstDev, err := deviceID(probe)
	if err != nil {
		return false, err
	}
	return srcDev == dstDev, nil
}

func deviceID(path string) (uint64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, fmt.Errorf("stat path: %w", err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, fmt.Errorf("stat %q: unexpected Sys type %T", path, info.Sys())
	}
	// Dev is int32 on darwin and uint64 on linux; cast keeps a single return type.
	return uint64(st.Dev), nil //nolint:unconvert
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
