package plan_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/template"
)

func baseOpts() plan.Options {
	return plan.Options{
		TargetRoot:     "/archive",
		Mode:           plan.ModeCopy,
		LayoutTpl:      template.DefaultStructure,
		NameTpl:        template.DefaultName,
		DupPolicy:      plan.DupKeepInPlace,
		UnsortedPolicy: plan.UnsortedDir,
		SourceIDs:      []int64{1},
	}
}

func tAt(y int, mo time.Month, d, h, mi, s, ns int) time.Time {
	return time.Date(y, mo, d, h, mi, s, ns, time.UTC)
}

func file(id, srcID int64, rel, hash string, taken time.Time, src media.Source, reliable bool) plan.File {
	return plan.File{
		ID:            id,
		SourceID:      srcID,
		AbsPath:       filepath.Join("/src", rel),
		RelPath:       rel,
		Size:          1000,
		Kind:          string(media.KindPhoto),
		TakenAt:       taken,
		TakenAtSource: string(src),
		Reliable:      reliable,
		FullHash:      hash,
	}
}

func byID(ops []plan.PlannedOp) map[int64]plan.PlannedOp {
	m := make(map[int64]plan.PlannedOp, len(ops))
	for _, op := range ops {
		m[op.FileID] = op
	}
	return m
}

func TestBuild_CanonicalPrefersEXIFOverMtime(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	files := []plan.File{
		file(1, 1, "a/IMG_1.jpg", "hashA", taken, media.SourceMtime, false),
		file(2, 1, "b/IMG_1.jpg", "hashA", taken, media.SourceEXIF, true),
	}
	res, err := plan.Build(files, baseOpts())
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.OpCopy, ops[2].Op)
	assert.Equal(t, plan.CategoryDated, ops[2].Category)
	assert.Equal(t, plan.OpSkipDup, ops[1].Op)
	assert.Equal(t, plan.CategorySkipDup, ops[1].Category)
	assert.Equal(t, 1, res.Stats.Dated)
	assert.Equal(t, 1, res.Stats.SkipDup)
	assert.Equal(t, 2, res.Stats.Total)
}

func TestBuild_CanonicalPrefersReliableFilenameOverUnreliableEXIF(t *testing.T) {
	files := []plan.File{
		file(1, 1, "a/IMG_1.jpg", "hashA", tAt(1970, 1, 1, 0, 0, 0, 0), media.SourceEXIF, false),
		file(2, 1, "b/IMG_1.jpg", "hashA", tAt(2019, 4, 12, 14, 30, 59, 0), media.SourceFilename, true),
	}
	res, err := plan.Build(files, baseOpts())
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryDated, ops[2].Category)
	assert.Contains(t, ops[2].DstPath, filepath.FromSlash("2019/2019-04"))
	assert.Equal(t, plan.OpSkipDup, ops[1].Op)
	assert.Equal(t, plan.CategorySkipDup, ops[1].Category)
}

func TestBuild_DupPolicy_MoveToDuplicates(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	files := []plan.File{
		file(1, 1, "a/IMG_1.jpg", "hashA", taken, media.SourceEXIF, true),
		file(2, 1, "b/IMG_1.jpg", "hashA", taken, media.SourceMtime, false),
	}
	opts := baseOpts()
	opts.Mode = plan.ModeMove
	opts.DupPolicy = plan.DupMoveToDuplicates

	res, err := plan.Build(files, opts)
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.OpMove, ops[1].Op)
	assert.Equal(t, plan.CategoryDated, ops[1].Category)
	assert.Equal(t, plan.OpMoveDup, ops[2].Op)
	assert.Equal(t, plan.CategoryDuplicates, ops[2].Category)
	assert.Equal(t, filepath.Join("/archive", "_duplicates", "b", "IMG_1.jpg"), ops[2].DstPath)
	assert.Equal(t, 1, res.Stats.Duplicates)
	assert.Equal(t, 1, res.Stats.Dated)
}

func TestBuild_DupPolicy_KeepInPlace_Move(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	files := []plan.File{
		file(1, 1, "a/IMG_1.jpg", "hashA", taken, media.SourceEXIF, true),
		file(2, 1, "b/IMG_1.jpg", "hashA", taken, media.SourceMtime, false),
	}
	opts := baseOpts()
	opts.Mode = plan.ModeMove
	opts.DupPolicy = plan.DupKeepInPlace

	res, err := plan.Build(files, opts)
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.OpMove, ops[1].Op)
	assert.Equal(t, plan.OpSkipDup, ops[2].Op)
	assert.Equal(t, plan.CategorySkipDup, ops[2].Category)
	assert.Empty(t, ops[2].DstPath)
}

