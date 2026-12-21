package plan_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/template"
)

func TestBuild_OccupiedArchivePathGetsCounterSuffix(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	target := t.TempDir()
	files := []plan.File{
		file(1, 1, "DCIM/IMG_20190412_143059.jpg", "new", taken, media.SourceEXIF, true),
	}
	opts := baseOpts()
	opts.TargetRoot = target
	opts.ArchivePaths = []string{
		"2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg",
		"2019/2019-04/2019-04-12_143059_IMG_20190412_143059_01.jpg",
	}

	res, err := plan.Build(files, opts)
	require.NoError(t, err)
	require.Len(t, res.Ops, 1)
	assert.Equal(t,
		filepath.Join(target, "2019", "2019-04", "2019-04-12_143059_IMG_20190412_143059_02.jpg"),
		res.Ops[0].DstPath,
	)
	assert.Equal(t, 1, res.Stats.CollisionsResolved)
	assert.Equal(t, 1, res.Stats.ArchiveCollisions)
}

func TestBuild_OccupiedArchivePathUsesCounterEvenWithSubSeconds(t *testing.T) {
	taken := time.Date(2019, 4, 12, 14, 30, 59, int(200*time.Millisecond), time.UTC)
	incoming := file(1, 1, "IMG_20190412_143059.jpg", "new", taken, media.SourceEXIF, true)
	incoming.HasSubSecond = true

	opts := baseOpts()
	opts.TargetRoot = t.TempDir()
	opts.NameTpl = template.NameDateTime
	opts.ArchivePaths = []string{"2019/2019-04/2019-04-12_143059.jpg"}

	res, err := plan.Build([]plan.File{incoming}, opts)
	require.NoError(t, err)
	require.Len(t, res.Ops, 1)
	assert.Equal(t, "2019-04-12_143059_01.jpg", filepath.Base(res.Ops[0].DstPath))
}

func TestBuild_OccupiedArchivePathCollisionIsCaseInsensitive(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	target := t.TempDir()

	t.Run("case", func(t *testing.T) {
		f := file(1, 1, "img_1234.jpg", "new", taken, media.SourceEXIF, true)
		opts := baseOpts()
		opts.TargetRoot = target
		opts.NameTpl = template.NameKeepOriginal
		opts.ArchivePaths = []string{"2019/2019-04/IMG_1234.jpg"}

		res, err := plan.Build([]plan.File{f}, opts)
		require.NoError(t, err)
		require.Len(t, res.Ops, 1)
		assert.Equal(t, filepath.Join(target, "2019", "2019-04", "img_1234_01.jpg"), res.Ops[0].DstPath)
	})

	t.Run("unicode normalization", func(t *testing.T) {
		const nfcName = "caf\u00e9.jpg"
		const nfdName = "cafe\u0301.jpg"
		require.NotEqual(t, nfcName, nfdName, "fixture must differ byte-wise")
		f := file(1, 1, nfdName, "new", taken, media.SourceEXIF, true)
		opts := baseOpts()
		opts.TargetRoot = target
		opts.NameTpl = template.NameKeepOriginal
		opts.ArchivePaths = []string{"2019/2019-04/" + nfcName}

		res, err := plan.Build([]plan.File{f}, opts)
		require.NoError(t, err)
		require.Len(t, res.Ops, 1)
		assert.Equal(t, filepath.Join(target, "2019", "2019-04", "cafe\u0301_01.jpg"), res.Ops[0].DstPath)
		assert.NotEqual(t,
			norm.NFC.String(strings.ToLower(filepath.Join(target, "2019", "2019-04", nfcName))),
			norm.NFC.String(strings.ToLower(res.Ops[0].DstPath)),
		)
	})
}

func TestBuild_OccupiedArchivePathKeepsRawJPEGStemTogether(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	target := t.TempDir()
	raw := file(1, 1, "DCIM/a.CR2", "raw", taken, media.SourceEXIF, true)
	raw.Kind = string(media.KindRAW)
	raw.GroupID = 3
	jpg := file(2, 1, "DCIM/a.JPG", "jpg", taken, media.SourceEXIF, true)
	jpg.GroupID = 3

	opts := baseOpts()
	opts.TargetRoot = target
	opts.NameTpl = template.NameDateTime
	opts.ArchivePaths = []string{"2019/2019-04/2019-04-12_143059.jpg"}

	res, err := plan.Build([]plan.File{raw, jpg}, opts)
	require.NoError(t, err)
	ops := byID(res.Ops)
	assert.Equal(t, filepath.Join(target, "2019", "2019-04", "2019-04-12_143059_01.cr2"), ops[1].DstPath)
	assert.Equal(t, filepath.Join(target, "2019", "2019-04", "2019-04-12_143059_01.jpg"), ops[2].DstPath)
	assert.Equal(t, 2, res.Stats.ArchiveCollisions)
	assert.Equal(t, 2, res.Stats.CollisionsResolved)
}

