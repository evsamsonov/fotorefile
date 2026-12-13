package cli

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/apply"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

func (a *app) newApplyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "apply [plan-id]",
		Short: `Execute the plan produced by "plan"`,
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			planID, err := resolveApplyPlanID(cmd, a.db, args)
			if err != nil {
				return err
			}

			report, err := apply.NewApplier(a.db).Apply(cmd.Context(), planID, apply.Options{
				ProgressOut: cmd.ErrOrStderr(),
			})
			if err != nil {
				return fmt.Errorf("apply plan: %w", err)
			}

			if _, err := fmt.Fprint(cmd.OutOrStdout(), report.Format()); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
			if report.Errors > 0 {
				noun := "operations"
				if report.Errors == 1 {
					noun = "operation"
				}
				return fmt.Errorf(
					"%d %s failed; re-run apply to retry",
					report.Errors,
					noun,
				)
			}
			return nil
		},
	}
}

func resolveApplyPlanID(cmd *cobra.Command, db *storage.DB, args []string) (int64, error) {
	ctx := cmd.Context()

	if len(args) == 1 {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			return 0, fmt.Errorf("invalid plan id %q", args[0])
		}
		if _, err := db.GetPlan(ctx, id); err != nil {
			return 0, fmt.Errorf("get plan: %w", err)
		}
		return id, nil
	}

	// Without an explicit ID, apply resumes the latest plan with pending work,
	// not merely the latest plan row.
	saved, err := db.LatestPendingPlan(ctx)
	if err != nil {
		if errors.Is(err, storage.ErrPlanNotFound) {
			return 0, fmt.Errorf("%w; create one with `fotorefile plan` or pass an explicit plan id", err)
		}
		return 0, fmt.Errorf("latest pending plan: %w", err)
	}
	return saved.ID, nil
}
