package cli

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/cleanup"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

func setupCleanupFixture(t *testing.T) (dbPath, srcRoot, target string) {
	t.Helper()
	dbPath = filepath.Join(t.TempDir(), "db.sqlite")
	srcRoot = filepath.Join(t.TempDir(), "src")
	target = filepath.Join(t.TempDir(), "archive")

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
	uniq[len(uniq)-2] ^= 0xff
	require.NoError(t, os.WriteFile(unique, uniq, 0o644))

	out, err := runCLI(t, "--db", dbPath, "scan", srcRoot)
	require.NoError(t, err, out)

	db := openTestDB(t, dbPath)
	srcs, err := db.ListSources(context.Background())
	_ = db.Close()
	require.NoError(t, err)
	require.Len(t, srcs, 1)

	out, err = runCLI(t, planNonInteractiveArgs(dbPath, srcs[0].ID, target)...)
	require.NoError(t, err, out)
	out, err = runCLI(t, "--db", dbPath, "apply")
	require.NoError(t, err, out)
	return dbPath, srcRoot, target
}

func mustBuildCleanupReport(t *testing.T, dbPath string) cleanup.Report {
	t.Helper()
	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	report, err := cleanup.NewBuilder(db).BuildReport(context.Background())
	require.NoError(t, err)
	return report
}

type stubCleanupConfirmer struct {
	result      bool
	err         error
	promptedFor int
}

func (s *stubCleanupConfirmer) Confirm(readyCount int) (bool, error) {
	s.promptedFor = readyCount
	return s.result, s.err
}

// runCleanupCLIWithStdin drives the real command tree with a scripted stdin,
// which exercises the non-TTY confirmation path.
func runCleanupCLIWithStdin(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	a := &app{}
	t.Cleanup(a.close)

	root := a.newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	err := root.Execute()
	a.close()
	return out.String(), err
}

type journalRow struct {
	OpType  string
	SrcPath string
	DstPath string
	Hash    string
	PlanID  sql.NullInt64
}

func mustJournalRows(t *testing.T, db *storage.DB, opType string) []journalRow {
	t.Helper()
	rows, err := db.Query(`
SELECT op_type, src_path, dst_path, COALESCE(hash, ''), plan_id
FROM journal WHERE op_type = ? ORDER BY id`, opType)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()

	var out []journalRow
	for rows.Next() {
		var r journalRow
		require.NoError(t, rows.Scan(&r.OpType, &r.SrcPath, &r.DstPath, &r.Hash, &r.PlanID))
		out = append(out, r)
	}
	require.NoError(t, rows.Err())
	return out
}

func TestCleanup_DeletesConfirmedDuplicate_WithYes(t *testing.T) {
	dbPath, _, _ := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	cand := before.Candidates[0]
	require.True(t, cand.Ready())

	out, err := runCLI(t, "--db", dbPath, "cleanup", "--yes")
	require.NoError(t, err, out)
	assertContains(t, out,
		"Cleanup candidates: 1", "ready to delete: 1",
		"Cleanup delete complete", "deleted: 1",
	)

	assert.NoFileExists(t, cand.SrcPath)
	canonData, err := os.ReadFile(cand.CanonicalPath)
	require.NoError(t, err)
	assert.Equal(t, applyMinimalJPEG, canonData)

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	rows := mustJournalRows(t, db, storage.JournalOpCleanupDelete)
	require.Len(t, rows, 1)
	assert.Equal(t, cand.SrcPath, rows[0].SrcPath)
	assert.Equal(t, cand.CanonicalPath, rows[0].DstPath)
	assert.False(t, rows[0].PlanID.Valid)
}

