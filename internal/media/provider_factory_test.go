package media

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewProviderWithFallback_ExiftoolAvailable(t *testing.T) {
	requireExiftool(t)

	provider, native, err := NewProviderWithFallback(2)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, provider.Close())
	}()

	assert.False(t, native)
	assert.IsType(t, (*exiftoolProvider)(nil), provider)
}

func TestNewProviderWithFallback_ExiftoolMissing(t *testing.T) {
	t.Setenv("PATH", "")

	var logBuf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, nil)))
	defer slog.SetDefault(previous)

	provider, native, err := NewProviderWithFallback(2)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, provider.Close())
	}()

	assert.True(t, native)
	assert.IsType(t, nativeProvider{}, provider)

	assert.Contains(t, logBuf.String(), "level=WARN")
	assert.Contains(t, logBuf.String(), "Exiftool not found")
}
