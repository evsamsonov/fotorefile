package apply

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

// Options configures plan execution.
type Options struct {
	// ProgressOut receives live progress lines. Nil means os.Stderr.
	ProgressOut io.Writer
}

// Report is the outcome of Apply, suitable for printing and tests.
type Report struct {
	PlanID    int64
	Mode      string
	Total     int // pending and previously failed ops considered
	Done      int
	Skipped   int
	Errors    int
	Conflicts int
	Duration  time.Duration
}

// Format summarizes apply results and suggests the next CLI step.
func (r Report) Format() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Apply complete: plan #%d (%s)\n", r.PlanID, r.Mode)
	fmt.Fprintf(&b, "Duration: %s\n\n", r.Duration.Round(time.Millisecond))
	fmt.Fprintf(&b, "Operations:\n")
	fmt.Fprintf(&b, "  done:    %d\n", r.Done)
	fmt.Fprintf(&b, "  skipped: %d\n", r.Skipped)
	fmt.Fprintf(&b, "  error:   %d\n", r.Errors)
	fmt.Fprintf(&b, "  total:   %d\n", r.Total)
	if r.Conflicts > 0 {
		fmt.Fprintf(&b, "  conflicts moved to _conflicts/: %d\n", r.Conflicts)
	}
	if r.Errors > 0 {
		fmt.Fprintf(&b, "\nSome operations failed; details are in the database and logs.\n")
		fmt.Fprintf(
			&b,
			"Re-run `fotorefile apply %d` after fixing the cause; failed and pending operations will be retried.\n",
			r.PlanID,
		)
	} else {
		fmt.Fprintf(&b, "\nNext: run `fotorefile cleanup` to remove confirmed source duplicates after a successful layout.\n")
	}
	return b.String()
}

// Applier executes plan operations against the filesystem using state in db.
type Applier struct {
	db *storage.DB
}

// NewApplier returns an Applier bound to db.
func NewApplier(db *storage.DB) *Applier {
	return &Applier{db: db}
}

// Apply executes pending and previously failed operations for planID. One
// failed operation does not stop the rest. Plan status is updated to done
// only when this run produced no errors (failed ops are retried on re-run).
func (a *Applier) Apply(ctx context.Context, planID int64, opts Options) (Report, error) {
	start := time.Now()
	saved, err := a.db.GetPlan(ctx, planID)
	if err != nil {
		return Report{}, fmt.Errorf("get plan: %w", err)
	}
	archive, err := a.resolveArchive(ctx, saved.TargetRoot)
	if err != nil {
		return Report{}, err
	}
	ops, err := a.db.ListOperations(ctx, planID)
	if err != nil {
		return Report{}, fmt.Errorf("list operations: %w", err)
	}
	todo := make([]storage.Operation, 0, len(ops))
	for _, op := range ops {
		switch op.Status {
		case storage.OpStatusPending, storage.OpStatusError:
			todo = append(todo, op)
		}
	}
	report := Report{PlanID: planID, Mode: saved.Mode, Total: len(todo)}

	prog := newProgress(opts.ProgressOut)
	prog.begin(int64(len(todo)))
	defer prog.finish()

	slog.Info(
		"Apply started",
		slog.Int64("plan_id", planID),
		slog.String("mode", saved.Mode),
		slog.Int("todo", len(todo)),
	)

	for _, op := range todo {
		if err := ctx.Err(); err != nil {
			// Cancellation leaves unfinished work resumable; do not use the
			// already-cancelled ctx for the status write.
			_ = a.db.SetPlanStatus(context.WithoutCancel(ctx), planID, storage.PlanStatusPending)
			return report, fmt.Errorf("apply: %w", err)
		}
		status, movedConflict, opErr := a.executeOne(ctx, op, saved.TargetRoot, archive)
		a.recordOutcome(&report, op, status, movedConflict, opErr, prog)
	}

	report.Duration = time.Since(start)
	finalStatus := storage.PlanStatusDone
	if report.Errors > 0 {
		finalStatus = storage.PlanStatusError
	}
	if err := a.db.SetPlanStatus(ctx, planID, finalStatus); err != nil {
		return report, fmt.Errorf("set plan status: %w", err)
	}

	slog.Info("Apply finished",
		slog.Int64("plan_id", planID),
		slog.Int("done", report.Done),
		slog.Int("skipped", report.Skipped),
		slog.Int("errors", report.Errors),
		slog.Duration("duration", report.Duration),
	)
	return report, nil
}

