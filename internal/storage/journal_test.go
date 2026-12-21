package storage

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFinishOperation_JournalAndStatusAtomic(t *testing.T) {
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
		FullHash:      "abc",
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

	require.NoError(t, db.FinishOperation(ctx, ops[0].ID, OpStatusDone, JournalEntry{
		OpType:  "copy",
		SrcPath: ops[0].SrcPath,
		DstPath: ops[0].DstPath,
		Hash:    "abc",
		PlanID:  plan.ID,
	}, nil))

	ops, err = db.ListOperations(ctx, plan.ID)
	require.NoError(t, err)
	assert.Equal(t, OpStatusDone, ops[0].Status)

	journal, err := db.ListJournalByPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.Len(t, journal, 1)
	assert.Equal(t, "copy", journal[0].OpType)
	assert.Equal(t, "abc", journal[0].Hash)
	assert.Equal(t, ops[0].SrcPath, journal[0].SrcPath)
	assert.Equal(t, ops[0].DstPath, journal[0].DstPath)
}
