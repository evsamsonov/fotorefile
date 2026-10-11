package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceRelatedGroupsForSource_RewritesWithoutDuplicating(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	ctx := context.Background()
	src, err := db.UpsertSource(ctx, t.TempDir())
	require.NoError(t, err)

	taken := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	require.NoError(t, db.UpsertFiles(ctx, []FileRecord{
		{
			SourceID:      src.ID,
			RelPath:       "IMG_1234.CR2",
			Size:          10,
			Mtime:         taken,
			Kind:          "raw",
			TakenAt:       taken,
			TakenAtSource: "exif",
			Reliable:      true,
		},
		{
			SourceID:      src.ID,
			RelPath:       "IMG_1234.JPG",
			Size:          11,
			Mtime:         taken,
			Kind:          "photo",
			TakenAt:       taken,
			TakenAtSource: "exif",
			Reliable:      true,
		},
	}))

	files, err := db.ListFilesBySource(ctx, src.ID)
	require.NoError(t, err)
	require.Len(t, files, 2)

	groups := []RelatedGroupAssignment{
		{
			Kind:    GroupKindRawJPEG,
			FileIDs: []int64{files[0].ID, files[1].ID},
		},
	}
	require.NoError(t, db.ReplaceRelatedGroupsForSource(ctx, src.ID, groups))
	assertSameGroup(ctx, t, db, src.ID)

	require.NoError(t, db.ReplaceRelatedGroupsForSource(ctx, src.ID, groups))
	assertSameGroup(ctx, t, db, src.ID)
}

func assertSameGroup(ctx context.Context, t *testing.T, db *DB, sourceID int64) {
	t.Helper()

	files, err := db.ListFilesBySource(ctx, sourceID)
	require.NoError(t, err)
	require.Len(t, files, 2)
	assert.NotZero(t, files[0].GroupID)
	assert.Equal(t, files[0].GroupID, files[1].GroupID)

	var groupCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM groups`).Scan(&groupCount))
	assert.Equal(t, 1, groupCount)
}
