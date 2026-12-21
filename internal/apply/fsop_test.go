package apply_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/apply"
	"github.com/evsamsonov/fotorefile/internal/hash"
)

func TestCopy_SameContentVerified(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "out", "dst.bin")
	payload := bytes.Repeat([]byte("verified-copy-payload-"), 200)
	mustWrite(t, src, payload)

	srcHash, err := hash.FullHash(src)
	require.NoError(t, err)

	require.NoError(t, apply.Copy(src, dst, srcHash))

	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, payload, got)
	dstHash, err := hash.FullHash(dst)
	require.NoError(t, err)
	assert.Equal(t, srcHash, dstHash)
	_, err = os.Stat(src)
	assert.NoError(t, err, "source must remain after copy")
	assertNoTmpLeft(t, filepath.Dir(dst))
}

func TestCopy_HashMismatch_SourceIntactTmpRemoved(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dstDir := filepath.Join(dir, "out")
	dst := filepath.Join(dstDir, "dst.bin")
	payload := []byte("original-source-bytes")
	mustWrite(t, src, payload)

	err := apply.Copy(src, dst, "0000000000000000000000000000000000000000000000000000000000000000")
	assert.ErrorIs(t, err, apply.ErrHashMismatch)

	got, err := os.ReadFile(src)
	require.NoError(t, err)
	assert.Equal(t, payload, got)
	_, err = os.Stat(dst)
	assert.ErrorIs(t, err, os.ErrNotExist)
	assertNoTmpLeft(t, dstDir)
}

func TestCopy_MtimePreserved(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	mustWrite(t, src, []byte("mtime-check"))

	want := time.Date(2019, 3, 14, 15, 9, 26, 0, time.Local)
	require.NoError(t, os.Chtimes(src, want, want))

	require.NoError(t, apply.Copy(src, dst, ""))

	info, err := os.Stat(dst)
	require.NoError(t, err)
	got := info.ModTime()
	// Filesystems may truncate sub-second precision; compare to the second.
	assert.Equal(t, want.Truncate(time.Second), got.Truncate(time.Second))
}

func TestCopy_ResumeAfterCrash_DestinationAlreadyVerified(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "out", "dst.bin")
	payload := []byte("payload-from-interrupted-run")
	mustWrite(t, src, payload)
	mustWrite(t, dst, payload)

	h, err := hash.FullHash(src)
	require.NoError(t, err)

	require.NoError(t, apply.Copy(src, dst, h))

	_, err = os.Stat(src)
	assert.NoError(t, err, "copy must never remove source")
	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, payload, got)
	assertNoTmpLeft(t, filepath.Dir(dst))
}

func TestCopy_ForeignDestination_NotOverwritten(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	mustWrite(t, src, []byte("new-content"))
	mustWrite(t, dst, []byte("unrelated-foreign-file"))

	err := apply.Copy(src, dst, "")
	assert.ErrorIs(t, err, apply.ErrExists)
	got, _ := os.ReadFile(dst)
	assert.Equal(t, "unrelated-foreign-file", string(got))
}

func TestMove_ResumeAfterCrash_SameFSRenameAlreadyDone(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	mustWrite(t, dst, []byte("already-renamed")) // src intentionally absent

	require.NoError(t, apply.Move(src, dst, ""))
	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, "already-renamed", string(got))
}

func TestMove_ResumeSrcGone_HashMatch(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	payload := []byte("renamed-payload")
	mustWrite(t, dst, payload)

	h, err := hash.FullHash(dst)
	require.NoError(t, err)

	require.NoError(t, apply.Move(src, dst, h))
	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, payload, got)
}

func TestMove_ResumeSrcGone_HashMismatch_ForeignDst(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	mustWrite(t, dst, []byte("foreign-content"))

	err := apply.Move(src, dst, "0000000000000000000000000000000000000000000000000000000000000000")
	assert.ErrorIs(t, err, apply.ErrExists)
	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, "foreign-content", string(got))
}

func TestMove_ResumeAfterCrash_CrossFSCopyAlreadyDone(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	payload := []byte("cross-fs-payload")
	mustWrite(t, src, payload)
	mustWrite(t, dst, payload)

	h, err := hash.FullHash(src)
	require.NoError(t, err)

	require.NoError(t, apply.Move(src, dst, h))
	_, err = os.Stat(src)
	assert.ErrorIs(t, err, os.ErrNotExist)
	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, payload, got)
}

func TestMove_ForeignDestination_NotOverwritten(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	mustWrite(t, src, []byte("new-content"))
	mustWrite(t, dst, []byte("unrelated-foreign-file"))

	err := apply.Move(src, dst, "")
	assert.ErrorIs(t, err, apply.ErrExists)
	_, err = os.Stat(src)
	assert.NoError(t, err, "source must remain when overwrite refused")
	got, _ := os.ReadFile(dst)
	assert.Equal(t, "unrelated-foreign-file", string(got))
}

func TestCopyAndMove_DirectoryDestination_ErrExists(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst-dir")
	mustWrite(t, src, []byte("source-content"))
	require.NoError(t, os.MkdirAll(dst, 0o755))

	for name, op := range map[string]func(string, string, string) error{
		"copy": apply.Copy,
		"move": apply.Move,
	} {
		t.Run(name, func(t *testing.T) {
			err := op(src, dst, "")
			assert.ErrorIs(t, err, apply.ErrExists)
			_, err = os.Stat(src)
			assert.NoError(t, err, "source must remain when destination is a directory")
			info, err := os.Stat(dst)
			require.NoError(t, err)
			assert.True(t, info.IsDir())
		})
	}
}

func TestCopy_ResumeIgnoresOrphanedTmpFiles(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	mustWrite(t, src, []byte("fresh-payload"))

	orphan := filepath.Join(dir, ".fotorefile-tmp-orphan123")
	mustWrite(t, orphan, []byte("garbage-from-killed-process"))

	require.NoError(t, apply.Copy(src, dst, ""))
	got, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, "fresh-payload", string(got))
	_, err = os.Stat(orphan)
	assert.NoError(t, err, "orphaned tmp file should be left alone, not consumed")
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, data, 0o644))
}

func assertNoTmpLeft(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return
		}
		require.NoError(t, err)
	}
	for _, e := range entries {
		assert.False(t, strings.HasPrefix(e.Name(), ".fotorefile-tmp-"), "leftover temp file: %s", e.Name())
	}
}
