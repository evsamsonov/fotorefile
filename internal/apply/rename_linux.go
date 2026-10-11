//go:build linux

package apply

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// renameNoReplace renames oldpath → newpath and fails if newpath already exists,
// so a concurrent creator cannot be silently overwritten (unlike os.Rename).
func renameNoReplace(oldpath, newpath string) error {
	err := unix.Renameat2(unix.AT_FDCWD, oldpath, unix.AT_FDCWD, newpath, unix.RENAME_NOREPLACE)
	if err == nil {
		return nil
	}
	if errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("%w: %s", ErrExists, newpath)
	}
	return fmt.Errorf("rename %q → %q: %w", oldpath, newpath, err)
}
