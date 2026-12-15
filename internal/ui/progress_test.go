package ui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time { return c.now }
func (c *fakeClock) Advance(d time.Duration) {
	c.now = c.now.Add(d)
}

func TestProgress_TerminalLiveLineErasedOnFinish(t *testing.T) {
	var out bytes.Buffer
	clock := &fakeClock{now: time.Unix(0, 0)}
	p := NewProgress(ProgressOptions{
		Out:      &out,
		Terminal: true,
		Total:    100,
		Clock:    clock.Now,
	})
	p.Start("Scanning")
	p.Update(50, "Scanning")
	assert.Contains(t, out.String(), "\r\x1b[2KScanning 50/100 (50%)")
	assert.NotContains(t, out.String(), "\n")
	p.Finish()
	assert.True(t, strings.HasSuffix(out.String(), "\r\x1b[2K"))
}

func TestProgress_PipeMilestonesRateLimitedWithoutANSI(t *testing.T) {
	var out bytes.Buffer
	clock := &fakeClock{now: time.Unix(0, 0)}
	p := NewProgress(ProgressOptions{
		Out:      &out,
		Terminal: false,
		Total:    100,
		Clock:    clock.Now,
	})
	p.Start("Scanning")
	p.Update(1, "Scanning")
	assert.Empty(t, out.String(), "no milestone before 10% or 10s")

	clock.Advance(5 * time.Second)
	p.Update(50, "Scanning")
	assert.Contains(t, out.String(), "Scanning: 50/100 (50%)")

	before := out.String()
	p.Update(51, "Scanning")
	assert.Equal(t, before, out.String(), "no duplicate milestone")

	clock.Advance(10 * time.Second)
	p.Update(52, "Scanning")
	assert.Greater(t, strings.Count(out.String(), "\n"), 1)
	assert.NotContains(t, out.String(), "\x1b[")
	assert.NotContains(t, out.String(), "\r")
}

func TestProgress_StillPrintedOnce(t *testing.T) {
	var out bytes.Buffer
	clock := &fakeClock{now: time.Unix(0, 0)}
	p := NewProgress(ProgressOptions{
		Out:        &out,
		Terminal:   false,
		Total:      0,
		Clock:      clock.Now,
		StillAfter: 30 * time.Second,
	})
	p.Start("Hashing")
	clock.Advance(31 * time.Second)
	p.Update(1, "Hashing")
	assert.Equal(t, 1, strings.Count(out.String(), "Still Hashing..."))

	clock.Advance(61 * time.Second)
	p.Update(2, "Hashing")
	assert.Equal(t, 1, strings.Count(out.String(), "Still Hashing..."))
}

func TestProgress_TerminalStillClearsLiveLineBeforeFinish(t *testing.T) {
	var out bytes.Buffer
	clock := &fakeClock{now: time.Unix(0, 0)}
	p := NewProgress(ProgressOptions{
		Out:        &out,
		Terminal:   true,
		Total:      100,
		Clock:      clock.Now,
		StillAfter: 30 * time.Second,
	})
	p.Start("Scanning")
	clock.Advance(31 * time.Second)
	p.Update(50, "Scanning")
	p.Finish()

	assert.Equal(t, "\r\x1b[2KScanning 50/100 (50%)\r\x1b[2KStill Scanning...\n", out.String())
	assert.NotContains(t, out.String(), "%)Still")
}
