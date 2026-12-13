// Package cli is the fotorefile command-line interface: root command, global flags, subcommands.
package cli

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

const defaultDBRelPath = ".fotorefile/db.sqlite"

// app owns process-wide CLI dependencies for one Execute invocation.
type app struct {
	dbPath         string
	db             *storage.DB
	cleanupConfirm cleanupConfirmer
	verbose        bool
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
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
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

	root.PersistentFlags().StringVar(&a.dbPath, "db", defaultDBPath(), "path to the SQLite state database")
	root.PersistentFlags().BoolVarP(&a.verbose, "verbose", "v", false, "enable debug logging")

	root.AddCommand(
		a.newScanCmd(),
		a.newPlanCmd(),
		a.newApplyCmd(),
		a.newCleanupCmd(),
		a.newSourcesCmd(),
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
