package apply

import (
	"context"
	"fmt"
	"io"
	"log/slog"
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
	PlanID   int64
	Mode     string
	Total    int // pending and previously failed ops considered
	Done     int
	Skipped  int
	Errors   int
	Duration time.Duration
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

	ops, err := a.db.ListOperations(ctx, planID)
	if err != nil {
		return Report{}, fmt.Errorf("list operations: %w", err)
	}

	var todo []storage.Operation
	for _, op := range ops {
		switch op.Status {
		case storage.OpStatusPending, storage.OpStatusError:
			todo = append(todo, op)
		}
	}

	report := Report{
		PlanID: planID,
		Mode:   saved.Mode,
		Total:  len(todo),
	}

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

		status, opErr := a.executeOne(ctx, op)
		switch status {
		case storage.OpStatusDone:
			report.Done++
		case storage.OpStatusSkipped:
			report.Skipped++
		default:
			report.Errors++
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

func (a *Applier) executeOne(ctx context.Context, op storage.Operation) (status string, opErr error) {
	f, err := a.db.GetFile(ctx, op.FileID)
	if err != nil {
		_ = a.db.SetOperationResult(ctx, op.ID, storage.OpStatusError, err.Error())
		return storage.OpStatusError, fmt.Errorf("get file: %w", err)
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
		}); err != nil {
			return storage.OpStatusError, fmt.Errorf("finish skip: %w", err)
		}
		return storage.OpStatusSkipped, nil

	case plan.OpCopy, plan.OpMove, plan.OpMoveDup:
		var fsErr error
		switch plan.OpKind(op.Op) {
		case plan.OpCopy:
			fsErr = Copy(op.SrcPath, op.DstPath, expectedHash)
		default:
			fsErr = Move(op.SrcPath, op.DstPath, expectedHash)
		}
		if fsErr != nil {
			_ = a.db.SetOperationResult(ctx, op.ID, storage.OpStatusError, fsErr.Error())
			return storage.OpStatusError, fmt.Errorf("%s: %w", op.Op, fsErr)
		}
		journalHash := expectedHash
		if journalHash == "" {
			// Same-filesystem moves skip verified copy, so hash the destination
			// when the scan did not persist a full hash.
			journalHash, _ = hash.FullHash(op.DstPath)
		}
		if err := a.db.FinishOperation(ctx, op.ID, storage.OpStatusDone, storage.JournalEntry{
			OpType:  op.Op,
			SrcPath: op.SrcPath,
			DstPath: op.DstPath,
			Hash:    journalHash,
			PlanID:  op.PlanID,
		}); err != nil {
			return storage.OpStatusError, fmt.Errorf("finish %s: %w", op.Op, err)
		}
		return storage.OpStatusDone, nil

	default:
		err := fmt.Errorf("unknown operation type %q", op.Op)
		_ = a.db.SetOperationResult(ctx, op.ID, storage.OpStatusError, err.Error())
		return storage.OpStatusError, err
	}
}
