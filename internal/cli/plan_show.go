package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

func (a *app) newPlanShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show [plan-id]",
		Short: "Show a human-readable dry-run report for a saved plan",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			id, err := resolvePlanID(ctx, a.db, arg)
			if err != nil {
				return err
			}
			saved, err := a.db.GetPlan(ctx, id)
			if err != nil {
				return fmt.Errorf("get plan: %w", err)
			}
			ops, err := a.db.ListOperations(ctx, id)
			if err != nil {
				return fmt.Errorf("list operations: %w", err)
			}
			prepared, err := preparedFromStored(ctx, a.db, saved, ops)
			if err != nil {
				return err
			}
			roots, err := loadSourceRoots(ctx, a.db)
			if err != nil {
				return fmt.Errorf("load sources: %w", err)
			}
			return writeDryRunReport(cmd.OutOrStdout(), saved.ID, prepared, roots)
		},
	}
}

func preparedFromStored(
	ctx context.Context,
	db *storage.DB,
	saved storage.Plan,
	ops []storage.Operation,
) (plan.Prepared, error) {
	planned := make([]plan.PlannedOp, len(ops))
	fileIDs := make([]int64, 0, len(ops))
	for i, op := range ops {
		planned[i] = plan.PlannedOp{
			FileID:   op.FileID,
			SrcPath:  op.SrcPath,
			DstPath:  op.DstPath,
			Op:       plan.OpKind(op.Op),
			Category: plan.Category(op.Category),
		}
		fileIDs = append(fileIDs, op.FileID)
	}
	sizes, err := db.FileSizesByID(ctx, fileIDs)
	if err != nil {
		return plan.Prepared{}, fmt.Errorf("file sizes by id: %w", err)
	}
	return plan.Prepared{
		Options: plan.Options{
			TargetRoot:       saved.TargetRoot,
			Mode:             plan.Mode(saved.Mode),
			LayoutTpl:        saved.LayoutTpl,
			NameTpl:          saved.NameTpl,
			DupPolicy:        plan.DupPolicy(saved.DupPolicy),
			UnsortedPolicy:   plan.UnsortedPolicy(saved.UnsortedPolicy),
			SourceIDs:        saved.SourceIDs,
			ArchiveSourceIDs: saved.ArchiveSourceIDs,
		},
		Result: plan.Result{
			Ops:   planned,
			Stats: plan.Summarize(planned, sizes, saved.CollisionsResolved),
		},
	}, nil
}
