package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// FileRecord is one row written into the files table during a scan.
// PartialHash / FullHash are lowercase hex SHA-256 digests (TEXT in SQLite).
// FullHash may be empty when the file is not a duplicate candidate.
type FileRecord struct {
	ID            int64 // set when reading existing rows; ignored on upsert
	SourceID      int64
	RelPath       string
	Size          int64
	Mtime         time.Time
	Kind          string
	TakenAt       time.Time
	TakenAtSource string
	Reliable      bool
	PartialHash   string // empty → NULL in DB
	FullHash      string // empty → NULL in DB
	GroupID       int64  // 0 when files.group_id is NULL
}

// UpsertFiles writes records in a single transaction, replacing any
// existing row with the same (source_id, rel_path). missing is always
// cleared to 0 so a re-discovered file is no longer marked absent.
//
// full_hash is preserved across re-scans when size and partial_hash are
// unchanged; otherwise it is cleared so lazy full-hash can recompute.
func (db *DB) UpsertFiles(ctx context.Context, records []FileRecord) error {
	if len(records) == 0 {
		return nil
	}

	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin files upsert: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareNamedContext(ctx, `
INSERT INTO files (
    source_id, rel_path, size, mtime, kind,
    taken_at, taken_at_source, reliable, partial_hash, full_hash, missing
) VALUES (
    :source_id, :rel_path, :size, :mtime, :kind,
    :taken_at, :taken_at_source, :reliable, :partial_hash, :full_hash, 0
)
ON CONFLICT(source_id, rel_path) DO UPDATE SET
    size = excluded.size,
    mtime = excluded.mtime,
    kind = excluded.kind,
    taken_at = excluded.taken_at,
    taken_at_source = excluded.taken_at_source,
    reliable = excluded.reliable,
    partial_hash = excluded.partial_hash,
    full_hash = CASE
        WHEN files.size = excluded.size
             AND files.partial_hash IS NOT DISTINCT FROM excluded.partial_hash
        THEN files.full_hash
        ELSE NULL
    END,
    missing = 0`)
	if err != nil {
		return fmt.Errorf("prepare files upsert: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for _, r := range records {
		reliable := 0
		if r.Reliable {
			reliable = 1
		}
		// Store mtime and taken_at as UTC RFC3339Nano for stable cross-source
		// comparison. taken_at is a naive wall-clock value: the trailing "Z"
		// only provides a uniform container for sorting, not a claim that the
		// recorded instant is UTC.
		_, err := stmt.ExecContext(ctx, map[string]any{
			"source_id":       r.SourceID,
			"rel_path":        r.RelPath,
			"size":            r.Size,
			"mtime":           r.Mtime.UTC().Format(time.RFC3339Nano),
			"kind":            r.Kind,
			"taken_at":        r.TakenAt.UTC().Format(time.RFC3339Nano),
			"taken_at_source": r.TakenAtSource,
			"reliable":        reliable,
			"partial_hash":    nullIfEmpty(r.PartialHash),
			"full_hash":       nullIfEmpty(r.FullHash),
		})
		if err != nil {
			return fmt.Errorf("upsert file %q: %w", r.RelPath, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit files upsert: %w", err)
	}
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// ListFilesBySource returns non-missing files for sourceID.
func (db *DB) ListFilesBySource(ctx context.Context, sourceID int64) ([]FileRecord, error) {
	rows, err := db.QueryContext(ctx, `
SELECT id, source_id, rel_path, size, mtime, kind, taken_at, taken_at_source,
       reliable, partial_hash, full_hash, group_id
FROM files
WHERE source_id = ? AND missing = 0
ORDER BY rel_path`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("list files for source %d: %w", sourceID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []FileRecord
	for rows.Next() {
		var (
			r                     FileRecord
			mtime, takenAt        string
			reliable              int
			partialHash, fullHash sql.NullString
			groupID               sql.NullInt64
		)
		if err := rows.Scan(
			&r.ID, &r.SourceID, &r.RelPath, &r.Size, &mtime, &r.Kind,
			&takenAt, &r.TakenAtSource, &reliable, &partialHash, &fullHash, &groupID,
		); err != nil {
			return nil, fmt.Errorf("scan file row: %w", err)
		}
		r.Mtime, err = time.Parse(time.RFC3339Nano, mtime)
		if err != nil {
			return nil, fmt.Errorf("parse mtime %q: %w", mtime, err)
		}
		r.TakenAt, err = time.Parse(time.RFC3339Nano, takenAt)
		if err != nil {
			return nil, fmt.Errorf("parse taken_at %q: %w", takenAt, err)
		}
		r.Reliable = reliable != 0
		r.PartialHash = partialHash.String
		r.FullHash = fullHash.String
		if groupID.Valid {
			r.GroupID = groupID.Int64
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

// GetFile includes missing rows.
func (db *DB) GetFile(ctx context.Context, id int64) (FileRecord, error) {
	var (
		r                     FileRecord
		mtime, takenAt        string
		reliable              int
		partialHash, fullHash sql.NullString
		groupID               sql.NullInt64
	)
	err := db.QueryRowContext(ctx, `
SELECT id, source_id, rel_path, size, mtime, kind, taken_at, taken_at_source,
       reliable, partial_hash, full_hash, group_id
FROM files WHERE id = ?`, id).Scan(
		&r.ID, &r.SourceID, &r.RelPath, &r.Size, &mtime, &r.Kind,
		&takenAt, &r.TakenAtSource, &reliable, &partialHash, &fullHash, &groupID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return FileRecord{}, fmt.Errorf("file %d: %w", id, err)
	}
	if err != nil {
		return FileRecord{}, fmt.Errorf("get file %d: %w", id, err)
	}
	r.Mtime, err = time.Parse(time.RFC3339Nano, mtime)
	if err != nil {
		return FileRecord{}, fmt.Errorf("parse mtime %q: %w", mtime, err)
	}
	r.TakenAt, err = time.Parse(time.RFC3339Nano, takenAt)
	if err != nil {
		return FileRecord{}, fmt.Errorf("parse taken_at %q: %w", takenAt, err)
	}
	r.Reliable = reliable != 0
	r.PartialHash = partialHash.String
	r.FullHash = fullHash.String
	if groupID.Valid {
		r.GroupID = groupID.Int64
	}
	return r, nil
}

// HashCandidate is a file that shares (size, partial_hash) with at least
// one other non-missing file and still needs a full SHA-256.
type HashCandidate struct {
	FileID      int64
	AbsPath     string
	Size        int64
	PartialHash string
}

// ListFullHashCandidates returns files that collide on (size, partial_hash)
// across the whole database (cross-source) and do not yet have full_hash.
func (db *DB) ListFullHashCandidates(ctx context.Context) ([]HashCandidate, error) {
	rows, err := db.QueryContext(ctx, `
SELECT f.id, s.root_path, f.rel_path, f.size, f.partial_hash
FROM files f
JOIN sources s ON s.id = f.source_id
WHERE f.missing = 0
  AND f.partial_hash IS NOT NULL
  AND f.partial_hash != ''
  AND (f.full_hash IS NULL OR f.full_hash = '')
  AND (f.size, f.partial_hash) IN (
      SELECT size, partial_hash
      FROM files
      WHERE missing = 0
        AND partial_hash IS NOT NULL
        AND partial_hash != ''
      GROUP BY size, partial_hash
      HAVING COUNT(*) >= 2
  )
ORDER BY f.id`)
	if err != nil {
		return nil, fmt.Errorf("list full-hash candidates: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []HashCandidate
	for rows.Next() {
		var (
			c                 HashCandidate
			rootPath, relPath string
		)
		err = rows.Scan(&c.FileID, &rootPath, &relPath, &c.Size, &c.PartialHash)
		if err != nil {
			return nil, fmt.Errorf("scan hash candidate: %w", err)
		}
		c.AbsPath = filepath.Join(rootPath, relPath)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

func (db *DB) SetFullHashes(ctx context.Context, updates map[int64]string) error {
	if len(updates) == 0 {
		return nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin set full hashes: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `UPDATE files SET full_hash = ? WHERE id = ?`)
	if err != nil {
		return fmt.Errorf("prepare set full hash: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for id, h := range updates {
		if _, err := stmt.ExecContext(ctx, h, id); err != nil {
			return fmt.Errorf("set full_hash for file %d: %w", id, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit set full hashes: %w", err)
	}
	return nil
}

// FileIndexEntry is the minimal row used for incremental scan decisions
// (path + size + mtime) and for filling report stats when a file is skipped.
type FileIndexEntry struct {
	RelPath       string
	Size          int64
	Mtime         time.Time
	Kind          string
	TakenAtSource string
	Reliable      bool
	Missing       bool
}

// LoadFileIndex returns every file row for a source keyed by rel_path,
// including rows already marked missing (needed to clear missing when a
// file reappears unchanged).
func (db *DB) LoadFileIndex(ctx context.Context, sourceID int64) (map[string]FileIndexEntry, error) {
	rows, err := db.QueryContext(ctx, `
SELECT rel_path, size, mtime, kind, COALESCE(taken_at_source, ''), reliable, missing
FROM files
WHERE source_id = ?`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("load file index for source %d: %w", sourceID, err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]FileIndexEntry)
	for rows.Next() {
		var (
			e        FileIndexEntry
			mtime    string
			reliable int
			missing  int
		)
		if err := rows.Scan(
			&e.RelPath, &e.Size, &mtime, &e.Kind, &e.TakenAtSource, &reliable, &missing,
		); err != nil {
			return nil, fmt.Errorf("scan file index row: %w", err)
		}
		e.Mtime, err = time.Parse(time.RFC3339Nano, mtime)
		if err != nil {
			return nil, fmt.Errorf("parse mtime %q: %w", mtime, err)
		}
		e.Reliable = reliable != 0
		e.Missing = missing != 0
		out[e.RelPath] = e
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

// ClearFilesMissing sets missing=0 for the given rel_paths of a source.
// Used when an unchanged file is rediscovered after being marked absent.
func (db *DB) ClearFilesMissing(ctx context.Context, sourceID int64, relPaths []string) error {
	if len(relPaths) == 0 {
		return nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin clear missing: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
UPDATE files SET missing = 0 WHERE source_id = ? AND rel_path = ?`)
	if err != nil {
		return fmt.Errorf("prepare clear missing: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for _, rel := range relPaths {
		if _, err := stmt.ExecContext(ctx, sourceID, rel); err != nil {
			return fmt.Errorf("clear missing for %q: %w", rel, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit clear missing: %w", err)
	}
	return nil
}

// MarkFilesMissing sets missing=1 for the given rel_paths of a source.
// Returns how many rows were updated (including rows already missing).
func (db *DB) MarkFilesMissing(ctx context.Context, sourceID int64, relPaths []string) (int, error) {
	if len(relPaths) == 0 {
		return 0, nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin mark missing: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
UPDATE files SET missing = 1 WHERE source_id = ? AND rel_path = ?`)
	if err != nil {
		return 0, fmt.Errorf("prepare mark missing: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	marked := 0
	for _, rel := range relPaths {
		res, err := stmt.ExecContext(ctx, sourceID, rel)
		if err != nil {
			return 0, fmt.Errorf("mark missing for %q: %w", rel, err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("rows affected for %q: %w", rel, err)
		}
		marked += int(n)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit mark missing: %w", err)
	}
	return marked, nil
}

func (db *DB) FileSizesByID(ctx context.Context, ids []int64) (map[int64]int64, error) {
	out := make(map[int64]int64, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	seen := make(map[int64]bool, len(ids))
	uniq := make([]int64, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		uniq = append(uniq, id)
	}

	const chunk = 500 // keeps IN (...) well under SQLite's parameter cap.
	for i := 0; i < len(uniq); i += chunk {
		end := min(i+chunk, len(uniq))
		part := uniq[i:end]
		rows, err := db.queryIn(ctx, `SELECT id, size FROM files WHERE id IN (?)`, part)
		if err != nil {
			return nil, fmt.Errorf("file sizes: %w", err)
		}
		for rows.Next() {
			var id, size int64
			if err := rows.Scan(&id, &size); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("scan file size: %w", err)
			}
			out[id] = size
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return nil, fmt.Errorf("iterate rows: %w", err)
		}
	}
	return out, nil
}

// DuplicateStats summarizes confirmed duplicate groups (identical full_hash,
// count ≥ 2) across the whole database.
func (db *DB) DuplicateStats(ctx context.Context) (files, groups int, bytes int64, err error) {
	rows, err := db.QueryContext(ctx, `
SELECT COUNT(*), SUM(cnt), SUM(total_bytes)
FROM (
    SELECT full_hash, COUNT(*) AS cnt, SUM(size) AS total_bytes
    FROM files
    WHERE missing = 0
      AND full_hash IS NOT NULL
      AND full_hash != ''
    GROUP BY full_hash
    HAVING COUNT(*) >= 2
)`)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("duplicate stats: %w", err)
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, 0, 0, fmt.Errorf("iterate rows: %w", err)
		}
		return 0, 0, 0, nil
	}

	var (
		g sql.NullInt64
		f sql.NullInt64
		b sql.NullInt64
	)
	if err := rows.Scan(&g, &f, &b); err != nil {
		return 0, 0, 0, fmt.Errorf("scan duplicate stats: %w", err)
	}
	return int(f.Int64), int(g.Int64), b.Int64, nil
}
