package plan

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnsureTargetWritable_CreatesAndAccepts(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nested", "archive")
	require.NoError(t, EnsureTargetWritable(root))
	info, err := os.Stat(root)
	require.NoError(t, err)
	assert.True(t, info.IsDir())
	// Second call is idempotent.
	assert.NoError(t, EnsureTargetWritable(root))
}

func TestEnsureTargetWritable_RejectsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-a-dir")
	require.NoError(t, os.WriteFile(path, []byte("x"), 0o644))
	assert.Error(t, EnsureTargetWritable(path), "expected error for non-directory target")
}
