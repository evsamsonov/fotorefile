//go:build e2e

package e2e_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// world holds per-scenario filesystem state and the last command result.
type world struct {
	root         string
	dbPath       string
	dirs         map[string]string // name -> abs path
	snapshots    map[string]map[string]fileSnap
	hideExiftool bool

	stdout   string
	exitCode int
	ran      bool

	planCreated  bool
	planApplied  bool
	targetName   string
	organizeDirs []string
	archiveDirs  []string
}

type fileSnap struct {
	sha256 string
	size   int64
	mode   os.FileMode
}

func newWorld() (*world, error) {
	root, err := os.MkdirTemp("", "fotorefile-e2e-*")
	if err != nil {
		return nil, err
	}
	dbDir := filepath.Join(root, "state")
	if err := os.MkdirAll(dbDir, 0o755); err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	return &world{
		root:      root,
		dbPath:    filepath.Join(dbDir, "db.sqlite"),
		dirs:      make(map[string]string),
		snapshots: make(map[string]map[string]fileSnap),
	}, nil
}

func (w *world) close() {
	if w == nil || w.root == "" {
		return
	}
	roots := []string{w.root}
	for _, p := range w.dirs {
		if p == "" || isUnderRoot(p, w.root) {
			continue
		}
		roots = append(roots, p)
	}
	for _, root := range roots {
		restoreWritable(root)
		_ = os.RemoveAll(root)
	}
}

func restoreWritable(root string) {
	// Restore write bits so RemoveAll can delete trees chmod'd 0555/0000 in scenarios.
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = os.Chmod(path, 0o755)
		} else {
			_ = os.Chmod(path, 0o644)
		}
		return nil
	})
}

func isUnderRoot(path string, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

// relUnderRoot returns the slash-separated path of path relative to root,
// or false when path is outside root.
func relUnderRoot(path string, root string) (string, bool) {
	if !isUnderRoot(path, root) {
		return "", false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func (w *world) dir(name string) (string, error) {
	if p, ok := w.dirs[name]; ok {
		return p, nil
	}
	return "", fmt.Errorf("unknown directory %q; create it with a Given step first", name)
}

func (w *world) ensureDir(name string) (string, error) {
	if p, ok := w.dirs[name]; ok {
		return p, nil
	}
	p := filepath.Join(w.root, "dirs", name)
	// Name "small-target" is reserved: when E2E_SMALL_DISK is set, create it on
	// that volume (Docker 1 MiB tmpfs) instead of under w.root. close() still
	// removes it; clear leftovers from a prior scenario that did not finish.
	if small := os.Getenv("E2E_SMALL_DISK"); small != "" && name == "small-target" {
		p = filepath.Join(small, name)
	}
	if err := os.MkdirAll(p, 0o755); err != nil {
		return "", err
	}
	if !isUnderRoot(p, w.root) {
		if err := clearDirContents(p); err != nil {
			return "", err
		}
	}
	w.dirs[name] = p
	return p, nil
}

func clearDirContents(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) expand(s string) string {
	out := s
	for name, abs := range w.dirs {
		out = strings.ReplaceAll(out, "{"+name+"}", abs)
	}
	out = strings.ReplaceAll(out, "{db}", w.dbPath)
	out = strings.ReplaceAll(out, "{root}", w.root)
	return out
}

func (w *world) snapshot(name string) error {
	dir, err := w.dir(name)
	if err != nil {
		return err
	}
	snap, err := snapshotTree(dir)
	if err != nil {
		return err
	}
	w.snapshots[name] = snap
	return nil
}

func snapshotTree(root string) (map[string]fileSnap, error) {
	out := make(map[string]fileSnap)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		snap := fileSnap{
			size: info.Size(),
			mode: info.Mode(),
		}
		// Directories: mode only. Unreadable files: size/mode without hash.
		if !d.IsDir() && info.Mode().Perm()&0o444 != 0 {
			sum, err := fileSHA256(path)
			if err != nil {
				return err
			}
			snap.sha256 = sum
		}
		out[filepath.ToSlash(rel)] = snap
		return nil
	})
	return out, err
}

func fileSnaps(snap map[string]fileSnap) map[string]fileSnap {
	out := make(map[string]fileSnap, len(snap))
	for path, s := range snap {
		if s.mode.IsDir() {
			continue
		}
		out[path] = s
	}
	return out
}

func fileSHA256(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func sortedKeys(m map[string]fileSnap) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
