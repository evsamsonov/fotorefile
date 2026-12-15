//go:build linux

package apply

import (
	"golang.org/x/sys/unix"
)

// renameNoReplace renames oldpath → newpath and fails if newpath already exists,
// so a concurrent creator cannot be silently overwritten (unlike os.Rename).
func renameNoReplace(oldpath, newpath string) error {
	return renameatNoReplace(unix.AT_FDCWD, oldpath, unix.AT_FDCWD, newpath, oldpath, newpath)
}

// renameatNoReplace renames between already-opened directory descriptors
// without replacing an existing destination.
func renameatNoReplace(
	oldDirFD int,
	oldName string,
	newDirFD int,
	newName string,
	oldPath string,
	newPath string,
) error {
	err := unix.Renameat2(oldDirFD, oldName, newDirFD, newName, unix.RENAME_NOREPLACE)
	if err == nil {
		return nil
	}
	return wrapRenameError(oldPath, newPath, err)
}
