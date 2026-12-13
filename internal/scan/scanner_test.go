package scan_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/scan"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

var minimalJPEG = []byte{
	0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46, 0x49, 0x46, 0x00, 0x01,
	0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xff, 0xdb, 0x00, 0x43,
	0x00, 0x08, 0x06, 0x06, 0x07, 0x06, 0x05, 0x08, 0x07, 0x07, 0x07, 0x09,
	0x09, 0x08, 0x0a, 0x0c, 0x14, 0x0d, 0x0c, 0x0b, 0x0b, 0x0c, 0x19, 0x12,
	0x13, 0x0f, 0x14, 0x1d, 0x1a, 0x1f, 0x1e, 0x1d, 0x1a, 0x1c, 0x1c, 0x20,
	0x24, 0x2e, 0x27, 0x20, 0x22, 0x2c, 0x23, 0x1c, 0x1c, 0x28, 0x37, 0x29,
	0x2c, 0x30, 0x31, 0x34, 0x34, 0x34, 0x1f, 0x27, 0x39, 0x3d, 0x38, 0x32,
	0x3c, 0x2e, 0x33, 0x34, 0x32, 0xff, 0xc0, 0x00, 0x0b, 0x08, 0x00, 0x01,
	0x00, 0x01, 0x01, 0x01, 0x11, 0x00, 0xff, 0xc4, 0x00, 0x1f, 0x00, 0x00,
	0x01, 0x05, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
	0x09, 0x0a, 0x0b, 0xff, 0xc4, 0x00, 0xb5, 0x10, 0x00, 0x02, 0x01, 0x03,
	0x03, 0x02, 0x04, 0x03, 0x05, 0x05, 0x04, 0x04, 0x00, 0x00, 0x01, 0x7d,
	0x01, 0x02, 0x03, 0x00, 0x04, 0x11, 0x05, 0x12, 0x21, 0x31, 0x41, 0x06,
	0x13, 0x51, 0x61, 0x07, 0x22, 0x71, 0x14, 0x32, 0x81, 0x91, 0xa1, 0x08,
	0x23, 0x42, 0xb1, 0xc1, 0x15, 0x52, 0xd1, 0xf0, 0x24, 0x33, 0x62, 0x72,
	0x82, 0x09, 0x0a, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x25, 0x26, 0x27, 0x28,
	0x29, 0x2a, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x43, 0x44, 0x45,
	0x46, 0x47, 0x48, 0x49, 0x4a, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x59,
	0x5a, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69, 0x6a, 0x73, 0x74, 0x75,
	0x76, 0x77, 0x78, 0x79, 0x7a, 0x83, 0x84, 0x85, 0x86, 0x87, 0x88, 0x89,
	0x8a, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98, 0x99, 0x9a, 0xa2, 0xa3,
	0xa4, 0xa5, 0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6,
	0xb7, 0xb8, 0xb9, 0xba, 0xc2, 0xc3, 0xc4, 0xc5, 0xc6, 0xc7, 0xc8, 0xc9,
	0xca, 0xd2, 0xd3, 0xd4, 0xd5, 0xd6, 0xd7, 0xd8, 0xd9, 0xda, 0xe1, 0xe2,
	0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9, 0xea, 0xf1, 0xf2, 0xf3, 0xf4,
	0xf5, 0xf6, 0xf7, 0xf8, 0xf9, 0xfa, 0xff, 0xda, 0x00, 0x08, 0x01, 0x01,
	0x00, 0x00, 0x3f, 0x00, 0x7b, 0xdf, 0xff, 0xd9,
}

