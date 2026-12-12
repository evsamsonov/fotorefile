package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

var applyMinimalJPEG = []byte{
	0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46, 0x49, 0x46, 0x00, 0x01,
	0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xff, 0xdb, 0x00, 0x43,
	0x00, 0x08, 0x06, 0x06, 0x07, 0x06, 0x05, 0x08, 0x07, 0x07, 0x07, 0x09,
	0x09, 0x08, 0x0a, 0x0c, 0x14, 0x0d, 0x0c, 0x0b, 0x0b, 0x0c, 0x19, 0x12,
	0x13, 0x0f, 0x14, 0x1d, 0x1a, 0x1f, 0x1e, 0x1d, 0x1a, 0x1c, 0x1c, 0x20,
	0x24, 0x2e, 0x27, 0x20, 0x22, 0x2c, 0x23, 0x1c, 0x1c, 0x28, 0x37, 0x29,
	0x2c, 0x30, 0x31, 0x34, 0x34, 0x34, 0x1f, 0x27, 0x39, 0x3d, 0x38, 0x32,
	0x3c, 0x2e, 0x33, 0x34, 0x32, 0xff, 0xc0, 0x00, 0x0b, 0x08, 0x00, 0x01,
	0x00, 0x01, 0x01, 0x01, 0x11, 0x00, 0xff, 0xc4, 0x00, 0x1f, 0x00, 0x00,
	0x01, 0x05, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
	0x09, 0x0a, 0x0b, 0xff, 0xc4, 0x00, 0xb5, 0x10, 0x00, 0x02, 0x01, 0x03,
	0x03, 0x02, 0x04, 0x03, 0x05, 0x05, 0x04, 0x04, 0x00, 0x00, 0x01, 0x7d,
	0x01, 0x02, 0x03, 0x00, 0x04, 0x11, 0x05, 0x12, 0x21, 0x31, 0x41, 0x06,
	0x13, 0x51, 0x61, 0x07, 0x22, 0x71, 0x14, 0x32, 0x81, 0x91, 0xa1, 0x08,
	0x23, 0x42, 0xb1, 0xc1, 0x15, 0x52, 0xd1, 0xf0, 0x24, 0x33, 0x62, 0x72,
	0x82, 0x09, 0x0a, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x25, 0x26, 0x27, 0x28,
	0x29, 0x2a, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x43, 0x44, 0x45,
	0x46, 0x47, 0x48, 0x49, 0x4a, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x59,
	0x5a, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69, 0x6a, 0x73, 0x74, 0x75,
	0x76, 0x77, 0x78, 0x79, 0x7a, 0x83, 0x84, 0x85, 0x86, 0x87, 0x88, 0x89,
	0x8a, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98, 0x99, 0x9a, 0xa2, 0xa3,
	0xa4, 0xa5, 0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6,
	0xb7, 0xb8, 0xb9, 0xba, 0xc2, 0xc3, 0xc4, 0xc5, 0xc6, 0xc7, 0xc8, 0xc9,
	0xca, 0xd2, 0xd3, 0xd4, 0xd5, 0xd6, 0xd7, 0xd8, 0xd9, 0xda, 0xe1, 0xe2,
	0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9, 0xea, 0xf1, 0xf2, 0xf3, 0xf4,
	0xf5, 0xf6, 0xf7, 0xf8, 0xf9, 0xfa, 0xff, 0xda, 0x00, 0x08, 0x01, 0x01,
	0x00, 0x00, 0x3f, 0x00, 0x7b, 0xdf, 0xff, 0xd9,
}

func TestApply_MoveWithMoveDup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	srcRoot := filepath.Join(t.TempDir(), "src")
	target := filepath.Join(t.TempDir(), "archive")

	canonical := filepath.Join(srcRoot, "DCIM", "IMG_20190412_143059.jpg")
	dup := filepath.Join(srcRoot, "backup", "IMG_20190412_143059.jpg")
	unique := filepath.Join(srcRoot, "other", "IMG_20200102_030405.jpg")
	for _, p := range []string{canonical, dup, unique} {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
	}
	require.NoError(t, os.WriteFile(canonical, applyMinimalJPEG, 0o644))
	require.NoError(t, os.WriteFile(dup, applyMinimalJPEG, 0o644))
	uniq := make([]byte, len(applyMinimalJPEG))
	copy(uniq, applyMinimalJPEG)
	uniq[len(uniq)-2] ^= 0xaa
	require.NoError(t, os.WriteFile(unique, uniq, 0o644))

	scanOut, err := runCLI(t, "--db", dbPath, "scan", srcRoot)
	require.NoError(t, err, scanOut)

	db := openTestDB(t, dbPath)
	srcs, err := db.ListSources(context.Background())
	_ = db.Close()
	require.NoError(t, err)
	require.Len(t, srcs, 1)

	planOut, err := runCLI(t, moveNonInteractiveArgs(dbPath, srcs[0].ID, target)...)
	require.NoError(t, err, planOut)

	applyOut, err := runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, applyOut)
	assertContains(t, applyOut, "done:")

	db = openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	saved, ops := mustLatestOps(t, db)
	assert.Equal(t, string(plan.ModeMove), saved.Mode)

	var moveDup int
	for _, op := range ops {
		assert.Equal(t, storage.OpStatusDone, op.Status, "op %d err=%v", op.ID, op.Error)
		if plan.OpKind(op.Op) == plan.OpMoveDup {
			moveDup++
			assert.FileExists(t, op.DstPath)
			assert.NoFileExists(t, op.SrcPath)
			assert.Contains(t, op.DstPath, "_duplicates")
		}
		if plan.OpKind(op.Op) == plan.OpMove {
			assert.FileExists(t, op.DstPath)
			assert.NoFileExists(t, op.SrcPath)
		}
	}
	assert.Equal(t, 1, moveDup)
}

