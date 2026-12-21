package plan

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"
)

func TestRenameMates_CounterExhausted(t *testing.T) {
	const dst = "/archive/2019/name.jpg"
	placed := []placedFile{{
		file: File{AbsPath: "/src/a.jpg"},
		op:   PlannedOp{DstPath: dst},
	}}
	counts := map[string]int{pathKey(dst): 1}
	dir, stem, ext := splitDest(dst)
	for n := 1; n < 10000; n++ {
		suffix := fmt.Sprintf("_%02d", n)
		counts[pathKey(filepath.Join(dir, stem+suffix+ext))] = 1
	}

	_, err := renameMates(placed, []int{0}, counts, true)
	if err == nil {
		t.Fatal("expected collision resolution to fail")
	}
}

func TestPathKey_NormalizesUnicodeAndCase(t *testing.T) {
	nfc := "/archive/2019/caf\u00e9.jpg"
	nfd := "/archive/2019/cafe\u0301.jpg"
	require.NotEqual(t, nfc, nfd, "fixture must differ byte-wise")

	assert.Equal(t, pathKey(nfc), pathKey(nfd))
	assert.Equal(t, pathKey(nfc), pathKey(strings.ToUpper(nfc)))
}

func TestResolveCollisions_NFCNFD(t *testing.T) {
	// Two names that differ only by Unicode normalization must not survive as
	// two plan paths.
	placed := []placedFile{
		{
			file: File{ID: 1, AbsPath: "/src/a.jpg"},
			op:   PlannedOp{FileID: 1, DstPath: "/archive/2019/caf\u00e9.jpg"},
		},
		{
			file: File{ID: 2, AbsPath: "/src/b.jpg"},
			op:   PlannedOp{FileID: 2, DstPath: "/archive/2019/cafe\u0301.jpg"},
		},
	}

	n, _, err := resolveCollisions(placed)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	// Lowest AbsPath keeps its spelling; the other gets a counter suffix.
	assert.Equal(t, "/archive/2019/caf\u00e9.jpg", placed[0].op.DstPath)
	assert.Equal(t, "/archive/2019/cafe\u0301_01.jpg", placed[1].op.DstPath)
	assert.NotEqual(t, nfcLowerKey(placed[0].op.DstPath), nfcLowerKey(placed[1].op.DstPath))
}

func nfcLowerKey(p string) string {
	return norm.NFC.String(strings.ToLower(p))
}
