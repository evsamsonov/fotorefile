package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// JournalOpCleanupDelete marks a file removed by the cleanup command.
const JournalOpCleanupDelete = "cleanup_delete"

type JournalEntry struct {
	ID         int64
	OpType     string
	SrcPath    string
	DstPath    string
	Hash       string // empty → NULL in DB
	ExecutedAt time.Time
	PlanID     int64 // 0 when journal.plan_id is NULL
}

// InsertJournal appends a journal row. planID may be 0 for cleanup entries
// not tied to a plan.
func (db *DB) InsertJournal(ctx context.Context, e JournalEntry) error {
	var planID any
	if e.PlanID != 0 {
		planID = e.PlanID
	}
	_, err := db.NamedExecContext(ctx, `
INSERT INTO journal (op_type, src_path, dst_path, hash, plan_id)
VALUES (:op_type, :src_path, :dst_path, :hash, :plan_id)`,
		map[string]any{
			"op_type":  e.OpType,
			colSrcPath: e.SrcPath,
			colDstPath: e.DstPath,
			colHash:    nullIfEmpty(e.Hash),
			colPlanID:  planID,
		},
	)
	if err != nil {
		return fmt.Errorf("insert journal: %w", err)
	}
	return nil
}

// FinishOperation records a journal row, operation status and optional archive
// inventory row in one transaction so a crash cannot leave status=done/skipped
// without provenance.
func (db *DB) FinishOperation(
	ctx context.Context,
	opID int64,
	status string,
	e JournalEntry,
	inv *ArchiveFile,
) error {
	if status != OpStatusDone && status != OpStatusSkipped {
		return fmt.Errorf("finish operation %d: status %q is not done/skipped", opID, status)
	}

	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin finish operation %d: %w", opID, err)
	}
	defer func() { _ = tx.Rollback() }()

	var planID any
	if e.PlanID != 0 {
		planID = e.PlanID
	}
	if _, err := tx.NamedExecContext(ctx, `
INSERT INTO journal (op_type, src_path, dst_path, hash, plan_id)
VALUES (:op_type, :src_path, :dst_path, :hash, :plan_id)`,
		map[string]any{
			"op_type":  e.OpType,
			colSrcPath: e.SrcPath,
			colDstPath: e.DstPath,
			colHash:    nullIfEmpty(e.Hash),
			colPlanID:  planID,
		},
	); err != nil {
		return fmt.Errorf("insert journal for operation %d: %w", opID, err)
	}

	var (
		errArg any
		verArg any
	)
	if status == OpStatusDone {
		verArg = time.Now().UTC().Format(time.RFC3339Nano)
	}
	res, err := tx.NamedExecContext(ctx, `
UPDATE operations
SET status = :status, error = :error, verified_at = COALESCE(:verified_at, verified_at)
WHERE id = :id`, map[string]any{
		colStatus:     status,
		"error":       errArg,
		colVerifiedAt: verArg,
		"id":          opID,
	})
	if err != nil {
		return fmt.Errorf("update operation %d: %w", opID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("operation %d rows affected: %w", opID, err)
	}
	if n == 0 {
		return fmt.Errorf("operation %d: not found", opID)
	}

	if inv != nil && status == OpStatusDone {
		if _, err := upsertArchiveFileTx(ctx, tx, *inv); err != nil {
			return fmt.Errorf("upsert inventory for operation %d: %w", opID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit finish operation %d: %w", opID, err)
	}
	return nil
}

func (db *DB) ListJournalByPlan(ctx context.Context, planID int64) ([]JournalEntry, error) {
	rows, err := db.QueryContext(ctx, `
SELECT id, op_type, src_path, dst_path, hash, executed_at, plan_id
FROM journal
WHERE plan_id = ?
ORDER BY id`, planID)
	if err != nil {
		return nil, fmt.Errorf("list journal for plan %d: %w", planID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []JournalEntry
	for rows.Next() {
		var (
			e          JournalEntry
			hash       sql.NullString
			executedAt string
			plan       sql.NullInt64
		)
		if err := rows.Scan(
			&e.ID, &e.OpType, &e.SrcPath, &e.DstPath, &hash, &executedAt, &plan,
		); err != nil {
			return nil, fmt.Errorf("scan journal: %w", err)
		}
		e.Hash = hash.String
		e.ExecutedAt, err = parsePlanTime(executedAt)
		if err != nil {
			return nil, err
		}
		if plan.Valid {
			e.PlanID = plan.Int64
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}
