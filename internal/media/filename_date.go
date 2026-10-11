package media

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// filenameConvention is one filename-date pattern. Every pattern is
// anchored to the whole basename and has either 6 capture groups
// (year..second) or 3 (year, month, day), so buildFilenameDate can
// assemble a time.Time generically.
type filenameConvention struct {
	name    string
	pattern *regexp.Regexp
	hasTime bool
}

// filenameConventions contains supported patterns in match priority order.
//
// Deliberately absent: a bare "N consecutive digits" heuristic (e.g.
// unprefixed YYYYMMDD or DDMMYYYY). Such a string is ambiguous by
// construction - "04122019" is readable as either 2019-12-04 or
// 2019-04-12 - so only conventions with an unambiguous, fixed field
// order are supported: either a distinguishing prefix that is itself
// evidence of the field order (IMG_/VID_ for Android's YYYYMMDD, WA
// for WhatsApp, etc.), or "-"-separated ISO fields (whose order is
// fixed by the ISO 8601 convention itself, not guessed).
var filenameConventions = []filenameConvention{
	{
		name:    "android-camera",
		pattern: regexp.MustCompile(`(?i)^(?:img|vid)[_-](\d{4})(\d{2})(\d{2})[_-](\d{2})(\d{2})(\d{2})$`),
		hasTime: true,
	},
	{
		name:    "whatsapp",
		pattern: regexp.MustCompile(`(?i)^img-(\d{4})(\d{2})(\d{2})-wa\d+$`),
		hasTime: false,
	},
	{
		name:    "telegram",
		pattern: regexp.MustCompile(`(?i)^photo_(\d{4})-(\d{2})-(\d{2})_(\d{2})-(\d{2})-(\d{2})$`),
		hasTime: true,
	},
	{
		name:    "screenshot-android",
		pattern: regexp.MustCompile(`(?i)^screenshot_(\d{4})(\d{2})(\d{2})-(\d{2})(\d{2})(\d{2})$`),
		hasTime: true,
	},
	{
		// macOS screenshot: "Screenshot YYYY-MM-DD at HH.MM.SS". macOS
		// writes the time in 24-hour form regardless of locale, so no
		// AM/PM variant is needed (and none is supported, to avoid
		// mis-reading a 12-hour value as 24-hour).
		name:    "screenshot-macos",
		pattern: regexp.MustCompile(`(?i)^screenshot (\d{4})-(\d{2})-(\d{2}) at (\d{2})\.(\d{2})\.(\d{2})$`),
		hasTime: true,
	},
	{
		name:    "iso-datetime",
		pattern: regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})[_ ](\d{2})[.:-](\d{2})[.:-](\d{2})$`),
		hasTime: true,
	},
	{
		// Android camera, date only: some export/sync tools drop the
		// time component but keep the YYYYMMDD field order.
		name:    "android-date-only",
		pattern: regexp.MustCompile(`(?i)^(?:img|vid)_(\d{4})(\d{2})(\d{2})$`),
		hasTime: false,
	},
	{
		name:    "iso-date-only",
		pattern: regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`),
		hasTime: false,
	},
}

// ParseFilenameDate recognizes a capture date in filename's basename.
//
// The first matching convention wins even if its date is calendar-invalid
// (ok=false; no fallthrough). Times are UTC. Plausibility is IsPlausible's job.
func ParseFilenameDate(filename string) (time.Time, bool) {
	base := baseNameWithoutExt(filename)

	for _, c := range filenameConventions {
		m := c.pattern.FindStringSubmatch(base)
		if m == nil {
			continue
		}
		return buildFilenameDate(m, c.hasTime)
	}
	return time.Time{}, false
}

func baseNameWithoutExt(filename string) string {
	base := filepath.Base(filename)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	return base
}

func buildFilenameDate(m []string, hasTime bool) (time.Time, bool) {
	fields := make([]int, len(m)-1)
	for i, s := range m[1:] {
		n, err := strconv.Atoi(s)
		if err != nil {
			return time.Time{}, false
		}
		fields[i] = n
	}

	hour, minute, second := 0, 0, 0
	if hasTime {
		hour, minute, second = fields[3], fields[4], fields[5]
	}
	return assembleDate(fields[0], fields[1], fields[2], hour, minute, second)
}

// assembleDate builds a UTC time.Time from calendar fields and reports
// whether they are calendar-correct, by round-tripping through
// time.Date: Go's time.Date silently normalizes out-of-range fields
// (e.g. month 40, or day 50 in a 30-day month) into a different, valid
// date instead of erroring, so a mismatch between the requested and
// resulting year/month/day/hour/minute/second means the input was
// invalid.
func assembleDate(year, month, day, hour, minute, second int) (time.Time, bool) {
	t := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
	if t.Year() != year || int(t.Month()) != month || t.Day() != day ||
		t.Hour() != hour || t.Minute() != minute || t.Second() != second {
		return time.Time{}, false
	}
	return t, true
}
