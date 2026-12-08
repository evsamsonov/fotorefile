//go:build unix

package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew_BackupFailureSkipsMigration(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory write permissions")
	}

	dbDir := t.TempDir()
	dbPath := filepath.Join(dbDir, "db.sqlite")
	createV1Database(t, dbPath)
	execSQL(t, dbPath, `INSERT INTO sources (root_path) VALUES ('/Volumes/Keep')`)

	// The lock file must already exist: a read-only directory would otherwise
	// fail lock creation before the backup is attempted.
	require.NoError(t, os.WriteFile(dbPath+".lock", nil, 0o600))
	require.NoError(t, os.Chmod(dbDir, 0o500))
	t.Cleanup(func() { _ = os.Chmod(dbDir, 0o700) })

	_, err := New(dbPath)
	require.Error(t, err)
	assert.ErrorContains(t, err, "back up database")

	require.NoError(t, os.Chmod(dbDir, 0o700))

	raw := openRaw(t, dbPath)
	var version int
	require.NoError(t, raw.QueryRow("PRAGMA user_version").Scan(&version))
	assert.Equal(t, 1, version)

	var rootPath string
	require.NoError(t, raw.QueryRow(`SELECT root_path FROM sources`).Scan(&rootPath))
	assert.Equal(t, "/Volumes/Keep", rootPath)

	backups, err := filepath.Glob(dbPath + ".bak-*")
	require.NoError(t, err)
	assert.Empty(t, backups)
}
