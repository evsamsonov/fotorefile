//go:build linux || darwin

package apply

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// renameRootedNoReplace renames oldRel to newRel inside rootPath without
// following symlinks in any parent component and without replacing newRel.
func renameRootedNoReplace(rootPath, oldRel, newRel string) error {
	rootFD, err := unix.Open(rootPath, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open archive root %q: %w", rootPath, err)
	}
	defer func() { _ = unix.Close(rootFD) }()

	oldDirFD, closeOld, err := openDirNoFollow(rootFD, filepath.Dir(oldRel), false)
	if err != nil {
		return fmt.Errorf("open source directory for %q: %w", oldRel, err)
	}
	defer closeOld()
	newDirFD, closeNew, err := openDirNoFollow(rootFD, filepath.Dir(newRel), true)
	if err != nil {
		return fmt.Errorf("open conflict directory for %q: %w", newRel, err)
	}
	defer closeNew()

	oldPath := filepath.Join(rootPath, oldRel)
	newPath := filepath.Join(rootPath, newRel)
	return renameatNoReplace(
		oldDirFD,
		filepath.Base(oldRel),
		newDirFD,
		filepath.Base(newRel),
		oldPath,
		newPath,
	)
}

func openDirNoFollow(rootFD int, relDir string, create bool) (int, func(), error) {
	dir := filepath.Clean(relDir)
	if dir == "." || dir == string(filepath.Separator) {
		return rootFD, func() {}, nil
	}
	if filepath.IsAbs(dir) || dir == ".." || strings.HasPrefix(dir, ".."+string(filepath.Separator)) {
		return -1, nil, fmt.Errorf("path %q escapes archive root", relDir)
	}

	cur := rootFD
	owned := false
	cleanup := func() {
		if owned {
			_ = unix.Close(cur)
		}
	}
	for _, comp := range strings.Split(filepath.ToSlash(dir), "/") {
		next, err := unix.Openat(
			cur,
			comp,
			unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC,
			0,
		)
		if errors.Is(err, unix.ENOENT) && create {
			if mkErr := unix.Mkdirat(cur, comp, 0o755); mkErr != nil && !errors.Is(mkErr, unix.EEXIST) {
				cleanup()
				return -1, nil, fmt.Errorf("mkdir %q: %w", comp, mkErr)
			}
			next, err = unix.Openat(
				cur,
				comp,
				unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC,
				0,
			)
		}
		if err != nil {
			cleanup()
			return -1, nil, fmt.Errorf(
				"open directory component %q without following symlinks: %w",
				comp,
				err,
			)
		}
		if owned {
			_ = unix.Close(cur)
		}
		cur = next
		owned = true
	}
	return cur, cleanup, nil
}
