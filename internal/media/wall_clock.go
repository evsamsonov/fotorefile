package media

import "time"

// wallClock rebuilds t's own location components as a UTC time. The result is
// a naive wall-clock value: the UTC location is only a container so that dates
// recorded in different zones compare and sort consistently, not a claim that
// the instant is UTC.
func wallClock(t time.Time) time.Time {
	year, month, day := t.Date()
	hour, minute, second := t.Clock()
	return time.Date(year, month, day, hour, minute, second, t.Nanosecond(), time.UTC)
}