func (a *Applier) resolveArchive(ctx context.Context, targetRoot string) (storage.Archive, error) {
	archiveRoot, err := storage.CanonicalArchiveRoot(targetRoot)
	if err != nil {
		return storage.Archive{}, fmt.Errorf("canonical archive root: %w", err)
	}
	archive, err := a.db.UpsertArchive(ctx, archiveRoot)
	if err != nil {
		return storage.Archive{}, fmt.Errorf("register archive: %w", err)
	}
	return archive, nil
}

func (a *Applier) recordOutcome(
	report *Report,
	op storage.Operation,
	status string,
	movedConflict bool,
	opErr error,
	prog *progress,
) {
	switch status {
	case storage.OpStatusDone:
		report.Done++
	case storage.OpStatusSkipped:
		report.Skipped++
	default:
		report.Errors++
	}
	if movedConflict {
		report.Conflicts++
	}
	errDelta := int64(0)
	if status == storage.OpStatusError {
		errDelta = 1
		slog.Warn("Operation failed",
			slog.Int64("op_id", op.ID),
			slog.String("op", op.Op),
			slog.String("src", op.SrcPath),
			slog.String("dst", op.DstPath),
			slog.Any("error", opErr),
		)
	}
	prog.tick(op.SrcPath, errDelta)
}

func (a *Applier) executeOne(
	ctx context.Context,
	op storage.Operation,
	targetRoot string,
	archive storage.Archive,
) (status string, movedConflict bool, opErr error) {
	f, err := a.db.GetFile(ctx, op.FileID)
	if err != nil {
		_ = a.db.SetOperationResult(ctx, op.ID, storage.OpStatusError, err.Error())
		return storage.OpStatusError, false, fmt.Errorf("get file: %w", err)
	}
	expectedHash := f.FullHash

	switch plan.OpKind(op.Op) {
	case plan.OpSkipDup:
		if err := a.db.FinishOperation(ctx, op.ID, storage.OpStatusSkipped, storage.JournalEntry{
			OpType:  op.Op,
			SrcPath: op.SrcPath,
			DstPath: op.DstPath,
			Hash:    expectedHash,
			PlanID:  op.PlanID,
		}, nil); err != nil {
			return storage.OpStatusError, false, fmt.Errorf("finish skip: %w", err)
		}
		return storage.OpStatusSkipped, false, nil

	case plan.OpCopy, plan.OpMove, plan.OpMoveDup:
		rel, err := archiveRelPath(targetRoot, op.DstPath)
		if err != nil {
			_ = a.db.SetOperationResult(ctx, op.ID, storage.OpStatusError, err.Error())
			return storage.OpStatusError, false, err
		}
		if rel != "" {
			moved, err := a.resolveInventoryConflict(ctx, archive, rel, op.DstPath)
			if err != nil {
				_ = a.db.SetOperationResult(ctx, op.ID, storage.OpStatusError, err.Error())
				return storage.OpStatusError, false, err
			}
			movedConflict = moved
		}

		var fsErr error
		switch plan.OpKind(op.Op) {
		case plan.OpCopy:
			fsErr = Copy(op.SrcPath, op.DstPath, expectedHash)
		default:
			fsErr = Move(op.SrcPath, op.DstPath, expectedHash)
		}
		if fsErr != nil {
			_ = a.db.SetOperationResult(ctx, op.ID, storage.OpStatusError, fsErr.Error())
			return storage.OpStatusError, movedConflict, fmt.Errorf("%s: %w", op.Op, fsErr)
		}
		journalHash, info, err := hashPlacedCopy(op.DstPath)
		if err != nil {
			_ = a.db.SetOperationResult(ctx, op.ID, storage.OpStatusError, err.Error())
			return storage.OpStatusError, movedConflict, err
		}
		inv := buildInventoryRow(archive.ID, rel, op, f, journalHash, info)
		if err := a.db.FinishOperation(ctx, op.ID, storage.OpStatusDone, storage.JournalEntry{
			OpType:  op.Op,
			SrcPath: op.SrcPath,
			DstPath: op.DstPath,
			Hash:    journalHash,
			PlanID:  op.PlanID,
		}, &inv); err != nil {
			return storage.OpStatusError, movedConflict, fmt.Errorf("finish %s: %w", op.Op, err)
		}
		return storage.OpStatusDone, movedConflict, nil

	default:
		err := fmt.Errorf("unknown operation type %q", op.Op)
		_ = a.db.SetOperationResult(ctx, op.ID, storage.OpStatusError, err.Error())
		return storage.OpStatusError, false, err
	}
}

