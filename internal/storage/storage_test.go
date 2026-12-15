package storage

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew_ReopeningIsIdempotentAndPreservesData(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	db, err := New(dbPath)
	require.NoError(t, err)

	res, err := db.Exec(`INSERT INTO sources (root_path) VALUES (?)`, "/Volumes/DiskA")
	require.NoError(t, err)
	id, err := res.LastInsertId()
	require.NoError(t, err)

	require.NoError(t, db.Close())

	db2, err := New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db2.Close() })

	var rootPath string
	err = db2.QueryRow(`SELECT root_path FROM sources WHERE id = ?`, id).Scan(&rootPath)
	require.NoError(t, err)
	assert.Equal(t, "/Volumes/DiskA", rootPath)

	assertUserVersion(t, db2, latestMigrationVersion(t))
}

func assertUserVersion(t *testing.T, db *DB, want int) {
	t.Helper()

	var got int
	require.NoError(t, db.QueryRow("PRAGMA user_version").Scan(&got))
	assert.Equal(t, want, got)
}
