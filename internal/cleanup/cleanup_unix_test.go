//go:build unix

package cleanup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDelete_RemoveErrorDoesNotStopOrJournal(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based failure is not reproducible as root")
	}

	f := newFixture(t, true)
	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	// A second ready candidate after the failing one proves that Delete keeps
	// going instead of returning on the first os.Remove error.
	secondPath := filepath.Join(f.srcRoot, "backup2", "IMG_20190412_143059.jpg")
	require.NoError(t, os.MkdirAll(filepath.Dir(secondPath), 0o755))
	require.NoError(t, os.WriteFile(secondPath, []byte(fixtureContent), 0o644))
	report.Candidates = append(report.Candidates, Candidate{
		SrcPath:        secondPath,
		CanonicalPath:  f.canonicalPath,
		ExpectedHash:   f.hash,
		Size:           int64(len(fixtureContent)),
		Status:         StatusReady,
		canonicalPaths: []string{f.canonicalPath},
	})

	parent := filepath.Dir(f.dupPath)
	require.NoError(t, os.Chmod(parent, 0o555))
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)

	assert.Equal(t, 1, res.Deleted)
	assert.Equal(t, 1, res.Errors)
	require.Len(t, res.FailedPaths, 1)
	assert.Equal(t, f.dupPath, res.FailedPaths[0].SrcPath)
	assert.FileExists(t, f.dupPath)
	assert.NoFileExists(t, secondPath)
	assert.Equal(t, 1, countJournal(t, f.db))
}

func TestBuildReport_UnreadableCandidate_MarksUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based failure is not reproducible as root")
	}

	f := newFixture(t, true)
	require.NoError(t, os.Chmod(f.dupPath, 0o000))
	t.Cleanup(func() { _ = os.Chmod(f.dupPath, 0o644) })

	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	c := report.Candidates[0]
	assert.False(t, c.Ready())
	assert.Equal(t, StatusCandidateUnreadable, c.Status)
	assert.Contains(t, report.Format(), string(StatusCandidateUnreadable))

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)
	assert.Zero(t, res.Deleted)
	assert.Equal(t, 1, res.Skipped)
	assert.FileExists(t, f.dupPath)
	assert.Zero(t, countJournal(t, f.db))
}

func TestBuildReport_CanonicalHardlinkToCandidate_NotReady(t *testing.T) {
	f := newFixture(t, true)
	require.NoError(t, os.Remove(f.canonicalPath))
	require.NoError(t, os.Link(f.dupPath, f.canonicalPath))

	report, err := NewBuilder(f.db).BuildReport(f.ctx)
	require.NoError(t, err)
	require.Len(t, report.Candidates, 1)

	c := report.Candidates[0]
	assert.False(t, c.Ready())
	assert.Equal(t, StatusCanonicalBad, c.Status)
	assert.Contains(t, c.Reason, "same file")

	res, err := NewBuilder(f.db).Delete(f.ctx, report)
	require.NoError(t, err)
	assert.Zero(t, res.Deleted)
	assert.Equal(t, 1, res.Skipped)
	assert.FileExists(t, f.dupPath)
	assert.Zero(t, countJournal(t, f.db))
}
