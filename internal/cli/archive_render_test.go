package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/inventory"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

func TestRenderArchiveList_Golden(t *testing.T) {
	summaries := []storage.ArchiveSummary{
		{RootPath: "/Volumes/A", Files: 2, Bytes: 1536},
		{RootPath: "/Volumes/B", Files: 3, Bytes: 1024, Missing: 1, Unverified: 1},
	}

	var tty bytes.Buffer
	require.NoError(t, renderArchiveList(&tty, summaries, archiveRenderOptions{Terminal: true}))
	assert.Equal(t, ""+
		"PATH        FILES  SIZE     STATE\n"+
		"/Volumes/A  2      1.5 KiB  ✓ ok\n"+
		"/Volumes/B  3      1.0 KiB  ⚠ needs verify: 1 missing, 1 unverified\n", tty.String())
	assert.NotContains(t, tty.String(), "\x1b[")

	var colored bytes.Buffer
	require.NoError(t, renderArchiveList(&colored, summaries, archiveRenderOptions{Terminal: true, Color: true}))
	assert.Contains(t, colored.String(), "\x1b[32m✓ ok\x1b[0m")
	assert.Contains(t, colored.String(), "⚠ needs verify")
	assert.Contains(t, colored.String(), "\x1b[33m")

	var pipe bytes.Buffer
	require.NoError(t, renderArchiveList(&pipe, summaries, archiveRenderOptions{Terminal: false, Color: true}))
	assert.Equal(t, ""+
		"/Volumes/A\t2\t1.5 KiB\tok\n"+
		"/Volumes/B\t3\t1.0 KiB\tneeds verify: 1 missing, 1 unverified\n", pipe.String())
	assert.NotContains(t, pipe.String(), "\x1b[")
}

func TestRenderArchiveList_EmptyGolden(t *testing.T) {
	var tty, pipe bytes.Buffer
	require.NoError(t, renderArchiveList(&tty, nil, archiveRenderOptions{Terminal: true}))
	require.NoError(t, renderArchiveList(&pipe, nil, archiveRenderOptions{Terminal: false}))
	assert.Equal(t, "No archives tracked\n", tty.String())
	assert.Empty(t, pipe.String())
}

func sampleVerifyReport() inventory.VerifyReport {
	issues := make([]inventory.VerifyIssue, 0, 14)
	issues = append(issues,
		inventory.VerifyIssue{Kind: inventory.IssueChanged, Path: "2019/a.jpg", Reason: "content differs"},
		inventory.VerifyIssue{Kind: inventory.IssueChanged, Path: "2019/b.jpg", Reason: "content differs"},
		inventory.VerifyIssue{Kind: inventory.IssueMissing, Path: "2019/c.jpg", Reason: "file is missing"},
		inventory.VerifyIssue{Kind: inventory.IssueMissing, Path: "2019/d.jpg", Reason: "file is missing"},
		inventory.VerifyIssue{Kind: inventory.IssueConflict, Path: "2019/E.jpg", Reason: "case conflict"},
	)
	for range 5 {
		issues = append(issues, inventory.VerifyIssue{Kind: inventory.IssueAdded, Path: "added.jpg", Reason: "new file"})
	}
	for range 4 {
		issues = append(issues, inventory.VerifyIssue{Kind: inventory.IssueUpdated, Path: "updated.jpg", Reason: "confirmed"})
	}
	return inventory.VerifyReport{
		Archive:   storage.Archive{RootPath: "/archive"},
		Inventory: 20,
		Confirmed: 10,
		Added:     5,
		Updated:   4,
		Missing:   2,
		Changed:   2,
		Conflicts: 1,
		Hashes:    9,
		Duration:  12 * time.Millisecond,
		Issues:    issues,
	}
}