func TestCleanup_CanonicalCorrupted_SkipsDeletion(t *testing.T) {
	dbPath, _, _ := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	require.True(t, before.Candidates[0].Ready())
	cand := before.Candidates[0]

	corrupted := []byte("this-is-not-the-original-content-at-all")
	require.NoError(t, os.WriteFile(cand.CanonicalPath, corrupted, 0o644))

	out, err := runCLI(t, "--db", dbPath, "cleanup", "--yes")
	require.NoError(t, err, out)
	assertContains(t, out,
		"Cleanup candidates: 1", "ready to delete: 0",
		string(cleanup.StatusCanonicalBad), "Nothing to delete.",
	)

	assert.FileExists(t, cand.SrcPath)
	got, err := os.ReadFile(cand.CanonicalPath)
	require.NoError(t, err)
	assert.Equal(t, corrupted, got)

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	assert.Empty(t, mustJournalRows(t, db, storage.JournalOpCleanupDelete))
}

func TestCleanup_CandidateChangedSinceScan_SkipsDeletion(t *testing.T) {
	dbPath, _, _ := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	require.True(t, before.Candidates[0].Ready())
	cand := before.Candidates[0]

	changed := []byte("duplicate-was-edited-after-scan")
	require.NoError(t, os.WriteFile(cand.SrcPath, changed, 0o644))

	out, err := runCLI(t, "--db", dbPath, "cleanup", "--yes")
	require.NoError(t, err, out)
	assertContains(t, out,
		"Cleanup candidates: 1", "ready to delete: 0",
		string(cleanup.StatusCandidateChanged), "Nothing to delete.",
	)

	got, err := os.ReadFile(cand.SrcPath)
	require.NoError(t, err)
	assert.Equal(t, changed, got)

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	assert.Empty(t, mustJournalRows(t, db, storage.JournalOpCleanupDelete))
}

func TestCleanup_ConfirmYes_Deletes(t *testing.T) {
	dbPath, _, _ := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	cand := before.Candidates[0]
	require.True(t, cand.Ready())

	confirmer := &stubCleanupConfirmer{result: true}

	out, err := runCLIWithApp(t, &app{cleanupConfirm: confirmer}, "--db", dbPath, "cleanup")
	require.NoError(t, err, out)
	assertContains(t, out, "Cleanup candidates: 1", "Cleanup delete complete", "deleted: 1")
	assert.Equal(t, 1, confirmer.promptedFor)

	assert.NoFileExists(t, cand.SrcPath)
	assert.FileExists(t, cand.CanonicalPath)
}

func TestCleanup_ConfirmError_NotDoubleWrapped(t *testing.T) {
	dbPath, _, _ := setupCleanupFixture(t)

	confirmer := &stubCleanupConfirmer{err: errors.New("boom")}

	_, err := runCLIWithApp(t, &app{cleanupConfirm: confirmer}, "--db", dbPath, "cleanup")
	require.EqualError(t, err, "confirm cleanup: boom")
	assert.NotContains(t, err.Error(), "run form: run form")
}

func TestCleanup_JournalFailure_ReturnsError(t *testing.T) {
	dbPath, _, _ := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	cand := before.Candidates[0]

	db := openTestDB(t, dbPath)
	_, err := db.Exec(`
CREATE TRIGGER fail_cleanup_delete
BEFORE INSERT ON journal
WHEN NEW.op_type = '` + storage.JournalOpCleanupDelete + `'
BEGIN
    SELECT RAISE(ABORT, 'journal blocked');
END`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	out, err := runCLI(t, "--db", dbPath, "cleanup", "--yes")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "1 deletion(s) not journaled")
	assertContains(t, out, "Cleanup delete complete", "journal errors: 1")

	assert.NoFileExists(t, cand.SrcPath)

	db = openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	assert.Empty(t, mustJournalRows(t, db, storage.JournalOpCleanupDelete))
}

func TestCleanup_DeclineConfirmation_NoChanges(t *testing.T) {
	dbPath, srcRoot, target := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	require.True(t, before.Candidates[0].Ready())

	srcBefore := snapshotTree(t, srcRoot)
	targetBefore := snapshotTree(t, target)

	out, err := runCLIWithApp(
		t,
		&app{cleanupConfirm: &stubCleanupConfirmer{}},
		"--db", dbPath, "cleanup",
	)
	require.NoError(t, err, out)
	assertContains(t, out, "Cleanup candidates: 1", "ready to delete: 1", "Cleanup cancelled")

	assert.Equal(t, srcBefore, snapshotTree(t, srcRoot))
	assert.Equal(t, targetBefore, snapshotTree(t, target))

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	assert.Empty(t, mustJournalRows(t, db, storage.JournalOpCleanupDelete))
}

