package media

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNativeProvider_Extract_JPEGWithExif(t *testing.T) {
	provider := NewNativeProvider()
	defer func() {
		assert.NoError(t, provider.Close())
	}()

	want := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)

	got, ok, err := provider.Extract(context.Background(), testdataPath("media/with_exif.jpg"))
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, got.TakenAt.Equal(want))
}

func TestNativeProvider_Extract_HEICUnsupported(t *testing.T) {
	provider := NewNativeProvider()

	got, ok, err := provider.Extract(context.Background(), testdataPath("media/with_exif.heic"))
	assert.NoError(t, err)
	assert.False(t, ok, "metadata = %+v; native fallback does not support HEIC", got)
}

func TestNativeProvider_Extract_MP4WithMVHDCreateDate(t *testing.T) {
	provider := NewNativeProvider()

	// exiftool -j -CreateDate testdata/media/with_createdate.mp4 reports
	// CreateDate = "2019:04:12 14:30:59" for this fixture; the "mvhd" box's
	// creation_time (1904 epoch) is expected to decode to the same instant.
	want := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)

	got, ok, err := provider.Extract(context.Background(), testdataPath("media/with_createdate.mp4"))
	require.NoError(t, err)
	require.True(t, ok)
	assert.True(t, got.TakenAt.Equal(want))
	assert.False(t, got.HasSubSecond, "mvhd has whole-second resolution only")
}

func TestNativeProvider_Extract_NonMediaFile(t *testing.T) {
	provider := NewNativeProvider()

	path := filepath.Join(t.TempDir(), "not_media.txt")
	require.NoError(t, os.WriteFile(path, []byte("just some text, no exif or moov box here"), 0o600))

	got, ok, err := provider.Extract(context.Background(), path)
	assert.NoError(t, err)
	assert.False(t, ok, "metadata = %+v", got)
}

func TestNativeProvider_Extract_MissingFile(t *testing.T) {
	provider := NewNativeProvider()

	path := filepath.Join(t.TempDir(), "does_not_exist.jpg")
	_, _, err := provider.Extract(context.Background(), path)
	assert.Error(t, err)
}

func TestNativeProvider_Extract_ContextCanceled(t *testing.T) {
	provider := NewNativeProvider()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := provider.Extract(ctx, testdataPath("media/with_exif.jpg"))
	assert.Error(t, err)
}
