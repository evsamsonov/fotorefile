// Package storage owns the SQLite state database. The database is a
// process cache, not a source of truth for user data: it can always be
// rebuilt by rescanning.
package storage

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const migrationsDir = "migrations"

func init() {
	// modernc.org/sqlite registers as "sqlite"; sqlx's default map only has "sqlite3".
	sqlx.BindDriver("sqlite", sqlx.QUESTION)
}

// DB is the SQLite state store. Persistence operations are methods on DB
// so callers do not thread a *sql.DB through every call.
type DB struct {
	*sqlx.DB
}

// New opens the SQLite state database at path and applies pending migrations.
//
// Opening an already up-to-date database is idempotent: no migration is
// re-applied and no existing data is touched. Schema versioning is tracked
// with SQLite's built-in "PRAGMA user_version", so no external migration
// library or metadata table is required.
//
// A single pooled connection avoids SQLITE_BUSY (one writer) and keeps
// per-connection PRAGMAs (foreign_keys, busy_timeout) applied.
func New(path string) (*DB, error) {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create database directory %q: %w", dir, err)
		}
	}

	sqlDB, err := sqlx.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open database %q: %w", path, err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := initConn(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	if err := migrate(sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("migrate database %q: %w", path, err)
	}

	return &DB{DB: sqlDB}, nil
}

func initConn(db *sqlx.DB) error {
	if err := db.Ping(); err != nil {
		return fmt.Errorf("connect to database: %w", err)
	}
	if _, err := db.Exec("PRAGMA foreign_keys = ON"); err != nil {
		return fmt.Errorf("enable foreign_keys pragma: %w", err)
	}
	// 5000 is milliseconds. Wait for a busy writer instead of failing with SQLITE_BUSY.
	if _, err := db.Exec("PRAGMA busy_timeout = 5000"); err != nil {
		return fmt.Errorf("set busy_timeout pragma: %w", err)
	}
	return nil
}

// Each migration runs in its own transaction that also bumps user_version,
// so a failure never leaves the schema at a half-applied version.
func migrate(db *sqlx.DB) error {
	names, err := migrationNames()
	if err != nil {
		return err
	}

	var current int
	if err := db.QueryRow("PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	for _, name := range names {
		version, err := versionOf(name)
		if err != nil {
			return err
		}
		if version <= current {
			continue
		}

		script, err := migrationsFS.ReadFile(migrationsDir + "/" + name)
		if err != nil {
			return fmt.Errorf("read migration %q: %w", name, err)
		}

		if err := applyMigration(db, string(script), version); err != nil {
			return fmt.Errorf("apply migration %q: %w", name, err)
		}
	}

	return nil
}

// Lexicographic file-name order is version order because of the "NNNN_" prefix.
func migrationNames() ([]string, error) {
	entries, err := migrationsFS.ReadDir(migrationsDir)
	if err != nil {
		return nil, fmt.Errorf("read embedded migrations: %w", err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	return names, nil
}

func versionOf(name string) (int, error) {
	prefix, _, ok := strings.Cut(name, "_")
	if !ok {
		return 0, fmt.Errorf("migration %q does not follow the <version>_<name>.sql convention", name)
	}
	version, err := strconv.Atoi(prefix)
	if err != nil {
		return 0, fmt.Errorf("parse version of migration %q: %w", name, err)
	}
	return version, nil
}

func applyMigration(db *sqlx.DB, script string, version int) (err error) {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()

	for _, stmt := range statementsOf(script) {
		if _, err = tx.Exec(stmt); err != nil {
			return fmt.Errorf("exec statement %q: %w", stmt, err)
		}
	}

	// PRAGMA user_version participates in the surrounding transaction, so
	// it only takes effect together with the schema change above.
	if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return fmt.Errorf("set schema version to %d: %w", version, err)
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// Naive ";" split is enough: migrations are our SQL, with no user input
// and no semicolons inside string literals or trigger bodies.
func statementsOf(script string) []string {
	parts := strings.Split(script, ";")
	statements := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		statements = append(statements, part)
	}
	return statements
}

func (db *DB) queryIn(ctx context.Context, query string, slice any) (*sql.Rows, error) {
	q, args, err := sqlx.In(query, slice)
	if err != nil {
		return nil, fmt.Errorf("build in query: %w", err)
	}
	rows, err := db.QueryContext(ctx, db.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}
	return rows, nil
}
