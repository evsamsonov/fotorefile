package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/scan"
)

func (a *app) newScanCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "scan <path>",
		Short: "Scan a directory tree and register it as a media source",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			report, err := scan.NewScanner(a.db).Scan(cmd.Context(), args[0], scan.Options{
				ProgressOut: cmd.ErrOrStderr(),
			})
			if err != nil {
				return fmt.Errorf("scan: %w", err)
			}

			if _, err := fmt.Fprint(cmd.OutOrStdout(), report.Format()); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
			return nil
		},
	}
}
