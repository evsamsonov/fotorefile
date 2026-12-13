package media

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func withLocalLocation(t *testing.T, loc *time.Location) {
	t.Helper()
	original := time.Local
	time.Local = loc
	t.Cleanup(func() { time.Local = original })
}

func TestWallClock(t *testing.T) {
	plus3 := time.FixedZone("UTC+3", 3*60*60)
	minus5 := time.FixedZone("UTC-5", -5*60*60)

	tests := []struct {
		name string
		in   time.Time
		want time.Time
	}{
		{
			name: "UTC+3 just after midnight keeps the recorded day",
			in:   time.Date(2024, 3, 1, 0, 30, 0, 0, plus3),
			want: time.Date(2024, 3, 1, 0, 30, 0, 0, time.UTC),
		},
		{
			name: "UTC+3 late evening keeps the recorded day",
			in:   time.Date(2024, 3, 1, 23, 30, 0, 0, plus3),
			want: time.Date(2024, 3, 1, 23, 30, 0, 0, time.UTC),
		},
		{
			name: "UTC-5 just after midnight keeps the recorded day",
			in:   time.Date(2024, 3, 1, 0, 30, 0, 0, minus5),
			want: time.Date(2024, 3, 1, 0, 30, 0, 0, time.UTC),
		},
		{
			name: "UTC-5 late evening keeps the recorded day",
			in:   time.Date(2024, 3, 1, 23, 30, 0, 0, minus5),
			want: time.Date(2024, 3, 1, 23, 30, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := wallClock(tt.in)
			assert.True(t, got.Equal(tt.want), "wallClock(%v) = %v, want %v", tt.in, got, tt.want)
			assert.Equal(t, time.UTC, got.Location())
		})
	}
}
