package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Archive inventory row states.
const (
	ArchiveStatusUnverified = "unverified"
	ArchiveStatusPresent    = "present"
	ArchiveStatusMissing    = "missing"
	ArchiveStatusChanged    = "changed"
	ArchiveStatusConflict   = "conflict"
)

// ErrArchiveNotFound is returned when an archive root or id is not tracked.
var ErrArchiveNotFound = errors.New("archive not found")

// ErrArchiveFileNotFound is returned when an archive has no row for a path.
var ErrArchiveFileNotFound = errors.New("archive file not found")

// CanonicalArchiveRoot resolves symlinks and normalizes an archive root so the
// same physical directory cannot be registered twice. For a path that does not
// exist yet, symlinks are resolved in the longest existing prefix; otherwise
// /link/archive and /real/archive would later register as two archives.
func CanonicalArchiveRoot(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve archive path %q: %w", path, err)
	}
	abs = filepath.Clean(abs)
	resolved, err := resolveExistingPrefix(abs)
	if err != nil {
		return "", fmt.Errorf("resolve archive symlinks %q: %w", path, err)
	}
	return resolved, nil
}

func resolveExistingPrefix(path string) (string, error) {
	clean := filepath.Clean(path)
	var suffix []string
	cur := clean
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for _, s := range slices.Backward(suffix) {
				resolved = filepath.Join(resolved, s)
			}
			return filepath.Clean(resolved), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("resolve symlinks %q: %w", cur, err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean, nil
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

// Archive is a registered archive root.
type Archive struct {
	ID       int64
	RootPath string
}

// ArchiveFile is one inventory row. Nullable columns are represented with
// sql.Null types because seeded rows have no size/mtime until verified.
type ArchiveFile struct {
	ID            int64
	ArchiveID     int64
	RelPath       string
	Size          sql.NullInt64
	Mtime         sql.NullTime
	Hash          sql.NullString
	PreviousHash  sql.NullString
	ChangedAt     sql.NullTime
	TakenAt       sql.NullTime
	TakenAtSource sql.NullString
	Reliable      bool
	GroupKey      sql.NullString
	OriginPath    sql.NullString
	PlacedAt      sql.NullTime
	Status        string
	VerifiedAt    sql.NullTime
}

// ArchiveSummary is one row of `archive list`.
type ArchiveSummary struct {
	RootPath   string
	Files      int64
	Bytes      int64
	Missing    int64
	Unverified int64
	Changed    int64
	Conflict   int64
}

// UpsertArchive inserts an archive by canonical root or returns the existing
// row. The ON CONFLICT no-op update keeps RETURNING working.
func (db *DB) UpsertArchive(ctx context.Context, rootPath string) (Archive, error) {
	const q = `
INSERT INTO archives (root_path)
VALUES (?)
ON CONFLICT(root_path) DO UPDATE SET root_path = excluded.root_path
RETURNING id, root_path`

	var a Archive
	if err := db.QueryRowContext(ctx, q, rootPath).Scan(&a.ID, &a.RootPath); err != nil {
		return Archive{}, fmt.Errorf("upsert archive %q: %w", rootPath, err)
	}
	return a, nil
}

func (db *DB) GetArchiveByRoot(ctx context.Context, rootPath string) (Archive, error) {
	var a Archive
	err := db.QueryRowContext(ctx, `
SELECT id, root_path FROM archives WHERE root_path = ?`, rootPath).
		Scan(&a.ID, &a.RootPath)
	if errors.Is(err, sql.ErrNoRows) {
		return Archive{}, fmt.Errorf("%w: root %q", ErrArchiveNotFound, rootPath)
	}
	if err != nil {
		return Archive{}, fmt.Errorf("get archive by root %q: %w", rootPath, err)
	}
	return a, nil
}

// ListArchiveSummaries returns every archive with inventory counts. Missing,
// changed, conflict and unverified rows still exist in the table, but Files
// and Bytes count rows whose media is not known to be absent.
func (db *DB) ListArchiveSummaries(ctx context.Context) ([]ArchiveSummary, error) {
	rows, err := db.QueryContext(ctx, `
SELECT a.root_path,
       COALESCE(SUM(CASE WHEN f.status != 'missing' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN f.status != 'missing' THEN COALESCE(f.size, 0) ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN f.status = 'missing' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN f.status = 'unverified' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN f.status = 'changed' THEN 1 ELSE 0 END), 0),
       COALESCE(SUM(CASE WHEN f.status = 'conflict' THEN 1 ELSE 0 END), 0)
FROM archives a
LEFT JOIN archive_files f ON f.archive_id = a.id
GROUP BY a.id, a.root_path
ORDER BY a.id`)
	if err != nil {
		return nil, fmt.Errorf("list archives: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []ArchiveSummary
	for rows.Next() {
		var s ArchiveSummary
		if err := rows.Scan(
			&s.RootPath, &s.Files, &s.Bytes,
			&s.Missing, &s.Unverified, &s.Changed, &s.Conflict,
		); err != nil {
			return nil, fmt.Errorf("scan archive summary: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate archive summaries: %w", err)
	}
	return out, nil
}

// UpsertArchiveFile inserts or updates one inventory row by (archive_id,
// rel_path). Existing provenance fields (origin_path, taken_at, group_key)
// are preserved when the incoming value is empty.
func (db *DB) UpsertArchiveFile(ctx context.Context, f ArchiveFile) (ArchiveFile, error) {
	return upsertArchiveFileTx(ctx, db, f)
}

type namedExecer interface {
	NamedExecContext(ctx context.Context, query string, arg any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func upsertArchiveFileTx(ctx context.Context, q namedExecer, f ArchiveFile) (ArchiveFile, error) {
	reliable := 0
	if f.Reliable {
		reliable = 1
	}
	_, err := q.NamedExecContext(ctx, `
INSERT INTO archive_files (
    archive_id, rel_path, size, mtime, hash, previous_hash, changed_at,
    taken_at, taken_at_source, reliable, group_key, origin_path, placed_at,
    status, verified_at
) VALUES (
    :archive_id, :rel_path, :size, :mtime, :hash, :previous_hash, :changed_at,
    :taken_at, :taken_at_source, :reliable, :group_key, :origin_path, :placed_at,
    :status, :verified_at
)
ON CONFLICT(archive_id, rel_path) DO UPDATE SET
    size = excluded.size,
    mtime = excluded.mtime,
    hash = excluded.hash,
    previous_hash = COALESCE(excluded.previous_hash, archive_files.previous_hash),
    changed_at = COALESCE(excluded.changed_at, archive_files.changed_at),
    taken_at = COALESCE(excluded.taken_at, archive_files.taken_at),
    taken_at_source = COALESCE(excluded.taken_at_source, archive_files.taken_at_source),
    reliable = excluded.reliable,
    group_key = COALESCE(excluded.group_key, archive_files.group_key),
    origin_path = COALESCE(excluded.origin_path, archive_files.origin_path),
    placed_at = COALESCE(excluded.placed_at, archive_files.placed_at),
    status = excluded.status,
    verified_at = excluded.verified_at`, map[string]any{
		"archive_id":      f.ArchiveID,
		"rel_path":        f.RelPath,
		colSize:           f.Size,
		colMtime:          nullableTimeArg(f.Mtime),
		colHash:           f.Hash,
		"previous_hash":   f.PreviousHash,
		"changed_at":      nullableTimeArg(f.ChangedAt),
		"taken_at":        nullableTimeArg(f.TakenAt),
		"taken_at_source": f.TakenAtSource,
		"reliable":        reliable,
		"group_key":       f.GroupKey,
		"origin_path":     f.OriginPath,
		"placed_at":       nullableTimeArg(f.PlacedAt),
		colStatus:         f.Status,
		colVerifiedAt:     nullableTimeArg(f.VerifiedAt),
	})
	if err != nil {
		return ArchiveFile{}, fmt.Errorf("upsert archive file %q: %w", f.RelPath, err)
	}
	return getArchiveFileByRel(ctx, q, f.ArchiveID, f.RelPath)
}

func nullableTimeArg(t sql.NullTime) any {
	if !t.Valid {
		return nil
	}
	return t.Time.UTC().Format(time.RFC3339Nano)
}

func getArchiveFileByRel(ctx context.Context, q namedExecer, archiveID int64, relPath string) (ArchiveFile, error) {
	row := q.QueryRowContext(ctx, `
SELECT id, archive_id, rel_path, size, mtime, hash, previous_hash, changed_at,
       taken_at, taken_at_source, reliable, group_key, origin_path, placed_at,
       status, verified_at
FROM archive_files
WHERE archive_id = ? AND rel_path = ?`, archiveID, relPath)
	f, err := scanArchiveFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ArchiveFile{}, fmt.Errorf("%w: archive %d path %q", ErrArchiveFileNotFound, archiveID, relPath)
	}
	if err != nil {
		return ArchiveFile{}, fmt.Errorf("get archive file %q: %w", relPath, err)
	}
	return f, nil
}

func (db *DB) GetArchiveFile(ctx context.Context, archiveID int64, relPath string) (ArchiveFile, error) {
	return getArchiveFileByRel(ctx, db, archiveID, relPath)
}

// ListArchiveFiles returns every inventory row for an archive.
func (db *DB) ListArchiveFiles(ctx context.Context, archiveID int64) ([]ArchiveFile, error) {
	rows, err := db.QueryContext(ctx, `
SELECT id, archive_id, rel_path, size, mtime, hash, previous_hash, changed_at,
       taken_at, taken_at_source, reliable, group_key, origin_path, placed_at,
       status, verified_at
FROM archive_files
WHERE archive_id = ?
ORDER BY rel_path, id`, archiveID)
	if err != nil {
		return nil, fmt.Errorf("list archive files for archive %d: %w", archiveID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []ArchiveFile
	for rows.Next() {
		f, err := scanArchiveFile(rows)
		if err != nil {
			return nil, fmt.Errorf("scan archive file: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate archive files: %w", err)
	}
	return out, nil
}

// ListArchiveCanonsByHash returns present/unverified candidates with hash.
// Present rows are filtered by incomingSize; unverified seeded rows have no
// known size and are always returned so the first use can verify them.
func (db *DB) ListArchiveCanonsByHash(
	ctx context.Context,
	archiveID int64,
	hash string,
	incomingSize int64,
) ([]ArchiveFile, error) {
	rows, err := db.QueryContext(ctx, `
SELECT id, archive_id, rel_path, size, mtime, hash, previous_hash, changed_at,
       taken_at, taken_at_source, reliable, group_key, origin_path, placed_at,
       status, verified_at
FROM archive_files
WHERE archive_id = ?
  AND hash = ?
  AND (
      status = ?
      OR (status = ? AND (size IS NULL OR size = ?))
  )
ORDER BY id DESC`, archiveID, hash, ArchiveStatusUnverified, ArchiveStatusPresent, incomingSize)
	if err != nil {
		return nil, fmt.Errorf("list archive canons for hash %q: %w", hash, err)
	}
	defer func() { _ = rows.Close() }()

	var out []ArchiveFile
	for rows.Next() {
		f, err := scanArchiveFile(rows)
		if err != nil {
			return nil, fmt.Errorf("scan archive canon: %w", err)
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate archive canons: %w", err)
	}
	return out, nil
}

// UpdateArchiveFileVerification updates only disk-derived fields and status;
// provenance fields such as origin_path are never touched.
func (db *DB) UpdateArchiveFileVerification(ctx context.Context, f ArchiveFile) error {
	_, err := db.NamedExecContext(ctx, `
UPDATE archive_files SET
    size = :size,
    mtime = :mtime,
    hash = :hash,
    previous_hash = :previous_hash,
    changed_at = :changed_at,
    status = :status,
    verified_at = :verified_at
WHERE id = :id`, map[string]any{
		"id":            f.ID,
		colSize:         f.Size,
		colMtime:        nullableTimeArg(f.Mtime),
		colHash:         f.Hash,
		"previous_hash": f.PreviousHash,
		"changed_at":    nullableTimeArg(f.ChangedAt),
		colStatus:       f.Status,
		colVerifiedAt:   nullableTimeArg(f.VerifiedAt),
	})
	if err != nil {
		return fmt.Errorf("update archive file %d: %w", f.ID, err)
	}
	return nil
}

// MarkArchiveFileConflict moves an inventory row to the conflict path and
// marks it conflict without losing provenance.
func (db *DB) MarkArchiveFileConflict(
	ctx context.Context,
	id int64,
	newRelPath string,
	verifiedAt time.Time,
) error {
	_, err := db.ExecContext(ctx, `
UPDATE archive_files
SET rel_path = ?, status = ?, verified_at = ?
WHERE id = ?`,
		newRelPath,
		ArchiveStatusConflict,
		verifiedAt.UTC().Format(time.RFC3339Nano),
		id,
	)
	if err != nil {
		return fmt.Errorf("mark archive file %d conflict: %w", id, err)
	}
	return nil
}

// SetArchiveFileStatus changes only status and verified_at (used for missing
// and other state transitions that must keep provenance intact).
func (db *DB) SetArchiveFileStatus(
	ctx context.Context,
	id int64,
	status string,
	verifiedAt time.Time,
) error {
	_, err := db.ExecContext(ctx, `
UPDATE archive_files SET status = ?, verified_at = ? WHERE id = ?`,
		status,
		verifiedAt.UTC().Format(time.RFC3339Nano),
		id,
	)
	if err != nil {
		return fmt.Errorf("set archive file %d status: %w", id, err)
	}
	return nil
}

// ListUnplannedPlacementPaths returns destination paths from journal copy/move
// entries that have no plan (plan deleted or plan_id NULL). Migration cannot
// derive their archive root; registration uses this list to warn about an
// unindexed archive instead of guessing.
func (db *DB) ListUnplannedPlacementPaths(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
SELECT dst_path FROM journal
WHERE plan_id IS NULL
  AND dst_path != ''
  AND op_type IN ('copy', 'move', 'move_dup')
ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list unplanned placements: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, fmt.Errorf("scan unplanned placement: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate unplanned placements: %w", err)
	}
	return out, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanArchiveFile(row rowScanner) (ArchiveFile, error) {
	var (
		f                                        ArchiveFile
		size                                     sql.NullInt64
		mtime, changedAt, takenAt, placedAt, ver sql.NullString
		hash, previousHash, takenAtSource        sql.NullString
		reliable                                 int
		groupKey, originPath                     sql.NullString
	)
	if err := row.Scan(
		&f.ID, &f.ArchiveID, &f.RelPath, &size, &mtime, &hash, &previousHash,
		&changedAt, &takenAt, &takenAtSource, &reliable, &groupKey, &originPath,
		&placedAt, &f.Status, &ver,
	); err != nil {
		return ArchiveFile{}, fmt.Errorf("scan archive file: %w", err)
	}
	f.Size = size
	f.Hash = hash
	f.PreviousHash = previousHash
	f.TakenAtSource = takenAtSource
	f.Reliable = reliable != 0
	f.GroupKey = groupKey
	f.OriginPath = originPath

	var err error
	if f.Mtime, err = parseNullableTime(mtime); err != nil {
		return ArchiveFile{}, err
	}
	if f.ChangedAt, err = parseNullableTime(changedAt); err != nil {
		return ArchiveFile{}, err
	}
	if f.TakenAt, err = parseNullableTime(takenAt); err != nil {
		return ArchiveFile{}, err
	}
	if f.PlacedAt, err = parseNullableTime(placedAt); err != nil {
		return ArchiveFile{}, err
	}
	if f.VerifiedAt, err = parseNullableTime(ver); err != nil {
		return ArchiveFile{}, err
	}
	return f, nil
}

func parseNullableTime(raw sql.NullString) (sql.NullTime, error) {
	if !raw.Valid || raw.String == "" {
		return sql.NullTime{}, nil
	}
	t, err := parsePlanTime(raw.String)
	if err != nil {
		return sql.NullTime{}, err
	}
	return sql.NullTime{Time: t, Valid: true}, nil
}
