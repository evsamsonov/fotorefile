package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Plan status values written by CreatePlan / updated by apply.
const (
	PlanStatusPending = "pending"
	PlanStatusDone    = "done"
	PlanStatusError   = "error"
)

// Named query / map keys shared across plan and operation writes.
const (
	colStatus     = "status"
	colSrcPath    = "src_path"
	colDstPath    = "dst_path"
	colPlanID     = "plan_id"
	colSize       = "size"
	colMtime      = "mtime"
	colHash       = "hash"
	colVerifiedAt = "verified_at"
)

// Operation status values.
const (
	OpStatusPending = "pending"
	OpStatusDone    = "done"
	OpStatusError   = "error"
	OpStatusSkipped = "skipped"
)

// ErrPlanNotFound is returned when GetPlan / LatestPlan cannot locate a plan.
var ErrPlanNotFound = errors.New("plan not found")

type Plan struct {
	ID                 int64
	CreatedAt          time.Time
	Mode               string
	TargetRoot         string
	LayoutTpl          string
	NameTpl            string
	DupPolicy          string
	UnsortedPolicy     string
	SourceIDs          []int64
	ArchiveSourceIDs   []int64
	Status             string
	CollisionsResolved int
}

// PlanSummary is one row of `plan list`: plan parameters plus the number of
// operations, without the per-plan template and source details.
type PlanSummary struct {
	ID         int64
	CreatedAt  time.Time
	Mode       string
	TargetRoot string
	Status     string
	Ops        int
}

type Operation struct {
	ID       int64
	PlanID   int64
	FileID   int64
	SrcPath  string
	DstPath  string
	Op       string
	Category string
	Status   string
	Error    sql.NullString
}

type CreateOpInput struct {
	FileID   int64
	SrcPath  string
	DstPath  string
	Op       string
	Category string
}

type CreatePlanInput struct {
	Mode               string
	TargetRoot         string
	LayoutTpl          string
	NameTpl            string
	DupPolicy          string
	UnsortedPolicy     string
	SourceIDs          []int64
	ArchiveSourceIDs   []int64
	CollisionsResolved int
	Ops                []CreateOpInput
}

