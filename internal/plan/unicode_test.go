package plan_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/template"
)

func TestBuild_NFCNFDCollision(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	const (
		nfcName = "caf\u00e9.jpg"
		nfdName = "cafe\u0301.jpg"
	)
	require.NotEqual(t, nfcName, nfdName, "fixture must differ byte-wise")

	files := []plan.File{
		file(1, 1, nfcName, "h1", taken, media.SourceEXIF, true),
		file(2, 1, nfdName, "h2", taken, media.SourceEXIF, true),
	}
	opts := baseOpts()
	opts.NameTpl = template.NameKeepOriginal

	res, err := plan.Build(files, opts)
	require.NoError(t, err)
	require.Len(t, res.Ops, 2)
	assert.Equal(t, 2, res.Stats.Dated)
	assert.Equal(t, 1, res.Stats.CollisionsResolved)

	ops := byID(res.Ops)
	// Destinations must stay distinct even after NFC + lower-case folding,
	// otherwise the plan would contain two paths that normalize to one name.
	assert.NotEqual(t, ops[1].DstPath, ops[2].DstPath)
	assert.NotEqual(t,
		norm.NFC.String(strings.ToLower(ops[1].DstPath)),
		norm.NFC.String(strings.ToLower(ops[2].DstPath)),
	)
}
