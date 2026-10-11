package media

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestParseFilenameDate(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		want     time.Time
		wantOK   bool
	}{
		{
			"android camera IMG with date and time",
			"IMG_20190412_143059.jpg",
			time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			true,
		},
		{
			"android camera VID with date and time",
			"VID_20200101_000000.mp4",
			time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
			true,
		},
		{
			"android camera lower case prefix",
			"img_20190412_143059.jpg",
			time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			true,
		},
		{
			"whatsapp date-only convention",
			"IMG-20190412-WA0001.jpg",
			time.Date(2019, 4, 12, 0, 0, 0, 0, time.UTC),
			true,
		},
		{
			"telegram desktop photo_ convention",
			"photo_2019-04-12_14-30-59.jpg",
			time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			true,
		},
		{
			"android screenshot",
			"Screenshot_20190412-143059.jpg",
			time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			true,
		},
		{
			"macos screenshot",
			"Screenshot 2024-01-15 at 14.30.45.png",
			time.Date(2024, 1, 15, 14, 30, 45, 0, time.UTC),
			true,
		},
		{
			"iso datetime with underscore and dash separators",
			"2019-04-12_14-30-59.jpg",
			time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			true,
		},
		{
			"iso datetime with space and dot separators",
			"2019-04-12 14.30.59.jpg",
			time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			true,
		},
		{
			"bare iso date, no time",
			"2019-04-12.jpg",
			time.Date(2019, 4, 12, 0, 0, 0, 0, time.UTC),
			true,
		},
		{
			"full path considers only base name",
			"/Volumes/DiskA/DCIM/IMG_20190412_143059.jpg",
			time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			true,
		},

		{"invalid month and day rejected", "IMG_20304050.jpg", time.Time{}, false},

		// Unprefixed digit runs are intentionally ambiguous and unsupported.
		{"ambiguous bare digit run rejected", "04122019.jpg", time.Time{}, false},

		{"frame counter not mistaken for a date", "IMG_2019.jpg", time.Time{}, false},

		{"no convention matches plain name", "vacation_photo.jpg", time.Time{}, false},
		{"no extension, no convention", "randomfile", time.Time{}, false},
		{"empty name", "", time.Time{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseFilenameDate(tt.filename)
			assert.Equal(t, tt.wantOK, ok)
			if tt.wantOK {
				assert.True(t, got.Equal(tt.want))
			}
		})
	}
}
