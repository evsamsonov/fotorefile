package storage

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestArchiveRepository_CanonsStatesAndExactPaths(t *testing.T) {
	db, err := New(filepath.Join(t.TempDir(), "db.sqlite"))
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	root, err := CanonicalArchiveRoot(t.TempDir())
	require.NoError(t, err)
	archive, err := db.UpsertArchive(ctx, root)
	require.NoError(t, err)
	archiveAgain, err := db.UpsertArchive(ctx, root)
	require.NoError(t, err)
	assert.Equal(t, archive.ID, archiveAgain.ID)

	now := time.Now().UTC()
	size10 := sql.NullInt64{Int64: 10, Valid: true}
	mtime := sql.NullTime{Time: now, Valid: true}
	present, err := db.UpsertArchiveFile(ctx, ArchiveFile{
		ArchiveID:  archive.ID,
		RelPath:    "2019/A.jpg",
		Size:       size10,
		Mtime:      mtime,
		Hash:       sql.NullString{String: "h1", Valid: true},
		OriginPath: sql.NullString{String: "/src/A.jpg", Valid: true},
		Status:     ArchiveStatusPresent,
		VerifiedAt: mtime,
	})
	require.NoError(t, err)
	_, err = db.UpsertArchiveFile(ctx, ArchiveFile{
		ArchiveID: archive.ID,
		RelPath:   "2019/a.jpg",
		Size:      size10,
		Mtime:     mtime,
		Hash:      sql.NullString{String: "h1", Valid: true},
		Status:    ArchiveStatusPresent,
	})
	require.NoError(t, err)
	_, err = db.UpsertArchiveFile(ctx, ArchiveFile{
		ArchiveID: archive.ID,
		RelPath:   "seeded.jpg",
		Hash:      sql.NullString{String: "h2", Valid: true},
		Status:    ArchiveStatusUnverified,
	})
	require.NoError(t, err)
	for _, status := range []string{ArchiveStatusMissing, ArchiveStatusChanged, ArchiveStatusConflict} {
		_, err = db.UpsertArchiveFile(ctx, ArchiveFile{
			ArchiveID: archive.ID,
			RelPath:   status + ".jpg",
			Size:      size10,
			Mtime:     mtime,
			Hash:      sql.NullString{String: "h1", Valid: true},
			Status:    status,
		})
		require.NoError(t, err)
	}

	// Present rows are filtered by incoming size; unverified rows are not.
	canons, err := db.ListArchiveCanonsByHash(ctx, archive.ID, "h1", 10)
	require.NoError(t, err)
	require.Len(t, canons, 2)
	paths := []string{canons[0].RelPath, canons[1].RelPath}
	assert.ElementsMatch(t, []string{"2019/A.jpg", "2019/a.jpg"}, paths)

	none, err := db.ListArchiveCanonsByHash(ctx, archive.ID, "h1", 99)
	require.NoError(t, err)
	assert.Empty(t, none)

	seeded, err := db.ListArchiveCanonsByHash(ctx, archive.ID, "h2", 99)
	require.NoError(t, err)
	require.Len(t, seeded, 1)
	assert.Equal(t, ArchiveStatusUnverified, seeded[0].Status)

	// State transitions update verification fields without losing provenance.
	present.Status = ArchiveStatusChanged
	present.PreviousHash = sql.NullString{String: "h1", Valid: true}
	present.ChangedAt = sql.NullTime{Time: now.Add(time.Second), Valid: true}
	present.Hash = sql.NullString{String: "h1-new", Valid: true}
	require.NoError(t, db.UpdateArchiveFileVerification(ctx, present))
	updated, err := db.GetArchiveFile(ctx, archive.ID, "2019/A.jpg")
	require.NoError(t, err)
	assert.Equal(t, ArchiveStatusChanged, updated.Status)
	assert.Equal(t, "/src/A.jpg", updated.OriginPath.String)
	assert.Equal(t, "h1-new", updated.Hash.String)
	assert.Equal(t, "h1", updated.PreviousHash.String)
	assert.True(t, updated.ChangedAt.Valid)

	require.NoError(t, db.SetArchiveFileStatus(ctx, updated.ID, ArchiveStatusMissing, now))
	missing, err := db.GetArchiveFile(ctx, archive.ID, "2019/A.jpg")
	require.NoError(t, err)
	assert.Equal(t, ArchiveStatusMissing, missing.Status)
	assert.Equal(t, "/src/A.jpg", missing.OriginPath.String)

	require.NoError(t, db.MarkArchiveFileConflict(ctx, missing.ID, "_conflicts/t/2019/A.jpg", now))
	conflict, err := db.GetArchiveFile(ctx, archive.ID, "_conflicts/t/2019/A.jpg")
	require.NoError(t, err)
	assert.Equal(t, ArchiveStatusConflict, conflict.Status)
	assert.Equal(t, "/src/A.jpg", conflict.OriginPath.String)

	// Upserting the same path updates the row instead of duplicating it and
	// replaces the hash rather than keeping the COALESCE'd old value.
	again, err := db.UpsertArchiveFile(ctx, ArchiveFile{
		ArchiveID:  archive.ID,
		RelPath:    "2019/a.jpg",
		Size:       sql.NullInt64{Int64: 11, Valid: true},
		Mtime:      mtime,
		Hash:       sql.NullString{String: "h1-overwritten", Valid: true},
		Status:     ArchiveStatusPresent,
		VerifiedAt: mtime,
	})
	require.NoError(t, err)
	assert.Equal(t, size10.Int64+1, again.Size.Int64)
	assert.Equal(t, "h1-overwritten", again.Hash.String)
	files, err := db.ListArchiveFiles(ctx, archive.ID)
	require.NoError(t, err)
	for _, f := range files {
		if f.RelPath == "2019/a.jpg" && f.ID != again.ID {
			t.Fatalf("duplicate row for case-sensitive path: %+v", f)
		}
	}
}

