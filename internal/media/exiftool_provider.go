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

	exiftool "github.com/ncruces/go-exiftool"
)

const exiftoolBinary = "exiftool"

// extractTimeout bounds one metadata extraction. A hung exiftool process is
// killed and replaced before the next file, so one broken file cannot stall
// the whole scan. It is a var so tests can shorten it.
var extractTimeout = 30 * time.Second

// errExtractionTimeout marks a file whose exiftool process had to be killed.
var errExtractionTimeout = errors.New("exiftool: extraction timed out")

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
// source metadata records one.
var exiftoolDateLayouts = []string{
	"2006:01:02 15:04:05Z07:00",
	"2006:01:02 15:04:05",
}

// exiftoolProvider is a Provider backed by a fixed-size pool of exiftool
// processes running in "-stay_open" mode, so extracting metadata from many
// files pays the cost of starting exiftool once per pool worker rather than
// once per file.
type exiftoolProvider struct {
	pool chan *exiftoolClient
	size int
}

// exiftoolClient owns one exiftool process. A client killed after a timeout
// stays in the pool but is recreated before its next use.
type exiftoolClient struct {
	server *exiftool.Server
	dead   bool
}

type extractResult struct {
	meta Metadata
	ok   bool
	err  error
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

	pool := make(chan *exiftoolClient, poolSize)
	for started := 0; started < poolSize; started++ {
		client, err := newExiftoolClient()
		if err != nil {
			closeStarted(pool)
			return nil, fmt.Errorf("start exiftool process %d/%d: %w", started+1, poolSize, err)
		}
		pool <- client
	}

	slog.Debug("Started exiftool process pool", slog.Int("size", poolSize))
	return &exiftoolProvider{
		pool: pool,
		size: poolSize,
	}, nil
}

func newExiftoolClient() (*exiftoolClient, error) {
	server, err := exiftool.NewServer()
	if err != nil {
		return nil, fmt.Errorf("start exiftool: %w", err)
	}
	return &exiftoolClient{server: server}, nil
}

// closeStarted drains and closes every exiftool process already placed
// on pool, used to roll back a partially started pool when
// NewExiftoolProvider fails to start one of its workers.
func closeStarted(pool chan *exiftoolClient) {
	close(pool)
	for client := range pool {
		if err := client.server.Close(); err != nil {
			slog.Error("Failed to close exiftool process during startup rollback", slog.Any("error", err))
		}
	}
}

// Extract honors ctx both while waiting for a free pool worker and while
// exiftool is answering. A command that answers after ctx is canceled keeps
// its worker until it finishes, so a killed process is never reused. A command
// exceeding extractTimeout is killed and its worker is recreated on next use.
func (p *exiftoolProvider) Extract(ctx context.Context, path string) (Metadata, bool, error) {
	client, err := p.acquire(ctx)
	if err != nil {
		return Metadata{}, false, err
	}

	done := make(chan extractResult, 1)
	go func() {
		meta, ok, err := extractWith(client.server, path)
		done <- extractResult{meta: meta, ok: ok, err: err}
	}()

	timeout := time.NewTimer(extractTimeout)
	defer timeout.Stop()

	select {
	case r := <-done:
		p.pool <- client
		return r.meta, r.ok, r.err
	case <-ctx.Done():
		// Do not kill a healthy process because the caller stopped waiting:
		// return the worker once exiftool answers, as before.
		go func() {
			<-done
			p.pool <- client
		}()
		return Metadata{}, false, fmt.Errorf("extract metadata: %w", ctx.Err())
	case <-timeout.C:
		_ = client.server.Close()
		<-done
		client.dead = true
		p.pool <- client
		return Metadata{}, false, fmt.Errorf("%w after %s for %q", errExtractionTimeout, extractTimeout, path)
	}
}

func (p *exiftoolProvider) acquire(ctx context.Context) (*exiftoolClient, error) {
	select {
	case client := <-p.pool:
		if !client.dead {
			return client, nil
		}
		server, err := exiftool.NewServer()
		if err != nil {
			client.dead = true
			p.pool <- client
			return nil, fmt.Errorf("restart exiftool: %w", err)
		}
		client.server = server
		client.dead = false
		return client, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("extract metadata: %w", ctx.Err())
	}
}

func extractWith(server *exiftool.Server, path string) (Metadata, bool, error) {
	args := make([]string, 0, len(dateTagPriority)*2+2)
	args = append(args, "-s")
	for _, tag := range dateTagPriority {
		args = append(args, "-"+tag.date)
		if tag.subSec != "" {
			args = append(args, "-"+tag.subSec)
		}
	}
	args = append(args, path)

	out, err := server.Command(args...)
	if err != nil {
		return Metadata{}, false, fmt.Errorf("exiftool: extract metadata from %q: %w", path, err)
	}

	fields := make(map[string][]byte, len(dateTagPriority)*2)
	if err := exiftool.Unmarshal(out, fields); err != nil {
		return Metadata{}, false, fmt.Errorf("exiftool: parse metadata from %q: %w", path, err)
	}
	return metadataFromFields(fields)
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
		client := <-p.pool
		if err := client.server.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	close(p.pool)
	return errors.Join(errs...)
}

func metadataFromFields(fields map[string][]byte) (Metadata, bool, error) {
	for _, tag := range dateTagPriority {
		raw := strings.TrimSpace(string(fields[tag.date]))
		if raw == "" {
			continue
		}

		takenAt, hasOffset, ok := parseExiftoolDate(raw)
		if !ok {
			continue
		}

		return applySubSecond(fields, tag, takenAt, hasOffset), true, nil
	}
	return Metadata{}, false, nil
}

func applySubSecond(fields map[string][]byte, tag dateTag, takenAt time.Time, hasOffset bool) Metadata {
	meta := Metadata{
		TakenAt:   takenAt,
		HasOffset: hasOffset,
	}
	if tag.subSec == "" {
		return meta
	}

	raw := strings.TrimSpace(string(fields[tag.subSec]))
	if raw == "" {
		return meta
	}

	d, ok := parseSubSecond(raw)
	if !ok {
		return meta
	}
	meta.TakenAt = takenAt.Add(d)
	meta.HasSubSecond = true
	return meta
}

func parseExiftoolDate(raw string) (time.Time, bool, bool) {
	for _, layout := range exiftoolDateLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			// Exiftool emits a trailing "Z" for UTC and a numeric offset
			// otherwise. Naive dates contain only ':' separators.
			hasOffset := strings.HasSuffix(raw, "Z") || strings.ContainsAny(raw, "+-")
			return t, hasOffset, true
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
