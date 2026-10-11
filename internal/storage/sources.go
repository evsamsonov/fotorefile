package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrSourceNotFound is returned when no source matches the given id or root path.
var ErrSourceNotFound = errors.New("source not found")

// ErrSourceUsedByPlan is returned when DeleteSource refuses because a plan
// still lists the source. PlanIDs are the plans to remove first.
type ErrSourceUsedByPlan struct {
	SourceID int64
	PlanIDs  []int64
}

func (e *ErrSourceUsedByPlan) Error() string {
	return fmt.Sprintf(
		"source %d is used by plan %s; remove the plan before deleting the source",
		e.SourceID, formatPlanIDs(e.PlanIDs),
	)
}

type Source struct {
	ID         int64
	RootPath   string
	LastScanAt sql.NullTime
}

// SourceSummary is a Source plus the number of non-missing file rows.
// FileCount excludes rows with missing=1 so the list reflects media still
// present at the last scan (same filter as ListFilesBySource).
type SourceSummary struct {
	Source
	FileCount int
}

// UpsertSource inserts a source or returns the existing row on UNIQUE(root_path).
// last_scan_at is left unchanged; call MarkSourceScanned after a successful scan.
//
// The ON CONFLICT branch is a no-op UPDATE so RETURNING still yields the
// existing row (DO NOTHING does not).
func (db *DB) UpsertSource(ctx context.Context, rootPath string) (Source, error) {
	const q = `
INSERT INTO sources (root_path)
VALUES (?)
ON CONFLICT(root_path) DO UPDATE SET
    root_path = excluded.root_path
RETURNING id, root_path, last_scan_at`

	var src Source
	err := db.QueryRowContext(ctx, q, rootPath).Scan(
		&src.ID, &src.RootPath, &src.LastScanAt,
	)
	if err != nil {
		return Source{}, fmt.Errorf("upsert source %q: %w", rootPath, err)
	}
	return src, nil
}

func (db *DB) MarkSourceScanned(ctx context.Context, sourceID int64, at time.Time) error {
	_, err := db.ExecContext(ctx,
		`UPDATE sources SET last_scan_at = ? WHERE id = ?`,
		at.UTC().Format(time.RFC3339Nano), sourceID,
	)
	if err != nil {
		return fmt.Errorf("mark source %d scanned: %w", sourceID, err)
	}
	return nil
}

func (db *DB) ListSources(ctx context.Context) ([]SourceSummary, error) {
	rows, err := db.QueryContext(ctx, `
SELECT s.id, s.root_path, s.last_scan_at,
       (SELECT COUNT(*) FROM files f WHERE f.source_id = s.id AND f.missing = 0)
FROM sources s
ORDER BY s.id`)
	if err != nil {
		return nil, fmt.Errorf("list sources: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []SourceSummary
	for rows.Next() {
		var s SourceSummary
		if err := rows.Scan(&s.ID, &s.RootPath, &s.LastScanAt, &s.FileCount); err != nil {
			return nil, fmt.Errorf("scan source row: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

func (db *DB) GetSource(ctx context.Context, id int64) (Source, error) {
	var src Source
	err := db.QueryRowContext(ctx, `
SELECT id, root_path, last_scan_at FROM sources WHERE id = ?`, id).
		Scan(&src.ID, &src.RootPath, &src.LastScanAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Source{}, fmt.Errorf("%w: id %d", ErrSourceNotFound, id)
	}
	if err != nil {
		return Source{}, fmt.Errorf("get source %d: %w", id, err)
	}
	return src, nil
}

func (db *DB) GetSourceByRoot(ctx context.Context, rootPath string) (Source, error) {
	var src Source
	err := db.QueryRowContext(ctx, `
SELECT id, root_path, last_scan_at FROM sources WHERE root_path = ?`, rootPath).
		Scan(&src.ID, &src.RootPath, &src.LastScanAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Source{}, fmt.Errorf("%w: root %q", ErrSourceNotFound, rootPath)
	}
	if err != nil {
		return Source{}, fmt.Errorf("get source by root %q: %w", rootPath, err)
	}
	return src, nil
}

// ResolveSource interprets ref as a numeric source id or as a filesystem
// path. Paths are resolved with filepath.Abs and Clean so they match the
// absolute root_path stored by scan.
//
// When ref parses as an integer, an existing id wins; if no such id exists,
// ResolveSource falls through to path lookup (so a folder literally named
// "12" still works when id 12 is absent).
func (db *DB) ResolveSource(ctx context.Context, ref string) (Source, error) {
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		src, err := db.GetSource(ctx, id)
		if err == nil {
			return src, nil
		}
		if !errors.Is(err, ErrSourceNotFound) {
			return Source{}, err
		}
	}

	abs, err := filepath.Abs(ref)
	if err != nil {
		return Source{}, fmt.Errorf("resolve source path %q: %w", ref, err)
	}
	return db.GetSourceByRoot(ctx, abs)
}

// DeleteSource removes the source row. File rows cascade with it, including
// missing ones, and groups left with no files are removed. It does not touch
// files on disk. If a plan lists the source in source_ids or
// archive_source_ids, nothing is deleted and ErrSourceUsedByPlan is returned.
//
// The returned count includes missing rows.
func (db *DB) DeleteSource(ctx context.Context, id int64) (int, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin delete source: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	planIDs, err := planIDsReferencingSource(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if len(planIDs) > 0 {
		return 0, &ErrSourceUsedByPlan{
			SourceID: id,
			PlanIDs:  planIDs,
		}
	}

	var fileCount int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM files WHERE source_id = ?`, id,
	).Scan(&fileCount); err != nil {
		return 0, fmt.Errorf("count files for source %d: %w", id, err)
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM sources WHERE id = ?`, id)
	if err != nil {
		return 0, fmt.Errorf("delete source %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected deleting source %d: %w", id, err)
	}
	if n == 0 {
		return 0, fmt.Errorf("%w: id %d", ErrSourceNotFound, id)
	}

	// files.group_id → groups: deleting files leaves orphan groups; clean them.
	if _, err := tx.ExecContext(ctx, `
DELETE FROM groups
WHERE id NOT IN (
    SELECT DISTINCT group_id FROM files WHERE group_id IS NOT NULL
)`); err != nil {
		return 0, fmt.Errorf("delete orphan groups after source %d: %w", id, err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit delete source: %w", err)
	}
	return fileCount, nil
}

func planIDsReferencingSource(ctx context.Context, tx *sql.Tx, sourceID int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT id FROM plans
WHERE EXISTS (SELECT 1 FROM json_each(source_ids) WHERE value = ?)
   OR EXISTS (SELECT 1 FROM json_each(archive_source_ids) WHERE value = ?)
ORDER BY id`,
		sourceID, sourceID)
	if err != nil {
		return nil, fmt.Errorf("list plans for source %d: %w", sourceID, err)
	}
	defer func() { _ = rows.Close() }()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan plan id for source %d: %w", sourceID, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("plans for source %d: %w", sourceID, err)
	}
	return ids, nil
}

func formatPlanIDs(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ", ")
}
