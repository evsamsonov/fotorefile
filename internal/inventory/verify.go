package inventory

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

// Verify issue kinds, ordered from most to least risky in reports.
const (
	IssueChanged  = "changed"
	IssueMissing  = "missing"
	IssueConflict = "conflict"
	IssueAdded    = "added"
	IssueUpdated  = "updated"
)

// VerifyIssue is one discrepancy found or repaired by archive verify.
type VerifyIssue struct {
	Kind   string
	Path   string
	Reason string
}

// VerifyReport is the structured result of archive verify.
type VerifyReport struct {
	Archive   storage.Archive
	Inventory int
	Confirmed int
	Added     int
	Updated   int
	Missing   int
	Changed   int
	Conflicts int
	Hashes    int
	Duration  time.Duration
	Issues    []VerifyIssue
}

// Verify reconciles the archive inventory with the files on disk. It never
// deletes, renames or overwrites archive files.
func (s *Service) Verify(ctx context.Context, path string) (VerifyReport, error) {
	start := time.Now()
	archive, rows, err := s.openArchiveRows(ctx, path)
	if err != nil {
		return VerifyReport{}, err
	}
	diskOrder, diskInfo, err := walkArchive(archive.RootPath)
	if err != nil {
		return VerifyReport{}, err
	}

	report := VerifyReport{Archive: archive}
	for _, rel := range diskOrder {
		row, exists := rows[rel]
		updated, err := s.verifyDiskFile(ctx, archive, row, exists, rel, diskInfo[rel], &report)
		if err != nil {
			return VerifyReport{}, err
		}
		rows[rel] = updated
	}
	if err := s.markMissingFiles(ctx, rows, diskInfo, &report); err != nil {
		return VerifyReport{}, err
	}

	report.Conflicts = appendCaseConflicts(&report, diskOrder)
	report.Inventory = len(rows)
	for _, row := range rows {
		if row.Status == storage.ArchiveStatusPresent {
			report.Confirmed++
		}
	}
	sortIssuesByRisk(report.Issues)
	report.Duration = time.Since(start)
	return report, nil
}

func (s *Service) openArchiveRows(
	ctx context.Context,
	path string,
) (storage.Archive, map[string]storage.ArchiveFile, error) {
	canonical, err := storage.CanonicalArchiveRoot(path)
	if err != nil {
		return storage.Archive{}, nil, fmt.Errorf("canonical archive root: %w", err)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return storage.Archive{}, nil, fmt.Errorf(
			"stat archive root %q: %w; pass an existing archive directory",
			canonical,
			err,
		)
	}
	if !info.IsDir() {
		return storage.Archive{}, nil, fmt.Errorf(
			"archive root %q is not a directory; pass an existing archive directory",
			canonical,
		)
	}
	archive, err := s.db.UpsertArchive(ctx, canonical)
	if err != nil {
		return storage.Archive{}, nil, fmt.Errorf("register archive: %w", err)
	}
	existing, err := s.db.ListArchiveFiles(ctx, archive.ID)
	if err != nil {
		return storage.Archive{}, nil, fmt.Errorf("list archive files: %w", err)
	}
	rows := make(map[string]storage.ArchiveFile, len(existing))
	for _, row := range existing {
		rows[row.RelPath] = row
	}
	return archive, rows, nil
}

func (s *Service) verifyDiskFile(
	ctx context.Context,
	archive storage.Archive,
	row storage.ArchiveFile,
	exists bool,
	rel string,
	info os.FileInfo,
	report *VerifyReport,
) (storage.ArchiveFile, error) {
	now := time.Now().UTC()
	if !exists {
		return s.addDiscoveredFile(ctx, archive, rel, info, now, report)
	}
	if row.Status == storage.ArchiveStatusConflict {
		if err := s.db.SetArchiveFileStatus(ctx, row.ID, row.Status, now); err != nil {
			return row, fmt.Errorf("refresh conflict row %q: %w", rel, err)
		}
		return row, nil
	}
	if metadataMatches(row, info) {
		return row, nil
	}
	absPath := filepath.Join(archive.RootPath, filepath.FromSlash(rel))
	sum, err := hash.FullHash(absPath)
	if err != nil {
		return row, fmt.Errorf("hash %q: %w", absPath, err)
	}
	report.Hashes++
	oldHash := row.Hash
	if oldHash.Valid && oldHash.String != "" && oldHash.String != sum {
		return s.recordVerifyChanged(ctx, archive, row, rel, absPath, sum, info, now, report)
	}
	sameHash := oldHash.Valid && oldHash.String == sum
	return s.recordVerifiedHash(ctx, row, rel, sum, info, now, report, sameHash)
}

