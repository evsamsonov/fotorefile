package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteSource_RefusesWhenPlanReferencesSource(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	ctx := context.Background()
	src, err := db.UpsertSource(ctx, filepath.Join(t.TempDir(), "src"))
	require.NoError(t, err)
	other, err := db.UpsertSource(ctx, filepath.Join(t.TempDir(), "other"))
	require.NoError(t, err)

	taken := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, db.UpsertFiles(ctx, []FileRecord{{
		SourceID:      src.ID,
		RelPath:       "a.jpg",
		Size:          4,
		Mtime:         taken,
		Kind:          "photo",
		TakenAt:       taken,
		TakenAtSource: "mtime",
	}}))

	target := t.TempDir()
	organizing, err := db.CreatePlan(ctx, CreatePlanInput{
		Mode:           "copy",
		TargetRoot:     target,
		LayoutTpl:      "{yyyy}",
		NameTpl:        "{orig}",
		DupPolicy:      "keep-in-place",
		UnsortedPolicy: "unsorted-dir",
		SourceIDs:      []int64{src.ID},
	})
	require.NoError(t, err)
	asArchive, err := db.CreatePlan(ctx, CreatePlanInput{
		Mode:             "copy",
		TargetRoot:       target,
		LayoutTpl:        "{yyyy}",
		NameTpl:          "{orig}",
		DupPolicy:        "keep-in-place",
		UnsortedPolicy:   "unsorted-dir",
		SourceIDs:        []int64{other.ID},
		ArchiveSourceIDs: []int64{src.ID},
	})
	require.NoError(t, err)

	_, err = db.DeleteSource(ctx, src.ID)
	var used *ErrSourceUsedByPlan
	require.ErrorAs(t, err, &used)
	assert.Equal(t, src.ID, used.SourceID)
	assert.Equal(t, []int64{organizing.ID, asArchive.ID}, used.PlanIDs)

	_, err = db.GetSource(ctx, src.ID)
	require.NoError(t, err)
	files, err := db.ListFilesBySource(ctx, src.ID)
	require.NoError(t, err)
	assert.Len(t, files, 1)
	_, err = db.GetPlan(ctx, organizing.ID)
	require.NoError(t, err)
	_, err = db.GetPlan(ctx, asArchive.ID)
	require.NoError(t, err)
}
