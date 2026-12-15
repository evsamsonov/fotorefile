package storage

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
)

// SkipDupCandidate is one file left untouched in a source because
// plan.Build recorded an op=skip_dup operation for it and apply has since
// processed that operation (status=skipped).
//
// Canonical copies come from the archive inventory of the plan's target
// archive. Every row matching ExpectedHash is returned, including missing,
// changed and conflict rows so cleanup can report why the copy is not
// confirmed.
type SkipDupCandidate struct {
	OperationID   int64
	FileID        int64
	SrcPath       string
	Category      string
	ExpectedHash  string
	ArchiveCopies []ArchiveCopy
}

// ArchiveCopy is an inventory row that may be the canonical archive copy.
type ArchiveCopy struct {
	ArchiveID int64
	RootPath  string
	RelPath   string
	Status    string
	AbsPath   string
}

// ListSkipDupCandidates returns every already-applied (status=skipped)
// skip_dup operation together with the archive inventory copies matching its
// hash. Operations whose file cleanup already deleted are excluded by matching
// a later cleanup_delete journal row.
func (db *DB) ListSkipDupCandidates(ctx context.Context) ([]SkipDupCandidate, error) {
	base, err := db.listSkipDupBaseRows(ctx)
	if err != nil {
		return nil, err
	}
	if len(base) == 0 {
		return nil, nil
	}

	out := make([]SkipDupCandidate, 0, len(base))
	for _, br := range base {
		c := br.candidate
		root, rootErr := CanonicalArchiveRoot(br.targetRoot)
		if rootErr != nil {
			return nil, fmt.Errorf("operation %d target root: %w", c.OperationID, rootErr)
		}
		archive, archiveErr := db.GetArchiveByRoot(ctx, root)
		if archiveErr != nil {
			if errors.Is(archiveErr, ErrArchiveNotFound) {
				out = append(out, c)
				continue
			}
			return nil, fmt.Errorf("operation %d archive %q: %w", c.OperationID, root, archiveErr)
		}
		rows, listErr := db.QueryContext(ctx, `
SELECT rel_path, status
FROM archive_files
WHERE archive_id = ? AND hash = ?
ORDER BY id DESC`, archive.ID, c.ExpectedHash)
		if listErr != nil {
			return nil, fmt.Errorf("operation %d archive copies: %w", c.OperationID, listErr)
		}
		for rows.Next() {
			var relPath, status string
			if err := rows.Scan(&relPath, &status); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("operation %d archive copy: %w", c.OperationID, err)
			}
			c.ArchiveCopies = append(c.ArchiveCopies, ArchiveCopy{
				ArchiveID: archive.ID,
				RootPath:  archive.RootPath,
				RelPath:   relPath,
				Status:    status,
				// Keep the plan's lexical target root so cleanup paths match
				// the rest of the plan even when the root goes through a symlink.
				AbsPath: filepath.Join(br.targetRoot, filepath.FromSlash(relPath)),
			})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("operation %d archive copies: %w", c.OperationID, err)
		}
		_ = rows.Close()
		out = append(out, c)
	}
	return out, nil
}

type skipDupBaseRow struct {
	candidate  SkipDupCandidate
	targetRoot string
}

func (db *DB) listSkipDupBaseRows(ctx context.Context) ([]skipDupBaseRow, error) {
	// Only a deletion recorded after the operation itself may hide it;
	// otherwise a rescanned duplicate at the same path would never reappear.
	rows, err := db.QueryContext(ctx, `
SELECT o.id, o.file_id, o.src_path, o.category,
       COALESCE(f.full_hash, ''), p.target_root
FROM operations o
JOIN files f ON f.id = o.file_id
JOIN plans p ON p.id = o.plan_id
WHERE o.op = 'skip_dup' AND o.status = 'skipped'
  AND NOT EXISTS (
      SELECT 1
      FROM journal j
      WHERE j.op_type = ?
        AND j.src_path = o.src_path
        AND j.hash = f.full_hash
        AND j.executed_at >= o.created_at
  )
ORDER BY o.id`, JournalOpCleanupDelete)
	if err != nil {
		return nil, fmt.Errorf("list skip_dup operations: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []skipDupBaseRow
	for rows.Next() {
		var br skipDupBaseRow
		if err := rows.Scan(
			&br.candidate.OperationID, &br.candidate.FileID,
			&br.candidate.SrcPath, &br.candidate.Category, &br.candidate.ExpectedHash,
			&br.targetRoot,
		); err != nil {
			return nil, fmt.Errorf("scan skip_dup operation: %w", err)
		}
		out = append(out, br)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}