func (s *Service) addDiscoveredFile(
	ctx context.Context,
	archive storage.Archive,
	rel string,
	info os.FileInfo,
	now time.Time,
	report *VerifyReport,
) (storage.ArchiveFile, error) {
	absPath := filepath.Join(archive.RootPath, filepath.FromSlash(rel))
	sum, err := hash.FullHash(absPath)
	if err != nil {
		return storage.ArchiveFile{}, fmt.Errorf("hash %q: %w", absPath, err)
	}
	row := storage.ArchiveFile{
		ArchiveID:  archive.ID,
		RelPath:    rel,
		Size:       sql.NullInt64{Int64: info.Size(), Valid: true},
		Mtime:      sql.NullTime{Time: info.ModTime().UTC(), Valid: true},
		Hash:       sql.NullString{String: sum, Valid: true},
		Status:     storage.ArchiveStatusPresent,
		PlacedAt:   sql.NullTime{Time: now, Valid: true},
		VerifiedAt: sql.NullTime{Time: now, Valid: true},
	}
	saved, err := s.db.UpsertArchiveFile(ctx, row)
	if err != nil {
		return storage.ArchiveFile{}, fmt.Errorf("add archive file %q: %w", rel, err)
	}
	report.Added++
	report.Hashes++
	report.Issues = append(report.Issues, VerifyIssue{
		Kind:   IssueAdded,
		Path:   rel,
		Reason: "not in inventory; added",
	})
	return saved, nil
}

func (s *Service) recordVerifyChanged(
	ctx context.Context,
	archive storage.Archive,
	row storage.ArchiveFile,
	rel string,
	absPath string,
	sum string,
	info os.FileInfo,
	now time.Time,
	report *VerifyReport,
) (storage.ArchiveFile, error) {
	row.PreviousHash = row.Hash
	row.ChangedAt = sql.NullTime{Time: now, Valid: true}
	row.Hash = sql.NullString{String: sum, Valid: true}
	row.Size = sql.NullInt64{Int64: info.Size(), Valid: true}
	row.Mtime = sql.NullTime{Time: info.ModTime().UTC(), Valid: true}
	row.Status = storage.ArchiveStatusChanged
	row.VerifiedAt = sql.NullTime{Time: now, Valid: true}
	if err := s.db.UpdateArchiveFileVerification(ctx, row); err != nil {
		return row, fmt.Errorf("update changed archive file %q: %w", rel, err)
	}
	if err := s.db.InsertJournal(ctx, storage.JournalEntry{
		OpType:  "verify",
		SrcPath: absPath,
		DstPath: archive.RootPath,
		Hash:    sum,
		PlanID:  0,
	}); err != nil {
		return row, fmt.Errorf("journal verify divergence %q: %w", rel, err)
	}
	report.Changed++
	report.Issues = append(report.Issues, VerifyIssue{
		Kind:   IssueChanged,
		Path:   rel,
		Reason: "content hash differs from recorded hash",
	})
	return row, nil
}

