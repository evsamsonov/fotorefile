package inventory

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

type testArchive struct {
	db      *storage.DB
	svc     *Service
	root    string
	archive storage.Archive
}

func newTestArchive(t *testing.T) *testArchive {
	t.Helper()
	db, err := storage.New(filepath.Join(t.TempDir(), "db.sqlite"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	root := t.TempDir()
	svc := New(db)
	archive, err := svc.Register(context.Background(), root)
	require.NoError(t, err)
	return &testArchive{db: db, svc: svc, root: root, archive: archive}
}

func writeFile(t *testing.T, path string, data []byte, mtime time.Time) os.FileInfo {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, data, 0o644))
	require.NoError(t, os.Chtimes(path, mtime, mtime))
	info, err := os.Stat(path)
	require.NoError(t, err)
	return info
}

func presentRow(t *testing.T, a *testArchive, rel, content string, mtime time.Time) storage.ArchiveFile {
	t.Helper()
	abs := filepath.Join(a.root, filepath.FromSlash(rel))
	info := writeFile(t, abs, []byte(content), mtime)
	sum, err := hash.FullHash(abs)
	require.NoError(t, err)
	now := time.Now().UTC()
	row, err := a.db.UpsertArchiveFile(context.Background(), storage.ArchiveFile{
		ArchiveID:  a.archive.ID,
		RelPath:    rel,
		Size:       sql.NullInt64{Int64: info.Size(), Valid: true},
		Mtime:      sql.NullTime{Time: info.ModTime().UTC(), Valid: true},
		Hash:       sql.NullString{String: sum, Valid: true},
		OriginPath: sql.NullString{String: "/src/" + rel, Valid: true},
		PlacedAt:   sql.NullTime{Time: now, Valid: true},
		Status:     storage.ArchiveStatusPresent,
		VerifiedAt: sql.NullTime{Time: now, Valid: true},
	})
	require.NoError(t, err)
	return row
}

func TestPlanningHashes_TwoWayChecks(t *testing.T) {
	ctx := context.Background()
	mtime := time.Date(2024, 3, 1, 1, 30, 0, 0, time.UTC)

	t.Run("unchanged confirmed", func(t *testing.T) {
		a := newTestArchive(t)
		row := presentRow(t, a, "keep.jpg", "same-content", mtime)
		incomingHash := row.Hash.String
		confirmed, err := a.svc.PlanningHashes(ctx, a.archive, map[string]int64{incomingHash: row.Size.Int64}, true)
		require.NoError(t, err)
		assert.True(t, confirmed[incomingHash])
	})

	t.Run("deleted copy becomes missing", func(t *testing.T) {
		a := newTestArchive(t)
		row := presentRow(t, a, "gone.jpg", "gone-content", mtime)
		require.NoError(t, os.Remove(filepath.Join(a.root, "gone.jpg")))
		confirmed, err := a.svc.PlanningHashes(ctx, a.archive, map[string]int64{row.Hash.String: row.Size.Int64}, true)
		require.NoError(t, err)
		assert.False(t, confirmed[row.Hash.String])
		updated, err := a.db.GetArchiveFile(ctx, a.archive.ID, "gone.jpg")
		require.NoError(t, err)
		assert.Equal(t, storage.ArchiveStatusMissing, updated.Status)
		assert.Equal(t, "/src/gone.jpg", updated.OriginPath.String)
	})

	t.Run("changed size becomes changed", func(t *testing.T) {
		a := newTestArchive(t)
		row := presentRow(t, a, "changed.jpg", "old-content", mtime)
		writeFile(t, filepath.Join(a.root, "changed.jpg"), []byte("new-longer-content"), mtime.Add(time.Minute))
		confirmed, err := a.svc.PlanningHashes(ctx, a.archive, map[string]int64{row.Hash.String: row.Size.Int64}, true)
		require.NoError(t, err)
		assert.False(t, confirmed[row.Hash.String])
		updated, err := a.db.GetArchiveFile(ctx, a.archive.ID, "changed.jpg")
		require.NoError(t, err)
		assert.Equal(t, storage.ArchiveStatusChanged, updated.Status)
		assert.Equal(t, row.Hash.String, updated.PreviousHash.String)
		assert.True(t, updated.ChangedAt.Valid)
		assert.NotEqual(t, row.Hash.String, updated.Hash.String)
		assert.Equal(t, "/src/changed.jpg", updated.OriginPath.String)
	})

	t.Run("unverified seeded row verified by hash", func(t *testing.T) {
		a := newTestArchive(t)
		writeFile(t, filepath.Join(a.root, "seeded.jpg"), []byte("seeded-content"), mtime)
		sum, err := hash.FullHash(filepath.Join(a.root, "seeded.jpg"))
		require.NoError(t, err)
		_, err = a.db.UpsertArchiveFile(ctx, storage.ArchiveFile{
			ArchiveID:  a.archive.ID,
			RelPath:    "seeded.jpg",
			Hash:       sql.NullString{String: sum, Valid: true},
			OriginPath: sql.NullString{String: "/src/seeded.jpg", Valid: true},
			Status:     storage.ArchiveStatusUnverified,
		})
		require.NoError(t, err)
		confirmed, err := a.svc.PlanningHashes(ctx, a.archive, map[string]int64{sum: int64(len("seeded-content"))}, true)
		require.NoError(t, err)
		assert.True(t, confirmed[sum])
		updated, err := a.db.GetArchiveFile(ctx, a.archive.ID, "seeded.jpg")
		require.NoError(t, err)
		assert.Equal(t, storage.ArchiveStatusPresent, updated.Status)
		assert.True(t, updated.Size.Valid)
		assert.True(t, updated.Mtime.Valid)
		assert.Equal(t, "/src/seeded.jpg", updated.OriginPath.String)
	})

	t.Run("missing changed and legacy conflict rows are not confirmed", func(t *testing.T) {
		a := newTestArchive(t)
		for _, status := range []string{
			storage.ArchiveStatusMissing,
			storage.ArchiveStatusChanged,
			"conflict",
		} {
			writeFile(t, filepath.Join(a.root, status+".jpg"), []byte("same"), mtime)
			sum, err := hash.FullHash(filepath.Join(a.root, status+".jpg"))
			require.NoError(t, err)
			_, err = a.db.UpsertArchiveFile(ctx, storage.ArchiveFile{
				ArchiveID: a.archive.ID,
				RelPath:   status + ".jpg",
				Size:      sql.NullInt64{Int64: 4, Valid: true},
				Hash:      sql.NullString{String: sum, Valid: true},
				Status:    status,
			})
			require.NoError(t, err)
			confirmed, err := a.svc.PlanningHashes(ctx, a.archive, map[string]int64{sum: 4}, false)
			require.NoError(t, err)
			assert.False(t, confirmed[sum], status)
		}
	})
}

