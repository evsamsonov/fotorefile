// Package scan implements the media-source scanning pipeline: directory
// walk, metadata extraction and partial hashing via a worker pool,
// single-goroutine batched SQLite writes, lazy full SHA-256 for duplicate
// candidates, related-file grouping, incremental skip/resume, live
// progress and a final report.
package scan

import (
	"fmt"
	"strings"
	"time"

	"github.com/evsamsonov/fotorefile/internal/media"
)

type KindStats struct {
	Count int
	Bytes int64
}

// Unreliable counts files already included in Count.
type SourceStats struct {
	Count      int
	Unreliable int
}

type Report struct {
	SourceID int64
	RootPath string

	ByKind map[media.Kind]KindStats

	NonMedia   int
	BySource   map[media.Source]SourceStats
	ReadErrors int
	// ReadErrorSamples is a short sample; the full list is only in the log.
	ReadErrorSamples []string

	SkippedUnchanged int
	MarkedMissing    int

	RelatedGroups int
	DupFiles      int
	DupGroups     int // distinct full_hash values with ≥2 non-missing files
	DupBytes      int64

	NativeFallback bool
	Duration       time.Duration
}

func (r Report) Format() string {
	var b strings.Builder

	fmt.Fprintf(&b, "Scan complete: %s\n", r.RootPath)
	fmt.Fprintf(&b, "Duration: %s\n\n", r.Duration.Round(time.Millisecond))

	fmt.Fprintf(&b, "Media files:\n")
	writeKind(&b, "  photos", r.ByKind[media.KindPhoto])
	writeKind(&b, "  RAW", r.ByKind[media.KindRAW])
	writeKind(&b, "  videos", r.ByKind[media.KindVideo])
	writeKind(&b, "  sidecars", r.ByKind[media.KindSidecar])
	fmt.Fprintf(&b, "  skipped non-media: %d\n", r.NonMedia)
	fmt.Fprintf(&b, "  skipped unchanged: %d\n", r.SkippedUnchanged)
	if r.MarkedMissing > 0 {
		fmt.Fprintf(&b, "  marked missing: %d\n", r.MarkedMissing)
	}
	fmt.Fprintln(&b)

	fmt.Fprintf(&b, "Taken-at sources:\n")
	for _, src := range []media.Source{
		media.SourceEXIF, media.SourceVideo, media.SourceFilename, media.SourceMtime,
	} {
		st := r.BySource[src]
		if st.Count == 0 {
			continue
		}
		line := fmt.Sprintf("  %s: %d", src, st.Count)
		if st.Unreliable > 0 {
			line += fmt.Sprintf(" (%d unreliable → use mtime as date by default)", st.Unreliable)
		}
		fmt.Fprintln(&b, line)
	}
	fmt.Fprintln(&b)

	fmt.Fprintf(&b, "Related file groups: %d\n", r.RelatedGroups)
	fmt.Fprintf(&b, "Potential duplicates: %d files in %d groups (%s)\n",
		r.DupFiles, r.DupGroups, formatBytes(r.DupBytes))
	fmt.Fprintf(&b, "Read errors: %d\n", r.ReadErrors)
	if r.ReadErrors > 0 {
		fmt.Fprintf(&b, "  (details were logged; sample paths: %s)\n",
			strings.Join(r.ReadErrorSamples, ", "))
	}
	if r.NativeFallback {
		fmt.Fprintf(&b, "\nNote: scanned with native metadata fallback (exiftool not found).\n")
	}
	fmt.Fprintf(&b, "\nNext: run `fotorefile plan` to build an organization plan.\n")
	return b.String()
}

func writeKind(b *strings.Builder, label string, st KindStats) {
	fmt.Fprintf(b, "%s: %d (%s)\n", label, st.Count, formatBytes(st.Bytes))
}

func formatBytes(n int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GiB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.2f MiB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