func TestCleanup_DryRunWithCandidates_NoChanges(t *testing.T) {
	dbPath, srcRoot, target := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	cand := before.Candidates[0]
	require.True(t, cand.Ready())

	srcBefore := snapshotTree(t, srcRoot)
	targetBefore := snapshotTree(t, target)

	out, err := runCleanupCLIWithStdin(t, "", "--db", dbPath, "cleanup", "--dry-run")
	require.NoError(t, err, out)
	assertContains(t, out,
		"Cleanup candidates: 1", "ready to delete: 1",
		"Dry run: no files were deleted.",
	)
	assert.NotContains(t, out, "Cleanup delete complete")

	assert.FileExists(t, cand.SrcPath)
	assert.Equal(t, srcBefore, snapshotTree(t, srcRoot))
	assert.Equal(t, targetBefore, snapshotTree(t, target))

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	assert.Empty(t, mustJournalRows(t, db, storage.JournalOpCleanupDelete))
}

func TestCleanup_DryRunWithoutCandidates_Succeeds(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	out, err := runCleanupCLIWithStdin(t, "", "--db", dbPath, "cleanup", "--dry-run")
	require.NoError(t, err, out)
	assertContains(t, out, "Cleanup candidates: 0", "Dry run: no files were deleted.")
}

func TestCleanup_DryRun_DoesNotPrompt(t *testing.T) {
	dbPath, _, _ := setupCleanupFixture(t)

	confirmer := &stubCleanupConfirmer{err: errors.New("must not prompt")}

	out, err := runCLIWithApp(t, &app{cleanupConfirm: confirmer}, "--db", dbPath, "cleanup", "--dry-run")
	require.NoError(t, err, out)
	assert.Zero(t, confirmer.promptedFor)
	assertContains(t, out, "Dry run: no files were deleted.")
}

func TestCleanup_NonTTYDecline_NoChanges(t *testing.T) {
	dbPath, srcRoot, target := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	cand := before.Candidates[0]

	srcBefore := snapshotTree(t, srcRoot)
	targetBefore := snapshotTree(t, target)

	out, err := runCleanupCLIWithStdin(t, "n\n", "--db", dbPath, "cleanup")
	require.NoError(t, err, out)
	assertContains(t, out, "Delete 1 file(s)?", "Cleanup cancelled; no files were deleted.")
	assert.NotContains(t, out, "Cleanup delete complete")

	assert.FileExists(t, cand.SrcPath)
	assert.Equal(t, srcBefore, snapshotTree(t, srcRoot))
	assert.Equal(t, targetBefore, snapshotTree(t, target))

	db := openTestDB(t, dbPath)
	defer func() { _ = db.Close() }()
	assert.Empty(t, mustJournalRows(t, db, storage.JournalOpCleanupDelete))
}

func TestCleanup_NonTTYConfirm_Deletes(t *testing.T) {
	dbPath, _, _ := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	cand := before.Candidates[0]

	out, err := runCleanupCLIWithStdin(t, "yes\n", "--db", dbPath, "cleanup")
	require.NoError(t, err, out)
	assertContains(t, out, "deleted: 1")

	assert.NoFileExists(t, cand.SrcPath)
	assert.FileExists(t, cand.CanonicalPath)
}

func TestCleanup_NonTTYEOF_CancelsSafely(t *testing.T) {
	dbPath, _, _ := setupCleanupFixture(t)

	before := mustBuildCleanupReport(t, dbPath)
	require.Len(t, before.Candidates, 1)
	cand := before.Candidates[0]

	out, err := runCleanupCLIWithStdin(t, "", "--db", dbPath, "cleanup")
	require.NoError(t, err, out)
	assertContains(t, out, "Cleanup cancelled; no files were deleted.")

	assert.FileExists(t, cand.SrcPath)
}