func TestCanonicalArchiveRoot_SymlinkAndRelativePath(t *testing.T) {
	base := t.TempDir()
	realRoot := filepath.Join(base, "real-archive")
	require.NoError(t, os.MkdirAll(realRoot, 0o755))
	link := filepath.Join(base, "archive-link")
	require.NoError(t, os.Symlink(realRoot, link))

	canonicalReal, err := CanonicalArchiveRoot(realRoot)
	require.NoError(t, err)
	canonicalLink, err := CanonicalArchiveRoot(link)
	require.NoError(t, err)
	assert.Equal(t, canonicalReal, canonicalLink)

	wd, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(base))
	t.Cleanup(func() { _ = os.Chdir(wd) })
	canonicalRel, err := CanonicalArchiveRoot("real-archive")
	require.NoError(t, err)
	assert.Equal(t, canonicalReal, canonicalRel)
}

func TestCanonicalArchiveRoot_ResolvesSymlinkInExistingPrefix(t *testing.T) {
	base := t.TempDir()
	realRoot := filepath.Join(base, "real")
	require.NoError(t, os.MkdirAll(realRoot, 0o755))
	link := filepath.Join(base, "link")
	require.NoError(t, os.Symlink(realRoot, link))

	pending := filepath.Join(link, "archive")
	before, err := CanonicalArchiveRoot(pending)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(pending, 0o755))
	after, err := CanonicalArchiveRoot(pending)
	require.NoError(t, err)
	canonicalReal, err := CanonicalArchiveRoot(filepath.Join(realRoot, "archive"))
	require.NoError(t, err)
	assert.Equal(t, canonicalReal, before)
	assert.Equal(t, before, after)

	db, err := New(filepath.Join(t.TempDir(), "db.sqlite"))
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	ctx := context.Background()
	a1, err := db.UpsertArchive(ctx, before)
	require.NoError(t, err)
	a2, err := db.UpsertArchive(ctx, after)
	require.NoError(t, err)
	assert.Equal(t, a1.ID, a2.ID)
	summaries, err := db.ListArchiveSummaries(ctx)
	require.NoError(t, err)
	assert.Len(t, summaries, 1)
}
