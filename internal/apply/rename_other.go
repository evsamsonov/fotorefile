//go:build !linux && !darwin

package apply

import (
	"errors"
	"fmt"
	"os"
)

// renameNoReplace best-effort refuses an existing newpath before os.Rename.
// Platforms without an exclusive-rename syscall still have a TOCTOU window.
func renameNoReplace(oldpath, newpath string) error {
	if _, err := os.Lstat(newpath); err == nil {
		return fmt.Errorf("%w: %s", ErrExists, newpath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat destination %q: %w", newpath, err)
	}
	if err := os.Rename(oldpath, newpath); err != nil {
		return fmt.Errorf("rename %q → %q: %w", oldpath, newpath, err)
	}
	return nil
}
