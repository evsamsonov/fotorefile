//go:build unix

package apply_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/apply"
)

func TestMove_SameFSRename(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "subdir", "dst.bin")
	mustWrite(t, src, []byte("rename-me"))

	srcSt := mustStatT(t, src)

	require.NoError(t, apply.Move(src, dst, ""))

	_, err := os.Stat(src)
	assert.ErrorIs(t, err, os.ErrNotExist)
	dstSt := mustStatT(t, dst)
	assert.Equal(t, srcSt.Ino, dstSt.Ino)
	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, "rename-me", string(got))
}

func mustStatT(t *testing.T, path string) *syscall.Stat_t {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	st, ok := info.Sys().(*syscall.Stat_t)
	require.True(t, ok, "unexpected Sys type %T", info.Sys())
	return st
}