func TestApply_ContinuesAfterOpError(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	srcRoot := filepath.Join(t.TempDir(), "src")
	target := filepath.Join(t.TempDir(), "archive")

	good := filepath.Join(srcRoot, "a", "IMG_20190412_143059.jpg")
	missing := filepath.Join(srcRoot, "b", "IMG_20200102_030405.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(good), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Dir(missing), 0o755))
	require.NoError(t, os.WriteFile(good, applyMinimalJPEG, 0o644))
	missingContent := make([]byte, len(applyMinimalJPEG))
	copy(missingContent, applyMinimalJPEG)
	missingContent[len(missingContent)-2] ^= 0xff
	require.NoError(t, os.WriteFile(missing, missingContent, 0o644))

	_, err := runCLI(t, "--db", dbPath, "scan", srcRoot)
	require.NoError(t, err)
	db := openTestDB(t, dbPath)
	srcs, _ := db.ListSources(context.Background())
	_ = db.Close()

	_, err = runCLI(t, planNonInteractiveArgs(dbPath, srcs[0].ID, target)...)
	require.NoError(t, err)

	require.NoError(t, os.Remove(missing))

	out, err := runCLI(t, "--db", dbPath, "apply")
	require.Error(t, err, out)
	assertContains(t, out, "error:")
	assert.ErrorContains(t, err, "1 operation failed; re-run apply to retry")

	db = openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	saved, ops := mustLatestOps(t, db)
	assert.Equal(t, storage.PlanStatusError, saved.Status)
	var doneN, errN int
	for _, op := range ops {
		switch op.Status {
		case storage.OpStatusDone:
			doneN++
		case storage.OpStatusError:
			errN++
		}
	}
	assert.GreaterOrEqual(t, doneN, 1, "ops=%+v", ops)
	assert.GreaterOrEqual(t, errN, 1, "ops=%+v", ops)
}

func TestApply_RetriesFailedOperations(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	srcRoot := filepath.Join(t.TempDir(), "src")
	target := filepath.Join(t.TempDir(), "archive")

	good := filepath.Join(srcRoot, "a", "IMG_20190412_143059.jpg")
	missing := filepath.Join(srcRoot, "b", "IMG_20200102_030405.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(good), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Dir(missing), 0o755))
	require.NoError(t, os.WriteFile(good, applyMinimalJPEG, 0o644))
	missingContent := make([]byte, len(applyMinimalJPEG))
	copy(missingContent, applyMinimalJPEG)
	missingContent[len(missingContent)-2] ^= 0xff
	require.NoError(t, os.WriteFile(missing, missingContent, 0o644))

	_, err := runCLI(t, "--db", dbPath, "scan", srcRoot)
	require.NoError(t, err)
	db := openTestDB(t, dbPath)
	srcs, err := db.ListSources(context.Background())
	_ = db.Close()
	require.NoError(t, err)

	_, err = runCLI(t, planNonInteractiveArgs(dbPath, srcs[0].ID, target)...)
	require.NoError(t, err)

	require.NoError(t, os.Remove(missing))
	out1, err := runCLI(t, "--db", dbPath, "apply")
	require.Error(t, err, out1)
	assertContains(t, out1, "error:", "will be retried")
	assert.ErrorContains(t, err, "1 operation failed; re-run apply to retry")

	db = openTestDB(t, dbPath)
	saved, ops := mustLatestOps(t, db)
	_ = db.Close()
	assert.Equal(t, storage.PlanStatusError, saved.Status)
	var errOp storage.Operation
	for _, op := range ops {
		if op.Status == storage.OpStatusError {
			errOp = op
			break
		}
	}
	require.NotZero(t, errOp.ID, "ops=%+v", ops)

	require.NoError(t, os.MkdirAll(filepath.Dir(missing), 0o755))
	require.NoError(t, os.WriteFile(missing, missingContent, 0o644))

	out2, err := runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out2)
	assertContains(t, out2, "error:   0")

	db = openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	saved, ops = mustLatestOps(t, db)
	assert.Equal(t, storage.PlanStatusDone, saved.Status)
	for _, op := range ops {
		assert.Equal(t, storage.OpStatusDone, op.Status, "op %d err=%v", op.ID, op.Error)
	}
	assert.FileExists(t, errOp.DstPath)
}
