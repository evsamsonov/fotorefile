package cli

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

func runCLISplit(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	a := &app{}
	t.Cleanup(a.close)
	root := a.newRootCmd()
	var stdout, stderr bytes.Buffer
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	root.SetArgs(args)
	err := root.Execute()
	a.close()
	return stdout.String(), stderr.String(), err
}

func archivePlanArgs(dbPath string, srcID int64, archive string) []string {
	return []string{
		"--db", dbPath, "plan",
		"--source", strconv.FormatInt(srcID, 10),
		"--archive", archive,
		"--mode", "copy",
		"--layout", "year-month",
		"--name", "datetime-orig",
		"--dup-policy", "keep-in-place",
		"--unsorted-policy", "unsorted-dir",
		"--yes",
	}
}

func scanSourceCLI(t *testing.T, dbPath, root string) int64 {
	t.Helper()
	out, err := runCLI(t, "--db", dbPath, "scan", root)
	require.NoError(t, err, out)
	abs, err := filepath.Abs(root)
	require.NoError(t, err)
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	src, err := db.GetSourceByRoot(context.Background(), abs)
	require.NoError(t, err)
	return src.ID
}

func writeMedia(t *testing.T, root, rel string, data []byte) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, data, 0o644))
	return path
}

func archiveInventoryRows(t *testing.T, dbPath, archiveRoot string) []storage.ArchiveFile {
	t.Helper()
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	canonical, err := storage.CanonicalArchiveRoot(archiveRoot)
	require.NoError(t, err)
	archive, err := db.GetArchiveByRoot(context.Background(), canonical)
	require.NoError(t, err)
	rows, err := db.ListArchiveFiles(context.Background(), archive.ID)
	require.NoError(t, err)
	return rows
}

func TestPlanArchive_InventoryDedupAfterSourceRemoved(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	require.NoError(t, os.MkdirAll(archive, 0o755))

	cam1 := filepath.Join(t.TempDir(), "camera1")
	writeMedia(t, cam1, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
	writeMedia(t, cam1, "DCIM/IMG_20190412_143100.jpg", flipLastByte(applyMinimalJPEG, 0x11))
	src1 := scanSourceCLI(t, dbPath, cam1)

	out, err := runCLI(t, archivePlanArgs(dbPath, src1, archive)...)
	require.NoError(t, err, out)
	assertContains(t, out, "already in archive: 0", "confirmed by check: 0")
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)

	require.NoError(t, os.RemoveAll(cam1))

	cam2 := filepath.Join(t.TempDir(), "camera2")
	writeMedia(t, cam2, "inbox/dup.jpg", applyMinimalJPEG)
	writeMedia(t, cam2, "inbox/IMG_20200102_030405.jpg", flipLastByte(applyMinimalJPEG, 0x22))
	src2 := scanSourceCLI(t, dbPath, cam2)

	stdout, stderr, err := runCLISplit(t, append(archivePlanArgs(dbPath, src2, archive), "--dry-run", "--verbose")...)
	require.NoError(t, err, stderr)
	assertContains(t, stdout, "already in archive: 1", "confirmed by check: 1", "not saved")
	assert.NotContains(t, stderr, "Scan ")
	assert.NotContains(t, stdout, "\x1b[")

	out, err = runCLI(t, archivePlanArgs(dbPath, src2, archive)...)
	require.NoError(t, err, out)
	assertContains(t, out, "already in archive: 1", "confirmed by check: 1")

	ops, err := latestPlanOps(t, dbPath)
	require.NoError(t, err)
	var skipped, copied int
	for _, op := range ops {
		switch op.Op {
		case "skip_dup":
			skipped++
			assert.Equal(t, "already_in_archive", op.Category)
		case "copy":
			copied++
			assert.NotContains(t, op.SrcPath, cam1)
		}
	}
	assert.Equal(t, 1, skipped)
	assert.Equal(t, 1, copied)

	// The archive directory is never registered as a scanned source.
	db := openTestDB(t, dbPath)
	sources, err := db.ListSources(context.Background())
	_ = db.Close()
	require.NoError(t, err)
	assert.Len(t, sources, 2)

	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)

	rows := archiveInventoryRows(t, dbPath, archive)
	require.Len(t, rows, 3)
	for _, row := range rows {
		assert.Equal(t, storage.ArchiveStatusPresent, row.Status)
	}

	var archiveFiles int
	require.NoError(t, filepath.Walk(archive, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			archiveFiles++
		}
		return nil
	}))
	assert.Equal(t, 3, archiveFiles, "duplicate content must not be copied twice")
}

