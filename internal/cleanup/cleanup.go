// Package cleanup implements verified deletion of confirmed source
// duplicates after a successful layout: the only place in fotorefile that
// removes user data, and only after re-reading both the candidate and its
// canonical copy from disk. Builder.BuildReport never touches the
// filesystem beyond reading; Builder.Delete removes files only for
// candidates BuildReport marked ready.
package cleanup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"sort"
	"strings"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/inventory"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

// CandidateStatus classifies the outcome of re-verifying one candidate
// against live disk content.
type CandidateStatus string

const (
	// StatusReady means the candidate and one canonical copy passed
	// re-verification: the candidate is safe to delete.
	StatusReady CandidateStatus = "ready"
	// StatusCanonicalBad means the canonical copy is missing or its
	// current hash no longer matches the candidate's scanned hash.
	StatusCanonicalBad CandidateStatus = "canonical_missing_or_corrupted"
	// StatusCandidateChanged means the candidate's current hash no longer
	// matches the hash recorded at scan time.
	StatusCandidateChanged CandidateStatus = "candidate_changed_since_scan"
	// StatusCandidateGone means the candidate file is no longer on disk.
	StatusCandidateGone CandidateStatus = "candidate_already_gone"
	// StatusCandidateUnreadable means the candidate exists but cannot be
	// read (permissions, I/O error).
	StatusCandidateUnreadable CandidateStatus = "candidate_unreadable"
)

type Candidate struct {
	SrcPath       string
	CanonicalPath string // the copy that passed verification; empty when not ready
	ExpectedHash  string
	Size          int64
	Status        CandidateStatus
	Reason        string // human-readable; empty when Status == StatusReady

	// canonicalPaths keeps every known copy so Delete can fall back to a
	// fresh one if the copy chosen for the report disappeared.
	canonicalPaths []string
	// archiveCopies links the candidate to inventory rows so every decision
	// is confirmed by a present archive copy.
	archiveCopies []storage.ArchiveCopy
}

func (c Candidate) Ready() bool { return c.Status == StatusReady }

// Report describes cleanup candidates without modifying the filesystem or
// database.
type Report struct {
	Candidates []Candidate
	BytesReady int64 // sum of Size across candidates with Status == StatusReady
}

func (r Report) ReadyCount() int {
	n := 0
	for _, c := range r.Candidates {
		if c.Ready() {
			n++
		}
	}
	return n
}

// Builder finds and deletes verified skip_dup candidates using state in db.
type Builder struct {
	db  *storage.DB
	inv *inventory.Service
}

// canonicalHashCache memoizes canonical-copy hashes for one BuildReport call.
// Several candidates usually share a canonical copy; without the cache each
// one re-reads the same file. Entries are validated against fresh Lstat data
// before reuse, so a canonical edited or replaced between candidates is
// re-hashed instead of returning a stale value. Candidate files are not cached.
type canonicalHashCache struct {
	entries map[string]canonicalHashEntry
	hits    int
	misses  int
}

type canonicalHashEntry struct {
	info os.FileInfo
	hash string
	err  error
}

func newCanonicalHashCache() *canonicalHashCache {
	return &canonicalHashCache{entries: make(map[string]canonicalHashEntry)}
}

// hashFile returns the SHA-256 of path, reusing a cached hash only when info
// still describes the same regular file (os.SameFile) with unchanged size and
// mtime. info must come from a fresh Lstat of path.
func (c *canonicalHashCache) hashFile(path string, info os.FileInfo) (string, error) {
	if c != nil {
		if entry, ok := c.entries[path]; ok && sameFileState(entry.info, info) {
			c.hits++
			return entry.hash, entry.err
		}
	}

	h, err := hash.FullHash(path)
	if err != nil {
		err = fmt.Errorf("hash canonical copy %q: %w", path, err)
	}
	if c != nil {
		c.entries[path] = canonicalHashEntry{info: info, hash: h, err: err}
		c.misses++
	}
	return h, err
}

// sameFileState reports whether cached and fresh describe the same regular
// file with the same size and mtime. os.SameFile is portable across platforms
// where a raw inode comparison is not.
func sameFileState(cached, fresh os.FileInfo) bool {
	if cached == nil || fresh == nil {
		return false
	}
	if !cached.Mode().IsRegular() || !fresh.Mode().IsRegular() {
		return false
	}
	return os.SameFile(cached, fresh) &&
		cached.Size() == fresh.Size() &&
		cached.ModTime().Equal(fresh.ModTime())
}

// NewBuilder returns a Builder bound to db.
func NewBuilder(db *storage.DB) *Builder {
	return &Builder{db: db, inv: inventory.New(db)}
}

