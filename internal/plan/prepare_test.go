package plan_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/storage"
	"github.com/evsamsonov/fotorefile/internal/template"
)

func TestPrepare_LoadFiles_Integration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := storage.New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	src, err := db.UpsertSource(ctx, root)
	require.NoError(t, err)

	taken := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)
	require.NoError(t, db.UpsertFiles(ctx, []storage.FileRecord{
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
			Size:          20,
			Mtime:         taken,
			Kind:          "photo",
			TakenAt:       taken,
			TakenAtSource: "exif",
			Reliable:      true,
			FullHash:      "h2",
		},
	}))

	files, err := plan.LoadFiles(ctx, db, []int64{src.ID}, nil)
	require.NoError(t, err)
	assert.Len(t, files, 2)

	target := filepath.Join(t.TempDir(), "out")
	prepared, err := plan.Prepare(files, plan.Options{
		TargetRoot:     target,
		Mode:           plan.ModeCopy,
		LayoutTpl:      template.DefaultStructure,
		NameTpl:        template.DefaultName,
		DupPolicy:      plan.DupKeepInPlace,
		UnsortedPolicy: plan.UnsortedDir,
		SourceIDs:      []int64{src.ID},
	})
	require.NoError(t, err)
	assert.Equal(t, 2, prepared.Result.Stats.Dated)
	assert.Equal(t, 2, prepared.Result.Stats.Total)
	assert.Equal(t, int64(30), prepared.Result.Stats.BytesToWrite)
}

func TestPrepare_CopyModeStoresKeepInPlace(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	files := []plan.File{
		file(1, 1, "a.jpg", "h1", taken, media.SourceEXIF, true),
		file(2, 1, "b.jpg", "h1", taken, media.SourceMtime, false),
	}
	opts := baseOpts()
	opts.DupPolicy = plan.DupMoveToDuplicates

	prepared, err := plan.Prepare(files, opts)
	require.NoError(t, err)
	assert.Equal(t, plan.DupKeepInPlace, prepared.Options.DupPolicy)
}

func TestScaleDuplicates(t *testing.T) {
	files := []plan.File{
		{SourceID: 1, FullHash: "a", Size: 10},
		{SourceID: 1, FullHash: "a", Size: 10},
		{SourceID: 1, FullHash: "b", Size: 5},
		{SourceID: 2, FullHash: "a", Size: 10},
	}
	scale := plan.ScaleDuplicates(files, []int64{1})
	assert.Equal(t, 1, scale.Groups)
	assert.Equal(t, 2, scale.Files)
	assert.Equal(t, int64(20), scale.Bytes)
}