func TestPlanArchive_RegistersCanonicalRootOnce(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	srcRoot := filepath.Join(t.TempDir(), "src")
	writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	base := t.TempDir()
	realArchive := filepath.Join(base, "real-archive")
	require.NoError(t, os.MkdirAll(realArchive, 0o755))
	link := filepath.Join(base, "archive-link")
	require.NoError(t, os.Symlink(realArchive, link))

	out, err := runCLI(t, archivePlanArgs(dbPath, srcID, link)...)
	require.NoError(t, err, out)

	wd, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(base))
	t.Cleanup(func() { _ = os.Chdir(wd) })

	out, err = runCLI(t, archivePlanArgs(dbPath, srcID, "real-archive")...)
	require.NoError(t, err, out)

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	summaries, err := db.ListArchiveSummaries(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 1)
	canonical, err := storage.CanonicalArchiveRoot(realArchive)
	require.NoError(t, err)
	assert.Equal(t, canonical, summaries[0].RootPath)
}

func TestPlan_RejectsRemovedArchiveSourceFlag(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	_, err := runCLI(t,
		"--db", dbPath, "plan",
		"--source", "1",
		"--archive-source", "/tmp/archive",
		"--target", t.TempDir(),
		"--mode", "copy",
		"--layout", "year-month",
		"--name", "datetime-orig",
		"--dup-policy", "keep-in-place",
		"--unsorted-policy", "unsorted-dir",
		"--yes",
	)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--archive-source was removed")
	assert.Contains(t, err.Error(), "--archive <path>")
	assert.Equal(t, 2, ExitCode(err))
}

func TestPlanCLI_UsageErrorsExit2(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	cases := []struct {
		name         string
		args         []string
		wantContains string
	}{
		{
			name: "unknown flag",
			args: []string{"plan", "--no-such-flag"},
		},
		{
			name: "missing verify argument",
			args: []string{"archive", "verify"},
		},
		{
			name: "extra list argument",
			args: []string{"archive", "list", "extra"},
		},
		{
			name:         "unknown command",
			args:         []string{"definitely-not-a-command"},
			wantContains: "unknown command",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"--db", dbPath}, tc.args...)
			_, err := runCLI(t, args...)
			require.Error(t, err)
			assert.Equal(t, 2, ExitCode(err))
			if tc.wantContains != "" {
				assert.Contains(t, err.Error(), tc.wantContains)
			}
		})
	}
}

func TestApply_WritesInventoryFieldsFromPlan(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")

	exifData, err := os.ReadFile(filepath.Join("..", "..", "testdata", "media", "with_exif.jpg"))
	require.NoError(t, err)
	writeMedia(t, srcRoot, "DCIM/with_exif.jpg", exifData)
	randomPath := writeMedia(t, srcRoot, "DCIM/random_photo.jpg", applyMinimalJPEG)
	mtime := time.Date(2021, 3, 4, 10, 0, 0, 0, time.UTC)
	require.NoError(t, os.Chtimes(randomPath, mtime, mtime))
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	out, err := runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)

	ops, err := latestPlanOps(t, dbPath)
	require.NoError(t, err)
	require.Len(t, ops, 2)

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	canonical, err := storage.CanonicalArchiveRoot(archive)
	require.NoError(t, err)
	arch, err := db.GetArchiveByRoot(context.Background(), canonical)
	require.NoError(t, err)
	rows, err := db.ListArchiveFiles(context.Background(), arch.ID)
	require.NoError(t, err)
	require.Len(t, rows, 2)

	sawEXIF, sawUnreliable := false, false
	for _, op := range ops {
		rel, err := filepath.Rel(archive, op.DstPath)
		require.NoError(t, err)
		row, err := db.GetArchiveFile(context.Background(), arch.ID, filepath.ToSlash(rel))
		require.NoError(t, err)
		assert.Equal(t, storage.ArchiveStatusPresent, row.Status)
		assert.Equal(t, op.SrcPath, row.OriginPath.String)
		assert.True(t, row.PlacedAt.Valid)
		assert.True(t, row.VerifiedAt.Valid)
		assert.True(t, row.Size.Valid)
		assert.True(t, row.Mtime.Valid)
		assert.True(t, row.Hash.Valid && row.Hash.String != "")

		f, err := db.GetFile(context.Background(), op.FileID)
		require.NoError(t, err)
		assert.Equal(t, f.TakenAtSource, row.TakenAtSource.String)
		assert.Equal(t, f.Reliable, row.Reliable)
		assert.True(t, row.TakenAt.Valid)
		if f.TakenAtSource == "exif" {
			sawEXIF = true
			assert.True(t, row.Reliable)
		} else {
			sawUnreliable = true
			assert.False(t, row.Reliable)
		}
	}
	assert.True(t, sawEXIF, "fixture with EXIF should be present")
	assert.True(t, sawUnreliable, "file without reliable date should be present")
}