func TestVerify_RepairsInventoryWithoutTouchingDisk(t *testing.T) {
	ctx := context.Background()
	mtime := time.Date(2024, 3, 1, 1, 30, 0, 0, time.UTC)
	a := newTestArchive(t)

	presentRow(t, a, "good.jpg", "good", mtime)
	changed := presentRow(t, a, "changed.jpg", "old-changed", mtime)
	missing := presentRow(t, a, "missing.jpg", "will-missing", mtime)
	writeFile(t, filepath.Join(a.root, "changed.jpg"), []byte("new-changed-content"), mtime.Add(time.Minute))
	require.NoError(t, os.Remove(filepath.Join(a.root, "missing.jpg")))
	writeFile(t, filepath.Join(a.root, "added.jpg"), []byte("added-manually"), mtime)

	seededPath := filepath.Join(a.root, "seeded.jpg")
	writeFile(t, seededPath, []byte("seeded-ok"), mtime)
	seededHash, err := hash.FullHash(seededPath)
	require.NoError(t, err)
	_, err = a.db.UpsertArchiveFile(ctx, storage.ArchiveFile{
		ArchiveID:  a.archive.ID,
		RelPath:    "seeded.jpg",
		Hash:       sql.NullString{String: seededHash, Valid: true},
		OriginPath: sql.NullString{String: "/src/seeded.jpg", Valid: true},
		Status:     storage.ArchiveStatusUnverified,
	})
	require.NoError(t, err)

	before := snapshotFiles(t, a.root)
	report, err := a.svc.Verify(ctx, a.root)
	require.NoError(t, err)
	assert.Equal(t, before, snapshotFiles(t, a.root), "verify must not modify archive files")

	assert.Equal(t, 1, report.Added)
	assert.Equal(t, 1, report.Updated)
	assert.Equal(t, 1, report.Missing)
	assert.Equal(t, 1, report.Changed)
	assert.Equal(t, 3, report.Hashes) // added, changed, seeded
	assert.Equal(t, 5, report.Inventory)
	assert.Equal(t, 3, report.Confirmed)

	updatedChanged, err := a.db.GetArchiveFile(ctx, a.archive.ID, "changed.jpg")
	require.NoError(t, err)
	assert.Equal(t, storage.ArchiveStatusChanged, updatedChanged.Status)
	assert.Equal(t, changed.Hash.String, updatedChanged.PreviousHash.String)
	assert.True(t, updatedChanged.ChangedAt.Valid)
	var journalCount int
	require.NoError(t, a.db.QueryRow(`SELECT COUNT(*) FROM journal WHERE op_type = 'verify'`).Scan(&journalCount))
	assert.Equal(t, 1, journalCount)

	updatedMissing, err := a.db.GetArchiveFile(ctx, a.archive.ID, "missing.jpg")
	require.NoError(t, err)
	assert.Equal(t, storage.ArchiveStatusMissing, updatedMissing.Status)
	assert.Equal(t, missing.OriginPath.String, updatedMissing.OriginPath.String)

	updatedSeeded, err := a.db.GetArchiveFile(ctx, a.archive.ID, "seeded.jpg")
	require.NoError(t, err)
	assert.Equal(t, storage.ArchiveStatusPresent, updatedSeeded.Status)

	_, err = a.db.GetArchiveFile(ctx, a.archive.ID, "added.jpg")
	require.NoError(t, err)

	// Issues are ordered risk-first: changed, missing, then added and updated.
	kinds := make([]string, len(report.Issues))
	for i, issue := range report.Issues {
		kinds[i] = issue.Kind
	}
	require.Equal(t, []string{IssueChanged, IssueMissing, IssueAdded, IssueUpdated}, kinds)

	// A second verify is clean and does not duplicate changes.
	second, err := a.svc.Verify(ctx, a.root)
	require.NoError(t, err)
	assert.Zero(t, second.Added)
	assert.Zero(t, second.Updated)
	assert.Zero(t, second.Missing)
	assert.Zero(t, second.Changed)
	assert.Zero(t, second.Hashes)
	assert.Empty(t, second.Issues)
}

