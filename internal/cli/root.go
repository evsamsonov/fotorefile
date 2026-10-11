// Package cli is the fotorefile command-line interface: root command, global flags, subcommands.
package cli

import (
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
}

// Execute closes the database after cobra returns: cobra does not own the connection.
func Execute() error {
	a := &app{}
	err := a.newRootCmd().Execute()
	a.close()
	if err != nil {
		return fmt.Errorf("execute: %w", err)
	}
	return nil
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
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(_ *cobra.Command, _ []string) error {
			slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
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