// BuildReport finds skip_dup candidates already processed by apply,
// re-verifies each one by reading both the candidate and its canonical
// copy from disk, and returns a Report describing every candidate found —
// ready or skipped with a reason. Rows whose canonical copy cannot be
// resolved yet (plan not applied, or its archive source removed) are not
// yet real candidates and are omitted entirely.
func (b *Builder) BuildReport(ctx context.Context) (Report, error) {
	return b.buildReport(ctx, newCanonicalHashCache())
}

// buildReport accepts the cache so tests can observe reuse; callers must use
// BuildReport, which scopes a fresh cache to this report.
func (b *Builder) buildReport(ctx context.Context, cache *canonicalHashCache) (Report, error) {
	rows, err := b.db.ListSkipDupCandidates(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("list skip dup candidates: %w", err)
	}

	actionable := make([]storage.SkipDupCandidate, 0, len(rows))
	fileIDs := make([]int64, 0, len(rows))
	for _, row := range rows {
		if len(row.ArchiveCopies) == 0 {
			continue
		}
		actionable = append(actionable, row)
		fileIDs = append(fileIDs, row.FileID)
	}
	if len(actionable) == 0 {
		return Report{}, nil
	}

	sizes, err := b.db.FileSizesByID(ctx, fileIDs)
	if err != nil {
		return Report{}, fmt.Errorf("file sizes by id: %w", err)
	}

	report := Report{Candidates: make([]Candidate, 0, len(actionable))}
	seen := make(map[string]bool, len(actionable))
	for _, row := range actionable {
		// A file reappears once per applied plan that skipped it. Keep the
		// first (smallest operations.id) row so the report and Delete list
		// each source path exactly once.
		if seen[row.SrcPath] {
			continue
		}
		seen[row.SrcPath] = true

		c := Candidate{
			SrcPath:       row.SrcPath,
			ExpectedHash:  row.ExpectedHash,
			Size:          sizes[row.FileID],
			archiveCopies: row.ArchiveCopies,
		}
		if err := b.verify(ctx, &c, cache); err != nil {
			return Report{}, fmt.Errorf("verify %s: %w", c.SrcPath, err)
		}
		if c.Ready() {
			report.BytesReady += c.Size
		}
		report.Candidates = append(report.Candidates, c)
	}
	sort.SliceStable(report.Candidates, func(i, j int) bool {
		return report.Candidates[i].SrcPath < report.Candidates[j].SrcPath
	})
	return report, nil
}

// verify re-reads the candidate and tries the known canonical copies from
// disk. The canonical copy must be a regular file distinct from the candidate:
// a symlink or hardlink back to the candidate would make deletion destroy
// the only copy. Copies are tried newest first; the first one that matches
// is recorded in CanonicalPath.
func (b *Builder) verify(ctx context.Context, c *Candidate, cache *canonicalHashCache) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("verify candidate: %w", err)
	}

	srcInfo, ok := checkCandidate(c)
	if !ok {
		return nil
	}
	if len(c.archiveCopies) > 0 {
		paths, reason, err := b.confirmInventoryCopies(ctx, c)
		if err != nil {
			return err
		}
		if len(paths) == 0 {
			c.Status = StatusCanonicalBad
			if reason == "" {
				reason = "canonical copy missing or corrupted: no confirmed archive inventory row"
			}
			c.Reason = reason
			return nil
		}
		c.canonicalPaths = paths
		c.archiveCopies = nil
	}
	return checkCanonical(ctx, c, srcInfo, cache)
}

func (b *Builder) confirmInventoryCopies(
	ctx context.Context,
	c *Candidate,
) ([]string, string, error) {
	paths := make([]string, 0, len(c.archiveCopies))
	var reason string
	for _, copy := range c.archiveCopies {
		if copy.Status != storage.ArchiveStatusPresent &&
			copy.Status != storage.ArchiveStatusUnverified {
			if reason == "" {
				reason = fmt.Sprintf(
					"canonical copy missing or corrupted: archive inventory status %s at %s",
					copy.Status,
					copy.RelPath,
				)
			}
			continue
		}
		archive := storage.Archive{ID: copy.ArchiveID, RootPath: copy.RootPath}
		row, err := b.db.GetArchiveFile(ctx, copy.ArchiveID, copy.RelPath)
		if err != nil {
			return nil, "", fmt.Errorf("get archive inventory row %q: %w", copy.RelPath, err)
		}
		ok, updated, err := b.inv.ConfirmArchiveCopy(ctx, archive, row, c.Size, c.ExpectedHash)
		if err != nil {
			return nil, "", fmt.Errorf("confirm archive copy %q: %w", copy.RelPath, err)
		}
		if ok {
			paths = append(paths, copy.AbsPath)
			continue
		}
		if reason == "" {
			reason = fmt.Sprintf(
				"canonical copy missing or corrupted: archive inventory status %s at %s",
				updated.Status,
				copy.RelPath,
			)
		}
	}
	return paths, reason, nil
}

