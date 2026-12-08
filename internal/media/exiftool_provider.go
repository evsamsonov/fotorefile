package media

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	exiftool "github.com/barasher/go-exiftool"
)

const exiftoolBinary = "exiftool"

type dateTag struct {
	date   string
	subSec string
}

// dateTagPriority lists the exiftool tags tried, in order, to determine
// a file's capture date: EXIF DateTimeOriginal first (photos, and HEIC
// which stores EXIF the same way), then EXIF/QuickTime CreateDate (some
// photos, most videos with an EXIF-shaped date box), then the video
// container's media/track creation date. Only the EXIF-based tags carry
// a sub-second tag: classic QuickTime "mvhd" dates (MediaCreateDate,
// TrackCreateDate) have whole-second resolution only, so they have none.
var dateTagPriority = []dateTag{
	{
		date:   "DateTimeOriginal",
		subSec: "SubSecTimeOriginal",
	},
	{
		date:   "CreateDate",
		subSec: "SubSecCreateDate",
	},
	{date: "MediaCreateDate"},
	{date: "TrackCreateDate"},
}

// exiftoolDateLayouts are the datetime formats exiftool emits by default
// (i.e. without a "-d" override) for the tags in dateTagPriority:
// "YYYY:MM:DD HH:MM:SS", optionally with a trailing UTC offset when the
// source metadata records one. hasOffset marks which layout proves the
// value carried such an offset.
var exiftoolDateLayouts = []struct {
	layout    string
	hasOffset bool
}{
	{layout: "2006:01:02 15:04:05Z07:00", hasOffset: true},
	{layout: "2006:01:02 15:04:05"},
}

// exiftoolProvider is a Provider backed by a fixed-size pool of exiftool
// processes running in "-stay_open" mode (via barasher/go-exiftool), so
// extracting metadata from many files pays the cost of starting exiftool
// once per pool worker rather than once per file.
type exiftoolProvider struct {
	pool chan *exiftool.Exiftool
	size int
}

// DefaultExiftoolPoolSize is runtime.NumCPU(), never less than 1.
func DefaultExiftoolPoolSize() int {
	if n := runtime.NumCPU(); n > 0 {
		return n
	}
	return 1
}

// NewExiftoolProvider starts a stay_open exiftool process pool of poolSize workers.
func NewExiftoolProvider(poolSize int) (Provider, error) {
	if _, err := exec.LookPath(exiftoolBinary); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrExiftoolNotFound, err)
	}
	if poolSize < 1 {
		poolSize = 1
	}

	pool := make(chan *exiftool.Exiftool, poolSize)
	for started := 0; started < poolSize; started++ {
		et, err := exiftool.NewExiftool()
		if err != nil {
			closeStarted(pool)
			return nil, fmt.Errorf("start exiftool process %d/%d: %w", started+1, poolSize, err)
		}
		pool <- et
	}

	slog.Debug("Started exiftool process pool", slog.Int("size", poolSize))
	return &exiftoolProvider{
		pool: pool,
		size: poolSize,
	}, nil
}

// closeStarted drains and closes every exiftool process already placed
// on pool, used to roll back a partially started pool when
// NewExiftoolProvider fails to start one of its workers.
func closeStarted(pool chan *exiftool.Exiftool) {
	close(pool)
	for et := range pool {
		if err := et.Close(); err != nil {
			slog.Error("Failed to close exiftool process during startup rollback", slog.Any("error", err))
		}
	}
}

type extractResult struct {
	meta Metadata
	ok   bool
	err  error
}

