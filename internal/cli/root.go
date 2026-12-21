// Package cli is the fotorefile command-line interface: root command, global flags, subcommands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

const defaultDBRelPath = ".fotorefile/db.sqlite"

// UsageError marks invalid command-line usage, which maps to exit code 2.
type UsageError struct {
	Err error
}

func (e *UsageError) Error() string { return e.Err.Error() }
func (e *UsageError) Unwrap() error { return e.Err }

// UsageErrorf wraps a formatted message as a usage error.
func UsageErrorf(format string, args ...any) error {
	return &UsageError{Err: fmt.Errorf(format, args...)}
}

// usageNoArgs wraps Cobra's unknown-command/extra-argument dispatch error in
// UsageError so exit code 2 comes from the error type, not message parsing.
func usageNoArgs(cmd *cobra.Command, args []string) error {
	if err := cobra.NoArgs(cmd, args); err != nil {
		return &UsageError{Err: err}
	}
	return nil
}

// ExitCode maps an execution error to the stable CLI exit codes: 0 success,
// 2 invalid usage, 1 runtime failure.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if _, ok := errors.AsType[*UsageError](err); ok {
		return 2
	}
	return 1
}

// app owns process-wide CLI dependencies for one Execute invocation.
type app struct {
	dbPath         string
	db             *storage.DB
	cleanupConfirm cleanupConfirmer
	verbose        bool
	quiet          bool
	noColor        bool
}

// ExecuteContext runs the CLI with ctx. Cancelling ctx stops long commands;
// command implementations leave pending work resumable.
func ExecuteContext(ctx context.Context) error {
	a := &app{}
	err := a.newRootCmd().ExecuteContext(ctx)
	a.close()
	if err != nil {
		return fmt.Errorf("execute: %w", err)
	}
	return nil
}

// Execute is ExecuteContext without cancellation.
func Execute() error {
	return ExecuteContext(context.Background())
}

func (a *app) close() {
	if a.db == nil {
		return
	}
	if err := a.db.Close(); err != nil {
		slog.Error("Failed to close database", slog.Any("error", err))
	}
	a.db = nil
}

func (a *app) newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "fotorefile",
		Short:         "Organize a photo/video archive: scan, plan, apply, cleanup",
		Version:       versionString(),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Parent() == nil && len(args) == 0 {
				// Running the root without a subcommand only prints help.
				return nil
			}
			if err := validateEarlyUsage(cmd); err != nil {
				return err
			}
			level := slog.LevelInfo
			if a.verbose {
				level = slog.LevelDebug
			}
			slog.SetDefault(slog.New(slog.NewTextHandler(cmd.ErrOrStderr(), &slog.HandlerOptions{Level: level})))
			if a.verbose {
				slog.Debug("Verbose logging enabled")
			}
			db, err := storage.New(a.dbPath)
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			if a.db != nil {
				_ = a.db.Close()
			}
			a.db = db
			return nil
		},
	}

	root.Args = usageNoArgs
	root.PersistentFlags().StringVar(&a.dbPath, "db", defaultDBPath(), "path to the SQLite state database")
	root.PersistentFlags().BoolVarP(&a.verbose, "verbose", "v", false, "enable debug logging")
	root.PersistentFlags().BoolVarP(&a.quiet, "quiet", "q", false, "show only errors and the final result")
	root.PersistentFlags().BoolVar(&a.noColor, "no-color", false, "disable colored output")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &UsageError{Err: err}
	})

	root.AddCommand(
		a.newScanCmd(),
		a.newPlanCmd(),
		a.newApplyCmd(),
		a.newCleanupCmd(),
		a.newSourcesCmd(),
		a.newArchiveCmd(),
	)

	return root
}

// defaultDBPath warns on stderr, not slog, when home cannot be resolved:
// the logger is only configured once the command runs.
func defaultDBPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		_, _ = fmt.Fprintf(
			os.Stderr,
			"warning: could not resolve home directory, falling back to %q: %v\n",
			defaultDBRelPath,
			err,
		)
		return defaultDBRelPath
	}
	return filepath.Join(home, defaultDBRelPath)
}