func TestBuild_DupPolicy_CopySkipsDuplicates(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	files := []plan.File{
		file(1, 1, "a/IMG_1.jpg", "hashA", taken, media.SourceEXIF, true),
		file(2, 1, "b/IMG_1.jpg", "hashA", taken, media.SourceFilename, true),
	}
	res, err := plan.Build(files, baseOpts())
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.OpCopy, ops[1].Op)
	assert.Equal(t, plan.OpSkipDup, ops[2].Op)
	assert.Equal(t, 1, res.Stats.SkipDup)
}

func TestBuild_UnsortedDefault(t *testing.T) {
	files := []plan.File{
		file(1, 1, "cam/shot.jpg", "", tAt(2020, 1, 2, 3, 4, 5, 0), media.SourceMtime, false),
	}
	res, err := plan.Build(files, baseOpts())
	require.NoError(t, err)

	op := res.Ops[0]
	assert.Equal(t, plan.CategoryUnsorted, op.Category)
	assert.Equal(t, filepath.Join("/archive", "_unsorted", "shot.jpg"), op.DstPath)
	assert.Equal(t, 1, res.Stats.Unsorted)
}

func TestBuild_ParentToken(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	f := file(1, 1, "Camera Uploads/2015-08-01/IMG_1.jpg", "", taken, media.SourceEXIF, true)
	f.Parent = "2015-08-01"
	opts := baseOpts()
	opts.LayoutTpl = "{yyyy}/{parent}"
	opts.NameTpl = "{parent}_{orig}"

	res, err := plan.Build([]plan.File{f}, opts)
	require.NoError(t, err)

	assert.Equal(t, filepath.Join("/archive", "2019", "2015-08-01", "2015-08-01_IMG_1.jpg"), res.Ops[0].DstPath)
}

func TestBuild_UnsortedParent(t *testing.T) {
	mtime := tAt(2020, 6, 15, 10, 0, 0, 0)
	f := file(1, 1, "cam/2015-08-01/shot.jpg", "", mtime, media.SourceMtime, false)
	f.Parent = "2015-08-01"
	opts := baseOpts()
	opts.UnsortedPolicy = plan.UnsortedParent

	res, err := plan.Build([]plan.File{f}, opts)
	require.NoError(t, err)

	op := res.Ops[0]
	assert.Equal(t, plan.CategoryUnsorted, op.Category)
	assert.Equal(t, filepath.Join("/archive", "_unsorted", "2015-08-01", "shot.jpg"), op.DstPath)
}

func TestBuild_UnsortedUseMtimeAsDate(t *testing.T) {
	mtime := tAt(2020, 6, 15, 10, 0, 0, 0)
	files := []plan.File{
		file(1, 1, "cam/shot.jpg", "", mtime, media.SourceMtime, false),
	}
	opts := baseOpts()
	opts.UnsortedPolicy = plan.UnsortedUseMtime

	res, err := plan.Build(files, opts)
	require.NoError(t, err)

	op := res.Ops[0]
	assert.Equal(t, plan.CategoryDated, op.Category)
	assert.Contains(t, op.DstPath, filepath.FromSlash("2020/2020-06"))
	assert.NotContains(t, op.DstPath, "_unsorted")
}

func TestBuild_GroupIntegrity_RawJPEG(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	raw := file(1, 1, "DCIM/IMG_1234.CR2", "h1", taken, media.SourceEXIF, true)
	raw.Kind = string(media.KindRAW)
	raw.GroupID = 10
	jpg := file(2, 1, "DCIM/IMG_1234.JPG", "h2", taken, media.SourceEXIF, true)
	jpg.GroupID = 10

	res, err := plan.Build([]plan.File{raw, jpg}, baseOpts())
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryDated, ops[1].Category)
	assert.Equal(t, plan.CategoryDated, ops[2].Category)
	assert.Equal(t, filepath.Dir(ops[1].DstPath), filepath.Dir(ops[2].DstPath))

	base1 := strings.TrimSuffix(filepath.Base(ops[1].DstPath), filepath.Ext(ops[1].DstPath))
	base2 := strings.TrimSuffix(filepath.Base(ops[2].DstPath), filepath.Ext(ops[2].DstPath))
	assert.Equal(t, base1, base2)
	assert.Equal(t, ".cr2", filepath.Ext(ops[1].DstPath))
	assert.Equal(t, ".jpg", filepath.Ext(ops[2].DstPath))
}