// Extract honors ctx both while waiting for a free pool worker and while
// exiftool is answering: go-exiftool offers no way to abort an in-flight
// ExtractMetadata (its Close takes the same lock), so the call is left
// running in a goroutine that hands the worker back once exiftool
// replies. A canceled Extract therefore returns immediately without
// shrinking the pool.
func (p *exiftoolProvider) Extract(ctx context.Context, path string) (Metadata, bool, error) {
	var et *exiftool.Exiftool
	select {
	case et = <-p.pool:
	case <-ctx.Done():
		return Metadata{}, false, fmt.Errorf("extract metadata: %w", ctx.Err())
	}

	done := make(chan extractResult, 1)
	go func() {
		meta, ok, err := extractWith(et, path)
		// Not a defer in Extract: the worker is only reusable once
		// exiftool answered, which may be after a canceled Extract
		// already returned.
		p.pool <- et
		done <- extractResult{
			meta: meta,
			ok:   ok,
			err:  err,
		}
	}()

	select {
	case r := <-done:
		return r.meta, r.ok, r.err
	case <-ctx.Done():
		return Metadata{}, false, fmt.Errorf("extract metadata: %w", ctx.Err())
	}
}

func extractWith(et *exiftool.Exiftool, path string) (Metadata, bool, error) {
	results := et.ExtractMetadata(path)
	if len(results) != 1 {
		return Metadata{}, false, fmt.Errorf("exiftool: unexpected result count %d for %q", len(results), path)
	}

	fm := results[0]
	if fm.Err != nil {
		return Metadata{}, false, fmt.Errorf("exiftool: extract metadata from %q: %w", path, fm.Err)
	}

	return metadataFromFields(fm)
}

// Close stops every exiftool process in the pool, joining and returning
// any errors encountered. Callers must not call Extract concurrently
// with, or after, Close: Close reclaims each worker from the pool
// channel, so it blocks until every started extraction replied -
// including one whose Extract was canceled - and forever if exiftool
// itself never answers.
func (p *exiftoolProvider) Close() error {
	var errs []error
	for i := 0; i < p.size; i++ {
		et := <-p.pool
		if err := et.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	close(p.pool)
	return errors.Join(errs...)
}

func metadataFromFields(fm exiftool.FileMetadata) (Metadata, bool, error) {
	for _, tag := range dateTagPriority {
		raw, err := fm.GetString(tag.date)
		if err != nil || raw == "" {
			continue
		}

		takenAt, hasOffset, ok := parseExiftoolDate(raw)
		if !ok {
			continue
		}

		return applySubSecond(fm, tag, takenAt, hasOffset), true, nil
	}
	return Metadata{}, false, nil
}

func applySubSecond(fm exiftool.FileMetadata, tag dateTag, takenAt time.Time, hasOffset bool) Metadata {
	if tag.subSec == "" {
		return Metadata{
			TakenAt:   takenAt,
			HasOffset: hasOffset,
		}
	}

	raw, err := fm.GetString(tag.subSec)
	if err != nil || raw == "" {
		return Metadata{
			TakenAt:   takenAt,
			HasOffset: hasOffset,
		}
	}

	d, ok := parseSubSecond(raw)
	if !ok {
		return Metadata{
			TakenAt:   takenAt,
			HasOffset: hasOffset,
		}
	}

	return Metadata{
		TakenAt:      takenAt.Add(d),
		HasSubSecond: true,
		HasOffset:    hasOffset,
	}
}

// parseExiftoolDate parses one raw tag value and reports whether it carried
// an explicit UTC offset.
func parseExiftoolDate(raw string) (t time.Time, hasOffset bool, ok bool) {
	for _, l := range exiftoolDateLayouts {
		if parsed, err := time.Parse(l.layout, raw); err == nil {
			return parsed, l.hasOffset, true
		}
	}
	return time.Time{}, false, false
}

// parseSubSecond turns an EXIF SubSecTime-style value (decimal digits
// representing the fractional part of a second, e.g. "50" meaning
// 0.50s) into a time.Duration.
func parseSubSecond(raw string) (time.Duration, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return 0, false
		}
	}

	frac, err := strconv.ParseFloat("0."+raw, 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(frac * float64(time.Second)), true
}
