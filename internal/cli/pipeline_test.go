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

// Pipeline fixture:
//
//	DCIM/IMG_20190412_143059.{CR2,JPG}  — RAW+JPEG pair, filename date
//	dupA,dupB/IMG_20200615_080910.jpg   — byte-identical duplicates
//	other/IMG_20220101_120000.jpg       — unique dated file
//	noisy/random_photo.jpg              — no date pattern, mtime only
//
// XOR bytes derive distinct JPEG-shaped payloads from applyMinimalJPEG.
const (
	xorPipelineRAW        byte = 0x01
	xorPipelineJPEGPair   byte = 0x02
	xorPipelineUniqueDate byte = 0x03
	xorPipelineNoDate     byte = 0x04
)

func flipLastByte(base []byte, xor byte) []byte {
	// XOR the byte before the EOI marker (0xFF 0xD9) so payloads stay JPEG-shaped but distinct.
	out := make([]byte, len(base))
	copy(out, base)
	out[len(out)-2] ^= xor
	return out
}

func buildPipelineTree(t *testing.T) string {
	t.Helper()
	srcRoot := filepath.Join(t.TempDir(), "src")
	write := func(rel string, data []byte) {
		p := filepath.Join(srcRoot, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, data, 0o644))
	}
	write(filepath.Join("DCIM", "IMG_20190412_143059.CR2"), flipLastByte(applyMinimalJPEG, xorPipelineRAW))
	write(filepath.Join("DCIM", "IMG_20190412_143059.JPG"), flipLastByte(applyMinimalJPEG, xorPipelineJPEGPair))
	write(filepath.Join("dupA", "IMG_20200615_080910.jpg"), applyMinimalJPEG)
	write(filepath.Join("dupB", "IMG_20200615_080910.jpg"), applyMinimalJPEG)
	write(filepath.Join("other", "IMG_20220101_120000.jpg"), flipLastByte(applyMinimalJPEG, xorPipelineUniqueDate))
	write(filepath.Join("noisy", "random_photo.jpg"), flipLastByte(applyMinimalJPEG, xorPipelineNoDate))
	return srcRoot
}

func scanPipelineSource(t *testing.T, dbPath, srcRoot string) int64 {
	t.Helper()
	out, err := runCLI(t, "--db", dbPath, "scan", srcRoot)
	require.NoError(t, err, out)
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	srcs, err := db.ListSources(context.Background())
	require.NoError(t, err)
	require.Len(t, srcs, 1)
	return srcs[0].ID
}

func assertFileContent(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func assertPipelineDatedAndUnsorted(t *testing.T, target string) {
	t.Helper()

	rawPath := filepath.Join(target, "2019", "2019-04", "2019-04-12_143059_IMG_20190412_143059.cr2")
	jpgPath := filepath.Join(target, "2019", "2019-04", "2019-04-12_143059_IMG_20190412_143059.jpg")
	assertFileContent(t, rawPath, flipLastByte(applyMinimalJPEG, xorPipelineRAW))
	assertFileContent(t, jpgPath, flipLastByte(applyMinimalJPEG, xorPipelineJPEGPair))
	assert.Equal(t, filepath.Dir(jpgPath), filepath.Dir(rawPath))

	uniquePath := filepath.Join(target, "2022", "2022-01", "2022-01-01_120000_IMG_20220101_120000.jpg")
	assertFileContent(t, uniquePath, flipLastByte(applyMinimalJPEG, xorPipelineUniqueDate))

	canonicalPath := filepath.Join(target, "2020", "2020-06", "2020-06-15_080910_IMG_20200615_080910.jpg")
	assertFileContent(t, canonicalPath, applyMinimalJPEG)

	unsortedPath := filepath.Join(target, "_unsorted", "random_photo.jpg")
	assertFileContent(t, unsortedPath, flipLastByte(applyMinimalJPEG, xorPipelineNoDate))
}

func assertPipelineDuplicatesDir(t *testing.T, target string) {
	t.Helper()
	dupDir := filepath.Join(target, "_duplicates")
	var found []string
	err := filepath.Walk(dupDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		found = append(found, path)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, found, 1)
	assertFileContent(t, found[0], applyMinimalJPEG)
}

func assertPipelineNoDuplicatesDir(t *testing.T, target string) {
	t.Helper()
	p := filepath.Join(target, "_duplicates")
	assert.NoDirExists(t, p)
}

func assertNoErrorOps(t *testing.T, dbPath string) {
	t.Helper()
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	saved, ops := mustLatestOps(t, db)
	assert.Equal(t, storage.PlanStatusDone, saved.Status)
	for _, op := range ops {
		assert.NotEqual(t, storage.OpStatusError, op.Status, "unexpected error op: %+v", op)
	}
}

func TestPipeline_ScanPlanApply_Move(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	target := filepath.Join(t.TempDir(), "archive")
	srcRoot := buildPipelineTree(t)

	srcID := scanPipelineSource(t, dbPath, srcRoot)

	planOut, err := runCLI(t, moveNonInteractiveArgs(dbPath, srcID, target)...)
	require.NoError(t, err, planOut)

	applyOut, err := runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, applyOut)
	assertContains(t, applyOut, "Apply complete:", "error:   0")
	assertNoErrorOps(t, dbPath)

	assertPipelineDatedAndUnsorted(t, target)
	assertPipelineDuplicatesDir(t, target)

	targetFiles := listNonProbeFiles(t, target)
	assert.Len(t, targetFiles, 6)
}

func TestPipeline_ScanPlanApply_Copy(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	target := filepath.Join(t.TempDir(), "archive")
	srcRoot := buildPipelineTree(t)

	before := snapshotTree(t, srcRoot)

	srcID := scanPipelineSource(t, dbPath, srcRoot)

	planOut, err := runCLI(t, planNonInteractiveArgs(dbPath, srcID, target)...)
	require.NoError(t, err, planOut)

	applyOut, err := runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, applyOut)
	assertContains(t, applyOut, "Apply complete:", "error:   0")
	assertNoErrorOps(t, dbPath)

	assert.Equal(t, before, snapshotTree(t, srcRoot))

	assertPipelineDatedAndUnsorted(t, target)
	assertPipelineNoDuplicatesDir(t, target)

	targetFiles := listNonProbeFiles(t, target)
	assert.Len(t, targetFiles, 5)

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	saved, ops := mustLatestOps(t, db)
	journal, err := db.ListJournalByPlan(context.Background(), saved.ID)
	require.NoError(t, err)
	assert.Len(t, journal, len(ops))
}
