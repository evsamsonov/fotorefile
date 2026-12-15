package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/inventory"
	"github.com/evsamsonov/fotorefile/internal/storage"
	"github.com/evsamsonov/fotorefile/internal/ui"
)

func (a *app) newArchiveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "archive",
		Short: "Inspect and repair archive inventory",
		Args:  usageNoArgs,
	}
	cmd.AddCommand(a.newArchiveListCmd())
	cmd.AddCommand(a.newArchiveVerifyCmd())
	return cmd
}

func (a *app) newArchiveListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List tracked archives with file count, size and inventory state",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) > 0 {
				return UsageErrorf("archive list takes no arguments; got %q", strings.Join(args, " "))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			summaries, err := a.db.ListArchiveSummaries(cmd.Context())
			if err != nil {
				return fmt.Errorf("list archives: %w", err)
			}
			opts := a.archiveRenderOptions(cmd)
			return renderArchiveList(cmd.OutOrStdout(), summaries, opts)
		},
	}
}

func (a *app) newArchiveVerifyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "verify <path>",
		Short: "Reconcile archive inventory with files on disk without modifying files",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return UsageErrorf("archive verify requires exactly one <path> argument")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			report, err := inventory.New(a.db).Verify(cmd.Context(), args[0])
			if err != nil {
				return fmt.Errorf("verify archive: %w", err)
			}
			opts := a.archiveRenderOptions(cmd)
			return renderArchiveVerify(cmd.OutOrStdout(), cmd.ErrOrStderr(), report, opts)
		},
	}
}

type archiveRenderOptions struct {
	Terminal    bool
	Color       bool
	StderrColor bool
	Verbose     bool
	Quiet       bool
}

func (a *app) archiveRenderOptions(cmd *cobra.Command) archiveRenderOptions {
	stdoutTerminal := isTerminalWriter(cmd.OutOrStdout())
	stderrTerminal := isTerminalWriter(cmd.ErrOrStderr())
	return archiveRenderOptions{
		Terminal:    stdoutTerminal,
		Color:       ui.ColorEnabled(stdoutTerminal, a.noColor),
		StderrColor: ui.ColorEnabled(stderrTerminal, a.noColor),
		Verbose:     a.verbose,
		Quiet:       a.quiet,
	}
}

func archiveInventoryState(s storage.ArchiveSummary) string {
	var parts []string
	if s.Missing > 0 {
		parts = append(parts, ui.Count(s.Missing, "missing", "missing"))
	}
	if s.Unverified > 0 {
		parts = append(parts, ui.Count(s.Unverified, "unverified", "unverified"))
	}
	if s.Changed > 0 {
		parts = append(parts, ui.Count(s.Changed, "changed", "changed"))
	}
	if s.Conflict > 0 {
		parts = append(parts, ui.Count(s.Conflict, "conflict", "conflict"))
	}
	if len(parts) == 0 {
		return "ok"
	}
	return "needs verify: " + strings.Join(parts, ", ")
}

func renderArchiveList(
	w io.Writer,
	summaries []storage.ArchiveSummary,
	opts archiveRenderOptions,
) error {
	if len(summaries) == 0 {
		if opts.Terminal && !opts.Quiet {
			if _, err := fmt.Fprintln(w, "No archives tracked"); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
		}
		return nil
	}

	if !opts.Terminal || opts.Quiet {
		for _, item := range summaries {
			if _, err := fmt.Fprintf(w, "%s\t%d\t%s\t%s\n",
				ui.EscapeControl(item.RootPath),
				item.Files,
				ui.FormatBytes(item.Bytes),
				archiveInventoryState(item),
			); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
		}
		return nil
	}

	rows := make([][]string, 0, len(summaries))
	for _, item := range summaries {
		state := archiveInventoryState(item)
		rendered := ui.Colorize("✓ ok", ui.ANSIGreen, opts.Color)
		if state != "ok" {
			rendered = ui.Colorize("⚠ "+state, ui.ANSIYellow, opts.Color)
		}
		rows = append(rows, []string{
			ui.EscapeControl(item.RootPath),
			fmt.Sprintf("%d", item.Files),
			ui.FormatBytes(item.Bytes),
			rendered,
		})
	}
	lines := ui.Table([]string{"PATH", "FILES", "SIZE", "STATE"}, rows)
	for _, line := range lines {
		if _, err := fmt.Fprintln(w, line); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
	}
	return nil
}

func renderArchiveVerify(
	stdout io.Writer,
	stderr io.Writer,
	report inventory.VerifyReport,
	opts archiveRenderOptions,
) error {
	if opts.Quiet {
		line := fmt.Sprintf(
			"Archive verified: %s (inventory=%d confirmed=%d added=%d updated=%d missing=%d changed=%d recomputed=%d) in %s\n",
			ui.EscapeControl(report.Archive.RootPath),
			report.Inventory,
			report.Confirmed,
			report.Added,
			report.Updated,
			report.Missing,
			report.Changed,
			report.Hashes,
			ui.FormatDuration(report.Duration),
		)
		if _, err := io.WriteString(stdout, line); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		return nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Archive: %s\n", ui.EscapeControl(report.Archive.RootPath))
	fmt.Fprintf(&b, "Inventory: %d files\n", report.Inventory)
	fmt.Fprintf(&b, "Confirmed: %d\n", report.Confirmed)
	fmt.Fprintf(&b, "Added: %d\n", report.Added)
	fmt.Fprintf(&b, "Updated: %d\n", report.Updated)
	fmt.Fprintf(&b, "Missing: %d\n", report.Missing)
	fmt.Fprintf(&b, "Changed: %d\n", report.Changed)
	fmt.Fprintf(&b, "Conflicts: %d\n", report.Conflicts)
	fmt.Fprintf(&b, "Hashes recomputed: %d\n", report.Hashes)
	fmt.Fprintf(&b, "Duration: %s\n", ui.FormatDuration(report.Duration))
	if _, err := io.WriteString(stdout, b.String()); err != nil {
		return fmt.Errorf("write output: %w", err)
	}

	issues := report.Issues
	if !opts.Verbose && len(issues) > 10 {
		issues = issues[:10]
	}
	var d strings.Builder
	if len(issues) > 0 {
		d.WriteString("Needs attention:\n")
		for _, issue := range issues {
			label, color := verifyIssueLabel(issue.Kind)
			label = ui.Colorize(label, color, opts.StderrColor)
			fmt.Fprintf(
				&d,
				"  %s  %s  %s\n",
				label,
				ui.EscapeControl(issue.Path),
				ui.EscapeControl(issue.Reason),
			)
		}
		if !opts.Verbose && len(report.Issues) > len(issues) {
			fmt.Fprintf(&d, "  shown %d of %d\n", len(issues), len(report.Issues))
		}
	}
	d.WriteString("Next: review the archive with `fotorefile archive list`.\n")
	if _, err := io.WriteString(stderr, d.String()); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	return nil
}

func verifyIssueLabel(kind string) (string, string) {
	switch kind {
	case inventory.IssueChanged:
		return "⚠ changed", ui.ANSIRed
	case inventory.IssueMissing:
		return "⚠ missing", ui.ANSIYellow
	case inventory.IssueConflict:
		return "⚠ conflict", ui.ANSIRed
	case inventory.IssueAdded:
		return "+ added", ui.ANSIGreen
	case inventory.IssueUpdated:
		return "~ updated", ui.ANSICyan
	default:
		return "• " + kind, ui.ANSIReset
	}
}
