// Package inventory implements archive inventory operations: registration,
// disk-backed confirmation of archive copies, and repair of the inventory
// from the filesystem. The media on disk is always the source of truth.
package inventory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

// Service binds inventory operations to a state database.
type Service struct {
	db *storage.DB
}

// New returns a Service bound to db.
func New(db *storage.DB) *Service {
	return &Service{db: db}
}

// Register canonicalizes root and inserts the archive if it is new.
func (s *Service) Register(ctx context.Context, root string) (storage.Archive, error) {
	canonical, err := storage.CanonicalArchiveRoot(root)
	if err != nil {
		return storage.Archive{}, fmt.Errorf("canonical archive root: %w", err)
	}
	archive, err := s.db.UpsertArchive(ctx, canonical)
	if err != nil {
		return storage.Archive{}, fmt.Errorf("register archive: %w", err)
	}
	return archive, nil
}

// Find looks up a registered archive by root without creating one.
func (s *Service) Find(ctx context.Context, root string) (storage.Archive, bool, error) {
	canonical, err := storage.CanonicalArchiveRoot(root)
	if err != nil {
		return storage.Archive{}, false, fmt.Errorf("canonical archive root: %w", err)
	}
	archive, err := s.db.GetArchiveByRoot(ctx, canonical)
	if errors.Is(err, storage.ErrArchiveNotFound) {
		return storage.Archive{}, false, nil
	}
	if err != nil {
		return storage.Archive{}, false, fmt.Errorf("find archive: %w", err)
	}
	return archive, true, nil
}

// DeploymentWarning returns a human-readable warning when an archive has no
// inventory rows but its root contains placement records from deleted plans.
// Those records cannot be seeded because their root is not derivable.
func (s *Service) DeploymentWarning(ctx context.Context, root string) (string, error) {
	canonical, err := storage.CanonicalArchiveRoot(root)
	if err != nil {
		return "", fmt.Errorf("canonical archive root: %w", err)
	}
	archive, found, err := s.Find(ctx, canonical)
	if err != nil {
		return "", err
	}
	if found {
		rows, err := s.db.ListArchiveFiles(ctx, archive.ID)
		if err != nil {
			return "", fmt.Errorf("list archive files: %w", err)
		}
		if len(rows) > 0 {
			return "", nil
		}
	}
	paths, err := s.db.ListUnplannedPlacementPaths(ctx)
	if err != nil {
		return "", fmt.Errorf("list unplanned placements: %w", err)
	}
	for _, dst := range paths {
		if pathInside(resolveExistingPrefix(dst), canonical) {
			return fmt.Sprintf(
				"archive %q is not indexed: placement history from deleted plans "+
					"cannot be seeded; run `fotorefile archive verify %s`",
				canonical,
				canonical,
			), nil
		}
	}
	return "", nil
}

// PlanningHashes confirms which incoming content hashes already exist in the
// archive inventory. Each candidate row is checked against the disk; when
// persist is true the inventory row is updated to match reality.
func (s *Service) PlanningHashes(
	ctx context.Context,
	archive storage.Archive,
	incoming map[string]int64,
	persist bool,
) (map[string]bool, error) {
	confirmed := make(map[string]bool)
	for h, size := range incoming {
		if h == "" {
			continue
		}
		candidates, err := s.db.ListArchiveCanonsByHash(ctx, archive.ID, h, size)
		if err != nil {
			return nil, fmt.Errorf("list canon candidates for %q: %w", h, err)
		}
		for _, row := range candidates {
			ok, _, err := s.confirmRow(ctx, archive, row, size, h, persist)
			if err != nil {
				return nil, err
			}
			if ok {
				confirmed[h] = true
				break
			}
		}
	}
	return confirmed, nil
}

// ConfirmArchiveCopy verifies an inventory row against the disk for cleanup
// and updates the row state. It returns true only when the archive copy is
// present and matches expectedHash and expectedSize.
func (s *Service) ConfirmArchiveCopy(
	ctx context.Context,
	archive storage.Archive,
	row storage.ArchiveFile,
	expectedSize int64,
	expectedHash string,
) (bool, storage.ArchiveFile, error) {
	return s.confirmRow(ctx, archive, row, expectedSize, expectedHash, true)
}

// confirmRow implements the two-way check before treating an archive copy as
// present: the file must exist, and its size/mtime (or full hash when they
// differ from the recorded values) must match the incoming content.
func (s *Service) confirmRow(
	ctx context.Context,
	archive storage.Archive,
	row storage.ArchiveFile,
	incomingSize int64,
	incomingHash string,
	persist bool,
) (bool, storage.ArchiveFile, error) {
	absPath := filepath.Join(archive.RootPath, filepath.FromSlash(row.RelPath))
	now := time.Now().UTC()
	info, err := os.Stat(absPath)
	if err != nil {
		return s.handleConfirmStat(ctx, absPath, row, now, persist, err)
	}
	if !info.Mode().IsRegular() {
		return s.markNotRegular(ctx, row, now, persist)
	}
	if fastPathMatches(row, info, incomingSize, incomingHash) {
		return s.persistRow(ctx, row, now, persist)
	}
	computed, err := hash.FullHash(absPath)
	if err != nil {
		return false, row, fmt.Errorf("hash archive copy %q: %w", absPath, err)
	}
	if computed == incomingHash && info.Size() == incomingSize {
		return s.confirmWithHash(ctx, row, info, computed, now, persist)
	}
	return s.recordDivergence(ctx, row, info, computed, now, persist)
}

