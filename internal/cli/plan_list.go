package cli

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

func (a *app) newPlanListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List saved plans",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			plans, err := a.db.ListPlans(cmd.Context())
			if err != nil {
				return fmt.Errorf("list plans: %w", err)
			}
			return writePlansList(cmd.OutOrStdout(), plans)
		},
	}
}

func writePlansList(w io.Writer, plans []storage.PlanSummary) error {
	if len(plans) == 0 {
		if _, err := fmt.Fprintln(w, "No plans saved."); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		return nil
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "ID\tCREATED\tMODE\tTARGET\tSTATUS\tOPS"); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	for _, p := range plans {
		if _, err := fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%d\n",
			p.ID, formatPlanCreatedAt(p.CreatedAt), p.Mode, p.TargetRoot, p.Status, p.Ops); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
	}
	if err := tw.Flush(); err != nil {
		return fmt.Errorf("flush table: %w", err)
	}
	return nil
}

func formatPlanCreatedAt(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format(time.RFC3339)
}