// CreatePlan inserts a plans row (status=pending) and all operations
// (status=pending) in one transaction. It does not touch the filesystem.
func (db *DB) CreatePlan(ctx context.Context, in CreatePlanInput) (Plan, error) {
	sourceJSON, err := json.Marshal(in.SourceIDs)
	if err != nil {
		return Plan{}, fmt.Errorf("encode source_ids: %w", err)
	}
	archiveJSON, err := json.Marshal(in.ArchiveSourceIDs)
	if err != nil {
		return Plan{}, fmt.Errorf("encode archive_source_ids: %w", err)
	}
	if in.ArchiveSourceIDs == nil {
		archiveJSON = []byte("[]")
	}
	if in.SourceIDs == nil {
		sourceJSON = []byte("[]")
	}

	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return Plan{}, fmt.Errorf("begin create plan: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.NamedExecContext(ctx, `
INSERT INTO plans (
    mode, target_root, layout_tpl, name_tpl, dup_policy, unsorted_policy,
    source_ids, archive_source_ids, status, collisions_resolved
) VALUES (
    :mode, :target_root, :layout_tpl, :name_tpl, :dup_policy, :unsorted_policy,
    :source_ids, :archive_source_ids, :status, :collisions_resolved
)`, map[string]any{
		"mode":                in.Mode,
		"target_root":         in.TargetRoot,
		"layout_tpl":          in.LayoutTpl,
		"name_tpl":            in.NameTpl,
		"dup_policy":          in.DupPolicy,
		"unsorted_policy":     in.UnsortedPolicy,
		"source_ids":          string(sourceJSON),
		"archive_source_ids":  string(archiveJSON),
		colStatus:             PlanStatusPending,
		"collisions_resolved": in.CollisionsResolved,
	})
	if err != nil {
		return Plan{}, fmt.Errorf("insert plan: %w", err)
	}
	planID, err := res.LastInsertId()
	if err != nil {
		return Plan{}, fmt.Errorf("plan id: %w", err)
	}

	stmt, err := tx.PrepareNamedContext(ctx, `
INSERT INTO operations (
    plan_id, file_id, src_path, dst_path, op, category, status
) VALUES (
    :plan_id, :file_id, :src_path, :dst_path, :op, :category, :status
)`)
	if err != nil {
		return Plan{}, fmt.Errorf("prepare operations insert: %w", err)
	}
	defer func() { _ = stmt.Close() }()

	for i, op := range in.Ops {
		if _, err := stmt.ExecContext(ctx, map[string]any{
			colPlanID:  planID,
			"file_id":  op.FileID,
			colSrcPath: op.SrcPath,
			colDstPath: op.DstPath,
			"op":       op.Op,
			"category": op.Category,
			colStatus:  OpStatusPending,
		}); err != nil {
			return Plan{}, fmt.Errorf("insert operation %d: %w", i, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return Plan{}, fmt.Errorf("commit create plan: %w", err)
	}

	return db.GetPlan(ctx, planID)
}

func (db *DB) GetPlan(ctx context.Context, id int64) (Plan, error) {
	var (
		p          Plan
		createdAt  string
		sourceRaw  string
		archiveRaw string
	)
	err := db.QueryRowContext(ctx, `
SELECT id, created_at, mode, target_root, layout_tpl, name_tpl,
       dup_policy, unsorted_policy, source_ids, archive_source_ids, status,
       collisions_resolved
FROM plans WHERE id = ?`, id).Scan(
		&p.ID, &createdAt, &p.Mode, &p.TargetRoot, &p.LayoutTpl, &p.NameTpl,
		&p.DupPolicy, &p.UnsortedPolicy, &sourceRaw, &archiveRaw, &p.Status,
		&p.CollisionsResolved,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Plan{}, fmt.Errorf("%w: id %d", ErrPlanNotFound, id)
	}
	if err != nil {
		return Plan{}, fmt.Errorf("get plan %d: %w", id, err)
	}
	p.CreatedAt, err = parsePlanTime(createdAt)
	if err != nil {
		return Plan{}, err
	}
	p.SourceIDs, err = decodeIDList(sourceRaw)
	if err != nil {
		return Plan{}, fmt.Errorf("plan %d source_ids: %w", id, err)
	}
	p.ArchiveSourceIDs, err = decodeIDList(archiveRaw)
	if err != nil {
		return Plan{}, fmt.Errorf("plan %d archive_source_ids: %w", id, err)
	}
	return p, nil
}

// ListPlans returns every saved plan, newest first so `plan list` puts the
// plan a user is most likely to target at the top.
func (db *DB) ListPlans(ctx context.Context) ([]PlanSummary, error) {
	rows, err := db.QueryContext(ctx, `
SELECT p.id, p.created_at, p.mode, p.target_root, p.status,
       (SELECT COUNT(*) FROM operations o WHERE o.plan_id = p.id)
FROM plans p
ORDER BY p.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []PlanSummary
	for rows.Next() {
		var (
			p         PlanSummary
			createdAt string
		)
		if err := rows.Scan(
			&p.ID, &createdAt, &p.Mode, &p.TargetRoot, &p.Status, &p.Ops,
		); err != nil {
			return nil, fmt.Errorf("scan plan row: %w", err)
		}
		p.CreatedAt, err = parsePlanTime(createdAt)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

// DeletePlan removes a plan and its operations. Operations cascade from the
// plan row; journal.plan_id is ON DELETE SET NULL, so execution history stays
// without pointing at a plan that no longer exists. Files on disk are not
// touched.
func (db *DB) DeletePlan(ctx context.Context, id int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete plan: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `DELETE FROM plans WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete plan %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("plan %d rows affected: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: id %d", ErrPlanNotFound, id)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete plan: %w", err)
	}
	return nil
}

// LatestPlan returns the plan with the highest id.
func (db *DB) LatestPlan(ctx context.Context) (Plan, error) {
	var id int64
	err := db.QueryRowContext(ctx, `SELECT id FROM plans ORDER BY id DESC LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Plan{}, fmt.Errorf("%w: no plans", ErrPlanNotFound)
	}
	if err != nil {
		return Plan{}, fmt.Errorf("latest plan: %w", err)
	}
	return db.GetPlan(ctx, id)
}

// LatestPendingPlan returns the most recently created plan that still has
// work left: plan status is pending/error, or at least one operation is
// pending or error (failed ops are retried by apply).
func (db *DB) LatestPendingPlan(ctx context.Context) (Plan, error) {
	var id int64
	err := db.QueryRowContext(ctx, `
SELECT p.id FROM plans p
WHERE p.status IN (?, ?)
   OR EXISTS (
       SELECT 1 FROM operations o
       WHERE o.plan_id = p.id AND o.status IN (?, ?)
   )
ORDER BY p.id DESC
LIMIT 1`,
		PlanStatusPending, PlanStatusError,
		OpStatusPending, OpStatusError,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Plan{}, fmt.Errorf("%w: no pending plans", ErrPlanNotFound)
	}
	if err != nil {
		return Plan{}, fmt.Errorf("latest pending plan: %w", err)
	}
	return db.GetPlan(ctx, id)
}

// SetOperationResult updates an operation's status and optional error message.
// When status is done, verified_at is set to the current UTC time.
func (db *DB) SetOperationResult(ctx context.Context, opID int64, status, errMsg string) error {
	var (
		errArg any
		verArg any
	)
	if errMsg != "" {
		errArg = errMsg
	}
	if status == OpStatusDone {
		verArg = time.Now().UTC().Format(time.RFC3339Nano)
	}
	res, err := db.NamedExecContext(ctx, `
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
	return nil
}

func (db *DB) SetPlanStatus(ctx context.Context, planID int64, status string) error {
	res, err := db.ExecContext(ctx, `UPDATE plans SET status = ? WHERE id = ?`, status, planID)
	if err != nil {
		return fmt.Errorf("update plan %d status: %w", planID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("plan %d rows affected: %w", planID, err)
	}
	if n == 0 {
		return fmt.Errorf("%w: id %d", ErrPlanNotFound, planID)
	}
	return nil
}

func (db *DB) ListOperations(ctx context.Context, planID int64) ([]Operation, error) {
	rows, err := db.QueryContext(ctx, `
SELECT id, plan_id, file_id, src_path, dst_path, op, category, status, error
FROM operations
WHERE plan_id = ?
ORDER BY id`, planID)
	if err != nil {
		return nil, fmt.Errorf("list operations for plan %d: %w", planID, err)
	}
	defer func() { _ = rows.Close() }()

	var out []Operation
	for rows.Next() {
		var op Operation
		if err := rows.Scan(
			&op.ID, &op.PlanID, &op.FileID, &op.SrcPath, &op.DstPath,
			&op.Op, &op.Category, &op.Status, &op.Error,
		); err != nil {
			return nil, fmt.Errorf("scan operation: %w", err)
		}
		out = append(out, op)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}
	return out, nil
}

func decodeIDList(raw string) ([]int64, error) {
	if raw == "" {
		return nil, nil
	}
	var ids []int64
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, fmt.Errorf("decode id list: %w", err)
	}
	return ids, nil
}

func parsePlanTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t, nil
	}
	// SQLite CURRENT_TIMESTAMP default: "YYYY-MM-DD HH:MM:SS"
	if t, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.UTC); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("parse plan created_at %q", s)
}
