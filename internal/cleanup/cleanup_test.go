package cleanup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

const fixtureContent = "fotorefile cleanup fixture"

type fixture struct {
	ctx context.Context
	db  *storage.DB

	srcRoot string
	target  string

	dupPath       string
	canonicalPath string
	hash          string

	plan storage.Plan
}

func newFixture(t *testing.T, applied bool) *fixture {
	t.Helper()

	ctx := context.Background()
	db, err := storage.New(filepath.Join(t.TempDir(), "db.sqlite"))
	require.NoError(t, err)

	f := &fixture{
		ctx:     ctx,
		db:      db,
		srcRoot: t.TempDir(),
		target:  t.TempDir(),
	}
	t.Cleanup(func() { _ = db.Close() })

	content := []byte(fixtureContent)
	f.hash = hashOf(content)
	canonSrc := filepath.Join(f.srcRoot, "DCIM", "IMG_20190412_143059.jpg")
	f.dupPath = filepath.Join(f.srcRoot, "backup", "IMG_20190412_143059.jpg")
	f.canonicalPath = filepath.Join(f.target, "2019", "2019-04", "IMG_20190412_143059.jpg")

	for _, p := range []string{canonSrc, f.dupPath, f.canonicalPath} {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, content, 0o644))
	}

	src, err := db.UpsertSource(ctx, f.srcRoot)
	require.NoError(t, err)

	now := time.Now()
	require.NoError(t, db.UpsertFiles(ctx, []storage.FileRecord{
		fileRecord(src.ID, "DCIM/IMG_20190412_143059.jpg", f.hash, now),
		fileRecord(src.ID, "backup/IMG_20190412_143059.jpg", f.hash, now),
	}))

	ids := fileIDsByRelPath(t, db, src.ID)
	f.plan = createPlan(t, db, storage.CreatePlanInput{
		Mode:             "copy",
		TargetRoot:       f.target,
		LayoutTpl:        "year-month",
		NameTpl:          "datetime-orig",
		DupPolicy:        "keep-in-place",
		UnsortedPolicy:   "unsorted-dir",
		SourceIDs:        []int64{src.ID},
		ArchiveSourceIDs: nil,
		Ops: []storage.CreateOpInput{
			{
				FileID:   ids["DCIM/IMG_20190412_143059.jpg"],
				SrcPath:  canonSrc,
				DstPath:  f.canonicalPath,
				Op:       "copy",
				Category: "dated",
			},
			{
				FileID:   ids["backup/IMG_20190412_143059.jpg"],
				SrcPath:  f.dupPath,
				Op:       "skip_dup",
				Category: "skip_dup",
			},
		},
	})
	if applied {
		markPlanApplied(t, db, f.plan.ID)
	}
	return f
}

// addAppliedPlan records a second plan that skips the same file, emulating
// planning and applying the same source twice.
func (f *fixture) addAppliedPlan(t *testing.T) {
	t.Helper()
	f.addAppliedPlanWithCanonical(t, f.canonicalPath)
}

func (f *fixture) addAppliedPlanWithCanonical(t *testing.T, canonicalPath string) {
	t.Helper()

	canonSrc := filepath.Join(f.srcRoot, "DCIM", "IMG_20190412_143059.jpg")
	ids := fileIDsByRelPath(t, f.db, f.plan.SourceIDs[0])
	plan := createPlan(t, f.db, storage.CreatePlanInput{
		Mode:           "copy",
		TargetRoot:     f.target,
		LayoutTpl:      "year-month",
		NameTpl:        "datetime-orig",
		DupPolicy:      "keep-in-place",
		UnsortedPolicy: "unsorted-dir",
		SourceIDs:      f.plan.SourceIDs,
		Ops: []storage.CreateOpInput{
			{
				FileID:   ids["DCIM/IMG_20190412_143059.jpg"],
				SrcPath:  canonSrc,
				DstPath:  canonicalPath,
				Op:       "copy",
				Category: "dated",
			},
			{
				FileID:   ids["backup/IMG_20190412_143059.jpg"],
				SrcPath:  f.dupPath,
				Op:       "skip_dup",
				Category: "skip_dup",
			},
		},
	})
	markPlanApplied(t, f.db, plan.ID)
}

