package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

func (a *app) newPlanExportCmd() *cobra.Command {
	var (
		format string
		output string
	)
	cmd := &cobra.Command{
		Use:   "export [plan-id]",
		Short: "Export plan operations (TSV: src, dst, op, category)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.ToLower(format) != "tsv" {
				return fmt.Errorf("unsupported format %q (want tsv)", format)
			}
			ctx := cmd.Context()
			arg := ""
			if len(args) > 0 {
				arg = args[0]
			}
			id, err := resolvePlanID(ctx, a.db, arg)
			if err != nil {
				return err
			}
			if _, err := a.db.GetPlan(ctx, id); err != nil {
				return fmt.Errorf("get plan: %w", err)
			}
			ops, err := a.db.ListOperations(ctx, id)
			if err != nil {
				return fmt.Errorf("list operations: %w", err)
			}

			out := cmd.OutOrStdout()
			closer := io.Closer(nil)
			if output != "" && output != "-" {
				f, err := os.Create(output)
				if err != nil {
					return fmt.Errorf("create export file: %w", err)
				}
				out = f
				closer = f
			}
			err = writeOpsTSV(out, ops)
			if closer != nil {
				if cerr := closer.Close(); err == nil {
					err = cerr
				}
			}
			return err
		},
	}
	cmd.Flags().StringVar(&format, "format", "tsv", "export format (tsv)")
	cmd.Flags().StringVarP(&output, "output", "o", "", "output file (default: stdout)")
	return cmd
}

func writeOpsTSV(w io.Writer, ops []storage.Operation) error {
	if _, err := fmt.Fprintln(w, "src\tdst\top\tcategory"); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	for _, op := range ops {
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
			tsvField(op.SrcPath), tsvField(op.DstPath), tsvField(op.Op), tsvField(op.Category)); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
	}
	return nil
}

func tsvField(s string) string {
	return strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s)
}
