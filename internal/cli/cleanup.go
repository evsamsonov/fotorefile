package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/cleanup"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

// cleanupConfirmer asks the user to confirm a deletion; injected so the
// command's prompt is a dependency rather than a global test hook.
type cleanupConfirmer interface {
	Confirm(readyCount int) (bool, error)
}

type huhCleanupConfirmer struct{}

func (a *app) newCleanupCmd() *cobra.Command {
	var (
		yes    bool
		dryRun bool
	)
	cmd := &cobra.Command{
		Use:   "cleanup",
		Short: "Delete confirmed duplicates after a successful layout",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			confirmer := a.cleanupConfirm
			if confirmer == nil {
				confirmer = newCleanupConfirmer(cmd)
			}
			return runCleanup(cmd, a.db, yes, dryRun, confirmer)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "delete without an interactive confirmation prompt")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the report and exit without confirming or deleting")
	return cmd
}

func runCleanup(
	cmd *cobra.Command,
	db *storage.DB,
	yes bool,
	dryRun bool,
	confirmer cleanupConfirmer,
) error {
	ctx := cmd.Context()
	builder := cleanup.NewBuilder(db)

	report, err := builder.BuildReport(ctx)
	if err != nil {
		return fmt.Errorf("build report: %w", err)
	}

	out := cmd.OutOrStdout()
	if _, err := fmt.Fprint(out, report.Format()); err != nil {
		return fmt.Errorf("write output: %w", err)
	}

	if dryRun {
		if _, err := fmt.Fprintln(out, "\nDry run: no files were deleted."); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		return nil
	}

	ready := report.ReadyCount()
	if ready == 0 {
		if _, err := fmt.Fprintln(out, "\nNothing to delete."); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		return nil
	}

	if !yes {
		ok, err := confirmer.Confirm(ready)
		if err != nil {
			return fmt.Errorf("confirm cleanup: %w", err)
		}
		if !ok {
			if _, err := fmt.Fprintln(out, "\nCleanup cancelled; no files were deleted."); err != nil {
				return fmt.Errorf("write output: %w", err)
			}
			return nil
		}
	}

	result, err := builder.Delete(ctx, report)
	if err != nil {
		return fmt.Errorf("delete: %w", err)
	}
	if _, err := fmt.Fprint(out, "\n"+result.Format()); err != nil {
		return fmt.Errorf("write output: %w", err)
	}
	if result.Errors > 0 {
		return fmt.Errorf("cleanup finished with %d delete error(s)", result.Errors)
	}
	if result.JournalErrors > 0 {
		return fmt.Errorf("cleanup finished with %d deletion(s) not journaled", result.JournalErrors)
	}
	return nil
}

// newCleanupConfirmer keeps the interactive huh form for terminals and falls
// back to a plain line prompt otherwise, so cleanup driving from a script (no
// TTY) neither renders a form nor hangs.
func newCleanupConfirmer(cmd *cobra.Command) cleanupConfirmer {
	if isTerminalReader(cmd.InOrStdin()) && isTerminalWriter(cmd.OutOrStdout()) {
		return huhCleanupConfirmer{}
	}
	return lineCleanupConfirmer{in: cmd.InOrStdin(), out: cmd.OutOrStdout()}
}

func isTerminalReader(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && isatty.IsTerminal(f.Fd())
}

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && isatty.IsTerminal(f.Fd())
}

// lineCleanupConfirmer reads one line from in: "y"/"yes" (case-insensitive)
// confirms, anything else — including EOF — cancels.
type lineCleanupConfirmer struct {
	in  io.Reader
	out io.Writer
}

func (c lineCleanupConfirmer) Confirm(readyCount int) (bool, error) {
	if c.out != nil {
		if _, err := fmt.Fprintf(c.out, "Delete %d file(s)? [y/N] ", readyCount); err != nil {
			return false, fmt.Errorf("write prompt: %w", err)
		}
	}

	answer, err := bufio.NewReader(c.in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("read confirmation: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}

func (huhCleanupConfirmer) Confirm(readyCount int) (bool, error) {
	var ok bool
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Delete confirmed duplicates?").
				Description(fmt.Sprintf(
					"%d file(s) passed re-verification and are ready to delete.", readyCount,
				)).
				Affirmative("Yes, delete").
				Negative("Cancel").
				Value(&ok),
		),
	)
	if err := form.Run(); err != nil {
		return false, fmt.Errorf("run form: %w", err)
	}
	return ok, nil
}
