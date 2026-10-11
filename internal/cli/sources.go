package cli

import (
	"database/sql"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

func (a *app) newSourcesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sources",
		Short: "Manage media sources registered in the database",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			list, err := a.db.ListSources(cmd.Context())
			if err != nil {
				return fmt.Errorf("list sources: %w", err)
			}
			return writeSourcesList(cmd.OutOrStdout(), list)
		},
	}
	cmd.AddCommand(a.newSourcesRmCmd())
	return cmd
}

func (a *app) newSourcesRmCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "rm <source>",
		Short: "Remove a source from the database (files on disk are untouched)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			src, err := a.db.ResolveSource(cmd.Context(), args[0])
			if err != nil {
				return fmt.Errorf("resolve source: %w", err)
			}

			fileRows, err := a.db.DeleteSource(cmd.Context(), src.ID)
			if err != nil {
				return fmt.Errorf("delete source: %w", err)
			}

			if _, err := fmt.Fprintf(cmd.OutOrStdout(),
				"Removed source #%d (%s) from the database (%d file row(s), including missing).\n"+
					"Files on disk were not modified.\n",
				src.ID, src.RootPath, fileRows); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
			return nil
		},
	}
}

func writeSourcesList(w io.Writer, list []storage.SourceSummary) error {
	if len(list) == 0 {
		if _, err := fmt.Fprintln(w, "No sources registered."); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		return nil
	}

	if _, err := fmt.Fprintln(w, "FILES = non-missing media rows (missing=0)."); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	if _, err := fmt.Fprintln(tw, "ID\tFILES\tSTATUS\tLAST_SCAN\tROOT"); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	for _, s := range list {
		if _, err := fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\n",
			s.ID, s.FileCount, formatSourceStatus(s.LastScanAt), formatLastScan(s.LastScanAt), s.RootPath); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
	}
	if err := tw.Flush(); err != nil {
		return fmt.Errorf("flush table: %w", err)
	}
	return nil
}

func formatLastScan(t sql.NullTime) string {
	if !t.Valid {
		return "-"
	}
	return t.Time.UTC().Format(time.RFC3339)
}

func formatSourceStatus(t sql.NullTime) string {
	if !t.Valid {
		return "not scanned"
	}
	return "scanned"
}
