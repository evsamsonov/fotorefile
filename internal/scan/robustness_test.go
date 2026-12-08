package scan_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/scan"
	"github.com/evsamsonov/fotorefile/internal/storage"
	"github.com/evsamsonov/fotorefile/internal/template"
)

type panicProvider struct {
	panicOn string
}

func (p panicProvider) Extract(ctx context.Context, path string) (media.Metadata, bool, error) {
	if filepath.Base(path) == p.panicOn {
		panic("synthetic parser panic")
	}
	return media.Metadata{
		TakenAt: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC),
	}, true, nil
}

func (p panicProvider) Close() error {
	return nil
}

func TestScan_PanicInProviderRecordsErrorAndContinues(t *testing.T) {
	withLocalLocation(t, time.UTC)

	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	panicPath := filepath.Join(root, "panic.jpg")
	mustWrite(t, panicPath, minimalJPEG)
	mustWrite(t, filepath.Join(root, "ok.jpg"), minimalJPEG)

	panicMtime := time.Date(2021, 5, 6, 7, 8, 9, 0, time.UTC)
	require.NoError(t, os.Chtimes(panicPath, panicMtime, panicMtime))

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	report, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     1,
		Provider:    panicProvider{panicOn: "panic.jpg"},
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)

	assert.Equal(t, 1, report.ReadErrors)
	assert.Len(t, report.ReadErrorSamples, 1)
	assert.Contains(t, report.ReadErrorSamples[0], "panic.jpg")
	assert.Equal(t, 2, report.ByKind[media.KindPhoto].Count)

	files, err := db.ListFilesBySource(ctx, report.SourceID)
	require.NoError(t, err)
	require.Len(t, files, 2)

	byRel := map[string]storage.FileRecord{}
	for _, f := range files {
		byRel[filepath.ToSlash(f.RelPath)] = f
	}

	panicked := byRel["panic.jpg"]
	assert.Equal(t, string(media.SourceMtime), panicked.TakenAtSource)
	assert.False(t, panicked.Reliable)
	assert.Equal(t, "2021-05-06 07:08:09", panicked.TakenAt.Format("2006-01-02 15:04:05"))

	other := byRel["ok.jpg"]
	assert.Equal(t, string(media.SourceEXIF), other.TakenAtSource)
	assert.True(t, other.Reliable)
	assert.Equal(t, "2020-01-02 03:04:05", other.TakenAt.Format("2006-01-02 15:04:05"))
}

func TestScan_PanicStackLoggedOnlyAtDebug(t *testing.T) {
	tests := []struct {
		name      string
		level     slog.Level
		wantStack bool
	}{
		{
			name:      "normal level hides the stack",
			level:     slog.LevelInfo,
			wantStack: false,
		},
		{
			name:      "debug level shows the stack",
			level:     slog.LevelDebug,
			wantStack: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logBuf bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: tt.level})))
			t.Cleanup(func() { slog.SetDefault(previous) })

			root := t.TempDir()
			dbPath := filepath.Join(t.TempDir(), "db.sqlite")
			mustWrite(t, filepath.Join(root, "panic.jpg"), minimalJPEG)

			db, err := storage.New(dbPath)
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })

			_, err = scan.NewScanner(db).Scan(context.Background(), root, scan.Options{
				Workers:     1,
				Provider:    panicProvider{panicOn: "panic.jpg"},
				ProgressOut: io.Discard,
			})
			require.NoError(t, err)

			logged := logBuf.String()
			if tt.wantStack {
				assert.Contains(t, logged, "Recovered from panic")
				assert.Contains(t, logged, "stack=")
			} else {
				assert.NotContains(t, logged, "Recovered from panic")
				assert.NotContains(t, logged, "stack=")
			}
		})
	}
}

func TestScan_MtimeUsesLocalWallClockInPlan(t *testing.T) {
	plus3 := time.FixedZone("UTC+3", 3*60*60)
	withLocalLocation(t, plus3)

	root := t.TempDir()
	dbPath := filepath.Join(t.TempDir(), "db.sqlite")
	photo := filepath.Join(root, "random.jpg")
	mustWrite(t, photo, minimalJPEG)

	// 2024-03-01 01:30 in UTC+3 is 2024-02-29 22:30 UTC. The raw instant
	// would sort into the previous day without wall-clock normalization.
	mtime := time.Date(2024, 3, 1, 1, 30, 0, 0, plus3)
	require.NoError(t, os.Chtimes(photo, mtime, mtime))

	db, err := storage.New(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	report, err := scan.NewScanner(db).Scan(ctx, root, scan.Options{
		Workers:     1,
		Provider:    &countingProvider{},
		ProgressOut: io.Discard,
	})
	require.NoError(t, err)

	files, err := db.ListFilesBySource(ctx, report.SourceID)
	require.NoError(t, err)
	require.Len(t, files, 1)

	rec := files[0]
	assert.Equal(t, string(media.SourceMtime), rec.TakenAtSource)
	assert.False(t, rec.Reliable)
	assert.Equal(t, "2024-03-01 01:30:00", rec.TakenAt.Format("2006-01-02 15:04:05"))

	res, err := plan.Build([]plan.File{{
		ID:            rec.ID,
		SourceID:      rec.SourceID,
		AbsPath:       photo,
		RelPath:       rec.RelPath,
		Size:          rec.Size,
		Kind:          rec.Kind,
		TakenAt:       rec.TakenAt,
		TakenAtSource: rec.TakenAtSource,
		Reliable:      rec.Reliable,
	}}, plan.Options{
		TargetRoot:     t.TempDir(),
		Mode:           plan.ModeCopy,
		LayoutTpl:      template.StructureYearMonthDay,
		NameTpl:        template.NameDateTimeOrig,
		DupPolicy:      plan.DupKeepInPlace,
		UnsortedPolicy: plan.UnsortedUseMtime,
		SourceIDs:      []int64{rec.SourceID},
	})
	require.NoError(t, err)
	require.Len(t, res.Ops, 1)

	dst := filepath.ToSlash(res.Ops[0].DstPath)
	assert.Contains(t, dst, "2024/2024-03/2024-03-01/")
	assert.True(t, strings.HasSuffix(dst, "2024-03-01_013000_random.jpg"), "unexpected destination %q", dst)
}

func withLocalLocation(t *testing.T, loc *time.Location) {
	t.Helper()
	original := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = original })
}
