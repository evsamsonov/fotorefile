package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

func TestSourcesListAndRm_Integration(t *testing.T) {
	diskRoot := t.TempDir()
	onDisk := filepath.Join(diskRoot, "keep_me.jpg")
	require.NoError(t, os.WriteFile(onDisk, []byte("not-really-jpeg"), 0o644))

	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	absRoot, srcID := seedSourceWithFiles(t, dbPath, diskRoot)

	assertFileCount(t, dbPath, 1)

	listOut, err := runCLI(t, "--db", dbPath, "sources")
	require.NoError(t, err)
	assertContains(t, listOut, "FILES = non-missing", "STATUS", "scanned", absRoot, strconv.FormatInt(srcID, 10))
	assert.NotContains(t, listOut, "not scanned")

	rmOut, err := runCLI(t, "--db", dbPath, "sources", "rm", absRoot)
	require.NoError(t, err, rmOut)
	assertContains(t, rmOut, "including missing", "Files on disk were not modified")

	assert.FileExists(t, onDisk)

	listAfter, err := runCLI(t, "--db", dbPath, "sources")
	require.NoError(t, err)
	assertContains(t, listAfter, "No sources registered.")
	assertNoFileRows(t, dbPath)
}

func TestSourcesRm_RefusesWhenPlanUsesSource(t *testing.T) {
	diskRoot := t.TempDir()
	onDisk := filepath.Join(diskRoot, "keep_me.jpg")
	require.NoError(t, os.WriteFile(onDisk, []byte("not-really-jpeg"), 0o644))

	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	absRoot, srcID := seedSourceWithFiles(t, dbPath, diskRoot)

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	plan, err := db.CreatePlan(context.Background(), storage.CreatePlanInput{
		Mode:           "copy",
		TargetRoot:     t.TempDir(),
		LayoutTpl:      "{yyyy}",
		NameTpl:        "{orig}",
		DupPolicy:      "keep-in-place",
		UnsortedPolicy: "unsorted-dir",
		SourceIDs:      []int64{srcID},
	})
	require.NoError(t, err)
	require.NoError(t, db.Close())

	_, err = runCLI(t, "--db", dbPath, "sources", "rm", absRoot)
	require.Error(t, err)
	assertContains(t, err.Error(), "remove the plan before deleting the source", strconv.FormatInt(plan.ID, 10))
	assert.FileExists(t, onDisk)

	listOut, err := runCLI(t, "--db", dbPath, "sources")
	require.NoError(t, err)
	assertContains(t, listOut, absRoot)
}

func TestSourcesRm_ByID(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	ctx := context.Background()

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	src, err := db.UpsertSource(ctx, "/tmp/fotorefile-test-source")
	require.NoError(t, err)
	require.NoError(t, db.Close())

	out, err := runCLI(t, "--db", dbPath, "sources", "rm", strconv.FormatInt(src.ID, 10))
	require.NoError(t, err, out)
	assertContains(t, out, "Removed source #"+strconv.FormatInt(src.ID, 10))
}

func seedSourceWithFiles(t *testing.T, dbPath, diskRoot string) (absRoot string, sourceID int64) {
	t.Helper()
	ctx := context.Background()

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	absRoot, err = filepath.Abs(diskRoot)
	require.NoError(t, err)
	src, err := db.UpsertSource(ctx, absRoot)
	require.NoError(t, err)
	scanAt := time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC)
	require.NoError(t, db.MarkSourceScanned(ctx, src.ID, scanAt))
	rec := func(rel string, size int64) storage.FileRecord {
		return storage.FileRecord{
			SourceID:      src.ID,
			RelPath:       rel,
			Size:          size,
			Mtime:         scanAt,
			Kind:          string(media.KindPhoto),
			TakenAt:       scanAt,
			TakenAtSource: "mtime",
		}
	}
	require.NoError(t, db.UpsertFiles(ctx, []storage.FileRecord{
		rec("keep_me.jpg", int64(len("not-really-jpeg"))),
		rec("gone.jpg", 10),
	}))
	_, err = db.MarkFilesMissing(ctx, src.ID, []string{"gone.jpg"})
	require.NoError(t, err)
	return absRoot, src.ID
}

func assertFileCount(t *testing.T, dbPath string, want int) {
	t.Helper()
	db, err := storage.New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	summaries, err := db.ListSources(context.Background())
	require.NoError(t, err)
	require.Len(t, summaries, 1)
	assert.Equal(t, want, summaries[0].FileCount)
}

func assertNoFileRows(t *testing.T, dbPath string) {
	t.Helper()
	db, err := storage.New(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	var n int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM files`).Scan(&n))
	assert.Equal(t, 0, n)
}

func assertContains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		assert.Contains(t, got, want)
	}
}

func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return runCLIWithApp(t, &app{}, args...)
}

func runCLIWithApp(t *testing.T, a *app, args ...string) (string, error) {
	t.Helper()
	t.Cleanup(a.close)

	root := a.newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	a.close()
	return out.String(), err
}
