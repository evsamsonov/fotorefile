//go:build unix

package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew_SetsOwnerOnlyPermissions(t *testing.T) {
	dbDir := filepath.Join(t.TempDir(), "created", ".fotorefile")
	dbPath := filepath.Join(dbDir, "db.sqlite")

	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()

	dirInfo, err := os.Stat(dbDir)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())

	fileInfo, err := os.Stat(dbPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fileInfo.Mode().Perm())
}

func TestNew_KeepsExistingDirectoryMode(t *testing.T) {
	dbDir := filepath.Join(t.TempDir(), "existing")
	require.NoError(t, os.Mkdir(dbDir, 0o755))
	require.NoError(t, os.Chmod(dbDir, 0o755))

	before, err := os.Stat(dbDir)
	require.NoError(t, err)

	dbPath := filepath.Join(dbDir, "db.sqlite")
	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()

	after, err := os.Stat(dbDir)
	require.NoError(t, err)
	assert.Equal(t, before.Mode().Perm(), after.Mode().Perm())

	fileInfo, err := os.Stat(dbPath)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), fileInfo.Mode().Perm())
}