// addCandidateWithCanonical records another file with the canonical content
// and an applied plan that skips it, so two candidates resolve the same
// canonical copy.
func (f *fixture) addCandidateWithCanonical(t *testing.T, relPath string) string {
	t.Helper()

	path := filepath.Join(f.srcRoot, filepath.FromSlash(relPath))
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(fixtureContent), 0o644))

	srcID := f.plan.SourceIDs[0]
	require.NoError(t, f.db.UpsertFiles(f.ctx, []storage.FileRecord{
		fileRecord(srcID, relPath, f.hash, time.Now()),
	}))
	ids := fileIDsByRelPath(t, f.db, srcID)

	canonSrc := filepath.Join(f.srcRoot, "DCIM", "IMG_20190412_143059.jpg")
	plan := createPlan(t, f.db, storage.CreatePlanInput{
		Mode:           "copy",
		TargetRoot:     f.target,
		LayoutTpl:      "year-month",
		NameTpl:        "datetime-orig",
		DupPolicy:      "keep-in-place",
		UnsortedPolicy: "unsorted-dir",
		SourceIDs:      f.plan.SourceIDs,
		Ops: []storage.CreateOpInput{
			{
				FileID:   ids["DCIM/IMG_20190412_143059.jpg"],
				SrcPath:  canonSrc,
				DstPath:  f.canonicalPath,
				Op:       "copy",
				Category: "dated",
			},
			{
				FileID:   ids[relPath],
				SrcPath:  path,
				Op:       "skip_dup",
				Category: "skip_dup",
			},
		},
	})
	markPlanApplied(t, f.db, plan.ID)
	return path
}

func fileRecord(sourceID int64, relPath, hash string, now time.Time) storage.FileRecord {
	return storage.FileRecord{
		SourceID:      sourceID,
		RelPath:       relPath,
		Size:          int64(len(fixtureContent)),
		Mtime:         now,
		Kind:          "photo",
		TakenAt:       now,
		TakenAtSource: "exif",
		Reliable:      true,
		PartialHash:   "partial",
		FullHash:      hash,
	}
}

func createPlan(t *testing.T, db *storage.DB, in storage.CreatePlanInput) storage.Plan {
	t.Helper()
	plan, err := db.CreatePlan(context.Background(), in)
	require.NoError(t, err)
	return plan
}

func markPlanApplied(t *testing.T, db *storage.DB, planID int64) {
	t.Helper()
	ctx := context.Background()
	saved, err := db.GetPlan(ctx, planID)
	require.NoError(t, err)
	root, err := storage.CanonicalArchiveRoot(saved.TargetRoot)
	require.NoError(t, err)
	archive, err := db.UpsertArchive(ctx, root)
	require.NoError(t, err)
	ops, err := db.ListOperations(ctx, planID)
	require.NoError(t, err)
	require.NotEmpty(t, ops)
	for _, op := range ops {
		status := storage.OpStatusSkipped
		if op.Op == "copy" || op.Op == "move" {
			status = storage.OpStatusDone
		}
		require.NoError(t, db.SetOperationResult(ctx, op.ID, status, ""))
		if status != storage.OpStatusDone || op.DstPath == "" {
			continue
		}
		rel, err := filepath.Rel(saved.TargetRoot, op.DstPath)
		require.NoError(t, err)
		info, err := os.Stat(op.DstPath)
		require.NoError(t, err)
		data, err := os.ReadFile(op.DstPath)
		require.NoError(t, err)
		now := time.Now().UTC()
		_, err = db.UpsertArchiveFile(ctx, storage.ArchiveFile{
			ArchiveID:  archive.ID,
			RelPath:    filepath.ToSlash(rel),
			Size:       sql.NullInt64{Int64: info.Size(), Valid: true},
			Mtime:      sql.NullTime{Time: info.ModTime().UTC(), Valid: true},
			Hash:       sql.NullString{String: hashOf(data), Valid: true},
			OriginPath: sql.NullString{String: op.SrcPath, Valid: true},
			PlacedAt:   sql.NullTime{Time: now, Valid: true},
			Status:     storage.ArchiveStatusPresent,
			VerifiedAt: sql.NullTime{Time: now, Valid: true},
		})
		require.NoError(t, err)
	}
}

func fileIDsByRelPath(t *testing.T, db *storage.DB, sourceID int64) map[string]int64 {
	t.Helper()
	files, err := db.ListFilesBySource(context.Background(), sourceID)
	require.NoError(t, err)
	out := make(map[string]int64, len(files))
	for _, f := range files {
		out[f.RelPath] = f.ID
	}
	return out
}

func hashOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func countJournal(t *testing.T, db *storage.DB) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM journal`).Scan(&n))
	return n
}

func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := make(map[string]string)
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[rel] = string(data)
		return nil
	})
	require.NoError(t, err)
	return out
}

func TestBuildReport_IsReadOnlyAndListsVerifiedCandidate(t *testing.T) {
	f := newFixture(t, true)
	srcBefore := snapshotTree(t, f.srcRoot)
	targetBefore := snapshotTree(t, f.target)

	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)

	require.Len(t, report.Candidates, 1)
	c := report.Candidates[0]
	assert.True(t, c.Ready())
	assert.Equal(t, f.dupPath, c.SrcPath)
	assert.Equal(t, f.canonicalPath, c.CanonicalPath)
	assert.Equal(t, f.hash, c.ExpectedHash)
	assert.Equal(t, int64(len(fixtureContent)), c.Size)
	assert.Equal(t, 1, report.ReadyCount())
	assert.Equal(t, int64(len(fixtureContent)), report.BytesReady)

	assert.Equal(t, srcBefore, snapshotTree(t, f.srcRoot))
	assert.Equal(t, targetBefore, snapshotTree(t, f.target))
	assert.Zero(t, countJournal(t, f.db))

	formatted := report.Format()
	assert.Contains(t, formatted, "Cleanup candidates: 1")
	assert.Contains(t, formatted, "[ready]")
	assert.Contains(t, formatted, f.dupPath)
	assert.Contains(t, formatted, f.canonicalPath)
}

func TestBuildReport_PlanNotApplied_NoCandidates(t *testing.T) {
	f := newFixture(t, false)

	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	assert.Empty(t, report.Candidates)
}

func TestBuildReport_RejectsUnsafeCandidates(t *testing.T) {
	cases := []struct {
		name               string
		mutate             func(*testing.T, *fixture)
		wantStatus         CandidateStatus
		wantReason         string
		wantCandidateExist bool
	}{
		{
			name: "canonical missing",
			mutate: func(t *testing.T, f *fixture) {
				require.NoError(t, os.Remove(f.canonicalPath))
			},
			wantStatus:         StatusCanonicalBad,
			wantReason:         "canonical copy missing or corrupted",
			wantCandidateExist: true,
		},
		{
			name: "candidate gone",
			mutate: func(t *testing.T, f *fixture) {
				require.NoError(t, os.Remove(f.dupPath))
			},
			wantStatus:         StatusCandidateGone,
			wantReason:         "candidate already gone",
			wantCandidateExist: false,
		},
		{
			name: "canonical symlink to candidate",
			mutate: func(t *testing.T, f *fixture) {
				require.NoError(t, os.Remove(f.canonicalPath))
				require.NoError(t, os.Symlink(f.dupPath, f.canonicalPath))
			},
			wantStatus:         StatusCanonicalBad,
			wantReason:         "not a regular file",
			wantCandidateExist: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, true)
			tc.mutate(t, f)

			report, err := NewBuilder(f.db).BuildReport(f.ctx)
			require.NoError(t, err)
			require.Len(t, report.Candidates, 1)

			c := report.Candidates[0]
			assert.False(t, c.Ready())
			assert.Equal(t, tc.wantStatus, c.Status)
			assert.Contains(t, c.Reason, tc.wantReason)
			assert.Contains(t, report.Format(), string(tc.wantStatus))

			res, err := NewBuilder(f.db).Delete(f.ctx, report)
			require.NoError(t, err)
			assert.Zero(t, res.Deleted)
			assert.Equal(t, 1, res.Skipped)
			assert.Zero(t, countJournal(t, f.db))

			if tc.wantCandidateExist {
				assert.FileExists(t, f.dupPath)
			} else {
				assert.NoFileExists(t, f.dupPath)
			}
		})
	}
}

func TestBuildReport_ArchiveLookupErrorIsNotIgnored(t *testing.T) {
	f := newFixture(t, true)
	_, err := f.db.Exec(`DROP TABLE archive_files`)
	require.NoError(t, err)
	_, err = f.db.Exec(`DROP TABLE archives`)
	require.NoError(t, err)

	_, err = NewBuilder(f.db).BuildReport(f.ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "archives")
}

func TestDelete_DeletesVerifiedCandidateAndJournals(t *testing.T) {
	f := newFixture(t, true)
	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)

	assert.Equal(t, 1, res.Deleted)
	assert.Zero(t, res.Skipped)
	assert.Zero(t, res.Rejected)
	assert.Zero(t, res.Errors)
	assert.Zero(t, res.JournalErrors)
	assert.Equal(t, int64(len(fixtureContent)), res.BytesFreed)
	assert.NoFileExists(t, f.dupPath)
	assert.FileExists(t, f.canonicalPath)

	require.Equal(t, 1, countJournal(t, f.db))
	var (
		opType, srcPath, dstPath, hash string
		planID                         sql.NullInt64
	)
	require.NoError(t, f.db.QueryRow(`