func (s *Service) recordVerifiedHash(
	ctx context.Context,
	row storage.ArchiveFile,
	rel string,
	sum string,
	info os.FileInfo,
	now time.Time,
	report *VerifyReport,
	sameHash bool,
) (storage.ArchiveFile, error) {
	mtime := info.ModTime().UTC()
	if sameHash && row.Status == storage.ArchiveStatusChanged {
		if !row.Size.Valid || row.Size.Int64 != info.Size() ||
			!row.Mtime.Valid || !row.Mtime.Time.UTC().Equal(mtime) {
			row.Size = sql.NullInt64{Int64: info.Size(), Valid: true}
			row.Mtime = sql.NullTime{Time: mtime, Valid: true}
			row.VerifiedAt = sql.NullTime{Time: now, Valid: true}
			if err := s.db.UpdateArchiveFileVerification(ctx, row); err != nil {
				return row, fmt.Errorf("refresh changed archive file %q: %w", rel, err)
			}
		}
		return row, nil
	}
	row.Hash = sql.NullString{String: sum, Valid: true}
	row.Size = sql.NullInt64{Int64: info.Size(), Valid: true}
	row.Mtime = sql.NullTime{Time: mtime, Valid: true}
	row.Status = storage.ArchiveStatusPresent
	row.VerifiedAt = sql.NullTime{Time: now, Valid: true}
	if err := s.db.UpdateArchiveFileVerification(ctx, row); err != nil {
		return row, fmt.Errorf("update archive file %q: %w", rel, err)
	}
	reason := "hashed and added to confirmed inventory"
	if sameHash {
		reason = "confirmed on disk"
	}
	report.Updated++
	report.Issues = append(report.Issues, VerifyIssue{
		Kind:   IssueUpdated,
		Path:   rel,
		Reason: reason,
	})
	return row, nil
}

func (s *Service) markMissingFiles(
	ctx context.Context,
	rows map[string]storage.ArchiveFile,
	diskInfo map[string]os.FileInfo,
	report *VerifyReport,
) error {
	for _, rel := range slices.Sorted(maps.Keys(rows)) {
		if _, seen := diskInfo[rel]; seen {
			continue
		}
		row := rows[rel]
		if row.Status == storage.ArchiveStatusMissing {
			continue
		}
		now := time.Now().UTC()
		if err := s.db.SetArchiveFileStatus(ctx, row.ID, storage.ArchiveStatusMissing, now); err != nil {
			return fmt.Errorf("mark missing archive file %q: %w", rel, err)
		}
		row.Status = storage.ArchiveStatusMissing
		row.VerifiedAt = sql.NullTime{Time: now, Valid: true}
		rows[rel] = row
		report.Missing++
		report.Issues = append(report.Issues, VerifyIssue{
			Kind:   IssueMissing,
			Path:   rel,
			Reason: "file is missing from archive",
		})
	}
	return nil
}

func metadataMatches(row storage.ArchiveFile, info os.FileInfo) bool {
	return (row.Status == storage.ArchiveStatusPresent ||
		row.Status == storage.ArchiveStatusChanged) &&
		row.Hash.Valid && row.Hash.String != "" &&
		row.Size.Valid && row.Mtime.Valid &&
		info.Size() == row.Size.Int64 &&
		info.ModTime().UTC().Equal(row.Mtime.Time.UTC())
}

func walkArchive(root string) ([]string, map[string]os.FileInfo, error) {
	var order []string
	infos := make(map[string]os.FileInfo)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if name == ".fotorefile-write-probe" || strings.HasPrefix(name, ".fotorefile-tmp-") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("stat %q: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("relative path for %q: %w", path, err)
		}
		rel = filepath.ToSlash(rel)
		order = append(order, rel)
		infos[rel] = info
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("walk archive %q: %w", root, err)
	}
	sort.Strings(order)
	return order, infos, nil
}

func appendCaseConflicts(report *VerifyReport, order []string) int {
	firstByLower := make(map[string]string, len(order))
	conflicts := 0
	for _, rel := range order {
		key := strings.ToLower(rel)
		first, seen := firstByLower[key]
		if !seen {
			firstByLower[key] = rel
			continue
		}
		report.Issues = append(report.Issues, VerifyIssue{
			Kind:   IssueConflict,
			Path:   rel,
			Reason: fmt.Sprintf("path differs only by case from %s", first),
		})
		conflicts++
	}
	return conflicts
}

func sortIssuesByRisk(issues []VerifyIssue) {
	rank := map[string]int{
		IssueChanged:  0,
		IssueMissing:  1,
		IssueConflict: 2,
		IssueAdded:    3,
		IssueUpdated:  4,
	}
	sort.SliceStable(issues, func(i, j int) bool {
		ri, rj := rank[issues[i].Kind], rank[issues[j].Kind]
		if ri != rj {
			return ri < rj
		}
		return issues[i].Path < issues[j].Path
	})
}