func TestBuild_GroupSidecarFollowsPrimary(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	jpg := file(1, 1, "DCIM/IMG_1.JPG", "h1", taken, media.SourceEXIF, true)
	jpg.GroupID = 7
	xmp := file(2, 1, "DCIM/IMG_1.xmp", "h2", tAt(1970, 1, 1, 0, 0, 0, 0), media.SourceMtime, false)
	xmp.Kind = string(media.KindSidecar)
	xmp.GroupID = 7

	res, err := plan.Build([]plan.File{jpg, xmp}, baseOpts())
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, filepath.Dir(ops[1].DstPath), filepath.Dir(ops[2].DstPath))
	assert.Equal(t, plan.CategoryDated, ops[2].Category)
	base1 := strings.TrimSuffix(filepath.Base(ops[1].DstPath), filepath.Ext(ops[1].DstPath))
	base2 := strings.TrimSuffix(filepath.Base(ops[2].DstPath), filepath.Ext(ops[2].DstPath))
	assert.Equal(t, base1, base2)
}

func TestBuild_GroupIntegrity_LivePhoto(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	heic := file(1, 1, "DCIM/IMG_1234.HEIC", "h1", taken, media.SourceEXIF, true)
	heic.Kind = string(media.KindPhoto)
	heic.GroupID = 11
	mov := file(2, 1, "DCIM/IMG_1234.MOV", "h2", taken, media.SourceVideo, true)
	mov.Kind = string(media.KindVideo)
	mov.GroupID = 11

	res, err := plan.Build([]plan.File{heic, mov}, baseOpts())
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryDated, ops[1].Category)
	assert.Equal(t, plan.CategoryDated, ops[2].Category)
	assert.Equal(t, filepath.Dir(ops[1].DstPath), filepath.Dir(ops[2].DstPath))
	base1 := strings.TrimSuffix(filepath.Base(ops[1].DstPath), filepath.Ext(ops[1].DstPath))
	base2 := strings.TrimSuffix(filepath.Base(ops[2].DstPath), filepath.Ext(ops[2].DstPath))
	assert.Equal(t, base1, base2)
	assert.Equal(t, ".heic", filepath.Ext(ops[1].DstPath))
	assert.Equal(t, ".mov", filepath.Ext(ops[2].DstPath))
}

func TestBuild_GroupUnreliableStaysInUnsorted(t *testing.T) {
	taken := tAt(2020, 1, 2, 3, 4, 5, 0)
	raw := file(1, 1, "DCIM/IMG.CR2", "h1", taken, media.SourceMtime, false)
	raw.Kind = string(media.KindRAW)
	raw.GroupID = 12
	jpg := file(2, 1, "DCIM/IMG.JPG", "h2", taken, media.SourceMtime, false)
	jpg.GroupID = 12

	res, err := plan.Build([]plan.File{raw, jpg}, baseOpts())
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryUnsorted, ops[1].Category)
	assert.Equal(t, plan.CategoryUnsorted, ops[2].Category)
	assert.Equal(t, filepath.Dir(ops[1].DstPath), filepath.Dir(ops[2].DstPath))
	assert.Equal(t, filepath.Join("/archive", "_unsorted"), filepath.Dir(ops[1].DstPath))
}

func TestBuild_SeriesCollision_SubSecond(t *testing.T) {
	base := tAt(2019, 4, 12, 14, 30, 59, 0)
	files := []plan.File{
		file(1, 1, "a.jpg", "h1", base.Add(100*time.Millisecond), media.SourceEXIF, true),
		file(2, 1, "b.jpg", "h2", base.Add(200*time.Millisecond), media.SourceEXIF, true),
		file(3, 1, "c.jpg", "h3", base.Add(300*time.Millisecond), media.SourceEXIF, true),
	}
	for i := range files {
		files[i].HasSubSecond = true
		// Same second wall-clock for template tokens; subsec differs.
		files[i].TakenAt = time.Date(2019, 4, 12, 14, 30, 59,
			files[i].TakenAt.Nanosecond(), time.UTC)
	}
	opts := baseOpts()
	opts.NameTpl = template.NameDateTime // no {orig} → guaranteed collision

	res, err := plan.Build(files, opts)
	require.NoError(t, err)
	assert.Equal(t, 3, res.Stats.Dated)
	assert.Equal(t, 2, res.Stats.CollisionsResolved)

	ops := byID(res.Ops)
	assert.Equal(t, "2019-04-12_143059.jpg", filepath.Base(ops[1].DstPath))
	assert.Equal(t, "2019-04-12_143059_200.jpg", filepath.Base(ops[2].DstPath))
	assert.Equal(t, "2019-04-12_143059_300.jpg", filepath.Base(ops[3].DstPath))
}