SELECT op_type, src_path, dst_path, hash, plan_id
FROM journal WHERE op_type = ?`, storage.JournalOpCleanupDelete).Scan(
		&opType, &srcPath, &dstPath, &hash, &planID,
	))
	assert.Equal(t, storage.JournalOpCleanupDelete, opType)
	assert.Equal(t, f.dupPath, srcPath)
	assert.Equal(t, f.canonicalPath, dstPath)
	assert.Equal(t, f.hash, hash)
	assert.False(t, planID.Valid)
}

// TestDelete_RejectsCandidateChangedAfterReport covers the window between
// the report (and interactive confirmation) and unlink.
func TestDelete_RejectsCandidateChangedAfterReport(t *testing.T) {
	f := newFixture(t, true)
	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	require.NoError(t, os.WriteFile(f.dupPath, []byte("edited after the report"), 0o644))

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)

	assert.Zero(t, res.Deleted)
	assert.Zero(t, res.Errors)
	assert.Equal(t, 1, res.Rejected)
	require.Len(t, res.RejectedPaths, 1)
	assert.Equal(t, StatusCandidateChanged, res.RejectedPaths[0].Status)
	assert.FileExists(t, f.dupPath)
	assert.FileExists(t, f.canonicalPath)
	assert.Zero(t, countJournal(t, f.db))
	assert.Contains(t, res.Format(), string(StatusCandidateChanged))
}

func TestDelete_RejectsCanonicalChangedAfterReport(t *testing.T) {
	f := newFixture(t, true)
	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	require.NoError(t, os.WriteFile(f.canonicalPath, []byte("corrupted canonical"), 0o644))

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)

	assert.Zero(t, res.Deleted)
	assert.Equal(t, 1, res.Rejected)
	require.Len(t, res.RejectedPaths, 1)
	assert.Equal(t, StatusCanonicalBad, res.RejectedPaths[0].Status)
	assert.FileExists(t, f.dupPath)
	assert.Zero(t, countJournal(t, f.db))
}

func TestDelete_JournalFailureIsReported(t *testing.T) {
	f := newFixture(t, true)
	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)

	require.NoError(t, f.db.Close())

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)

	assert.Equal(t, 1, res.Deleted)
	assert.Equal(t, 1, res.JournalErrors)
	assert.NoFileExists(t, f.dupPath)
	assert.Contains(t, res.Format(), "not journaled")
}

func TestDelete_RepeatedPlans_DeleteOnceWithoutErrors(t *testing.T) {
	f := newFixture(t, true)
	f.addAppliedPlan(t)

	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)

	assert.Equal(t, 1, res.Deleted)
	assert.Zero(t, res.Errors)
	assert.Equal(t, 1, countJournal(t, f.db))
}

func TestBuildReport_ArchiveInventoryResolvesCanonical(t *testing.T) {
	ctx := context.Background()
	db, err := storage.New(filepath.Join(t.TempDir(), "db.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	srcRoot := t.TempDir()
	archiveRoot := t.TempDir()
	hash := hashOf([]byte(fixtureContent))

	candidatePath := filepath.Join(srcRoot, "inbox", "x.jpg")
	archivePath := filepath.Join(archiveRoot, "2019", "x.jpg")
	for _, p := range []string{candidatePath, archivePath} {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(fixtureContent), 0o644))
	}

	src, err := db.UpsertSource(ctx, srcRoot)
	require.NoError(t, err)
	root, err := storage.CanonicalArchiveRoot(archiveRoot)
	require.NoError(t, err)
	archive, err := db.UpsertArchive(ctx, root)
	require.NoError(t, err)
	info, err := os.Stat(archivePath)
	require.NoError(t, err)
	now := time.Now().UTC()
	_, err = db.UpsertArchiveFile(ctx, storage.ArchiveFile{
		ArchiveID:  archive.ID,
		RelPath:    "2019/x.jpg",
		Size:       sql.NullInt64{Int64: info.Size(), Valid: true},
		Mtime:      sql.NullTime{Time: info.ModTime().UTC(), Valid: true},
		Hash:       sql.NullString{String: hash, Valid: true},
		PlacedAt:   sql.NullTime{Time: now, Valid: true},
		Status:     storage.ArchiveStatusPresent,
		VerifiedAt: sql.NullTime{Time: now, Valid: true},
	})
	require.NoError(t, err)

	require.NoError(t, db.UpsertFiles(ctx, []storage.FileRecord{
		fileRecord(src.ID, "inbox/x.jpg", hash, now),
	}))

	candidateID := fileIDsByRelPath(t, db, src.ID)["inbox/x.jpg"]
	plan := createPlan(t, db, storage.CreatePlanInput{
		Mode:           "copy",
		TargetRoot:     archiveRoot,
		LayoutTpl:      "year-month",
		NameTpl:        "datetime-orig",
		DupPolicy:      "keep-in-place",
		UnsortedPolicy: "unsorted-dir",
		SourceIDs:      []int64{src.ID},
		Ops: []storage.CreateOpInput{{
			FileID:   candidateID,
			SrcPath:  candidatePath,
			Op:       "skip_dup",
			Category: "already_in_archive",
		}},
	})
	markPlanApplied(t, db, plan.ID)

	report, err := NewBuilder(db).BuildReport(ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)
	c := report.Candidates[0]
	assert.True(t, c.Ready())
	assert.Equal(t, archivePath, c.CanonicalPath)

	res, err := NewBuilder(db).Delete(ctx, report)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Deleted)
	assert.NoFileExists(t, candidatePath)
	assert.FileExists(t, archivePath)
}

func TestBuildReport_UsesNewerValidCanonical(t *testing.T) {
	f := newFixture(t, true)
	require.NoError(t, os.Remove(f.canonicalPath))

	fresh := filepath.Join(f.target, "fresh", "copy.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(fresh), 0o755))
	require.NoError(t, os.WriteFile(fresh, []byte(fixtureContent), 0o644))
	f.addAppliedPlanWithCanonical(t, fresh)

	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	c := report.Candidates[0]
	assert.True(t, c.Ready())
	assert.Equal(t, fresh, c.CanonicalPath)

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Deleted)
	assert.NoFileExists(t, f.dupPath)
	assert.FileExists(t, fresh)
}

func TestBuildReport_CanceledContext_ReturnsErrorWithoutChanges(t *testing.T) {
	f := newFixture(t, true)
	before := snapshotTree(t, f.srcRoot)

	ctx, cancel := context.WithCancel(f.ctx)
	cancel()

	_, err := NewBuilder(f.db).BuildReport(ctx)
	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, before, snapshotTree(t, f.srcRoot))
	assert.Zero(t, countJournal(t, f.db))
}

func TestDelete_CanceledContext_DoesNotDelete(t *testing.T) {
	f := newFixture(t, true)
	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	ctx, cancel := context.WithCancel(f.ctx)
	cancel()

	res, err := NewBuilder(f.db).Delete(ctx, report)
	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, res.Deleted)
	assert.FileExists(t, f.dupPath)
	assert.Zero(t, countJournal(t, f.db))
}

func TestBuildReport_AlreadyCleanedCandidateExcluded(t *testing.T) {
	f := newFixture(t, true)
	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)
	require.Equal(t, 1, res.Deleted)

	report, err = NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	assert.Empty(t, report.Candidates)
}

func TestBuildReport_OldJournalDoesNotHideNewCandidate(t *testing.T) {
	f := newFixture(t, true)
	_, err := f.db.Exec(`
