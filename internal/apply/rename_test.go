package apply

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenameNoReplace_RefusesExisting(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	require.NoError(t, os.WriteFile(src, []byte("new"), 0o644))
	require.NoError(t, os.WriteFile(dst, []byte("keep-me"), 0o644))

	err := renameNoReplace(src, dst)
	assert.ErrorIs(t, err, ErrExists)

	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, "keep-me", string(got))
	_, err = os.Stat(src)
	assert.NoError(t, err, "source must remain when rename is refused")
}
