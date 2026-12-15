//go:build !linux && !darwin

package apply

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// renameRootedNoReplace is a best-effort portable fallback for platforms
// without the dirfd-based no-follow implementation.
func renameRootedNoReplace(rootPath, oldRel, newRel string) error {
	if err := checkComponentsNoSymlink(rootPath, filepath.Dir(newRel), true); err != nil {
		return err
	}
	if err := checkComponentsNoSymlink(rootPath, filepath.Dir(oldRel), false); err != nil {
		return err
	}
	return renameNoReplace(
		filepath.Join(rootPath, oldRel),
		filepath.Join(rootPath, newRel),
	)
}

func checkComponentsNoSymlink(rootPath, relDir string, create bool) error {
	dir := filepath.Clean(relDir)
	if dir == "." {
		return nil
	}
	cur := rootPath
	for _, part := range strings.Split(filepath.ToSlash(dir), "/") {
		if part == ".." {
			return fmt.Errorf("path %q escapes archive root", relDir)
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if os.IsNotExist(err) && create {
			if err := os.Mkdir(cur, 0o755); err != nil {
				return fmt.Errorf("mkdir %q: %w", cur, err)
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("lstat %q: %w", cur, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("path component %q is a symlink", cur)
		}
		if !info.IsDir() {
			return fmt.Errorf("path component %q is not a directory", cur)
		}
	}
	return nil
}
