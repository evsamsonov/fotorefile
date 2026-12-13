package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

// planRmConfirmer asks the user to confirm plan deletion; injected into
// runPlanRm so the prompt is a dependency rather than a global test hook.
type planRmConfirmer interface {
	Confirm(plan storage.Plan) (bool, error)
}

type huhPlanRmConfirmer struct{}

func (a *app) newPlanRmCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <plan-id>",
		Short: "Remove a saved plan from the database (files on disk are untouched)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPlanRm(cmd, a.db, args[0], yes, huhPlanRmConfirmer{})
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "delete without an interactive confirmation prompt")
	return cmd
}

func runPlanRm(
	cmd *cobra.Command,
	db *storage.DB,
	arg string,
	yes bool,
	confirmer planRmConfirmer,
) error {
	ctx := cmd.Context()
	id, err := parsePlanIDArg(arg)
	if err != nil {
		return err
	}

	// Resolve first so a typo or stale id fails before the confirmation prompt.
	saved, err := db.GetPlan(ctx, id)
	if err != nil {
		return fmt.Errorf("get plan: %w", err)
	}

	out := cmd.OutOrStdout()
	if !yes {
		ok, err := confirmer.Confirm(saved)
		if err != nil {
			return fmt.Errorf("confirm remove: %w", err)
		}
		if !ok {
			if _, err := fmt.Fprintln(out, "Plan removal cancelled; nothing was deleted."); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
			return nil
		}
	}

	if err := db.DeletePlan(ctx, saved.ID); err != nil {
		return fmt.Errorf("delete plan: %w", err)
	}
	if _, err := fmt.Fprintf(out,
		"Removed plan #%d from the database.\n"+
			"Files on disk were not modified; journal history is kept.\n",
		saved.ID); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	return nil
}

func parsePlanIDArg(arg string) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(arg), 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid plan id %q (want a positive integer)", arg)
	}
	return id, nil
}

func (huhPlanRmConfirmer) Confirm(p storage.Plan) (bool, error) {
	var ok bool
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title(fmt.Sprintf("Remove plan #%d?", p.ID)).
				Description(fmt.Sprintf(
					"Target: %s\n"+
						"The plan and its operations are deleted from the database.\n"+
						"Files on disk are not modified; journal history is kept.",
					p.TargetRoot,
				)).
				Affirmative("Yes, remove").
				Negative("Cancel").
				Value(&ok),
		),
	)
	if err := form.Run(); err != nil {
		return false, fmt.Errorf("run form: %w", err)
	}
	return ok, nil
}
