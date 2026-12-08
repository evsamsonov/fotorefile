package storage

import (
	"database/sql"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew_BacksUpAndMigratesOldDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	createV1Database(t, dbPath)
	execSQL(t, dbPath, `INSERT INTO sources (root_path) VALUES ('/Volumes/Keep')`)

	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()

	assertUserVersion(t, db, latestMigrationVersion(t))

	var rootPath string
	require.NoError(t, db.QueryRow(`SELECT root_path FROM sources`).Scan(&rootPath))
	assert.Equal(t, "/Volumes/Keep", rootPath)

	backups, err := filepath.Glob(dbPath + ".bak-v1-*")
	require.NoError(t, err)
	require.Len(t, backups, 1)

	// The backup is the pre-migration database, not an empty file.
	raw := openRaw(t, backups[0])
	var version int
	require.NoError(t, raw.QueryRow("PRAGMA user_version").Scan(&version))
	assert.Equal(t, 1, version)
	require.NoError(t, raw.QueryRow(`SELECT root_path FROM sources`).Scan(&rootPath))
	assert.Equal(t, "/Volumes/Keep", rootPath)
}

func TestNew_RefusesDatabaseNewerThanBinary(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	createV1Database(t, dbPath)
	execSQL(t, dbPath, "PRAGMA user_version = 999", `INSERT INTO sources (root_path) VALUES ('/Volumes/Keep')`)

	latest := latestMigrationVersion(t)

	_, err := New(dbPath)
	require.Error(t, err)
	assert.ErrorContains(t, err, "999")
	assert.ErrorContains(t, err, strconv.Itoa(latest))

	raw := openRaw(t, dbPath)
	var version int
	require.NoError(t, raw.QueryRow("PRAGMA user_version").Scan(&version))
	assert.Equal(t, 999, version)

	var rootPath string
	require.NoError(t, raw.QueryRow(`SELECT root_path FROM sources`).Scan(&rootPath))
	assert.Equal(t, "/Volumes/Keep", rootPath)

	backups, err := filepath.Glob(dbPath + ".bak-*")
	require.NoError(t, err)
	assert.Empty(t, backups)
}

func TestNew_MigrationFailureKeepsVersionAndBackup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	createV1Database(t, dbPath)
	// 0002 adds operations.category; pre-creating it makes that migration fail
	// after the backup has already been written.
	execSQL(t, dbPath, "ALTER TABLE operations ADD COLUMN category TEXT NOT NULL DEFAULT ''")
	execSQL(t, dbPath, `INSERT INTO sources (root_path) VALUES ('/Volumes/Keep')`)

	_, err := New(dbPath)
	require.Error(t, err)
	assert.ErrorContains(t, err, "migrate database")

	raw := openRaw(t, dbPath)
	var version int
	require.NoError(t, raw.QueryRow("PRAGMA user_version").Scan(&version))
	assert.Equal(t, 1, version)

	var rootPath string
	require.NoError(t, raw.QueryRow(`SELECT root_path FROM sources`).Scan(&rootPath))
	assert.Equal(t, "/Volumes/Keep", rootPath)

	backups, err := filepath.Glob(dbPath + ".bak-v1-*")
	require.NoError(t, err)
	assert.Len(t, backups, 1)
}

func createV1Database(t *testing.T, path string) {
	t.Helper()

	script, err := migrationsFS.ReadFile(migrationsDir + "/0001_init.sql")
	require.NoError(t, err)

	statements := statementsOf(string(script))
	statements = append(statements, "PRAGMA user_version = 1")
	execSQL(t, path, statements...)
}

func execSQL(t *testing.T, path string, statements ...string) {
	t.Helper()

	raw := openRaw(t, path)
	for _, stmt := range statements {
		_, err := raw.Exec(stmt)
		require.NoError(t, err, stmt)
	}
}

func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()

	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	return raw
}

// latestMigrationVersion keeps assertions independent of the migration count.
func latestMigrationVersion(t *testing.T) int {
	t.Helper()

	names, err := migrationNames()
	require.NoError(t, err)
	require.NotEmpty(t, names)
	version, err := versionOf(names[len(names)-1])
	require.NoError(t, err)
	return version
}