func TestRenderArchiveVerify_GoldenAndRiskOrder(t *testing.T) {
	report := sampleVerifyReport()

	var stdout, stderr bytes.Buffer
	require.NoError(t, renderArchiveVerify(&stdout, &stderr, report, archiveRenderOptions{}))
	assert.Equal(t, ""+
		"Archive: /archive\n"+
		"Inventory: 20 files\n"+
		"Confirmed: 10\n"+
		"Added: 5\n"+
		"Updated: 4\n"+
		"Missing: 2\n"+
		"Changed: 2\n"+
		"Conflicts: 1\n"+
		"Hashes recomputed: 9\n"+
		"Duration: 12ms\n", stdout.String())
	assert.NotContains(t, stdout.String(), "Next:")
	assert.Contains(t, stderr.String(), "Needs attention:\n")
	assert.True(t, strings.HasSuffix(stderr.String(), "Next: review the archive with `fotorefile archive list`.\n"))
	assert.Contains(t, stderr.String(), "shown 10 of 14")
	assert.Equal(t, 10, countIssueLines(stderr.String()))
	// Risk entries come before neutral ones.
	changedAt := indexOf(stderr.String(), "⚠ changed  2019/a.jpg")
	missingAt := indexOf(stderr.String(), "⚠ missing  2019/c.jpg")
	conflictAt := indexOf(stderr.String(), "⚠ conflict  2019/E.jpg")
	addedAt := indexOf(stderr.String(), "+ added  added.jpg")
	assert.True(t, changedAt >= 0 && changedAt < missingAt)
	assert.True(t, missingAt < conflictAt)
	assert.True(t, conflictAt < addedAt)
	assert.NotContains(t, stderr.String(), "\x1b[")

	var verboseOut, verboseErr bytes.Buffer
	require.NoError(t, renderArchiveVerify(&verboseOut, &verboseErr, report, archiveRenderOptions{Verbose: true}))
	assert.Equal(t, 14, countIssueLines(verboseErr.String()))
	assert.NotContains(t, verboseErr.String(), "shown")
	assert.Contains(t, verboseErr.String(), "~ updated  updated.jpg")
	assert.Greater(t, indexOf(verboseErr.String(), "~ updated  updated.jpg"), indexOf(verboseErr.String(), "⚠ changed"))

	var quietOut, quietErr bytes.Buffer
	require.NoError(t, renderArchiveVerify(&quietOut, &quietErr, report, archiveRenderOptions{Quiet: true}))
	wantQuiet := "Archive verified: /archive " +
		"(inventory=20 confirmed=10 added=5 updated=4 missing=2 changed=2 recomputed=9) in 12ms\n"
	assert.Equal(t, wantQuiet, quietOut.String())
	assert.Empty(t, quietErr.String())

	var colorOut, colorErr bytes.Buffer
	require.NoError(t, renderArchiveVerify(&colorOut, &colorErr, report, archiveRenderOptions{Color: true}))
	assert.NotContains(t, colorErr.String(), "\x1b[", "stdout color gate must not enable stderr color")

	var stderrColorOut, stderrColorErr bytes.Buffer
	require.NoError(t, renderArchiveVerify(
		&stderrColorOut,
		&stderrColorErr,
		report,
		archiveRenderOptions{StderrColor: true},
	))
	assert.Contains(t, stderrColorErr.String(), "\x1b[31m⚠ changed\x1b[0m")
	assert.Contains(t, stderrColorErr.String(), "⚠ changed")
	assert.NotContains(t, stderrColorOut.String(), "\x1b[")
}

func TestRenderArchiveVerify_EmptyIssues(t *testing.T) {
	report := inventory.VerifyReport{
		Archive:   storage.Archive{RootPath: "/archive"},
		Inventory: 2,
		Confirmed: 2,
		Duration:  time.Millisecond,
	}
	var stdout, stderr bytes.Buffer
	require.NoError(t, renderArchiveVerify(&stdout, &stderr, report, archiveRenderOptions{}))
	assert.Contains(t, stdout.String(), "Added: 0", "Updated: 0", "Missing: 0", "Changed: 0")
	assert.Equal(t, "Next: review the archive with `fotorefile archive list`.\n", stderr.String())
}

func TestRenderArchiveVerify_DoesNotMutateResult(t *testing.T) {
	report := sampleVerifyReport()
	beforeIssues := append([]inventory.VerifyIssue(nil), report.Issues...)
	for range 2 {
		var stdout, stderr bytes.Buffer
		require.NoError(t, renderArchiveVerify(&stdout, &stderr, report, archiveRenderOptions{}))
	}
	assert.Equal(t, beforeIssues, report.Issues)
}

func countIssueLines(s string) int {
	n := 0
	for _, line := range nonEmptyLines(s) {
		if line == "Needs attention:" || strings.HasPrefix(strings.TrimSpace(line), "shown ") {
			continue
		}
		if strings.HasPrefix(line, "  ") {
			n++
		}
	}
	return n
}

func indexOf(s, substr string) int {
	for i := 0; i+len(substr) <= len(s); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

func TestArchiveRenderOptions_GateColorPerStream(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	a := &app{verbose: true, quiet: true}
	cmd := a.newArchiveListCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)

	opts := a.archiveRenderOptions(cmd)
	assert.False(t, opts.Terminal)
	assert.False(t, opts.Color)
	assert.False(t, opts.StderrColor)
	assert.True(t, opts.Verbose)
	assert.True(t, opts.Quiet)
}
