package cli

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/apply"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

// Simulates apply killed after the filesystem move but before the DB update.
func TestApply_ResumeAfterSimulatedInterruption(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	srcRoot := filepath.Join(t.TempDir(), "src")
	target := filepath.Join(t.TempDir(), "archive")

	srcs, payloads := seedResumeSourceFiles(t, srcRoot)

	_, err := runCLI(t, "--db", dbPath, "scan", srcRoot)
	require.NoError(t, err)
	saved := resumeTestPlan(t, dbPath, target)

	ops := interruptedPlanOperations(t, dbPath)

	applyOut, err := runCLI(t, "--db", dbPath, "apply", strconv.FormatInt(saved.ID, 10))
	require.NoError(t, err, applyOut)
	assertContains(t, applyOut, "Apply complete:", "error:   0")

	assertResumeCompletedCleanly(t, dbPath, ops, srcs, payloads)
}

func seedResumeSourceFiles(t *testing.T, srcRoot string) ([]string, [][]byte) {
	t.Helper()
	srcs := []string{
		filepath.Join(srcRoot, "a", "IMG_20190412_143059.jpg"),
		filepath.Join(srcRoot, "b", "IMG_20200102_030405.jpg"),
		filepath.Join(srcRoot, "c", "IMG_20210815_091011.jpg"),
	}
	payloads := [][]byte{distinctJPEG(0x01), distinctJPEG(0x02), distinctJPEG(0x03)}
	for i, p := range srcs {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, payloads[i], 0o644))
	}
	return srcs, payloads
}

func resumeTestPlan(t *testing.T, dbPath, target string) storage.Plan {
	t.Helper()
	db := openTestDB(t, dbPath)
	srcs, err := db.ListSources(context.Background())
	_ = db.Close()
	require.NoError(t, err)
	require.Len(t, srcs, 1)

	_, err = runCLI(t, moveNonInteractiveArgs(dbPath, srcs[0].ID, target)...)
	require.NoError(t, err)

	db = openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	saved, ops := mustLatestOps(t, db)
	require.Len(t, ops, 3)
	for _, op := range ops {
		require.Equal(t, storage.OpStatusPending, op.Status)
	}
	return saved
}

func interruptedPlanOperations(t *testing.T, dbPath string) []storage.Operation {
	t.Helper()
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	_, ops := mustLatestOps(t, db)

	require.NoError(t, apply.Move(ops[0].SrcPath, ops[0].DstPath, ""))
	require.NoError(t, db.SetOperationResult(ctx, ops[0].ID, storage.OpStatusDone, ""))

	// Move succeeded on disk, but DB row stays pending — the interrupted-apply window.
	require.NoError(t, apply.Move(ops[1].SrcPath, ops[1].DstPath, ""))
	require.NoFileExists(t, ops[1].SrcPath)

	return ops
}

func assertResumeCompletedCleanly(
	t *testing.T,
	dbPath string,
	preOps []storage.Operation,
	srcs []string,
	payloads [][]byte,
) {
	t.Helper()
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()

	final, finalOps := mustLatestOps(t, db)
	assert.Equal(t, storage.PlanStatusDone, final.Status)
	assert.Len(t, finalOps, len(preOps))
	for _, op := range finalOps {
		assert.Equal(t, storage.OpStatusDone, op.Status, "op %d (%s → %s) err=%v",
			op.ID, op.SrcPath, op.DstPath, op.Error.String)
		assert.NoFileExists(t, op.SrcPath)
	}

	byDst := make(map[string][]byte, len(finalOps))
	for _, op := range finalOps {
		data, err := os.ReadFile(op.DstPath)
		require.NoError(t, err)
		byDst[op.SrcPath] = data
	}
	for i, src := range srcs {
		got, ok := byDst[src]
		require.True(t, ok, "no operation found for source %s", src)
		assert.Equal(t, payloads[i], got)
	}
}

func distinctJPEG(marker byte) []byte {
	b := make([]byte, len(applyMinimalJPEG))
	copy(b, applyMinimalJPEG)
	b[len(b)-2] ^= marker
	return b
}
