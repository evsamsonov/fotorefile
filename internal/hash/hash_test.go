package hash_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/hash"
)

func TestPartialHash_MiddleDifferenceSharesPartialDiffersFull(t *testing.T) {
	// Head and tail identical → same partial_hash; middle differs → different full_hash.
	dir := t.TempDir()
	const n = 300_000 // > 128 KiB
	aData := bytes.Repeat([]byte{0xAB}, n)
	bData := bytes.Repeat([]byte{0xAB}, n)
	bData[n/2] ^= 0xff

	a := filepath.Join(dir, "a.bin")
	b := filepath.Join(dir, "b.bin")
	mustWrite(t, a, aData)
	mustWrite(t, b, bData)

	pa, err := hash.PartialHash(a)
	require.NoError(t, err)
	pb, err := hash.PartialHash(b)
	require.NoError(t, err)
	assert.Equal(t, pa, pb)

	fa, err := hash.FullHash(a)
	require.NoError(t, err)
	fb, err := hash.FullHash(b)
	require.NoError(t, err)
	assert.NotEqual(t, fa, fb)
}

func mustWrite(t *testing.T, path string, data []byte) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, data, 0o644))
}