func TestBuild_SeriesCollision_MtimeSubSecondIgnored(t *testing.T) {
	base := tAt(2019, 4, 12, 14, 30, 59, 0)
	files := []plan.File{
		file(1, 1, "a/IMG.JPG", "h1", base.Add(100*time.Millisecond), media.SourceMtime, true),
		file(2, 1, "b/IMG.JPG", "h2", base.Add(200*time.Millisecond), media.SourceMtime, true),
	}
	for i := range files {
		files[i].HasSubSecond = true
		// mtime nanoseconds are filesystem noise; they must not shape names.
		files[i].TakenAt = time.Date(2019, 4, 12, 14, 30, 59,
			files[i].TakenAt.Nanosecond(), time.UTC)
	}
	opts := baseOpts()
	opts.NameTpl = template.NameDateTime

	res, err := plan.Build(files, opts)
	require.NoError(t, err)
	require.Equal(t, 1, res.Stats.CollisionsResolved)

	ops := byID(res.Ops)
	assert.Equal(t, "2019-04-12_143059.jpg", filepath.Base(ops[1].DstPath))
	assert.Equal(t, "2019-04-12_143059_01.jpg", filepath.Base(ops[2].DstPath))
}

func TestBuild_SeriesCollision_CounterSuffix(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	files := []plan.File{
		file(1, 1, "a.jpg", "h1", taken, media.SourceEXIF, true),
		file(2, 1, "b.jpg", "h2", taken, media.SourceEXIF, true),
		file(3, 1, "c.jpg", "h3", taken, media.SourceEXIF, true),
	}
	opts := baseOpts()
	opts.NameTpl = template.NameDateTime

	res, err := plan.Build(files, opts)
	require.NoError(t, err)
	assert.Equal(t, 2, res.Stats.CollisionsResolved)

	ops := byID(res.Ops)
	assert.Equal(t, "2019-04-12_143059.jpg", filepath.Base(ops[1].DstPath))
	assert.Equal(t, "2019-04-12_143059_01.jpg", filepath.Base(ops[2].DstPath))
	assert.Equal(t, "2019-04-12_143059_02.jpg", filepath.Base(ops[3].DstPath))
}

func TestBuild_CaseInsensitiveCollision(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	f1 := file(1, 1, "IMG_1234.jpg", "h1", taken, media.SourceEXIF, true)
	f2 := file(2, 1, "img_1234.jpg", "h2", taken, media.SourceEXIF, true)
	opts := baseOpts()
	opts.NameTpl = template.NameKeepOriginal

	res, err := plan.Build([]plan.File{f1, f2}, opts)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Stats.CollisionsResolved)

	ops := byID(res.Ops)
	assert.Equal(t, "IMG_1234.jpg", filepath.Base(ops[1].DstPath))
	assert.Equal(t, "img_1234_01.jpg", filepath.Base(ops[2].DstPath))
	assert.NotEqual(t, strings.ToLower(ops[1].DstPath), strings.ToLower(ops[2].DstPath))
}

func TestBuild_RejectsOverlappingSourceAndArchive(t *testing.T) {
	opts := baseOpts()
	opts.ArchiveSourceIDs = []int64{1, 2}

	_, err := plan.Build(nil, opts)
	require.Error(t, err)
	assert.ErrorContains(t, err, "source and archive-source overlap")
	assert.ErrorContains(t, err, "1")
}

