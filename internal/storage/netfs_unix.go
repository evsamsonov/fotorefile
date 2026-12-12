//go:build unix

package storage

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// requireLocalFilesystem refuses a database path on a known network filesystem.
// SQLite and flock are unsafe there, and the sqlite driver fails with an opaque
// panic instead of a usable message; rejecting early keeps the failure explicit
// and leaves nothing half-written.
//
// The database directory may not exist yet, so the nearest existing ancestor is
// probed. An ancestor that cannot be inspected is not rejected here: the normal
// create/open path reports the real error.
func requireLocalFilesystem(path string) error {
	probe, ok := existingDir(filepath.Dir(path))
	if !ok {
		return nil
	}

	var st unix.Statfs_t
	if err := unix.Statfs(probe, &st); err != nil {
		// Best effort: the database open below reports the real failure.
		return nil
	}

	if kind := networkFilesystemName(&st); kind != "" {
		return fmt.Errorf(
			"database path %q is on a network filesystem (%s); the database must be on a local disk",
			path,
			kind,
		)
	}
	return nil
}

// existingDir walks up from path until it finds an existing directory.
func existingDir(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}

	for {
		if info, err := os.Stat(abs); err == nil && info.IsDir() {
			return abs, true
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return "", false
		}
		abs = parent
	}
}
