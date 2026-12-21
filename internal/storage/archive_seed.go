package storage

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// seedArchiveInventory fills archive_files from journal entries that still
// belong to a saved plan: the plan's target_root supplies the archive root.
// Entries whose plan was deleted (plan_id NULL) have no derivable root and
// are intentionally left for archive verify.
type seedPlan struct {
	id         int64
	targetRoot string
	archiveID  int64
}

type seedJournalRow struct {
	planID   int64
	src, dst string
	hash     sql.NullString
	executed string
}

func seedArchiveInventory(ctx context.Context, tx *sqlx.Tx) error {
	plans, err := loadSeedPlans(ctx, tx)
	if err != nil {
		return err
	}
	byPlan := make(map[int64]seedPlan, len(plans))
	for _, p := range plans {
		archiveID, err := registerSeedArchive(ctx, tx, p)
		if err != nil {
			return err
		}
		p.archiveID = archiveID
		byPlan[p.id] = p
	}

	journal, err := loadSeedJournal(ctx, tx)
	if err != nil {
		return err
	}
	for _, r := range journal {
		p, ok := byPlan[r.planID]
		if !ok {
			continue
		}
		if err := seedArchiveRow(ctx, tx, p.archiveID, p.targetRoot, r); err != nil {
			return err
		}
	}
	return nil
}

func loadSeedPlans(ctx context.Context, tx *sqlx.Tx) ([]seedPlan, error) {
	rows, err := tx.QueryxContext(ctx, `SELECT id, target_root FROM plans ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query plans: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var all []seedPlan
	for rows.Next() {
		var p seedPlan
		if err := rows.Scan(&p.id, &p.targetRoot); err != nil {
			return nil, fmt.Errorf("scan plan: %w", err)
		}
		all = append(all, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate plans: %w", err)
	}
	return all, nil
}

func registerSeedArchive(ctx context.Context, tx *sqlx.Tx, p seedPlan) (int64, error) {
	root, err := CanonicalArchiveRoot(p.targetRoot)
	if err != nil {
		return 0, fmt.Errorf("plan %d target root: %w", p.id, err)
	}
	var archiveID int64
	if err := tx.QueryRowContext(ctx, `
INSERT INTO archives (root_path)
VALUES (?)
ON CONFLICT(root_path) DO UPDATE SET root_path = excluded.root_path
RETURNING id`, root).Scan(&archiveID); err != nil {
		return 0, fmt.Errorf("register archive %q: %w", root, err)
	}
	return archiveID, nil
}

// loadSeedJournal returns seedable entries ordered by journal.id globally so
// a later operation for the same path wins even when its plan has a lower id.
func loadSeedJournal(ctx context.Context, tx *sqlx.Tx) ([]seedJournalRow, error) {
	rows, err := tx.QueryContext(ctx, `
SELECT j.plan_id, j.src_path, j.dst_path, j.hash, j.executed_at
FROM journal j
JOIN plans p ON p.id = j.plan_id
WHERE j.dst_path != ''
  AND j.op_type IN ('copy', 'move', 'move_dup')
ORDER BY j.id`)
	if err != nil {
		return nil, fmt.Errorf("query journal: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var journal []seedJournalRow
	for rows.Next() {
		var r seedJournalRow
		if err := rows.Scan(&r.planID, &r.src, &r.dst, &r.hash, &r.executed); err != nil {
			return nil, fmt.Errorf("scan journal: %w", err)
		}
		journal = append(journal, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate journal: %w", err)
	}
	return journal, nil
}

func seedArchiveRow(
	ctx context.Context,
	tx *sqlx.Tx,
	archiveID int64,
	targetRoot string,
	r seedJournalRow,
) error {
	rel, ok := relInside(targetRoot, r.dst)
	if !ok {
		return nil
	}
	placedAt := r.executed
	if placedAt != "" {
		if t, err := parsePlanTime(placedAt); err == nil {
			placedAt = t.UTC().Format(time.RFC3339Nano)
		}
	}
	if _, err := tx.ExecContext(ctx, `
INSERT INTO archive_files (
    archive_id, rel_path, hash, origin_path, placed_at, status
) VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(archive_id, rel_path) DO UPDATE SET
    hash = excluded.hash,
    origin_path = excluded.origin_path,
    placed_at = excluded.placed_at,
    status = excluded.status,
    size = NULL,
    mtime = NULL,
    previous_hash = NULL,
    changed_at = NULL,
    verified_at = NULL`,
		archiveID,
		filepath.ToSlash(rel),
		r.hash,
		r.src,
		nullIfEmpty(placedAt),
		ArchiveStatusUnverified,
	); err != nil {
		return fmt.Errorf("seed archive file %q: %w", rel, err)
	}
	return nil
}

func relInside(root, path string) (string, bool) {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	if err != nil || rel == "." || rel == ".." {
		return "", false
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}
