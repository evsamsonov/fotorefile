package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSkipDup = "skip_dup"

func TestCreatePlan_PersistsPendingOpsWithoutTouchingDisk(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	ctx := context.Background()
	srcRoot := filepath.Join(t.TempDir(), "src")
	src, err := db.UpsertSource(ctx, srcRoot)
	require.NoError(t, err)
	taken := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)
	require.NoError(t, db.UpsertFiles(ctx, []FileRecord{
		{
			SourceID:      src.ID,
			RelPath:       "a.jpg",
			Size:          10,
			Mtime:         taken,
			Kind:          "photo",
			TakenAt:       taken,
			TakenAtSource: "exif",
			Reliable:      true,
			FullHash:      "h1",
		},
		{
			SourceID:      src.ID,
			RelPath:       "b.jpg",
			Size:          10,
			Mtime:         taken,
			Kind:          "photo",
			TakenAt:       taken,
			TakenAtSource: "mtime",
			Reliable:      false,
			FullHash:      "h1",
		},
	}))
	files, err := db.ListFilesBySource(ctx, src.ID)
	require.NoError(t, err)
	require.Len(t, files, 2)

	target := filepath.Join(t.TempDir(), "archive")
	plan, err := db.CreatePlan(ctx, CreatePlanInput{
		Mode:               "copy",
		TargetRoot:         target,
		LayoutTpl:          "{yyyy}/{yyyy}-{mm}",
		NameTpl:            "{yyyy}-{mm}-{dd}_{hhmmss}_{orig}",
		DupPolicy:          "keep-in-place",
		UnsortedPolicy:     "unsorted-dir",
		SourceIDs:          []int64{src.ID},
		ArchiveSourceIDs:   nil,
		CollisionsResolved: 4,
		Ops: []CreateOpInput{
			{
				FileID:   files[0].ID,
				SrcPath:  filepath.Join(srcRoot, "a.jpg"),
				DstPath:  filepath.Join(target, "2019", "2019-04", "a.jpg"),
				Op:       "copy",
				Category: "dated",
			},
			{
				FileID:   files[1].ID,
				SrcPath:  filepath.Join(srcRoot, "b.jpg"),
				DstPath:  "",
				Op:       testSkipDup,
				Category: testSkipDup,
			},
		},
	})
	require.NoError(t, err)
	require.NotZero(t, plan.ID)
	assert.Equal(t, PlanStatusPending, plan.Status)
	assert.Equal(t, 4, plan.CollisionsResolved)

	ops, err := db.ListOperations(ctx, plan.ID)
	require.NoError(t, err)
	require.Len(t, ops, 2)
	for _, op := range ops {
		assert.Equal(t, OpStatusPending, op.Status)
	}
	assert.Equal(t, "dated", ops[0].Category)
	assert.Equal(t, testSkipDup, ops[1].Category)

	latest, err := db.LatestPlan(ctx)
	require.NoError(t, err)
	assert.Equal(t, plan.ID, latest.ID)
	assert.Equal(t, 4, latest.CollisionsResolved)
}

func TestLatestPendingPlan_IncludesPlanWithErrorOps(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	ctx := context.Background()
	srcRoot := filepath.Join(t.TempDir(), "src")
	src, err := db.UpsertSource(ctx, srcRoot)
	require.NoError(t, err)
	taken := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)
	require.NoError(t, db.UpsertFiles(ctx, []FileRecord{{
		SourceID:      src.ID,
		RelPath:       "a.jpg",
		Size:          10,
		Mtime:         taken,
		Kind:          "photo",
		TakenAt:       taken,
		TakenAtSource: "exif",
		Reliable:      true,
		FullHash:      "h1",
	}}))
	files, err := db.ListFilesBySource(ctx, src.ID)
	require.NoError(t, err)
	require.Len(t, files, 1)

	target := filepath.Join(t.TempDir(), "archive")
	plan, err := db.CreatePlan(ctx, CreatePlanInput{
		Mode:           "copy",
		TargetRoot:     target,
		LayoutTpl:      "{yyyy}",
		NameTpl:        "{orig}",
		DupPolicy:      "keep-in-place",
		UnsortedPolicy: "unsorted-dir",
		SourceIDs:      []int64{src.ID},
		Ops: []CreateOpInput{{
			FileID:   files[0].ID,
			SrcPath:  filepath.Join(srcRoot, "a.jpg"),
			DstPath:  filepath.Join(target, "a.jpg"),
			Op:       "copy",
			Category: "dated",
		}},
	})
	require.NoError(t, err)
	ops, err := db.ListOperations(ctx, plan.ID)
	require.NoError(t, err)
	require.Len(t, ops, 1)

	require.NoError(t, db.SetOperationResult(ctx, ops[0].ID, OpStatusError, "boom"))
	require.NoError(t, db.SetPlanStatus(ctx, plan.ID, PlanStatusError))

	got, err := db.LatestPendingPlan(ctx)
	require.NoError(t, err)
	assert.Equal(t, plan.ID, got.ID)
}