func TestVerify_RepairsLegacyConflictRow(t *testing.T) {
	ctx := context.Background()
	mtime := time.Date(2024, 3, 1, 1, 30, 0, 0, time.UTC)
	a := newTestArchive(t)

	path := filepath.Join(a.root, "legacy.jpg")
	writeFile(t, path, []byte("legacy-content"), mtime)
	sum, err := hash.FullHash(path)
	require.NoError(t, err)
	_, err = a.db.UpsertArchiveFile(ctx, storage.ArchiveFile{
		ArchiveID: a.archive.ID,
		RelPath:   "legacy.jpg",
		Hash:      sql.NullString{String: sum, Valid: true},
		Status:    "conflict",
	})
	require.NoError(t, err)

	report, err := a.svc.Verify(ctx, a.root)
	require.NoError(t, err)
	assert.Equal(t, 1, report.Updated)
	row, err := a.db.GetArchiveFile(ctx, a.archive.ID, "legacy.jpg")
	require.NoError(t, err)
	assert.Equal(t, storage.ArchiveStatusPresent, row.Status)
}

func TestVerify_ReportsCaseConflictWithoutMerging(t *testing.T) {
	probe := filepath.Join(t.TempDir(), "CaseProbe.jpg")
	require.NoError(t, os.WriteFile(probe, []byte("x"), 0o644))
	if _, err := os.Stat(filepath.Join(filepath.Dir(probe), "caseprobe.jpg")); err == nil {
		t.Skip("filesystem is case-insensitive")
	}

	ctx := context.Background()
	a := newTestArchive(t)
	mtime := time.Date(2024, 3, 1, 1, 30, 0, 0, time.UTC)
	writeFile(t, filepath.Join(a.root, "A.jpg"), []byte("upper"), mtime)
	writeFile(t, filepath.Join(a.root, "a.jpg"), []byte("lower"), mtime)

	report, err := a.svc.Verify(ctx, a.root)
	require.NoError(t, err)
	assert.Equal(t, 2, report.Added)
	rows, err := a.db.ListArchiveFiles(ctx, a.archive.ID)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.ElementsMatch(t, []string{"A.jpg", "a.jpg"}, []string{rows[0].RelPath, rows[1].RelPath})
	var conflictIssues int
	for _, issue := range report.Issues {
		if issue.Kind == IssueConflict {
			conflictIssues++
		}
	}
	assert.Equal(t, 1, conflictIssues)
}

func TestDeploymentWarning_UnlinkedJournalUnderArchive(t *testing.T) {
	ctx := context.Background()
	db, err := storage.New(filepath.Join(t.TempDir(), "db.sqlite"))
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	svc := New(db)
	root := t.TempDir()
	canonical, err := storage.CanonicalArchiveRoot(root)
	require.NoError(t, err)

	warning, err := svc.DeploymentWarning(ctx, root)
	require.NoError(t, err)
	assert.Empty(t, warning)

	require.NoError(t, db.InsertJournal(ctx, storage.JournalEntry{
		OpType:  "copy",
		SrcPath: "/src/a.jpg",
		DstPath: filepath.Join(root, "2019", "a.jpg"),
		Hash:    "h",
		PlanID:  0,
	}))

	warning, err = svc.DeploymentWarning(ctx, root)
	require.NoError(t, err)
	assert.Contains(t, warning, canonical)
	assert.Contains(t, warning, "not indexed")
	assert.Contains(t, warning, "archive verify")
}

func snapshotFiles(t *testing.T, root string) map[string]string {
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
		out[rel] = string(data) + "|" + info.ModTime().UTC().Format(time.RFC3339Nano)
		return nil
	})
	require.NoError(t, err)
	return out
}