// checkCandidate validates the file being considered for deletion. It
// returns the file info only when the candidate is a regular file whose
// current hash still matches the scan.
func checkCandidate(c *Candidate) (os.FileInfo, bool) {
	srcInfo, err := os.Stat(c.SrcPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			c.Status = StatusCandidateGone
			c.Reason = fmt.Sprintf("candidate already gone: %v", err)
		} else {
			c.Status = StatusCandidateUnreadable
			c.Reason = fmt.Sprintf("candidate cannot be read: %v", err)
		}
		return nil, false
	}
	if !srcInfo.Mode().IsRegular() {
		c.Status = StatusCandidateChanged
		c.Reason = "candidate is not a regular file, needs rescan"
		return nil, false
	}

	srcHash, err := hash.FullHash(c.SrcPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			c.Status = StatusCandidateGone
			c.Reason = fmt.Sprintf("candidate already gone: %v", err)
		} else {
			c.Status = StatusCandidateUnreadable
			c.Reason = fmt.Sprintf("candidate cannot be read: %v", err)
		}
		return nil, false
	}
	if srcHash != c.ExpectedHash {
		c.Status = StatusCandidateChanged
		c.Reason = "candidate changed since scan, needs rescan"
		return nil, false
	}
	return srcInfo, true
}

// checkCanonical records StatusReady when one known copy is a regular file,
// distinct from the candidate, with the expected hash.
func checkCanonical(ctx context.Context, c *Candidate, srcInfo os.FileInfo, cache *canonicalHashCache) error {
	if len(c.canonicalPaths) == 0 {
		c.Status = StatusCanonicalBad
		c.Reason = "canonical copy missing or corrupted: no known copy"
		return nil
	}

	var reason string
	for _, path := range c.canonicalPaths {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("check canonical copy: %w", err)
		}
		ok, pathReason := canonicalCopyMatches(path, c.ExpectedHash, srcInfo, cache)
		if ok {
			c.CanonicalPath = path
			c.Status = StatusReady
			c.Reason = ""
			return nil
		}
		if reason == "" {
			reason = pathReason
		}
	}

	c.Status = StatusCanonicalBad
	c.Reason = reason
	if c.Reason == "" {
		c.Reason = "canonical copy missing or corrupted"
	}
	return nil
}

func canonicalCopyMatches(path, expectedHash string, srcInfo os.FileInfo, cache *canonicalHashCache) (bool, string) {
	canonInfo, err := os.Lstat(path)
	if err != nil {
		return false, fmt.Sprintf("canonical copy missing or corrupted: %v", err)
	}
	if !canonInfo.Mode().IsRegular() {
		return false, fmt.Sprintf("canonical copy is not a regular file: %s", path)
	}
	if os.SameFile(canonInfo, srcInfo) {
		return false, fmt.Sprintf("canonical copy is the same file as the candidate: %s", path)
	}

	canonHash, err := cache.hashFile(path, canonInfo)
	if err != nil {
		return false, fmt.Sprintf("canonical copy missing or corrupted: %v", err)
	}
	if canonHash != expectedHash {
		return false, fmt.Sprintf("canonical copy missing or corrupted: hash mismatch at %s", path)
	}
	return true, ""
}

// FailedDelete records one candidate whose file could not be removed.
type FailedDelete struct {
	SrcPath string
	Err     error
}

// RejectedDelete records one candidate that was ready in the report but
// failed re-verification immediately before deletion.
type RejectedDelete struct {
	SrcPath string
	Status  CandidateStatus
	Reason  string
}

// DeleteResult summarizes how many candidates were deleted, skipped,
// rejected, or failed, and how much space was freed.
type DeleteResult struct {
	Deleted       int
	Skipped       int // candidates in the report that were already not ready
	Rejected      int // ready in the report, but failed re-verification
	JournalErrors int // files removed but not recorded in the journal
	Errors        int
	BytesFreed    int64
	FailedPaths   []FailedDelete
	RejectedPaths []RejectedDelete
}

