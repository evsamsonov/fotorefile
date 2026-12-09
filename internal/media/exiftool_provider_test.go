package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	exiftool "github.com/ncruces/go-exiftool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func requireExiftool(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath(exiftoolBinary); err != nil {
		t.Skipf("exiftool not found in PATH: %v", err)
	}
}

func testdataPath(name string) string {
	return filepath.Join("..", "..", "testdata", name)
}

func TestExiftoolProvider_Extract_KnownFiles(t *testing.T) {
	requireExiftool(t)

	want := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)

	tests := []struct {
		name string
		path string
	}{
		{"jpeg with DateTimeOriginal", testdataPath("media/with_exif.jpg")},
		{"heic with DateTimeOriginal", testdataPath("media/with_exif.heic")},
		{"mp4 with CreateDate", testdataPath("media/with_createdate.mp4")},
	}

	provider, err := NewExiftoolProvider(2)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, provider.Close())
	}()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok, err := provider.Extract(context.Background(), tt.path)
			require.NoError(t, err)
			require.True(t, ok)
			assert.True(t, got.TakenAt.Equal(want))
		})
	}
}

// TestExiftoolProvider_Extract_ContextCanceled_DoesNotLeakWorker locks the
// invariant Extract relies on: canceling ctx must return promptly without
// stranding the pool worker outside the pool, no matter which of Extract's
// two selects happens to observe the already-expired ctx first (Go picks
// among ready select cases at random, so a single call could get lucky and
// take the unraced path). Looping drives the odds of never observing the
// race down to negligible: with poolSize=1, a single iteration that
// ignores ctx and blocks on a slow/hung extraction would eventually make
// every later call - including the final one below - hang forever.
func TestExiftoolProvider_Extract_ContextCanceled_DoesNotLeakWorker(t *testing.T) {
	requireExiftool(t)

	provider, err := NewExiftoolProvider(1)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, provider.Close())
	}()

	path := testdataPath("media/with_exif.jpg")

	const iterations = 30
	for i := range iterations {
		ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
		_, _, err := provider.Extract(ctx, path)
		cancel()
		require.ErrorIs(t, err, context.DeadlineExceeded, "iteration %d", i)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, ok, err := provider.Extract(context.Background(), path)
		assert.NoError(t, err)
		assert.True(t, ok)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Extract blocked: pool worker was not returned after a canceled call")
	}
}

// TestExiftoolProvider_Extract_TimeoutRestartsWorker forces a hung exiftool,
// then verifies the pool recreates the killed worker on the next extraction.
func TestExiftoolProvider_Extract_TimeoutRestartsWorker(t *testing.T) {
	requireExiftool(t)

	dir := t.TempDir()
	fake := filepath.Join(dir, "fake-exiftool")
	require.NoError(t, os.WriteFile(fake, []byte("#!/bin/sh\nexec sleep 30\n"), 0o755))

	oldExec := exiftool.Exec
	oldTimeout := extractTimeout
	exiftool.Exec = fake
	extractTimeout = 100 * time.Millisecond
	defer func() {
		exiftool.Exec = oldExec
		extractTimeout = oldTimeout
	}()

	provider, err := NewExiftoolProvider(1)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, provider.Close())
	}()

	_, _, err = provider.Extract(context.Background(), testdataPath("media/with_exif.jpg"))
	require.ErrorIs(t, err, errExtractionTimeout)

	// The killed process must be replaced before the worker is used again.
	exiftool.Exec = oldExec
	extractTimeout = oldTimeout
	got, ok, err := provider.Extract(context.Background(), testdataPath("media/with_exif.jpg"))
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, got.TakenAt.Equal(time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)))
}

func TestExiftoolProvider_Extract_NoDateTags(t *testing.T) {
	requireExiftool(t)

	path := filepath.Join(t.TempDir(), "no_metadata.txt")
	require.NoError(t, os.WriteFile(path, []byte("not a media file, no exif tags here"), 0o600))

	provider, err := NewExiftoolProvider(1)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, provider.Close())
	}()

	got, ok, err := provider.Extract(context.Background(), path)
	assert.NoError(t, err)
	assert.False(t, ok, "metadata = %+v", got)
}

func TestParseExiftoolDate_Offset(t *testing.T) {
	plus3 := time.FixedZone("UTC+3", 3*60*60)
	minus5 := time.FixedZone("UTC-5", -5*60*60)

	tests := []struct {
		name       string
		raw        string
		want       time.Time
		wantOffset bool
		wantOK     bool
	}{
		{
			name:       "explicit positive offset",
			raw:        "2019:04:12 22:30:00+03:00",
			want:       time.Date(2019, 4, 12, 22, 30, 0, 0, plus3),
			wantOffset: true,
			wantOK:     true,
		},
		{
			name:       "explicit negative offset",
			raw:        "2019:04:12 22:30:00-05:00",
			want:       time.Date(2019, 4, 12, 22, 30, 0, 0, minus5),
			wantOffset: true,
			wantOK:     true,
		},
		{
			name:       "explicit UTC offset",
			raw:        "2019:04:12 14:30:59Z",
			want:       time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			wantOffset: true,
			wantOK:     true,
		},
		{
			name:       "no offset",
			raw:        "2019:04:12 14:30:59",
			want:       time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			wantOffset: false,
			wantOK:     true,
		},
		{
			name:       "invalid value",
			raw:        "not a date",
			want:       time.Time{},
			wantOffset: false,
			wantOK:     false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, hasOffset, ok := parseExiftoolDate(tt.raw)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.wantOffset, hasOffset)
			if tt.wantOK {
				assert.True(t, got.Equal(tt.want), "parseExiftoolDate(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}
