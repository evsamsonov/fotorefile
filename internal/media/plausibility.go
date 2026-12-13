package media

import "time"

// MinPlausibleTakenAt is the earliest plausible capture time (1980-01-01 UTC),
// chiefly to reject the zero Unix timestamp (1970-01-01) from broken metadata.
// A var so tests can override; production code should not reassign it.
var MinPlausibleTakenAt = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// MaxPlausibleFuture bounds how far into the future a capture date may
// be and still be considered plausible: now + 1 day, chosen to tolerate
// clock skew and timezone rounding without accepting obviously-wrong
// far-future dates.
const MaxPlausibleFuture = 24 * time.Hour

// nowFunc is time.Now; tests replace it to pin the MaxPlausibleFuture bound.
var nowFunc = time.Now

// IsPlausible reports whether t is in [MinPlausibleTakenAt, now+MaxPlausibleFuture].
// now is reduced to its local wall-clock components so naive capture dates and
// the comparison bound share the same UTC-container representation.
func IsPlausible(t time.Time) bool {
	if t.Before(MinPlausibleTakenAt) {
		return false
	}
	return !t.After(wallClock(nowFunc()).Add(MaxPlausibleFuture))
}
