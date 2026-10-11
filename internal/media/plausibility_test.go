package media

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func withFixedNow(t *testing.T, now time.Time) {
	t.Helper()
	original := nowFunc
	nowFunc = func() time.Time { return now }
	t.Cleanup(func() { nowFunc = original })
}

func TestIsPlausible(t *testing.T) {
	fixedNow := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)
	withFixedNow(t, fixedNow)

	tests := []struct {
		name string
		t    time.Time
		want bool
	}{
		{
			"unix epoch artifact is implausible",
			time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC),
			false,
		},
		{
			"just before the 1980 threshold is implausible",
			time.Date(1979, 12, 31, 23, 59, 59, 0, time.UTC),
			false,
		},
		{
			"exactly the 1980 threshold is plausible",
			MinPlausibleTakenAt,
			true,
		},
		{
			"yesterday relative to fixed now is plausible",
			fixedNow.AddDate(0, 0, -1),
			true,
		},
		{
			"today is plausible",
			fixedNow,
			true,
		},
		{
			"two days in the future is implausible",
			fixedNow.AddDate(0, 0, 2),
			false,
		},
		{
			"exactly now+1 day is plausible",
			fixedNow.Add(MaxPlausibleFuture),
			true,
		},
		{
			"just past now+1 day is implausible",
			fixedNow.Add(MaxPlausibleFuture).Add(time.Second),
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, IsPlausible(tt.t))
		})
	}
}