func TestBuild_GroupStaysTogetherWhenMemberIsInArchive(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	archive := file(10, 2, "2019/keep.jpg", "jpghash", taken, media.SourceEXIF, true)
	raw := file(1, 1, "DCIM/IMG.CR2", "rawhash", taken, media.SourceEXIF, true)
	raw.Kind = string(media.KindRAW)
	raw.GroupID = 10
	jpg := file(2, 1, "DCIM/IMG.JPG", "jpghash", taken, media.SourceEXIF, true)
	jpg.GroupID = 10

	opts := baseOpts()
	opts.ArchiveSourceIDs = []int64{2}
	res, err := plan.Build([]plan.File{archive, raw, jpg}, opts)
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryDated, ops[1].Category)
	assert.Equal(t, plan.CategoryDated, ops[2].Category)
	assert.Equal(t, filepath.Dir(ops[1].DstPath), filepath.Dir(ops[2].DstPath))
	base1 := strings.TrimSuffix(filepath.Base(ops[1].DstPath), filepath.Ext(ops[1].DstPath))
	base2 := strings.TrimSuffix(filepath.Base(ops[2].DstPath), filepath.Ext(ops[2].DstPath))
	assert.Equal(t, base1, base2)
}

func TestBuild_GroupAllNonCanonicalGoesToDuplicates(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	canon := file(1, 1, "keep/IMG.jpg", "hashA", taken, media.SourceEXIF, true)
	raw := file(2, 1, "DCIM/IMG.CR2", "hashA", taken, media.SourceMtime, false)
	raw.Kind = string(media.KindRAW)
	raw.GroupID = 5
	jpg := file(3, 1, "DCIM/IMG.JPG", "hashA", taken, media.SourceMtime, false)
	jpg.GroupID = 5

	opts := baseOpts()
	opts.Mode = plan.ModeMove
	opts.DupPolicy = plan.DupMoveToDuplicates
	res, err := plan.Build([]plan.File{canon, raw, jpg}, opts)
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryDated, ops[1].Category)
	assert.Equal(t, filepath.Join("/archive", "_duplicates", "DCIM", "IMG.CR2"), ops[2].DstPath)
	assert.Equal(t, filepath.Join("/archive", "_duplicates", "DCIM", "IMG.JPG"), ops[3].DstPath)
	assert.Equal(t, plan.CategoryDuplicates, ops[2].Category)
	assert.Equal(t, plan.CategoryDuplicates, ops[3].Category)
}

func TestBuild_GroupWithCanonicalAndDupStaysTogether(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	raw := file(1, 1, "DCIM/IMG.CR2", "hashA", taken, media.SourceEXIF, true)
	raw.Kind = string(media.KindRAW)
	raw.GroupID = 8
	jpg := file(2, 1, "DCIM/IMG.JPG", "hashA", taken, media.SourceEXIF, true)
	jpg.GroupID = 8

	res, err := plan.Build([]plan.File{raw, jpg}, baseOpts())
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryDated, ops[1].Category)
	assert.Equal(t, plan.CategoryDated, ops[2].Category)
	assert.Equal(t, filepath.Dir(ops[1].DstPath), filepath.Dir(ops[2].DstPath))
	base1 := strings.TrimSuffix(filepath.Base(ops[1].DstPath), filepath.Ext(ops[1].DstPath))
	base2 := strings.TrimSuffix(filepath.Base(ops[2].DstPath), filepath.Ext(ops[2].DstPath))
	assert.Equal(t, base1, base2)
}

func TestBuild_GroupSkippedWhenEveryMemberIsInArchive(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	archiveRaw := file(10, 2, "2019/IMG.CR2", "rawhash", taken, media.SourceEXIF, true)
	archiveJPG := file(11, 2, "2019/IMG.JPG", "jpghash", taken, media.SourceEXIF, true)
	raw := file(1, 1, "DCIM/IMG.CR2", "rawhash", taken, media.SourceEXIF, true)
	raw.Kind = string(media.KindRAW)
	raw.GroupID = 10
	jpg := file(2, 1, "DCIM/IMG.JPG", "jpghash", taken, media.SourceEXIF, true)
	jpg.GroupID = 10

	opts := baseOpts()
	opts.ArchiveSourceIDs = []int64{2}
	res, err := plan.Build([]plan.File{archiveRaw, archiveJPG, raw, jpg}, opts)
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryAlreadyInArchive, ops[1].Category)
	assert.Equal(t, plan.CategoryAlreadyInArchive, ops[2].Category)
	assert.Equal(t, plan.OpSkipDup, ops[1].Op)
	assert.Equal(t, plan.OpSkipDup, ops[2].Op)
	assert.Empty(t, ops[1].DstPath)
	assert.Empty(t, ops[2].DstPath)
	assert.Equal(t, 2, res.Stats.AlreadyInArchive)
}

