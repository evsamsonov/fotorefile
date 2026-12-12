// Package apply implements verified filesystem copy/move for plan execution.
package apply

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/evsamsonov/fotorefile/internal/hash"
)

// Prefix for in-directory temp copies; orphaned files are left untouched on resume.
const tmpPrefix = ".fotorefile-tmp-"

var (
	ErrExists = errors.New("destination already exists")
	// ErrHashMismatch is returned when the written copy's SHA-256 does not
	// match the expected source hash. The temporary copy is removed and the
	// source is left untouched.
	ErrHashMismatch = errors.New("copy hash does not match source")
	// ErrRenameUnsupported is returned when the destination filesystem has
	// no exclusive (no-replace) rename, e.g. exFAT/FAT.
	ErrRenameUnsupported = errors.New("destination filesystem does not support exclusive (no-replace) rename")
)

// Copy creates dst via a temp file in the destination directory, verifies
// SHA-256 against expectedHash (or a fresh hash of src when expectedHash
// is empty), then atomically renames into place. Existing destinations are
// never overwritten. The copy preserves source mtime and permission bits
// only: owner, group, and extended attributes are not copied.
func Copy(src, dst, expectedHash string) error {
	return copyVerified(src, dst, expectedHash, false)
}

// Move uses an exclusive rename on the same filesystem (no content re-read).
// Across filesystems it copies with hash verification and deletes src only
// after success. Existing destinations are never overwritten.
//
// Resume-safe: matching content at dst counts as already done; if src is
// gone, dst is accepted only when expectedHash is empty or matches.
func Move(src, dst, expectedHash string) error {
	dstInfo, dstStatErr := os.Lstat(dst)
	dstExists := dstStatErr == nil
	if dstStatErr != nil && !errors.Is(dstStatErr, os.ErrNotExist) {
		return fmt.Errorf("stat destination %q: %w", dst, dstStatErr)
	}

	_, srcStatErr := os.Stat(src)
	srcExists := srcStatErr == nil
	if srcStatErr != nil && !errors.Is(srcStatErr, os.ErrNotExist) {
		return fmt.Errorf("stat source %q: %w", src, srcStatErr)
	}

	if !srcExists {
		if !dstExists {
			return fmt.Errorf("stat source %q: %w", src, srcStatErr)
		}
		// Src gone + dst present usually means an interrupted same-fs rename.
		// When a hash is known, verify dst so a foreign file is not treated as success.
		if expectedHash == "" {
			slog.Debug("Move already completed before interruption (rename, no hash to verify)",
				slog.String("src", src), slog.String("dst", dst))
			return nil
		}
		return resolveExistingDestination(src, dst, expectedHash, dstInfo, true)
	}

	if dstExists {
		wantHash := expectedHash
		if wantHash == "" {
			var err error
			wantHash, err = hash.FullHash(src)
			if err != nil {
				return fmt.Errorf("hash source %q: %w", src, err)
			}
		}
		return resolveExistingDestination(src, dst, wantHash, dstInfo, true)
	}

	same, err := sameFilesystem(src, dst)
	if err != nil {
		return fmt.Errorf("compare filesystems for %q → %q: %w", src, dst, err)
	}
	if same {
		slog.Debug(
			"Same-fs move via rename",
			slog.String("src", src),
			slog.String("dst", dst),
		)
		if err := ensureParent(dst); err != nil {
			return err
		}
		return renameNoReplace(src, dst)
	}

	slog.Debug(
		"Cross-fs move via verified copy",
		slog.String("src", src),
		slog.String("dst", dst),
	)
	return copyVerified(src, dst, expectedHash, true)
}

