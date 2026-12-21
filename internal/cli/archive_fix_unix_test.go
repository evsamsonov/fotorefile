//go:build unix

package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

func TestApply_UnreadablePlacedCopyIsNotCommittedAsPresent(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based read failure is not reproducible as root")
	}
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")
	srcPath := writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	args := []string{
		"--db", dbPath, "plan",
		"--source", strconv.FormatInt(srcID, 10),
		"--archive", archive,
		"--mode", "move",
		"--layout", "year-month",
		"--name", "datetime-orig",
		"--dup-policy", "keep-in-place",
		"--unsorted-policy", "unsorted-dir",
		"--yes",
	}
	out, err := runCLI(t, args...)
	require.NoError(t, err, out)

	require.NoError(t, os.Chmod(srcPath, 0o000))
	t.Cleanup(func() { _ = os.Chmod(srcPath, 0o644) })

	_, err = runCLI(t, "--db", dbPath, "apply")
	require.Error(t, err)

	db := openTestDB(t, dbPath)
	var journalCount, inventoryCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM journal`).Scan(&journalCount))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM archive_files`).Scan(&inventoryCount))
	require.NoError(t, db.Close())
	assert.Zero(t, journalCount)
	assert.Zero(t, inventoryCount)

	ops, err := latestPlanOps(t, dbPath)
	require.NoError(t, err)
	require.Len(t, ops, 1)
	assert.Equal(t, storage.OpStatusError, ops[0].Status)
}
