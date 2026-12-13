//go:build unix

package storage

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequireLocalFilesystem_AcceptsTempDir(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "db.sqlite")

	assert.NoError(t, requireLocalFilesystem(dbPath))
}

func TestRequireLocalFilesystem_AcceptsExistingDatabase(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := New(dbPath)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	assert.NoError(t, requireLocalFilesystem(dbPath))
}