func copyVerified(src, dst, expectedHash string, removeSrc bool) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("stat source %q: %w", src, err)
	}
	if srcInfo.IsDir() {
		return fmt.Errorf("source is a directory: %q", src)
	}

	if err := ensureParent(dst); err != nil {
		return err
	}

	wantHash := expectedHash
	if wantHash == "" {
		wantHash, err = hash.FullHash(src)
		if err != nil {
			return fmt.Errorf("hash source %q: %w", src, err)
		}
	}

	if dstInfo, statErr := os.Lstat(dst); statErr == nil {
		return resolveExistingDestination(src, dst, wantHash, dstInfo, removeSrc)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("stat destination %q: %w", dst, statErr)
	}

	tmp, err := os.CreateTemp(filepath.Dir(dst), tmpPrefix+"*")
	if err != nil {
		return fmt.Errorf("create temp in %q: %w", filepath.Dir(dst), err)
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			if rmErr := os.Remove(tmpPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
				slog.Warn(
					"Failed to remove incomplete temp copy",
					slog.String("path", tmpPath),
					slog.Any("error", rmErr),
				)
			}
		}
	}()

	if err := copyFileContents(src, tmp); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp %q: %w", tmpPath, err)
	}

	gotHash, err := hash.FullHash(tmpPath)
	if err != nil {
		return fmt.Errorf("hash temp copy %q: %w", tmpPath, err)
	}
	if gotHash != wantHash {
		slog.Warn("Copy hash mismatch",
			slog.String("src", src),
			slog.String("tmp", tmpPath),
			slog.String("want", wantHash),
			slog.String("got", gotHash),
		)
		return fmt.Errorf("%w: want %s, got %s", ErrHashMismatch, wantHash, gotHash)
	}

	mtime := srcInfo.ModTime()
	// Preserve source mtime; access time reflects creation of the copy.
	if err := os.Chtimes(tmpPath, time.Now(), mtime); err != nil {
		return fmt.Errorf("preserve mtime on %q: %w", tmpPath, err)
	}
	// Preserve permission bits before the rename so the copy is never visible
	// with the restrictive mode CreateTemp picked.
	if err := os.Chmod(tmpPath, srcInfo.Mode().Perm()); err != nil {
		return fmt.Errorf("preserve mode on %q: %w", tmpPath, err)
	}

	// Re-check destination: another writer may have created it during copy.
	if dstInfo, statErr := os.Lstat(dst); statErr == nil {
		return resolveExistingDestination(src, dst, wantHash, dstInfo, removeSrc)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("stat destination %q: %w", dst, statErr)
	}
	if err := renameNoReplace(tmpPath, dst); err != nil {
		return err
	}
	cleanupTmp = false

	if removeSrc {
		if err := os.Remove(src); err != nil {
			return fmt.Errorf("remove source after verified copy %q: %w", src, err)
		}
	}
	return nil
}

func copyFileContents(src string, dst *os.File) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open source %q: %w", src, err)
	}
	defer func() { _ = in.Close() }()

	if _, err := io.Copy(dst, in); err != nil {
		return fmt.Errorf("copy %q → %q: %w", src, dst.Name(), err)
	}
	if err := dst.Sync(); err != nil {
		return fmt.Errorf("sync temp %q: %w", dst.Name(), err)
	}
	return nil
}

func ensureParent(dst string) error {
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // archive directories are meant to be browsable
		return fmt.Errorf("mkdir %q: %w", dir, err)
	}
	return nil
}

// resolveExistingDestination treats existing dst as already completed when its
// hash matches wantHash (for move, removes leftover src); otherwise returns
// ErrExists and leaves dst untouched.
func resolveExistingDestination(src, dst, wantHash string, dstInfo os.FileInfo, removeSrc bool) error {
	if dstInfo.IsDir() || wantHash == "" {
		return fmt.Errorf("%w: %s", ErrExists, dst)
	}
	gotHash, err := hash.FullHash(dst)
	if err != nil {
		slog.Warn("Failed to hash existing destination",
			slog.String("dst", dst),
			slog.Any("error", err),
		)
		return fmt.Errorf("%w: %s", ErrExists, dst)
	}
	if gotHash != wantHash {
		return fmt.Errorf("%w: %s", ErrExists, dst)
	}

	slog.Debug(
		"Destination already matches expected content; treating operation as already completed",
		slog.String("src", src),
		slog.String("dst", dst),
	)
	if removeSrc {
		if err := os.Remove(src); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove source after detecting already-completed copy %q: %w", src, err)
		}
	}
	return nil
}

// wrapRenameError turns an exclusive-rename errno into an actionable error.
// EEXIST stays a plain destination conflict; the unsupported-rename errnos
// get a message naming the usual cause (exFAT/FAT) instead of a bare EINVAL.
func wrapRenameError(oldpath, newpath string, err error) error {
	if errors.Is(err, syscall.EEXIST) {
		return fmt.Errorf("%w: %s", ErrExists, newpath)
	}
	if isRenameUnsupported(err) {
		return fmt.Errorf(
			"%w (e.g. exFAT/FAT): rename %q → %q: %w",
			ErrRenameUnsupported,
			oldpath,
			newpath,
			err,
		)
	}
	return fmt.Errorf("rename %q → %q: %w", oldpath, newpath, err)
}

// isRenameUnsupported reports errnos returned by filesystems without an
// exclusive rename primitive: EINVAL from the VFS or older kernels, and
// ENOTSUP/EOPNOTSUPP from the filesystem driver.
func isRenameUnsupported(err error) bool {
	return errors.Is(err, syscall.EINVAL) ||
		errors.Is(err, syscall.ENOTSUP) ||
		errors.Is(err, syscall.EOPNOTSUPP)
}