// Delete removes every ready candidate in report from disk and journals
// each removal. One failed deletion does not stop the rest: it is counted
// in Errors and recorded in FailedPaths. Candidates that were not ready
// are counted in Skipped and never touched.
//
// Every candidate is re-verified from disk immediately before unlink, even
// if BuildReport already marked it ready: an interactive confirmation can
// take arbitrarily long, and a file edited in the meantime must not be
// deleted.
func (b *Builder) Delete(ctx context.Context, report Report) (DeleteResult, error) {
	var res DeleteResult
	// Fresh cache: hashes computed for the report are not trusted here, so
	// every candidate is compared against the current on-disk state.
	cache := newCanonicalHashCache()
	for _, c := range report.Candidates {
		if err := ctx.Err(); err != nil {
			return res, fmt.Errorf("delete cancelled: %w", err)
		}
		if !c.Ready() {
			res.Skipped++
			continue
		}

		if err := b.verify(ctx, &c, cache); err != nil {
			return res, fmt.Errorf("verify %s: %w", c.SrcPath, err)
		}
		if !c.Ready() {
			res.Rejected++
			res.RejectedPaths = append(res.RejectedPaths, RejectedDelete{
				SrcPath: c.SrcPath,
				Status:  c.Status,
				Reason:  c.Reason,
			})
			slog.Warn("Cleanup candidate failed re-verification",
				slog.String("src", c.SrcPath),
				slog.String("status", string(c.Status)),
				slog.String("reason", c.Reason),
			)
			continue
		}

		if err := os.Remove(c.SrcPath); err != nil {
			res.Errors++
			res.FailedPaths = append(res.FailedPaths, FailedDelete{
				SrcPath: c.SrcPath,
				Err:     err,
			})
			slog.Warn("Cleanup delete failed",
				slog.String("src", c.SrcPath),
				slog.Any("error", err),
			)
			continue
		}

		if err := b.db.InsertJournal(ctx, storage.JournalEntry{
			OpType:  storage.JournalOpCleanupDelete,
			SrcPath: c.SrcPath,
			DstPath: c.CanonicalPath,
			Hash:    c.ExpectedHash,
			PlanID:  0, // cleanup spans plans; no single plan ID
		}); err != nil {
			// The file is already gone, so this cannot be rolled back; report
			// it explicitly rather than pretending the deletion was journaled.
			res.JournalErrors++
			slog.Warn("Journal insert failed after cleanup delete",
				slog.String("src", c.SrcPath),
				slog.Any("error", err),
			)
		}
		res.Deleted++
		res.BytesFreed += c.Size
	}
	return res, nil
}

// Format returns a human-readable pre-deletion report: how many
// candidates were found, how many are ready to delete (with total bytes),
// how many were skipped and why, and one line per candidate.
func (r Report) Format() string {
	var b strings.Builder
	ready := r.ReadyCount()
	skipped := len(r.Candidates) - ready

	fmt.Fprintf(&b, "Cleanup candidates: %d\n", len(r.Candidates))
	fmt.Fprintf(&b, "  ready to delete: %d (%s)\n", ready, formatBytes(r.BytesReady))
	fmt.Fprintf(&b, "  skipped:         %d\n", skipped)
	if skipped > 0 {
		byReason := make(map[CandidateStatus]int)
		for _, c := range r.Candidates {
			if !c.Ready() {
				byReason[c.Status]++
			}
		}
		for _, status := range []CandidateStatus{
			StatusCanonicalBad,
			StatusCandidateChanged,
			StatusCandidateGone,
			StatusCandidateUnreadable,
		} {
			if n := byReason[status]; n > 0 {
				fmt.Fprintf(&b, "    %s: %d\n", status, n)
			}
		}
	}

	if len(r.Candidates) == 0 {
		return b.String()
	}
	b.WriteString("\nDetails:\n")
	for _, c := range r.Candidates {
		if c.Ready() {
			fmt.Fprintf(&b, "  [ready]   %s  (dup of %s)\n", c.SrcPath, c.CanonicalPath)
		} else {
			fmt.Fprintf(&b, "  [skipped] %s  (%s)\n", c.SrcPath, c.Reason)
		}
	}
	return b.String()
}

// Format returns a human-readable post-deletion report.
func (r DeleteResult) Format() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Cleanup delete complete.\n")
	fmt.Fprintf(&b, "  deleted: %d (%s freed)\n", r.Deleted, formatBytes(r.BytesFreed))
	fmt.Fprintf(&b, "  skipped: %d\n", r.Skipped)
	if r.Rejected > 0 {
		fmt.Fprintf(&b, "  rejected: %d (changed since the report)\n", r.Rejected)
		for _, c := range r.RejectedPaths {
			fmt.Fprintf(&b, "    rejected %s (%s: %s)\n", c.SrcPath, c.Status, c.Reason)
		}
	}
	if r.JournalErrors > 0 {
		fmt.Fprintf(&b, "  journal errors: %d (files deleted but not journaled)\n", r.JournalErrors)
	}
	fmt.Fprintf(&b, "  errors:  %d\n", r.Errors)
	for _, f := range r.FailedPaths {
		fmt.Fprintf(&b, "    error deleting %s: %v\n", f.SrcPath, f.Err)
	}
	return b.String()
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
