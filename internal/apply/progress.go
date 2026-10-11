package apply

import (
	"fmt"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mattn/go-isatty"
)

type progress struct {
	out    io.Writer
	isTTY  bool
	every  time.Duration
	mu     sync.Mutex
	lastAt time.Time

	total     atomic.Int64
	done      atomic.Int64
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
		every:     500 * time.Millisecond, // min interval between TTY progress redraws
		startedAt: time.Now(),
	}
}

func (p *progress) begin(total int64) {
	p.done.Store(0)
	p.errors.Store(0)
	p.total.Store(total)
	p.startedAt = time.Now()
	p.render(true)
}

func (p *progress) tick(path string, errDelta int64) {
	p.done.Add(1)
	if errDelta != 0 {
		p.errors.Add(errDelta)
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

	done := p.done.Load()
	total := p.total.Load()
	elapsed := now.Sub(p.startedAt).Seconds()
	var speed float64
	if elapsed > 0 {
		speed = float64(done) / elapsed
	}
	cur, _ := p.current.Load().(string)
	line := fmt.Sprintf(
		"Applying: %d/%d (%.1f ops/s, ETA %s), errors %d, current %s",
		done, total, speed, formatETA(speed, done, total), p.errors.Load(), cur,
	)

	if p.isTTY {
		// Carriage return plus ANSI EL clears the previous progress line.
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