func TestScan_IntegrationTree(t *testing.T) {
	root, db := setupIntegrationScanTree(t)
	ctx := context.Background()
	report, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     2,
		BatchSize:   2,
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)

	assertIntegrationReport(t, report)
	files, err := db.ListFilesBySource(ctx, report.SourceID)
	require.NoError(t, err)
	require.Len(t, files, 4)
	assertIntegrationFiles(t, files)

	report2, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     2,
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)
	assert.Equal(t, report.SourceID, report2.SourceID)
	assert.Equal(t, 4, report2.SkippedUnchanged)

	var sourceCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM sources`).Scan(&sourceCount))
	assert.Equal(t, 1, sourceCount)

	formatted := report.Format()
	assert.Contains(t, formatted, "fotorefile plan")
	assert.Contains(t, formatted, "skipped non-media: 2")
}

func setupIntegrationScanTree(t *testing.T) (string, *storage.DB) {
	t.Helper()
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	mustCopy(t, testdata("media/with_exif.jpg"), filepath.Join(root, "photos", "with_exif.jpg"))
	mustCopy(t, testdata("media/with_createdate.mp4"), filepath.Join(root, "videos", "with_createdate.mp4"))
	mustCopy(t, testdata("media/with_exif.heic"), filepath.Join(root, "photos", "with_exif.heic"))

	filenameDated := filepath.Join(root, "photos", "IMG_20190412_143059.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(filenameDated), 0o755))
	require.NoError(t, os.WriteFile(filenameDated, minimalJPEG, 0o644))

	mustWrite(t, filepath.Join(root, "docs", "report.pdf"), []byte("%PDF-1.4 fake"))
	mustWrite(t, filepath.Join(root, "notes.txt"), []byte("not media"))

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return root, db
}

func assertIntegrationReport(t *testing.T, report scan.Report) {
	t.Helper()
	assert.NotZero(t, report.SourceID)
	assert.Equal(t, 2, report.NonMedia)
	assert.Equal(t, 3, report.ByKind[media.KindPhoto].Count)
	assert.Equal(t, 1, report.ByKind[media.KindVideo].Count)
	assert.GreaterOrEqual(t, report.BySource[media.SourceFilename].Count, 1)
	assert.GreaterOrEqual(t, report.BySource[media.SourceEXIF].Count, 1)
	if report.BySource[media.SourceVideo].Count < 1 {
		mtimeCount := report.BySource[media.SourceMtime].Count
		assert.GreaterOrEqual(t, mtimeCount, 1, "expected video or mtime dating for mp4")
	}
}

func assertIntegrationFiles(t *testing.T, files []storage.FileRecord) {
	t.Helper()
	byRel := map[string]storage.FileRecord{}
	for _, f := range files {
		byRel[filepath.ToSlash(f.RelPath)] = f
		assert.False(t, f.TakenAt.IsZero(), "file %q has zero taken_at", f.RelPath)
		assert.NotEmpty(t, f.TakenAtSource, "file %q has empty taken_at_source", f.RelPath)
		assert.NotEmpty(t, f.PartialHash, "file %q missing partial_hash", f.RelPath)
	}

	wantTaken := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)
	exifJPEG := byRel["photos/with_exif.jpg"]
	assert.True(t, exifJPEG.TakenAt.Equal(wantTaken), "with_exif.jpg taken_at = %v, want %v", exifJPEG.TakenAt, wantTaken)
	assert.Equal(t, string(media.SourceEXIF), exifJPEG.TakenAtSource)
	assert.True(t, exifJPEG.Reliable)

	named := byRel["photos/IMG_20190412_143059.jpg"]
	assert.True(t, named.TakenAt.Equal(wantTaken), "IMG_…jpg taken_at = %v, want %v", named.TakenAt, wantTaken)
	assert.Equal(t, string(media.SourceFilename), named.TakenAtSource)
	assert.True(t, named.Reliable)

	mp4 := byRel["videos/with_createdate.mp4"]
	assert.Equal(t, string(media.KindVideo), mp4.Kind)
	if mp4.TakenAtSource == string(media.SourceVideo) {
		// The fixture's tag has no offset, so its UTC value is an instant and
		// layout uses the machine-local wall clock.
		wantLocal := wallClockLocal(wantTaken)
		assert.True(t, mp4.TakenAt.Equal(wantLocal), "mp4 taken_at = %v, want %v", mp4.TakenAt, wantLocal)
	}
}

func wallClockLocal(t time.Time) time.Time {
	t = t.In(time.Local)
	year, month, day := t.Date()
	hour, minute, second := t.Clock()
	return time.Date(year, month, day, hour, minute, second, t.Nanosecond(), time.UTC)
}

func TestScan_DuplicateCandidatesGetFullHash(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")

	payload := append([]byte(nil), minimalJPEG...)
	other := append([]byte(nil), minimalJPEG...)
	other[len(other)-2] ^= 0xff // same size, different content (and different partial)

	mustWrite(t, filepath.Join(root, "a.jpg"), payload)
	mustWrite(t, filepath.Join(root, "copy_of_a.jpg"), payload)
	mustWrite(t, filepath.Join(root, "different.jpg"), other)

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	report, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     2,
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)

	files, err := db.ListFilesBySource(ctx, report.SourceID)
	require.NoError(t, err)
	require.Len(t, files, 3)

	byRel := map[string]storage.FileRecord{}
	for _, f := range files {
		byRel[filepath.ToSlash(f.RelPath)] = f
		assert.NotEmpty(t, f.PartialHash, "%s: empty partial_hash", f.RelPath)
	}

	a := byRel["a.jpg"]
	copyA := byRel["copy_of_a.jpg"]
	diff := byRel["different.jpg"]

	assert.Equal(t, a.PartialHash, copyA.PartialHash)
	require.NotEmpty(t, a.FullHash)
	require.NotEmpty(t, copyA.FullHash)
	assert.Equal(t, a.FullHash, copyA.FullHash)
	assert.NotEqual(t, a.PartialHash, diff.PartialHash)
	assert.Empty(t, diff.FullHash)

	assert.Equal(t, 1, report.DupGroups)
	assert.Equal(t, 2, report.DupFiles)
	assert.Equal(t, a.Size+copyA.Size, report.DupBytes)
}

func testdata(name string) string {
	return filepath.Join("..", "..", "testdata", name)
}

func mustCopy(t *testing.T, src, dst string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(dst), 0o755))
	in, err := os.ReadFile(src)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(dst, in, 0o644))
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, data, 0o644))
}