func TestApply_VerificationFailureLeavesNoJournalOrInventory(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")
	writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	out, err := runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)

	// Make the recorded full hash differ from the source so copy verification
	// fails deterministically.
	db := openTestDB(t, dbPath)
	_, err = db.Exec(`UPDATE files SET full_hash = 'not-the-source-hash'`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	_, err = runCLI(t, "--db", dbPath, "apply")
	require.Error(t, err)

	db = openTestDB(t, dbPath)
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
	assert.NoFileExists(t, ops[0].DstPath)
}

func TestApply_CommitFailureThenRetryAndVerify(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")
	writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	out, err := runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)

	db := openTestDB(t, dbPath)
	_, err = db.Exec(`CREATE TRIGGER fail_journal BEFORE INSERT ON journal
BEGIN SELECT RAISE(ABORT, 'deterministic commit failure'); END`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	_, err = runCLI(t, "--db", dbPath, "apply")
	require.Error(t, err)

	targetPath := filepath.Join(archive, "2019", "2019-04", "2019-04-12_143059_IMG_20190412_143059.jpg")
	assert.FileExists(t, targetPath)
	assert.Empty(t, archiveInventoryRows(t, dbPath, archive))

	// Verify finds the written file that has no inventory row.
	stdout, stderr, err := runCLISplit(t, "--db", dbPath, "archive", "verify", archive)
	require.NoError(t, err, stderr)
	assertContains(t, stdout, "Added: 1")
	assertContains(t, stderr, "added")

	db = openTestDB(t, dbPath)
	_, err = db.Exec(`DROP TRIGGER fail_journal`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	// Retry succeeds, updates the existing inventory row and does not create
	// a duplicate.
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)

	rows := archiveInventoryRows(t, dbPath, archive)
	require.Len(t, rows, 1)
	assert.Equal(t, storage.ArchiveStatusPresent, rows[0].Status)
	assert.FileExists(t, targetPath)

	db = openTestDB(t, dbPath)
	var journalCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM journal`).Scan(&journalCount))
	require.NoError(t, db.Close())
	assert.Equal(t, 1, journalCount)

	stdout, stderr, err = runCLISplit(t, "--db", dbPath, "archive", "verify", archive)
	require.NoError(t, err, stderr)
	assertContains(t, stdout, "Added: 0", "Missing: 0", "Changed: 0")
}

func TestPlanAndApply_ChangedArchiveCopyGetsSuffix(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")
	writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	out, err := runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)

	targetPath := filepath.Join(archive, "2019", "2019-04", "2019-04-12_143059_IMG_20190412_143059.jpg")
	modified := flipLastByte(applyMinimalJPEG, 0x55)
	require.NoError(t, os.WriteFile(targetPath, modified, 0o644))

	_, stderr, err := runCLISplit(t, "--db", dbPath, "archive", "verify", archive)
	require.NoError(t, err, stderr)
	assertContains(t, stderr, "changed")

	rows := archiveInventoryRows(t, dbPath, archive)
	require.Len(t, rows, 1)
	assert.Equal(t, storage.ArchiveStatusChanged, rows[0].Status)
	oldOrigin := rows[0].OriginPath.String

	out, err = runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)
	assertContains(t, out, "archive collisions:  1")

	ops, err := latestPlanOps(t, dbPath)
	require.NoError(t, err)
	require.Len(t, ops, 1)
	wantPath := filepath.Join(archive, "2019", "2019-04", "2019-04-12_143059_IMG_20190412_143059_01.jpg")
	assert.Equal(t, wantPath, ops[0].DstPath)

	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)

	got, err := os.ReadFile(targetPath)
	require.NoError(t, err)
	assert.Equal(t, modified, got, "existing changed archive copy must stay in place")
	placed, err := os.ReadFile(wantPath)
	require.NoError(t, err)
	assert.Equal(t, applyMinimalJPEG, placed)
	assertNoFilesUnder(t, filepath.Join(archive, "_conflicts"))

	rows = archiveInventoryRows(t, dbPath, archive)
	require.Len(t, rows, 2)
	for _, row := range rows {
		switch row.RelPath {
		case "2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg":
			assert.Equal(t, storage.ArchiveStatusChanged, row.Status)
			assert.Equal(t, oldOrigin, row.OriginPath.String)
		case "2019/2019-04/2019-04-12_143059_IMG_20190412_143059_01.jpg":
			assert.Equal(t, storage.ArchiveStatusPresent, row.Status)
		default:
			t.Fatalf("unexpected inventory path %q", row.RelPath)
		}
	}

	latest, err := latestPlan(t, dbPath)
	require.NoError(t, err)
	out, err = runCLI(t, "--db", dbPath, "apply", strconv.FormatInt(latest.ID, 10))
	require.NoError(t, err, out)
	assertContains(t, out, "done:    0")
	assertNoFilesUnder(t, filepath.Join(archive, "_conflicts"))
}

func TestApply_RaceFileAtDestinationFailsSafelyAndRetries(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")
	srcA := writeMedia(t, srcRoot, "a/IMG_20190412_143059.jpg", applyMinimalJPEG)
	contentB := flipLastByte(applyMinimalJPEG, 0x11)
	srcB := writeMedia(t, srcRoot, "b/IMG_20190413_143059.jpg", contentB)
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	out, err := runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)
	ops, err := latestPlanOps(t, dbPath)
	require.NoError(t, err)
	require.Len(t, ops, 2)
	var opA, opB storage.Operation
	for _, op := range ops {
		if strings.Contains(op.SrcPath, "IMG_20190412_143059") {
			opA = op
		} else {
			opB = op
		}
	}
	require.NotEmpty(t, opA.DstPath)
	require.NotEmpty(t, opB.DstPath)

	blocker := flipLastByte(applyMinimalJPEG, 0x77)
	writeMedia(t, archive, mustRelPath(t, archive, opA.DstPath), blocker)

	stdout, stderr, err := runCLISplit(t, "--db", dbPath, "apply")
	require.Error(t, err)
	assert.Contains(t, stderr, "destination already exists")
	assertContains(t, stdout, "done:    1", "error:   1")

	got, err := os.ReadFile(opA.DstPath)
	require.NoError(t, err)
	assert.Equal(t, blocker, got, "foreign destination must not be overwritten")
	got, err = os.ReadFile(opB.DstPath)
	require.NoError(t, err)
	assert.Equal(t, contentB, got, "other operations must still complete")
	assert.FileExists(t, srcA)
	assert.FileExists(t, srcB)
	assertNoFilesUnder(t, filepath.Join(archive, "_conflicts"))

	ops, err = latestPlanOps(t, dbPath)
	require.NoError(t, err)
	statuses := make(map[string]string, len(ops))
	for _, op := range ops {
		statuses[op.SrcPath] = op.Status
	}
	assert.Equal(t, storage.OpStatusError, statuses[filepath.Join(srcRoot, "a", "IMG_20190412_143059.jpg")])
	assert.Equal(t, storage.OpStatusDone, statuses[filepath.Join(srcRoot, "b", "IMG_20190413_143059.jpg")])

	require.NoError(t, os.Remove(opA.DstPath))
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)
	got, err = os.ReadFile(opA.DstPath)
	require.NoError(t, err)
	assert.Equal(t, applyMinimalJPEG, got)

	ops, err = latestPlanOps(t, dbPath)
	require.NoError(t, err)
	for _, op := range ops {
		assert.Equal(t, storage.OpStatusDone, op.Status)
	}
	assert.Len(t, archiveInventoryRows(t, dbPath, archive), 2)
	assertNoFilesUnder(t, filepath.Join(archive, "_conflicts"))
}

func TestApply_RaceDestinationWithExpectedHashCountsAsCompleted(t *testing.T) {
	for _, mode := range []string{"copy", "move"} {
		t.Run(mode, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "db.sqlite")
			archive := filepath.Join(t.TempDir(), "archive")
			srcRoot := filepath.Join(t.TempDir(), "src")
			srcPath := writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
			srcID := scanSourceCLI(t, dbPath, srcRoot)

			args := archivePlanArgs(dbPath, srcID, archive)
			for i := range args {
				if args[i] == "--mode" && i+1 < len(args) {
					args[i+1] = mode
				}
			}
			out, err := runCLI(t, args...)
			require.NoError(t, err, out)
			ops, err := latestPlanOps(t, dbPath)
			require.NoError(t, err)
			require.Len(t, ops, 1)
			writeMedia(t, archive, mustRelPath(t, archive, ops[0].DstPath), applyMinimalJPEG)

			out, err = runCLI(t, "--db", dbPath, "apply")
			require.NoError(t, err, out)
			got, err := os.ReadFile(ops[0].DstPath)
			require.NoError(t, err)
			assert.Equal(t, applyMinimalJPEG, got)
			if mode == "move" {
				assert.NoFileExists(t, srcPath)
			} else {
				assert.FileExists(t, srcPath)
			}
			rows := archiveInventoryRows(t, dbPath, archive)
			require.Len(t, rows, 1)
			assert.Equal(t, storage.ArchiveStatusPresent, rows[0].Status)
			assertNoFilesUnder(t, filepath.Join(archive, "_conflicts"))
		})
	}
}

func mustRelPath(t *testing.T, root, path string) string {
	t.Helper()
	rel, err := filepath.Rel(root, path)
	require.NoError(t, err)
	return rel
}

func TestArchiveListAndVerifyCLI(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	require.NoError(t, os.MkdirAll(archive, 0o755))
	writeMedia(t, archive, "manual/added.jpg", applyMinimalJPEG)

	// Empty DB: pipe stdout stays empty, TTY renderer prints the friendly line.
	stdout, stderr, err := runCLISplit(t, "--db", dbPath, "archive", "list")
	require.NoError(t, err, stderr)
	assert.Empty(t, stdout)
	assert.Empty(t, stderr)

	var ttyOut bytes.Buffer
	require.NoError(t, renderArchiveList(&ttyOut, nil, archiveRenderOptions{Terminal: true}))
	assert.Equal(t, "No archives tracked\n", ttyOut.String())

	// Verify creates the archive and adds the manual file.
	stdout, stderr, err = runCLISplit(t, "--db", dbPath, "archive", "verify", archive)
	require.NoError(t, err, stderr)
	assertContains(t, stdout,
		"Archive: ", "Inventory: 1 files", "Confirmed: 1", "Added: 1",
		"Updated: 0", "Missing: 0", "Changed: 0", "Hashes recomputed: 1",
	)
	assert.NotContains(t, stdout, "\x1b[")
	assert.Contains(t, stderr, "Needs attention:")
	assert.Contains(t, stderr, "manual/added.jpg")
	assert.Contains(t, stderr, "Next: review the archive with")
	assert.NotContains(t, stdout, "Next:")
	assert.NotContains(t, stderr, "\x1b[")

	// Second archive: pipe list has one tab-separated row per archive.
	archive2 := filepath.Join(t.TempDir(), "archive2")
	writeMedia(t, archive2, "b/one.jpg", flipLastByte(applyMinimalJPEG, 0x33))
	_, stderr, err = runCLISplit(t, "--db", dbPath, "archive", "verify", archive2)
	require.NoError(t, err, stderr)

	stdout, stderr, err = runCLISplit(t, "--db", dbPath, "archive", "list")
	require.NoError(t, err, stderr)
	lines := nonEmptyLines(stdout)
	require.Len(t, lines, 2)
	canonical, err := storage.CanonicalArchiveRoot(archive)
	require.NoError(t, err)
	canonical2, err := storage.CanonicalArchiveRoot(archive2)
	require.NoError(t, err)
	fields := strings.Split(lines[0], "\t")
	require.Len(t, fields, 4)
	assert.Equal(t, canonical, fields[0])
	assert.Equal(t, "1", fields[1])
	assert.Equal(t, "ok", fields[3])
	fields2 := strings.Split(lines[1], "\t")
	require.Len(t, fields2, 4)
	assert.Equal(t, canonical2, fields2[0])
	assert.Equal(t, "1", fields2[1])
	assert.Equal(t, "ok", fields2[3])
	for _, line := range lines {
		assert.NotContains(t, line, "PATH")
		assert.NotContains(t, line, "\x1b[")
	}
	assert.Empty(t, stderr)
}

func TestArchiveVerify_QuietVerboseAndLimit(t *testing.T) {
	cases := []struct {
		name            string
		flags           []string
		preVerify       bool
		wantStdout      string
		wantFileLines   int
		wantShown       string
		wantStderrEmpty bool
		wantQuiet       bool
	}{
		{
			name:          "default limit",
			wantStdout:    "Added: 12",
			wantFileLines: 10,
			wantShown:     "shown 10 of 12",
		},
		{
			name:          "verbose",
			flags:         []string{"--verbose"},
			wantStdout:    "Added: 12",
			wantFileLines: 12,
		},
		{
			name:            "quiet clean",
			flags:           []string{"--quiet"},
			preVerify:       true,
			wantStdout:      "Archive verified: ",
			wantStderrEmpty: true,
			wantQuiet:       true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dbPath := filepath.Join(t.TempDir(), "db.sqlite")
			archive := filepath.Join(t.TempDir(), "archive")
			for i := range 12 {
				writeMedia(
					t,
					archive,
					"manual/file_"+strconv.Itoa(i)+".jpg",
					flipLastByte(applyMinimalJPEG, byte(i+1)),
				)
			}
			if tc.preVerify {
				_, stderr, err := runCLISplit(t, "--db", dbPath, "archive", "verify", archive)
				require.NoError(t, err, stderr)
			}

			args := append([]string{"--db", dbPath}, tc.flags...)
			args = append(args, "archive", "verify", archive)
			stdout, stderr, err := runCLISplit(t, args...)
			require.NoError(t, err, stderr)
			assert.Contains(t, stdout, tc.wantStdout)
			if tc.wantQuiet {
				assert.True(t, strings.HasPrefix(stdout, "Archive verified: "))
				assert.Len(t, nonEmptyLines(stdout), 1)
			}
			if tc.wantStderrEmpty {
				assert.Empty(t, stderr)
				return
			}
			assert.Equal(t, tc.wantFileLines, strings.Count(stderr, "manual/file_"))
			if tc.wantShown != "" {
				assert.Contains(t, stderr, tc.wantShown)
			} else {
				assert.NotContains(t, stderr, "shown")
			}
		})
	}
}

func TestArchiveVerify_LockAndRuntimeExitCode(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	cases := []struct {
		name         string
		path         string
		wantContains string
	}{
		{
			name:         "missing archive",
			path:         filepath.Join(t.TempDir(), "missing"),
			wantContains: "pass an existing archive directory",
		},
		{
			name: "runtime path text does not change exit code",
			path: filepath.Join(t.TempDir(), "unknown flag"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runCLI(t, "--db", dbPath, "archive", "verify", tc.path)
			require.Error(t, err)
			assert.Equal(t, 1, ExitCode(err))
			if tc.wantContains != "" {
				assert.Contains(t, err.Error(), tc.wantContains)
			}
		})
	}

	// Verify takes the regular exclusive database lock: while another holder
	// has it, verify fails without modifying anything.
	archive := filepath.Join(t.TempDir(), "archive")
	require.NoError(t, os.MkdirAll(archive, 0o755))
	holder, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = holder.Close() })
	_, err = runCLI(t, "--db", dbPath, "archive", "verify", archive)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "another fotorefile is using this database")
}

func TestPlan_WarningGoesToStderrAndStdoutStaysClean(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	srcRoot := filepath.Join(t.TempDir(), "src")
	writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)
	archive := filepath.Join(t.TempDir(), "archive")
	require.NoError(t, os.MkdirAll(archive, 0o755))

	db := openTestDB(t, dbPath)
	require.NoError(t, db.InsertJournal(context.Background(), storage.JournalEntry{
		OpType:  "copy",
		SrcPath: filepath.Join(srcRoot, "DCIM", "IMG_20190412_143059.jpg"),
		DstPath: filepath.Join(archive, "2019", "old.jpg"),
		Hash:    "old-hash",
		PlanID:  0,
	}))
	require.NoError(t, db.Close())

	args := append(archivePlanArgs(dbPath, srcID, archive), "--dry-run")
	stdout, stderr, err := runCLISplit(t, args...)
	require.NoError(t, err, stderr)
	assert.Contains(t, stderr, "not indexed")
	assert.Contains(t, stderr, "archive verify")
	assert.Contains(t, stdout, "Dry-run plan")
	assert.NotContains(t, stdout, "not indexed")
	assert.NotContains(t, stdout, "\x1b[")
}

func TestCleanup_RequiresPresentArchiveInventory(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")
	writeMedia(t, srcRoot, "a/same.jpg", applyMinimalJPEG)
	writeMedia(t, srcRoot, "b/same.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	out, err := runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)

	rows := archiveInventoryRows(t, dbPath, archive)
	require.Len(t, rows, 1)
	require.Equal(t, storage.ArchiveStatusPresent, rows[0].Status)

	// Mark the inventory row missing: cleanup must report the candidate as
	// skipped with a reason instead of deleting it.
	db := openTestDB(t, dbPath)
	require.NoError(t, db.SetArchiveFileStatus(
		context.Background(),
		rows[0].ID,
		storage.ArchiveStatusMissing,
		time.Now().UTC(),
	))
	require.NoError(t, db.Close())

	out, err = runCLI(t, "--db", dbPath, "cleanup", "--dry-run")
	require.NoError(t, err, out)
	assertContains(t, out, "ready to delete: 0", "skipped:         1", "missing")
	assert.FileExists(t, filepath.Join(srcRoot, "b", "same.jpg"))

	// Restore present; cleanup deletes the source duplicate but leaves the
	// archive copy and its inventory row intact.
	db = openTestDB(t, dbPath)
	require.NoError(t, db.SetArchiveFileStatus(
		context.Background(),
		rows[0].ID,
		storage.ArchiveStatusPresent,
		time.Now().UTC(),
	))
	require.NoError(t, db.Close())

	out, err = runCLI(t, "--db", dbPath, "cleanup", "--yes")
	require.NoError(t, err, out)
	assertContains(t, out, "deleted: 1")
	assert.NoFileExists(t, filepath.Join(srcRoot, "b", "same.jpg"))
	rows = archiveInventoryRows(t, dbPath, archive)
	require.Len(t, rows, 1)
	assert.Equal(t, storage.ArchiveStatusPresent, rows[0].Status)
	assert.FileExists(t, filepath.Join(archive, filepath.FromSlash(rows[0].RelPath)))

	// Archive inventory still deduplicates future top-ups after cleanup.
	cam2 := filepath.Join(t.TempDir(), "cam2")
	writeMedia(t, cam2, "x/another.jpg", applyMinimalJPEG)
	src2 := scanSourceCLI(t, dbPath, cam2)
	out, err = runCLI(t, archivePlanArgs(dbPath, src2, archive)...)
	require.NoError(t, err, out)
	assertContains(t, out, "already in archive: 1", "confirmed by check: 1")
}

func TestPlanArchive_DeletedArchiveCopyIsCopiedAgain(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")
	writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)
	out, err := runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)

	rows := archiveInventoryRows(t, dbPath, archive)
	require.Len(t, rows, 1)
	archivePath := filepath.Join(archive, filepath.FromSlash(rows[0].RelPath))
	require.NoError(t, os.Remove(archivePath))

	out, err = runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)
	assertContains(t, out, "already in archive: 0", "confirmed by check: 0")
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)
	assert.FileExists(t, archivePath)

	rows = archiveInventoryRows(t, dbPath, archive)
	require.Len(t, rows, 1)
	assert.Equal(t, storage.ArchiveStatusPresent, rows[0].Status)
}

func TestPlanArchive_ComputesMissingFullHashForSingleFileDedup(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	writeMedia(t, archive, "2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg", applyMinimalJPEG)

	_, stderr, err := runCLISplit(t, "--db", dbPath, "archive", "verify", archive)
	require.NoError(t, err, stderr)

	srcRoot := filepath.Join(t.TempDir(), "src")
	writeMedia(t, srcRoot, "already.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	db := openTestDB(t, dbPath)
	rows, err := db.ListFilesBySource(context.Background(), srcID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Empty(t, rows[0].FullHash, "scan keeps full hash lazy for unique files")
	require.NoError(t, db.Close())

	out, err := runCLI(t, archivePlanArgs(dbPath, srcID, archive)...)
	require.NoError(t, err, out)
	assertContains(t, out, "already in archive: 1", "confirmed by check: 1")

	db = openTestDB(t, dbPath)
	rows, err = db.ListFilesBySource(context.Background(), srcID)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	require.Len(t, rows, 1)
	assert.NotEmpty(t, rows[0].FullHash, "planning persists the computed full hash")
}

func TestApply_SameFSMoveRecordsActualHashNotStaleScanHash(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	archive := filepath.Join(t.TempDir(), "archive")
	srcRoot := filepath.Join(t.TempDir(), "src")
	srcPath := writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", applyMinimalJPEG)
	srcID := scanSourceCLI(t, dbPath, srcRoot)

	h1, err := hash.FullHash(srcPath)
	require.NoError(t, err)
	db := openTestDB(t, dbPath)
	records, err := db.ListFilesBySource(context.Background(), srcID)
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.NoError(t, db.SetFullHashes(context.Background(), map[int64]string{records[0].ID: h1}))
	require.NoError(t, db.Close())

	changed := flipLastByte(applyMinimalJPEG, 0x44)
	h2, err := hash.FullHash(writeMedia(t, srcRoot, "DCIM/IMG_20190412_143059.jpg", changed))
	require.NoError(t, err)
	require.NotEqual(t, h1, h2)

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
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)

	targetPath := filepath.Join(archive, "2019", "2019-04", "2019-04-12_143059_IMG_20190412_143059.jpg")
	got, err := os.ReadFile(targetPath)
	require.NoError(t, err)
	assert.Equal(t, changed, got)
	rows := archiveInventoryRows(t, dbPath, archive)
	require.Len(t, rows, 1)
	assert.Equal(t, h2, rows[0].Hash.String)

	// A new file with the stale old content must not be falsely skipped.
	srcB := filepath.Join(t.TempDir(), "srcB")
	writeMedia(t, srcB, "b.jpg", applyMinimalJPEG)
	srcBID := scanSourceCLI(t, dbPath, srcB)
	out, err = runCLI(t, archivePlanArgs(dbPath, srcBID, archive)...)
	require.NoError(t, err, out)
	assertContains(t, out, "already in archive: 0", "confirmed by check: 0")
	ops, err := latestPlanOps(t, dbPath)
	require.NoError(t, err)
	require.Len(t, ops, 1)
	assert.Equal(t, "copy", ops[0].Op)
	assert.NotEqual(t, "already_in_archive", ops[0].Category)
}

func TestPlan_ArchiveSourceRejectedBeforeOpeningOrMigratingDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	db := openTestDB(t, dbPath)
	_, err := db.Exec(`DROP TABLE archive_files`)
	require.NoError(t, err)
	_, err = db.Exec(`DROP TABLE archives`)
	require.NoError(t, err)
	_, err = db.Exec(`PRAGMA user_version = 3`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	before, err := os.ReadFile(dbPath)
	require.NoError(t, err)

	args := []string{
		"--db", dbPath, "plan",
		"--source", "1",
		"--archive-source", filepath.Join(t.TempDir(), "archive"),
		"--target", t.TempDir(),
		"--mode", "copy",
		"--layout", "year-month",
		"--name", "datetime-orig",
		"--dup-policy", "keep-in-place",
		"--unsorted-policy", "unsorted-dir",
		"--yes",
	}
	_, err = runCLI(t, args...)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--archive-source was removed")
	assert.Equal(t, 2, ExitCode(err))

	after, err := os.ReadFile(dbPath)
	require.NoError(t, err)
	assert.Equal(t, before, after, "rejected flag must not touch the database file")

	raw, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	var version int
	require.NoError(t, raw.QueryRow(`PRAGMA user_version`).Scan(&version))
	assert.Equal(t, 3, version)
	var archivesTable string
	require.NoError(t, raw.QueryRow(
		`SELECT COALESCE((SELECT name FROM sqlite_master WHERE type='table' AND name='archives'), '')`,
	).Scan(&archivesTable))
	assert.Empty(t, archivesTable)
	require.NoError(t, raw.Close())

	backups, err := filepath.Glob(dbPath + ".bak-*")
	require.NoError(t, err)
	assert.Empty(t, backups)

	freshDB := filepath.Join(t.TempDir(), "fresh.sqlite")
	freshArgs := append([]string{"--db", freshDB}, args[2:]...)
	_, err = runCLI(t, freshArgs...)
	require.Error(t, err)
	assert.Equal(t, 2, ExitCode(err))
	assert.NoFileExists(t, freshDB)
}

func TestPlanHelp_TargetUsesArchiveInventorySemantics(t *testing.T) {
	out, err := runCLI(t, "--db", filepath.Join(t.TempDir(), "db.sqlite"), "plan", "--help")
	require.NoError(t, err, out)
	assert.Contains(t, out, "compatibility alias for --archive; uses archive inventory")
	assert.NotContains(t, out, "non-inventory legacy")
}

func assertNoFilesUnder(t *testing.T, root string) {
	t.Helper()
	_, err := os.Stat(root)
	if os.IsNotExist(err) {
		return
	}
	require.NoError(t, err)
	err = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			t.Errorf("unexpected file left under %s: %s", root, path)
		}
		return nil
	})
	require.NoError(t, err)
}

func latestPlanOps(t *testing.T, dbPath string) ([]storage.Operation, error) {
	t.Helper()
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	saved, err := db.LatestPlan(context.Background())
	if err != nil {
		return nil, err
	}
	return db.ListOperations(context.Background(), saved.ID)
}

func latestPlan(t *testing.T, dbPath string) (storage.Plan, error) {
	t.Helper()
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	return db.LatestPlan(context.Background())
}
