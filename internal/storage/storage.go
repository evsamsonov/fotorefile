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
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

const migrationsDir = "migrations"

const (
	// lockTimeout bounds how long a second process waits for the database lock
	// before reporting a busy database; long enough to outlast a short scan
	// pause, short enough to keep the command interactive.
	lockTimeout    = 2 * time.Second
	lockRetryDelay = 50 * time.Millisecond
)

// errDatabaseInUse marks the "another process holds the lock" failure so tests
// and callers can distinguish it from an I/O error on the lock file.
var errDatabaseInUse = errors.New("another fotorefile is using this database")

func init() {
	// modernc.org/sqlite registers as "sqlite"; sqlx's default map only has "sqlite3".
	sqlx.BindDriver("sqlite", sqlx.QUESTION)
}

// DB is the SQLite state store. Persistence operations are methods on DB
// so callers do not thread a *sql.DB through every call.
type DB struct {
	*sqlx.DB
	lock *flock.Flock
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
//
// New refuses a path on a known network filesystem before anything is created:
// SQLite and flock are unsafe there, and the failed open is not actionable.
//
// New takes an exclusive lock on "<path>.lock" before SQLite is opened: every
// command may migrate, so a shared/read-only mode would still let two processes
// apply one plan concurrently. The lock file stays on disk after Close; the
// kernel drops the lock when the process dies.
func New(path string) (*DB, error) {
	if err := requireLocalFilesystem(path); err != nil {
		return nil, err
	}

	if dir := filepath.Dir(path); dir != "." && dir != "" {
		// Only directories created here get 0700; MkdirAll leaves an existing
		// directory's mode alone.
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create database directory %q: %w", dir, err)
		}
	}

	lock := flock.New(path + ".lock")
	if err := acquireLock(lock, path); err != nil {
		_ = lock.Unlock()
		return nil, err
	}

	// A database created by this open holds no data, so the initial schema
	// migrations have nothing to back up; an existing one may. Stat after the
	// lock so another process cannot create the file between the check and open.
	existedBefore := fileExists(path)

	sqlDB, err := sqlx.Open("sqlite", path)
	if err != nil {
		_ = lock.Unlock()
		return nil, fmt.Errorf("open database %q: %w", path, err)
	}
	sqlDB.SetMaxOpenConns(1)

	db, err := openDatabase(sqlDB, path, existedBefore)
	if err != nil {
		_ = lock.Unlock()
		return nil, err
	}

	db.lock = lock
	return db, nil
}

// Close releases the SQLite connection, then the process lock. The sqlx handle
// stays in place (calling methods after Close returns a "database is closed"
// error rather than panicking), so double close must be harmless.
func (db *DB) Close() error {
	if db == nil {
		return nil
	}

	var err error
	if db.DB != nil {
		err = db.DB.Close()
	}
	if db.lock != nil {
		err = errors.Join(err, db.lock.Unlock())
		db.lock = nil
	}
	return err
}

func openDatabase(sqlDB *sqlx.DB, path string, existedBefore bool) (*DB, error) {
	if err := initConn(sqlDB); err != nil {
		return nil, errors.Join(err, sqlDB.Close())
	}

	if err := migrate(sqlDB, path, existedBefore); err != nil {
		return nil, errors.Join(fmt.Errorf("migrate database %q: %w", path, err), sqlDB.Close())
	}

	if err := chmodDatabase(path); err != nil {
		return nil, errors.Join(err, sqlDB.Close())
	}

	return &DB{DB: sqlDB}, nil
}

// acquireLock waits up to lockTimeout for another process to release the lock.
func acquireLock(lock *flock.Flock, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), lockTimeout)
	defer cancel()

	locked, err := lock.TryLockContext(ctx, lockRetryDelay)
	if err != nil {
		// Only a timeout means the database is busy; an error opening the lock
		// file must keep its own message.
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return fmt.Errorf("%w %q: %w", errDatabaseInUse, path, err)
		}
		return fmt.Errorf("lock database %q: %w", path, err)
	}
	if !locked {
		return fmt.Errorf("%w %q", errDatabaseInUse, path)
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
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
// so a failure never leaves the schema at a half-applied version. A database
// written by a newer binary is refused untouched, and an existing database is
// copied before the first pending migration so a failed upgrade can be undone.
// Released migration files are never edited; schema changes get a new file.
func migrate(db *sqlx.DB, path string, existedBefore bool) error {
	names, err := migrationNames()
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("no embedded migrations")
	}

	latest, err := versionOf(names[len(names)-1])
	if err != nil {
		return err
	}

	var current int
	if err := db.QueryRow("PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	if current > latest {
		return fmt.Errorf(
			"database schema version %d is newer than the latest supported version %d",
			current,
			latest,
		)
	}
	if current == latest {
		return nil
	}

	// A brand-new database holds no data yet, so its initial schema does not
	// need a backup; an existing file may contain the user's only state.
	if existedBefore {
		if err := createBackup(path, current); err != nil {
			return fmt.Errorf("back up database: %w", err)
		}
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

// createBackup writes a plain file copy of the database as it is right before
// migrations run. WAL is not handled separately: the project never enables it,
// and the copy is only a restore point for a schema change.
func createBackup(dbPath string, version int) (err error) {
	backupPath := fmt.Sprintf(
		"%s.bak-v%d-%s",
		dbPath,
		version,
		time.Now().UTC().Format("20060102T150405Z"),
	)

	src, err := os.Open(dbPath)
	if err != nil {
		return fmt.Errorf("open database %q: %w", dbPath, err)
	}
	defer func() { err = errors.Join(err, src.Close()) }()

	dst, err := os.OpenFile(backupPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create backup %q: %w", backupPath, err)
	}
	defer func() { err = errors.Join(err, dst.Close()) }()

	if _, err := io.Copy(dst, src); err != nil {
		return fmt.Errorf("copy into backup %q: %w", backupPath, err)
	}
	if err := dst.Sync(); err != nil {
		return fmt.Errorf("sync backup %q: %w", backupPath, err)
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
	tx, err := db.BeginTxx(context.Background(), nil)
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

	// The archive inventory migration seeds rows from saved plans in Go within
	// the same transaction, so a failure rolls back the tables and version too.
	if version == 4 {
		if err = seedArchiveInventory(context.Background(), tx); err != nil {
			return fmt.Errorf("seed archive inventory: %w", err)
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