func archiveRelPath(targetRoot, dstPath string) (string, error) {
	if dstPath == "" {
		return "", nil
	}
	rel, err := filepath.Rel(filepath.Clean(targetRoot), filepath.Clean(dstPath))
	if err != nil {
		return "", fmt.Errorf("destination %q relative to target %q: %w", dstPath, targetRoot, err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("destination %q is outside target %q", dstPath, targetRoot)
	}
	return filepath.ToSlash(rel), nil
}

// resolveInventoryConflict moves an existing archive file whose inventory row
// is changed into _conflicts/ before the incoming file is placed at rel.
func (a *Applier) resolveInventoryConflict(
	ctx context.Context,
	archive storage.Archive,
	rel string,
	dstPath string,
) (bool, error) {
	row, err := a.db.GetArchiveFile(ctx, archive.ID, rel)
	if errors.Is(err, storage.ErrArchiveFileNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get inventory row for %q: %w", rel, err)
	}
	if row.Status != storage.ArchiveStatusChanged {
		return false, nil
	}
	if _, statErr := os.Lstat(dstPath); errors.Is(statErr, os.ErrNotExist) {
		return false, nil
	} else if statErr != nil {
		return false, fmt.Errorf("stat changed archive copy %q: %w", dstPath, statErr)
	}

	conflictRel, err := moveChangedCopyAside(archive.RootPath, rel)
	if err != nil {
		return false, err
	}
	now := time.Now().UTC()
	if err := a.db.MarkArchiveFileConflict(ctx, row.ID, conflictRel, now); err != nil {
		if rollbackErr := restoreChangedCopy(archive.RootPath, rel, conflictRel); rollbackErr != nil {
			return true, errors.Join(
				fmt.Errorf("update inventory row for conflict %q: %w", conflictRel, err),
				fmt.Errorf("restore changed copy %q: %w", rel, rollbackErr),
			)
		}
		return false, fmt.Errorf("update inventory row for conflict %q: %w", conflictRel, err)
	}
	slog.Warn("Moved changed archive copy to _conflicts",
		slog.String("archive", archive.RootPath),
		slog.String("path", rel),
		slog.String("conflict_path", conflictRel),
	)
	return true, nil
}

func hashPlacedCopy(dstPath string) (string, os.FileInfo, error) {
	info, err := os.Stat(dstPath)
	if err != nil {
		return "", nil, fmt.Errorf("stat placed copy %q: %w", dstPath, err)
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("placed copy %q is not a regular file", dstPath)
	}
	sum, err := hash.FullHash(dstPath)
	if err != nil {
		return "", nil, fmt.Errorf("hash placed copy %q: %w", dstPath, err)
	}
	if sum == "" {
		return "", nil, fmt.Errorf("hash placed copy %q: empty hash", dstPath)
	}
	return sum, info, nil
}

func buildInventoryRow(
	archiveID int64,
	rel string,
	op storage.Operation,
	f storage.FileRecord,
	journalHash string,
	info os.FileInfo,
) storage.ArchiveFile {
	now := time.Now().UTC()
	row := storage.ArchiveFile{
		ArchiveID:  archiveID,
		RelPath:    rel,
		Hash:       sql.NullString{String: journalHash, Valid: true},
		OriginPath: sql.NullString{String: op.SrcPath, Valid: op.SrcPath != ""},
		PlacedAt:   sql.NullTime{Time: now, Valid: true},
		Status:     storage.ArchiveStatusPresent,
		VerifiedAt: sql.NullTime{Time: now, Valid: true},
		Reliable:   f.Reliable,
		Size:       sql.NullInt64{Int64: info.Size(), Valid: true},
		Mtime:      sql.NullTime{Time: info.ModTime().UTC(), Valid: true},
	}
	if !f.TakenAt.IsZero() {
		row.TakenAt = sql.NullTime{Time: f.TakenAt, Valid: true}
	}
	if f.TakenAtSource != "" {
		row.TakenAtSource = sql.NullString{String: f.TakenAtSource, Valid: true}
	}
	if f.GroupID != 0 {
		row.GroupKey = sql.NullString{String: strconv.FormatInt(f.GroupID, 10), Valid: true}
	}
	return row
}
