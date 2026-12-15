package ui

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// ProgressOptions configures a Progress renderer. Zero values select the
// documented defaults.
type ProgressOptions struct {
	Out               io.Writer
	Terminal          bool
	Total             int64
	Clock             func() time.Time
	MilestoneInterval time.Duration
	MilestonePercent  int64
	StillAfter        time.Duration
}

// Progress renders progress on stderr: a live line on a terminal, rare
// milestone lines in a pipe, and one "Still ..." notice for long operations.
type Progress struct {
	out               io.Writer
	terminal          bool
	total             int64
	clock             func() time.Time
	milestoneInterval time.Duration
	milestonePercent  int64
	stillAfter        time.Duration

	started       time.Time
	lastMilestone time.Time
	lastPercent   int64
	stillPrinted  bool
	label         string
	liveVisible   bool
}

// NewProgress builds a Progress with defaults for unset options.
func NewProgress(opts ProgressOptions) *Progress {
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	interval := opts.MilestoneInterval
	if interval <= 0 {
		interval = 10 * time.Second
	}
	percent := opts.MilestonePercent
	if percent <= 0 {
		percent = 10
	}
	stillAfter := opts.StillAfter
	if stillAfter <= 0 {
		stillAfter = 30 * time.Second
	}
	return &Progress{
		out:               opts.Out,
		terminal:          opts.Terminal,
		total:             opts.Total,
		clock:             clock,
		milestoneInterval: interval,
		milestonePercent:  percent,
		stillAfter:        stillAfter,
	}
}

// Start records the operation start and initial label.
func (p *Progress) Start(label string) {
	p.started = p.clock()
	p.lastMilestone = p.started
	p.label = label
	p.lastPercent = 0
	p.stillPrinted = false
}

// Update reports progress to done units and optionally updates the label.
func (p *Progress) Update(done int64, label string) {
	if label != "" {
		p.label = label
	}
	now := p.clock()
	if p.terminal {
		line := p.line(done, " ")
		if _, err := fmt.Fprintf(p.out, "\r\x1b[2K%s", line); err != nil {
			return
		}
		p.liveVisible = true
		p.maybeStill(now)
		return
	}

	percent := p.percent(done)
	milestone := now.Sub(p.lastMilestone) >= p.milestoneInterval
	if p.total > 0 && percent-p.lastPercent >= p.milestonePercent {
		milestone = true
	}
	if milestone {
		line := p.line(done, ": ")
		if _, err := fmt.Fprintf(p.out, "%s\n", line); err != nil {
			return
		}
		p.lastMilestone = now
		p.lastPercent = percent
	}
	p.maybeStill(now)
}

// Finish erases a live terminal progress line before the result is printed.
func (p *Progress) Finish() {
	if p.terminal && p.liveVisible {
		_, _ = fmt.Fprint(p.out, "\r\x1b[2K")
		p.liveVisible = false
	}
}

func (p *Progress) percent(done int64) int64 {
	if p.total <= 0 {
		return 0
	}
	pct := done * 100 / p.total
	if pct > 100 {
		return 100
	}
	return pct
}

func (p *Progress) line(done int64, separator string) string {
	var b strings.Builder
	b.WriteString(p.label)
	if p.total > 0 {
		fmt.Fprintf(&b, "%s%d/%d (%d%%)", separator, done, p.total, p.percent(done))
	} else {
		fmt.Fprintf(&b, "%s%d", separator, done)
	}
	return b.String()
}

func (p *Progress) maybeStill(now time.Time) {
	if p.stillPrinted || p.started.IsZero() {
		return
	}
	if now.Sub(p.started) < p.stillAfter {
		return
	}
	p.stillPrinted = true
	if p.terminal && p.liveVisible {
		if _, err := fmt.Fprint(p.out, "\r\x1b[2K"); err != nil {
			return
		}
		p.liveVisible = false
	}
	if _, err := fmt.Fprintf(p.out, "Still %s...\n", p.label); err != nil {
		return
	}
}
