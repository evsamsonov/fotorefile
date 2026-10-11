package scan_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/scan"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

// countingProvider counts Extract calls so tests can assert that unchanged
// files are not re-read on a second scan.
type countingProvider struct {
	inner media.Provider
	n     atomic.Int64
}

func (c *countingProvider) Extract(ctx context.Context, path string) (media.Metadata, bool, error) {
	c.n.Add(1)
	if c.inner != nil {
		return c.inner.Extract(ctx, path)
	}
	return media.Metadata{}, false, nil
}

func (c *countingProvider) Close() error {
	if c.inner != nil {
		return c.inner.Close()
	}
	return nil
}

func TestScan_SkipsUnchangedOnRescan(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	mustWrite(t, filepath.Join(root, "photos", "IMG_20190412_143059.jpg"), minimalJPEG)

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	counter := &countingProvider{}
	report1, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     1,
		Provider:    counter,
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), counter.n.Load())
	assert.Equal(t, 0, report1.SkippedUnchanged)

	files1, err := db.ListFilesBySource(ctx, report1.SourceID)
	require.NoError(t, err)
	require.Len(t, files1, 1)
	before := files1[0]

	counter.n.Store(0)
	report2, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     1,
		Provider:    counter,
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(0), counter.n.Load())
	assert.Equal(t, 1, report2.SkippedUnchanged)

	files2, err := db.ListFilesBySource(ctx, report2.SourceID)
	require.NoError(t, err)
	require.Len(t, files2, 1)
	after := files2[0]
	assert.Equal(t, before.PartialHash, after.PartialHash)
	assert.True(t, after.TakenAt.Equal(before.TakenAt), "taken_at changed on skip: %v → %v", before.TakenAt, after.TakenAt)
	assert.Equal(t, before.TakenAtSource, after.TakenAtSource)
}

func TestScan_MarksDeletedFileMissing(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	keep := filepath.Join(root, "keep.jpg")
	gone := filepath.Join(root, "gone.jpg")
	mustWrite(t, keep, minimalJPEG)
	mustWrite(t, gone, minimalJPEG)

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	opts := scan.Options{Workers: 1, Provider: &countingProvider{}, ProgressOut: io.Discard}
	report1, err := scan.NewScanner(db).Scan(ctx, root, opts)
	require.NoError(t, err)
	assert.Equal(t, 2, report1.ByKind[media.KindPhoto].Count)

	require.NoError(t, os.Remove(gone))

	report2, err := scan.NewScanner(db).Scan(ctx, root, opts)
	require.NoError(t, err)
	assert.Equal(t, 1, report2.MarkedMissing)
	assert.Equal(t, 1, report2.SkippedUnchanged)

	present, err := db.ListFilesBySource(ctx, report2.SourceID)
	require.NoError(t, err)
	require.Len(t, present, 1)
	assert.Equal(t, "keep.jpg", filepath.ToSlash(present[0].RelPath))

	var missing int
	err = db.QueryRowContext(ctx, `
SELECT missing FROM files WHERE source_id = ? AND rel_path = ?`,
		report2.SourceID, "gone.jpg").Scan(&missing)
	require.NoError(t, err)
	assert.Equal(t, 1, missing)
}

func TestScan_MtimeWithinTwoSecondsIsUnchanged(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	path := filepath.Join(root, "photo.jpg")
	mustWrite(t, path, minimalJPEG)

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	counter := &countingProvider{}
	_, err = scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     1,
		Provider:    counter,
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)

	info, err := os.Stat(path)
	require.NoError(t, err)
	// Nudge mtime by 2s (exFAT tolerance boundary) without changing size.
	nudged := info.ModTime().Add(2 * time.Second)
	require.NoError(t, os.Chtimes(path, nudged, nudged))

	counter.n.Store(0)
	report2, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     1,
		Provider:    counter,
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(0), counter.n.Load())
	assert.Equal(t, 1, report2.SkippedUnchanged)
}

func TestScan_RestoresReappearedUnchangedFile(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	path := filepath.Join(root, "photo.jpg")
	mustWrite(t, path, minimalJPEG)

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	counter := &countingProvider{}
	opts := scan.Options{Workers: 1, Provider: counter, ProgressOut: io.Discard}

	report1, err := scan.NewScanner(db).Scan(ctx, root, opts)
	require.NoError(t, err)

	info, err := os.Stat(path)
	require.NoError(t, err)
	origMtime := info.ModTime()

	require.NoError(t, os.Remove(path))
	report2, err := scan.NewScanner(db).Scan(ctx, root, opts)
	require.NoError(t, err)
	assert.Equal(t, 1, report2.MarkedMissing)

	mustWrite(t, path, minimalJPEG)
	require.NoError(t, os.Chtimes(path, origMtime, origMtime))

	counter.n.Store(0)
	report3, err := scan.NewScanner(db).Scan(ctx, root, opts)
	require.NoError(t, err)
	assert.Equal(t, int64(0), counter.n.Load())
	assert.Equal(t, 1, report3.SkippedUnchanged)

	present, err := db.ListFilesBySource(ctx, report1.SourceID)
	require.NoError(t, err)
	require.Len(t, present, 1)

	var missing int
	err = db.QueryRowContext(ctx, `
SELECT missing FROM files WHERE source_id = ? AND rel_path = ?`,
		report1.SourceID, "photo.jpg").Scan(&missing)
	require.NoError(t, err)
	assert.Equal(t, 0, missing)
}

func TestScan_ReprocessesWhenSizeChanges(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	path := filepath.Join(root, "photo.jpg")
	mustWrite(t, path, minimalJPEG)

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	counter := &countingProvider{}
	report1, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     1,
		Provider:    counter,
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)

	files1, err := db.ListFilesBySource(ctx, report1.SourceID)
	require.NoError(t, err)
	require.Len(t, files1, 1)
	before := files1[0]

	info, err := os.Stat(path)
	require.NoError(t, err)
	grown := append(append([]byte(nil), minimalJPEG...), 0x00, 0x01, 0x02, 0x03)
	mustWrite(t, path, grown)
	// Keep mtime so only size differs — the skip predicate's other axis.
	require.NoError(t, os.Chtimes(path, info.ModTime(), info.ModTime()))

	counter.n.Store(0)
	report2, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     1,
		Provider:    counter,
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)
	assert.Equal(t, int64(1), counter.n.Load())
	assert.Equal(t, 0, report2.SkippedUnchanged)

	files2, err := db.ListFilesBySource(ctx, report2.SourceID)
	require.NoError(t, err)
	require.Len(t, files2, 1)
	after := files2[0]
	assert.Equal(t, int64(len(grown)), after.Size)
	assert.NotEqual(t, before.PartialHash, after.PartialHash)
}