func (s *Service) handleConfirmStat(
	ctx context.Context,
	absPath string,
	row storage.ArchiveFile,
	now time.Time,
	persist bool,
	statErr error,
) (bool, storage.ArchiveFile, error) {
	if !errors.Is(statErr, os.ErrNotExist) {
		return false, row, fmt.Errorf("stat archive copy %q: %w", absPath, statErr)
	}
	if !persist {
		return false, row, nil
	}
	row.Status = storage.ArchiveStatusMissing
	row.VerifiedAt = sql.NullTime{Time: now, Valid: true}
	if err := s.db.UpdateArchiveFileVerification(ctx, row); err != nil {
		return false, row, fmt.Errorf("mark archive file %q missing: %w", row.RelPath, err)
	}
	return false, row, nil
}

func (s *Service) markNotRegular(
	ctx context.Context,
	row storage.ArchiveFile,
	now time.Time,
	persist bool,
) (bool, storage.ArchiveFile, error) {
	if !persist {
		return false, row, nil
	}
	row.Status = storage.ArchiveStatusChanged
	row.VerifiedAt = sql.NullTime{Time: now, Valid: true}
	if err := s.db.UpdateArchiveFileVerification(ctx, row); err != nil {
		return false, row, fmt.Errorf("mark archive file %q changed: %w", row.RelPath, err)
	}
	return false, row, nil
}

func (s *Service) persistRow(
	ctx context.Context,
	row storage.ArchiveFile,
	now time.Time,
	persist bool,
) (bool, storage.ArchiveFile, error) {
	if !persist {
		return true, row, nil
	}
	row.VerifiedAt = sql.NullTime{Time: now, Valid: true}
	if err := s.db.UpdateArchiveFileVerification(ctx, row); err != nil {
		return false, row, fmt.Errorf("verify archive file %q: %w", row.RelPath, err)
	}
	return true, row, nil
}

func (s *Service) confirmWithHash(
	ctx context.Context,
	row storage.ArchiveFile,
	info os.FileInfo,
	computed string,
	now time.Time,
	persist bool,
) (bool, storage.ArchiveFile, error) {
	row.Size = sql.NullInt64{Int64: info.Size(), Valid: true}
	row.Mtime = sql.NullTime{Time: info.ModTime().UTC(), Valid: true}
	row.Hash = sql.NullString{String: computed, Valid: true}
	row.Status = storage.ArchiveStatusPresent
	return s.persistRow(ctx, row, now, persist)
}

func (s *Service) recordDivergence(
	ctx context.Context,
	row storage.ArchiveFile,
	info os.FileInfo,
	computed string,
	now time.Time,
	persist bool,
) (bool, storage.ArchiveFile, error) {
	row.Status = storage.ArchiveStatusChanged
	row.PreviousHash = row.Hash
	row.ChangedAt = sql.NullTime{Time: now, Valid: true}
	row.Hash = sql.NullString{String: computed, Valid: true}
	row.Size = sql.NullInt64{Int64: info.Size(), Valid: true}
	row.Mtime = sql.NullTime{Time: info.ModTime().UTC(), Valid: true}
	row.VerifiedAt = sql.NullTime{Time: now, Valid: true}
	if !persist {
		return false, row, nil
	}
	if err := s.db.UpdateArchiveFileVerification(ctx, row); err != nil {
		return false, row, fmt.Errorf("mark archive file %q changed: %w", row.RelPath, err)
	}
	return false, row, nil
}

func fastPathMatches(
	row storage.ArchiveFile,
	info os.FileInfo,
	incomingSize int64,
	incomingHash string,
) bool {
	return row.Status == storage.ArchiveStatusPresent &&
		row.Hash.Valid && row.Hash.String == incomingHash &&
		row.Size.Valid && row.Mtime.Valid &&
		row.Size.Int64 == incomingSize && info.Size() == incomingSize &&
		row.Mtime.Time.UTC().Equal(info.ModTime().UTC())
}

func pathInside(path, root string) bool {
	cleanRoot := filepath.Clean(root)
	if rel, err := filepath.Rel(cleanRoot, filepath.Clean(path)); err == nil && relInside(rel) {
		return true
	}
	if resolvedRoot, err := filepath.EvalSymlinks(cleanRoot); err == nil {
		if rel, err := filepath.Rel(resolvedRoot, filepath.Clean(path)); err == nil && relInside(rel) {
			return true
		}
	}
	return false
}

// resolveExistingPrefix resolves symlinks in the longest existing ancestor of
// path, so journal paths recorded through a /tmp-style symlink compare equal
// to canonical archive roots even when the file itself no longer exists.
func resolveExistingPrefix(path string) string {
	clean := filepath.Clean(path)
	var suffix []string
	cur := clean
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for _, s := range slices.Backward(suffix) {
				resolved = filepath.Join(resolved, s)
			}
			return resolved
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

func relInside(rel string) bool {
	if rel == "" || rel == "." || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
