package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

func TestVersion_PrintsBuildInfoWithoutOpeningDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	out, err := runCLI(t, "--db", dbPath, "--version")
	require.NoError(t, err)
	assertContains(t, out, version, commit, date)
	assert.NoFileExists(t, dbPath)
}

func TestVerbose_EnablesDebugLogs(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	quiet, err := runCLI(t, "--db", dbPath, "sources")
	require.NoError(t, err)
	assert.NotContains(t, quiet, "level=DEBUG")

	verbose, err := runCLI(t, "--db", dbPath, "--verbose", "sources")
	require.NoError(t, err)
	assertContains(t, verbose, "level=DEBUG", "Verbose logging enabled")
}

func TestApply_CancelledContextLeavesPlanPending(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	srcRoot := filepath.Join(t.TempDir(), "src")
	target := filepath.Join(t.TempDir(), "archive")

	src := filepath.Join(srcRoot, "a", "IMG_20190412_143059.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(src), 0o755))
	require.NoError(t, os.WriteFile(src, applyMinimalJPEG, 0o644))

	_, err := runCLI(t, "--db", dbPath, "scan", srcRoot)
	require.NoError(t, err)

	db := openTestDB(t, dbPath)
	srcs, err := db.ListSources(context.Background())
	_ = db.Close()
	require.NoError(t, err)
	require.Len(t, srcs, 1)

	_, err = runCLI(t, moveNonInteractiveArgs(dbPath, srcs[0].ID, target)...)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	a := &app{}
	t.Cleanup(a.close)
	root := a.newRootCmd()
	root.SetArgs([]string{"--db", dbPath, "apply"})
	err = root.ExecuteContext(ctx)
	a.close()
	require.Error(t, err)
	assert.ErrorIs(t, err, context.Canceled)

	db = openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	saved, _ := mustLatestOps(t, db)
	assert.Equal(t, storage.PlanStatusPending, saved.Status)
	assert.FileExists(t, src)
}