func TestBuild_GroupCollisionKeepsSharedStem(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	other := file(1, 1, "0.jpg", "h0", taken, media.SourceEXIF, true)
	raw := file(2, 1, "DCIM/IMG.CR2", "h1", taken, media.SourceEXIF, true)
	raw.Kind = string(media.KindRAW)
	raw.GroupID = 3
	jpg := file(3, 1, "DCIM/IMG.JPG", "h2", taken, media.SourceEXIF, true)
	jpg.GroupID = 3

	opts := baseOpts()
	opts.NameTpl = template.NameDateTime
	res, err := plan.Build([]plan.File{other, raw, jpg}, opts)
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, "2019-04-12_143059.jpg", filepath.Base(ops[1].DstPath))
	assert.Equal(t, "2019-04-12_143059_01.cr2", filepath.Base(ops[2].DstPath))
	assert.Equal(t, "2019-04-12_143059_01.jpg", filepath.Base(ops[3].DstPath))
}

func TestBuild_DuplicateCollisionIgnoresMtimeSubSecond(t *testing.T) {
	canon := file(1, 1, "keep/IMG.jpg", "hashA", tAt(2019, 4, 12, 14, 30, 59, 0), media.SourceEXIF, true)
	takenA := tAt(2019, 4, 12, 14, 30, 59, int(100*time.Millisecond))
	a := file(2, 1, "DCIM/IMG.jpg", "hashA", takenA, media.SourceMtime, false)
	a.HasSubSecond = true
	a.AbsPath = "/src/a/DCIM/IMG.jpg"
	takenB := tAt(2019, 4, 12, 14, 30, 59, int(200*time.Millisecond))
	b := file(3, 1, "DCIM/IMG.jpg", "hashA", takenB, media.SourceMtime, false)
	b.HasSubSecond = true
	b.AbsPath = "/src/b/DCIM/IMG.jpg"

	opts := baseOpts()
	opts.Mode = plan.ModeMove
	opts.DupPolicy = plan.DupMoveToDuplicates
	res, err := plan.Build([]plan.File{canon, a, b}, opts)
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, "IMG.jpg", filepath.Base(ops[2].DstPath))
	assert.Equal(t, "IMG_01.jpg", filepath.Base(ops[3].DstPath))
}

func TestBuild_RejectsDestinationOutsideTarget(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	canon := file(1, 1, "keep/IMG.jpg", "hashA", taken, media.SourceEXIF, true)
	dup := file(2, 1, "dup/IMG.jpg", "hashA", taken, media.SourceMtime, false)
	dup.RelPath = "../../etc/passwd"

	opts := baseOpts()
	opts.Mode = plan.ModeMove
	opts.DupPolicy = plan.DupMoveToDuplicates
	_, err := plan.Build([]plan.File{canon, dup}, opts)
	require.Error(t, err)
	assert.ErrorContains(t, err, "outside target")
}

func TestWritableBytes_SameVolumeMoveIsFree(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.jpg")
	require.NoError(t, os.WriteFile(src, []byte("xx"), 0o644))
	dst := filepath.Join(dir, "out", "a.jpg")
	sizes := map[int64]int64{1: 100}

	moved := plan.WritableBytes([]plan.PlannedOp{{
		FileID:  1,
		SrcPath: src,
		DstPath: dst,
		Op:      plan.OpMove,
	}}, sizes)
	assert.Equal(t, int64(0), moved)

	copied := plan.WritableBytes([]plan.PlannedOp{{
		FileID:  1,
		SrcPath: src,
		DstPath: dst,
		Op:      plan.OpCopy,
	}}, sizes)
	assert.Equal(t, int64(100), copied)
}

func TestWritableBytes_UnknownVolumeCountsSize(t *testing.T) {
	n := plan.WritableBytes([]plan.PlannedOp{{
		FileID:  1,
		SrcPath: filepath.Join(t.TempDir(), "missing.jpg"),
		DstPath: filepath.Join(t.TempDir(), "out", "a.jpg"),
		Op:      plan.OpMove,
	}}, map[int64]int64{1: 100})
	assert.Equal(t, int64(100), n)
}

