package storage

import (
	"context"
	"fmt"
	"path/filepath"
)

// hashChunkSize bounds how many full_hash values are placed in a single
// SQL IN (...) clause when resolving candidates, mirroring the id-chunking
// pattern used by FileSizesByID.
const hashChunkSize = 300

// SkipDupCandidate is one file left untouched in a source because
// plan.Build recorded an op=skip_dup operation for it (a confirmed
// duplicate kept in place, or a file already present in an archive
// source) and apply has since processed that operation (status=skipped).
// Such an operation never touches the filesystem, so the file still sits
// at SrcPath exactly as scanned.
//
// CanonicalPaths describe the files this one is a duplicate of, resolved
// per Category:
//   - "skip_dup": destinations of the applied (op copy|move, status=done)
//     operations that placed a file sharing ExpectedHash, newest first.
//   - "already_in_archive": on-disk paths (root_path + rel_path) of files
//     sharing ExpectedHash inside one of the plan's archive sources, newest
//     first.
//
// Several paths are returned because an older copy may have been deleted
// while a later plan placed a fresh one. Callers must try them in order and
// verify each against the disk.
//
// CanonicalPaths is empty when that lookup found nothing — the plan that
// would place the canonical copy has not finished yet, or its archive
// source was removed from the database. Such rows are not yet real
// cleanup candidates and callers should treat them as "not applicable"
// rather than as a failed re-verification.
//
// ExpectedHash is files.full_hash as recorded at the most recent scan;
// callers MUST re-read both paths from disk before relying on them for
// deletion — this function only reports what the database currently
// believes.
type SkipDupCandidate struct {
	OperationID    int64
	FileID         int64
	SrcPath        string
	Category       string
	ExpectedHash   string
	CanonicalPaths []string
}

// ListSkipDupCandidates returns every already-applied (status=skipped)
// skip_dup operation together with the resolved locations of the canonical
// copies its file duplicates. Operations whose file cleanup already deleted
// are excluded by matching a later cleanup_delete journal row, so repeated
// cleanup runs report nothing until the source is rescanned.
func (db *DB) ListSkipDupCandidates(ctx context.Context) ([]SkipDupCandidate, error) {
	base, err := db.listSkipDupBaseRows(ctx)
	if err != nil {
		return nil, err
	}
	if len(base) == 0 {
		return nil, nil
	}

	hashSet := make(map[string]bool, len(base))
	for _, br := range base {
		if br.candidate.ExpectedHash != "" {
			hashSet[br.candidate.ExpectedHash] = true
		}
	}
	hashes := make([]string, 0, len(hashSet))
	for h := range hashSet {
		hashes = append(hashes, h)
	}

	transferCanonical, err := db.canonicalTransferPaths(ctx, hashes)
	if err != nil {
		return nil, err
	}
	filesByHash, err := db.filesWithHash(ctx, hashes)
	if err != nil {
		return nil, err
	}

	out := make([]SkipDupCandidate, 0, len(base))
	for _, br := range base {
		c := br.candidate
		switch c.Category {
		case "already_in_archive":
			archiveIDs, decErr := decodeIDList(br.archiveRaw)
			if decErr != nil {
				return nil, fmt.Errorf("operation %d archive_source_ids: %w", c.OperationID, decErr)
			}
			archiveSet := idSet(archiveIDs)
			for _, fh := range filesByHash[c.ExpectedHash] {
				if archiveSet[fh.sourceID] {
					c.CanonicalPaths = append(c.CanonicalPaths, fh.absPath)
				}
			}
		default:
			// "skip_dup" and any future skip-and-never-touch category.
			c.CanonicalPaths = transferCanonical[c.ExpectedHash]
		}
		out = append(out, c)
	}
	return out, nil
}

type skipDupBaseRow struct {
	candidate  SkipDupCandidate
	archiveRaw string
}

func (db *DB) listSkipDupBaseRows(ctx context.Context) ([]skipDupBaseRow, error) {
	// Only a deletion recorded after the operation itself may hide it;
	// otherwise a rescanned duplicate at the same path would never reappear.
	rows, err := db.QueryContext(ctx, `
SELECT o.id, o.file_id, o.src_path, o.category,
       COALESCE(f.full_hash, ''), COALESCE(p.archive_source_ids, '[]')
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
			&br.archiveRaw,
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

// Paths are ordered newest first so a fresh copy is preferred over an old
// destination that may no longer exist. Duplicate destinations are dropped.
func (db *DB) canonicalTransferPaths(ctx context.Context, hashes []string) (map[string][]string, error) {
	out := make(map[string][]string, len(hashes))
	seen := make(map[string]map[string]bool, len(hashes))
	err := forEachHashChunk(hashes, func(chunk []string) error {
		rows, err := db.queryIn(ctx, `
SELECT f.full_hash, o.dst_path
FROM operations o
JOIN files f ON f.id = o.file_id
WHERE o.op IN ('copy', 'move') AND o.status = 'done'
  AND f.full_hash IN (?)
ORDER BY o.id DESC`, chunk)
		if err != nil {
			return fmt.Errorf("canonical transfer paths: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var h, dst string
			if err := rows.Scan(&h, &dst); err != nil {
				return fmt.Errorf("scan canonical transfer path: %w", err)
			}
			if seen[h] == nil {
				seen[h] = make(map[string]bool)
			}
			if seen[h][dst] {
				continue
			}
			seen[h][dst] = true
			out[h] = append(out[h], dst)
		}
		return rows.Err()
	})
	return out, err
}

type hashedFile struct {
	sourceID int64
	absPath  string
}

// Results are in descending files.id order so the newest archive-source
// copy is tried first.
func (db *DB) filesWithHash(ctx context.Context, hashes []string) (map[string][]hashedFile, error) {
	out := make(map[string][]hashedFile)
	err := forEachHashChunk(hashes, func(chunk []string) error {
		rows, err := db.queryIn(ctx, `
SELECT f.full_hash, f.source_id, s.root_path, f.rel_path
FROM files f
JOIN sources s ON s.id = f.source_id
WHERE f.full_hash IN (?)
ORDER BY f.id DESC`, chunk)
		if err != nil {
			return fmt.Errorf("files with hash: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var (
				h, rootPath, relPath string
				sourceID             int64
			)
			if err := rows.Scan(&h, &sourceID, &rootPath, &relPath); err != nil {
				return fmt.Errorf("scan file with hash: %w", err)
			}
			out[h] = append(out[h], hashedFile{
				sourceID: sourceID,
				absPath:  filepath.Join(rootPath, relPath),
			})
		}
		return rows.Err()
	})
	return out, err
}

func forEachHashChunk(hashes []string, fn func([]string) error) error {
	if len(hashes) == 0 {
		return nil
	}
	for i := 0; i < len(hashes); i += hashChunkSize {
		end := min(i+hashChunkSize, len(hashes))
		if err := fn(hashes[i:end]); err != nil {
			return err
		}
	}
	return nil
}

func idSet(ids []int64) map[int64]bool {
	m := make(map[int64]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}