func TestBuild_OccupiedArchivePathAppliesToUnsortedAndDuplicates(t *testing.T) {
	t.Run("unsorted", func(t *testing.T) {
		mtime := tAt(2020, 1, 2, 3, 4, 5, 0)
		f := file(1, 1, "cam/shot.jpg", "new", mtime, media.SourceMtime, false)
		opts := baseOpts()
		opts.TargetRoot = t.TempDir()
		opts.ArchivePaths = []string{"_unsorted/shot.jpg"}

		res, err := plan.Build([]plan.File{f}, opts)
		require.NoError(t, err)
		require.Len(t, res.Ops, 1)
		assert.Equal(t, filepath.Join(opts.TargetRoot, "_unsorted", "shot_01.jpg"), res.Ops[0].DstPath)
		assert.Equal(t, 1, res.Stats.ArchiveCollisions)
	})

	t.Run("duplicates", func(t *testing.T) {
		taken := tAt(2019, 4, 12, 14, 30, 59, 0)
		canon := file(1, 1, "a/IMG.jpg", "hashA", taken, media.SourceEXIF, true)
		dup := file(2, 1, "b/IMG.jpg", "hashA", taken, media.SourceMtime, false)
		opts := baseOpts()
		opts.TargetRoot = t.TempDir()
		opts.Mode = plan.ModeMove
		opts.DupPolicy = plan.DupMoveToDuplicates
		opts.ArchivePaths = []string{"_duplicates/b/IMG.jpg"}

		res, err := plan.Build([]plan.File{canon, dup}, opts)
		require.NoError(t, err)
		ops := byID(res.Ops)
		assert.Equal(t, filepath.Join(opts.TargetRoot, "_duplicates", "b", "IMG_01.jpg"), ops[2].DstPath)
		assert.Equal(t, plan.CategoryDuplicates, ops[2].Category)
		assert.Equal(t, 1, res.Stats.ArchiveCollisions)
	})
}

func TestBuild_ConfirmedArchiveDuplicateStillSkipsWithoutSuffix(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	f := file(1, 1, "DCIM/IMG_20190412_143059.jpg", "same", taken, media.SourceEXIF, true)
	opts := baseOpts()
	opts.TargetRoot = t.TempDir()
	opts.ArchiveHashes = map[string]bool{"same": true}
	opts.ArchivePaths = []string{"2019/2019-04/2019-04-12_143059_IMG_20190412_143059.jpg"}

	res, err := plan.Build([]plan.File{f}, opts)
	require.NoError(t, err)
	require.Len(t, res.Ops, 1)
	assert.Equal(t, plan.OpSkipDup, res.Ops[0].Op)
	assert.Equal(t, plan.CategoryAlreadyInArchive, res.Ops[0].Category)
	assert.Empty(t, res.Ops[0].DstPath)
	assert.Zero(t, res.Stats.ArchiveCollisions)
}

func TestBuild_DiskOnlyOccupiedPathGetsSuffix(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	target := t.TempDir()
	f := file(1, 1, "IMG_20190412_143059.jpg", "new", taken, media.SourceEXIF, true)
	opts := baseOpts()
	opts.TargetRoot = target
	opts.NameTpl = template.NameDateTime
	blocker := filepath.Join(target, "2019", "2019-04", "2019-04-12_143059.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(blocker), 0o755))
	require.NoError(t, os.WriteFile(blocker, []byte("foreign"), 0o644))

	res, err := plan.Build([]plan.File{f}, opts)
	require.NoError(t, err)
	require.Len(t, res.Ops, 1)
	assert.Equal(t, filepath.Join(target, "2019", "2019-04", "2019-04-12_143059_01.jpg"), res.Ops[0].DstPath)
	assert.Equal(t, 1, res.Stats.ArchiveCollisions)
}