func TestBuild_ArchiveExclusion(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	archive := file(10, 2, "2019/keep.jpg", "same", taken, media.SourceEXIF, true)
	incomingNew := file(1, 1, "new.jpg", "fresh", taken, media.SourceEXIF, true)
	incomingDup := file(2, 1, "old.jpg", "same", taken, media.SourceEXIF, true)

	opts := baseOpts()
	opts.SourceIDs = []int64{1}
	opts.ArchiveSourceIDs = []int64{2}

	res, err := plan.Build([]plan.File{archive, incomingNew, incomingDup}, opts)
	require.NoError(t, err)
	assert.Equal(t, 2, res.Stats.Total) // only organizing source files
	assert.Equal(t, 1, res.Stats.AlreadyInArchive)
	assert.Equal(t, 1, res.Stats.Dated)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryAlreadyInArchive, ops[2].Category)
	assert.Equal(t, plan.OpSkipDup, ops[2].Op)
	assert.Empty(t, ops[2].DstPath)
	assert.Equal(t, plan.CategoryDated, ops[1].Category)
	_, hasArchiveFile := ops[10]
	assert.False(t, hasArchiveFile)
}

func TestBuild_InventoryHashesMatchArchiveSourcePaths(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	archive := file(10, 2, "2019/keep.jpg", "same", taken, media.SourceEXIF, true)
	incomingNew := file(1, 1, "new.jpg", "fresh", taken, media.SourceEXIF, true)
	incomingDup := file(2, 1, "old.jpg", "same", taken, media.SourceEXIF, true)

	legacy := baseOpts()
	legacy.Mode = plan.ModeMove
	legacy.DupPolicy = plan.DupMoveToDuplicates
	legacy.ArchiveSourceIDs = []int64{2}
	legacyRes, err := plan.Build([]plan.File{archive, incomingNew, incomingDup}, legacy)
	require.NoError(t, err)

	inventoryOpts := baseOpts()
	inventoryOpts.Mode = plan.ModeMove
	inventoryOpts.DupPolicy = plan.DupMoveToDuplicates
	inventoryOpts.ArchiveHashes = map[string]bool{"same": true}
	inventoryRes, err := plan.Build([]plan.File{incomingNew, incomingDup}, inventoryOpts)
	require.NoError(t, err)

	legacyOps := byID(legacyRes.Ops)
	inventoryOps := byID(inventoryRes.Ops)
	require.Len(t, inventoryRes.Ops, 2)
	assert.Equal(t, legacyOps[1].DstPath, inventoryOps[1].DstPath)
	assert.Equal(t, legacyOps[1].Op, inventoryOps[1].Op)
	assert.Equal(t, legacyOps[1].Category, inventoryOps[1].Category)
	assert.Equal(t, legacyOps[2].DstPath, inventoryOps[2].DstPath)
	assert.Equal(t, legacyOps[2].Op, inventoryOps[2].Op)
	assert.Equal(t, legacyOps[2].Category, inventoryOps[2].Category)
	assert.Equal(t, 1, inventoryRes.Stats.ArchiveConfirmed)
}

func TestBuild_EmptyHashIsNotArchiveHit(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	archive := file(10, 2, "2019/keep.jpg", "same", taken, media.SourceEXIF, true)
	noHash := file(1, 1, "cam/shot.jpg", "", taken, media.SourceEXIF, true)

	opts := baseOpts()
	opts.ArchiveSourceIDs = []int64{2}
	res, err := plan.Build([]plan.File{archive, noHash}, opts)
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryDated, ops[1].Category)
	assert.Equal(t, 0, res.Stats.AlreadyInArchive)
	assert.Equal(t, 1, res.Stats.Dated)
}

func TestBuild_CanonicalTieBreakSmallerPath(t *testing.T) {
	taken := tAt(2019, 4, 12, 14, 30, 59, 0)
	files := []plan.File{
		file(1, 1, "z/IMG.jpg", "hashA", taken, media.SourceEXIF, true),
		file(2, 1, "a/IMG.jpg", "hashA", taken, media.SourceEXIF, true),
	}
	res, err := plan.Build(files, baseOpts())
	require.NoError(t, err)

	ops := byID(res.Ops)
	assert.Equal(t, plan.CategoryDated, ops[2].Category) // a/ wins
	assert.Equal(t, plan.CategorySkipDup, ops[1].Category)
}
