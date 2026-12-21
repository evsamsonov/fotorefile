// Package ui centralizes CLI formatting: byte sizes, durations, pluralization,
// visible-width alignment, color gating and progress rendering.
package ui

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/mattn/go-runewidth"
)

// ANSI SGR color codes used by the CLI.
const (
	ANSIReset  = "\x1b[0m"
	ANSIRed    = "\x1b[31m"
	ANSIYellow = "\x1b[33m"
	ANSIGreen  = "\x1b[32m"
	ANSICyan   = "\x1b[36m"
)

var ansiSGR = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// FormatBytes renders a byte count using binary units.
func FormatBytes(n int64) string {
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

// FormatDuration renders a short human duration for receipts.
func FormatDuration(d time.Duration) string {
	if d < time.Millisecond {
		return "0ms"
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Round(time.Millisecond)/time.Millisecond)
	}
	return fmt.Sprintf("%.2fs", d.Seconds())
}

// Plural selects singular or plural for English output.
func Plural(n int64, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

// Count formats "N noun" with the matching English plural.
func Count(n int64, singular, plural string) string {
	return fmt.Sprintf("%d %s", n, Plural(n, singular, plural))
}

// StripANSI removes SGR escape sequences.
func StripANSI(s string) string {
	return ansiSGR.ReplaceAllString(s, "")
}

// VisibleWidth returns the terminal cell width of s, ignoring ANSI SGR codes.
func VisibleWidth(s string) int {
	return runewidth.StringWidth(StripANSI(s))
}

// PadRight pads s with spaces to at least width visible cells.
func PadRight(s string, width int) string {
	gap := width - VisibleWidth(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

// Table renders aligned columns with two spaces between them. The last
// column is not padded, so lines have no trailing whitespace.
func Table(headers []string, rows [][]string) []string {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = VisibleWidth(h)
	}
	for _, row := range rows {
		for i, cell := range row {
			if i < len(widths) && VisibleWidth(cell) > widths[i] {
				widths[i] = VisibleWidth(cell)
			}
		}
	}
	format := func(cells []string) string {
		var b strings.Builder
		for i, cell := range cells {
			if i > 0 {
				b.WriteString("  ")
			}
			if i < len(cells)-1 {
				b.WriteString(PadRight(cell, widths[i]))
			} else {
				b.WriteString(cell)
			}
		}
		return b.String()
	}
	out := make([]string, 0, len(rows)+1)
	out = append(out, format(headers))
	for _, row := range rows {
		out = append(out, format(row))
	}
	return out
}

// EscapeControl renders C0/C1 control characters as visible \xNN escapes so
// paths from the filesystem cannot inject terminal sequences or fake lines.
func EscapeControl(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			fmt.Fprintf(&b, "\\x%02x", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Colorize wraps s in an ANSI color when enabled.
func Colorize(s, code string, enabled bool) string {
	if !enabled {
		return s
	}
	return code + s + ANSIReset
}

// ColorEnabled reports whether ANSI color may be emitted: only on a terminal
// and only when NO_COLOR and --no-color are absent.
func ColorEnabled(terminal bool, noColor bool) bool {
	if !terminal || noColor {
		return false
	}
	return os.Getenv("NO_COLOR") == ""
}
