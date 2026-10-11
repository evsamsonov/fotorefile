package scan

import (
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mattn/go-isatty"
)

// progressPhase selects which line render prints.
type progressPhase string

const (
	phaseWalk    progressPhase = "walk"
	phaseProcess progressPhase = "process"
	phaseHash    progressPhase = "hash"
)

// When the writer is a TTY it rewrites a single line; otherwise it emits
// periodic full lines without carriage returns.
type progress struct {
	out    io.Writer
	isTTY  bool
	every  time.Duration
	mu     sync.Mutex
	lastAt time.Time

	phase     progressPhase
	found     atomic.Int64
	total     atomic.Int64
	done      atomic.Int64
	skipped   atomic.Int64
	errors    atomic.Int64
	current   atomic.Value // string
	startedAt time.Time
}

func newProgress(out io.Writer) *progress {
	if out == nil {
		out = os.Stderr
	}
	tty := false
	if f, ok := out.(*os.File); ok {
		tty = isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd())
	}
	return &progress{
		out:       out,
		isTTY:     tty,
		every:     500 * time.Millisecond, // min interval between progress renders
		startedAt: time.Now(),
	}
}

func (p *progress) setPhase(phase progressPhase) {
	p.mu.Lock()
	p.phase = phase
	p.lastAt = time.Time{}
	p.mu.Unlock()
	// Walk starts at 0 found; wait for addFound (or process phase) to
	// avoid a spurious "found 0" flash on fast trees.
	if phase != phaseWalk {
		p.render(true)
	}
}

func (p *progress) beginPhase(phase progressPhase, total int64) {
	p.done.Store(0)
	p.total.Store(total)
	p.startedAt = time.Now()
	p.setPhase(phase)
}

func (p *progress) addFound(n int64) {
	p.found.Add(n)
	p.render(false)
}

func (p *progress) setTotal(n int64) {
	p.total.Store(n)
}

func (p *progress) addSkipped(n int64) {
	p.skipped.Add(n)
}

func (p *progress) fileDone(path string, errCountDelta int64) {
	p.done.Add(1)
	if errCountDelta != 0 {
		p.errors.Add(errCountDelta)
	}
	p.current.Store(path)
	p.render(false)
}

func (p *progress) finish() {
	p.render(true)
	if p.isTTY {
		_, _ = fmt.Fprintln(p.out)
	}
}

func (p *progress) render(force bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := time.Now()
	if !force && !p.lastAt.IsZero() && now.Sub(p.lastAt) < p.every {
		return
	}
	p.lastAt = now

	var line string
	switch p.phase {
	case phaseWalk:
		line = fmt.Sprintf("Scanning: found %d media files…", p.found.Load())
	case phaseProcess, phaseHash:
		done := p.done.Load()
		total := p.total.Load()
		elapsed := now.Sub(p.startedAt).Seconds()
		var speed float64
		if elapsed > 0 {
			speed = float64(done) / elapsed
		}
		eta := formatETA(speed, done, total)
		cur, _ := p.current.Load().(string)
		label := "Processing"
		if p.phase == phaseHash {
			label = "Hashing duplicates"
		}
		skipped := p.skipped.Load()
		if p.phase == phaseProcess && skipped > 0 {
			line = fmt.Sprintf(
				"%s: %d/%d (%.1f files/s, ETA %s), skipped unchanged %d, errors %d, current %s",
				label, done, total, speed, eta, skipped, p.errors.Load(), cur,
			)
		} else {
			line = fmt.Sprintf(
				"%s: %d/%d (%.1f files/s, ETA %s), errors %d, current %s",
				label, done, total, speed, eta, p.errors.Load(), cur,
			)
		}
	default:
		return
	}

	if p.isTTY {
		_, _ = fmt.Fprintf(p.out, "\r\033[K%s", line)
	} else {
		_, _ = fmt.Fprintln(p.out, line)
	}
}

func formatETA(speed float64, done, total int64) string {
	switch {
	case speed > 0 && done < total:
		remain := time.Duration(float64(total-done)/speed) * time.Second
		return remain.Round(time.Second).String()
	case done >= total && total > 0:
		return "0s"
	default:
		return "?"
	}
}