INSERT INTO journal (op_type, src_path, dst_path, hash, executed_at)
VALUES (?, ?, ?, ?, ?)`,
		storage.JournalOpCleanupDelete, f.dupPath, f.canonicalPath, f.hash, "2000-01-01 00:00:00",
	)
	require.NoError(t, err)

	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)
	assert.True(t, report.Candidates[0].Ready())
}

func TestBuildReport_UnjournaledDeletionShowsCandidateGone(t *testing.T) {
	f := newFixture(t, true)
	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)
	require.Equal(t, 1, res.Deleted)

	_, err = f.db.Exec(`DELETE FROM journal`)
	require.NoError(t, err)

	report, err = NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)
	assert.Equal(t, StatusCandidateGone, report.Candidates[0].Status)
}

func TestBuildReport_CandidateNotRegular_MarksChanged(t *testing.T) {
	f := newFixture(t, true)
	require.NoError(t, os.Remove(f.dupPath))
	require.NoError(t, os.Mkdir(f.dupPath, 0o755))

	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	c := report.Candidates[0]
	assert.Equal(t, StatusCandidateChanged, c.Status)
	assert.Contains(t, c.Reason, "not a regular file")

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)
	assert.Zero(t, res.Deleted)
	assert.Equal(t, 1, res.Skipped)
	info, err := os.Stat(f.dupPath)
	require.NoError(t, err)
	assert.True(t, info.IsDir())
	assert.Zero(t, countJournal(t, f.db))
}

func TestBuildReport_HashesSharedCanonicalOnce(t *testing.T) {
	f := newFixture(t, true)
	f.addCandidateWithCanonical(t, "backup2/IMG_20190412_143059.jpg")

	cache := newCanonicalHashCache()
	report, err := NewBuilder(f.db).buildReport(f.ctx, cache)
	require.NoError(t, err)

	require.Len(t, report.Candidates, 2)
	assert.Equal(t, 2, report.ReadyCount())
	assert.Equal(t, 1, cache.misses, "shared canonical must be hashed only once")
	assert.Equal(t, 1, cache.hits)
}

func TestCanonicalHashCache_InvalidatesChangedCanonical(t *testing.T) {
	first := []byte("aaaa")
	cases := []struct {
		name        string
		mutate      func(t *testing.T, path string, before os.FileInfo)
		wantContent []byte
	}{
		{
			name: "content and size change",
			mutate: func(t *testing.T, path string, _ os.FileInfo) {
				require.NoError(t, os.WriteFile(path, []byte("bbbbbbbb"), 0o644))
			},
			wantContent: []byte("bbbbbbbb"),
		},
		{
			name: "mtime change only",
			mutate: func(t *testing.T, path string, before os.FileInfo) {
				ts := before.ModTime().Add(2 * time.Second)
				require.NoError(t, os.Chtimes(path, ts, ts))
			},
			wantContent: first,
		},
		{
			name: "replaced file with same size and mtime",
			mutate: func(t *testing.T, path string, before os.FileInfo) {
				// Build the replacement while the original still exists, so the
				// new file cannot reuse its inode, then swap it in atomically.
				replacement := path + ".new"
				require.NoError(t, os.WriteFile(replacement, []byte("bbbb"), 0o644))
				require.NoError(t, os.Chtimes(replacement, before.ModTime(), before.ModTime()))
				require.NoError(t, os.Rename(replacement, path))
			},
			wantContent: []byte("bbbb"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "canonical.jpg")
			require.NoError(t, os.WriteFile(path, first, 0o644))

			cache := newCanonicalHashCache()
			before, err := os.Lstat(path)
			require.NoError(t, err)
			_, err = cache.hashFile(path, before)
			require.NoError(t, err)

			tc.mutate(t, path, before)

			fresh, err := os.Lstat(path)
			require.NoError(t, err)
			got, err := cache.hashFile(path, fresh)
			require.NoError(t, err)
			assert.Equal(t, hashOf(tc.wantContent), got)
			assert.Equal(t, 2, cache.misses, "changed canonical must be re-hashed")
			assert.Zero(t, cache.hits)
		})
	}
}

// BenchmarkCanonicalHashCache contrasts re-validating a cached canonical
// hash with re-reading the file for every candidate.
func BenchmarkCanonicalHashCache(b *testing.B) {
	path := filepath.Join(b.TempDir(), "canonical.jpg")
	require.NoError(b, os.WriteFile(path, make([]byte, 1<<20), 0o644))

	b.Run("cached", func(b *testing.B) {
		cache := newCanonicalHashCache()
		for b.Loop() {
			info, err := os.Lstat(path)
			if err != nil {
				b.Fatal(err)
			}
			if _, err := cache.hashFile(path, info); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("uncached", func(b *testing.B) {
		for b.Loop() {
			if _, err := hash.FullHash(path); err != nil {
				b.Fatal(err)
			}
		}
	})
}
