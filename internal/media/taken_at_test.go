package media

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDetermineTakenAt(t *testing.T) {
	fixedNow := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)
	withFixedNow(t, fixedNow)

	exifDate := time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC)
	zeroUnixEpoch := time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)
	mtime := time.Date(2022, 3, 3, 8, 0, 0, 0, time.UTC)

	tests := append(
		takenAtProviderCases(fixedNow, exifDate, zeroUnixEpoch, mtime),
		takenAtFallbackCases(mtime)...,
	)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DetermineTakenAt(tt.kind, tt.filename, tt.providerMeta, tt.providerOK, tt.mtime)
			assert.True(t, got.Time.Equal(tt.want.Time))
			assert.Equal(t, tt.want.Source, got.Source)
			assert.Equal(t, tt.want.Reliable, got.Reliable)
		})
	}
}

type takenAtCase struct {
	name         string
	kind         Kind
	filename     string
	providerMeta Metadata
	providerOK   bool
	mtime        time.Time
	want         TakenAt
}

func takenAtProviderCases(fixedNow, exifDate, zeroUnixEpoch, mtime time.Time) []takenAtCase {
	return []takenAtCase{
		{
			name:         "plausible EXIF date wins for a photo",
			kind:         KindPhoto,
			filename:     "IMG_1234.jpg",
			providerMeta: Metadata{TakenAt: exifDate},
			providerOK:   true,
			mtime:        mtime,
			want:         TakenAt{Time: exifDate, Source: SourceEXIF, Reliable: true},
		},
		{
			name:         "plausible EXIF date wins for a RAW file",
			kind:         KindRAW,
			filename:     "IMG_1234.CR2",
			providerMeta: Metadata{TakenAt: exifDate},
			providerOK:   true,
			mtime:        mtime,
			want:         TakenAt{Time: exifDate, Source: SourceEXIF, Reliable: true},
		},
		{
			name:         "implausible EXIF date (zero unix epoch) is kept but marked unreliable",
			kind:         KindPhoto,
			filename:     "IMG_1234.jpg",
			providerMeta: Metadata{TakenAt: zeroUnixEpoch},
			providerOK:   true,
			mtime:        mtime,
			want:         TakenAt{Time: zeroUnixEpoch, Source: SourceEXIF, Reliable: false},
		},
		{
			name:         "plausible video container date wins for a video",
			kind:         KindVideo,
			filename:     "VID_1234.mp4",
			providerMeta: Metadata{TakenAt: exifDate},
			providerOK:   true,
			mtime:        mtime,
			want:         TakenAt{Time: exifDate, Source: SourceVideo, Reliable: true},
		},
		{
			name:         "implausible (future) video date is kept but marked unreliable",
			kind:         KindVideo,
			filename:     "VID_1234.mp4",
			providerMeta: Metadata{TakenAt: fixedNow.AddDate(0, 0, 5)},
			providerOK:   true,
			mtime:        mtime,
			want:         TakenAt{Time: fixedNow.AddDate(0, 0, 5), Source: SourceVideo, Reliable: false},
		},
	}
}

func takenAtFallbackCases(mtime time.Time) []takenAtCase {
	return []takenAtCase{
		{
			name:         "no provider metadata, plausible filename date is used",
			kind:         KindPhoto,
			filename:     "IMG_20190412_143059.jpg",
			providerMeta: Metadata{},
			providerOK:   false,
			mtime:        mtime,
			want: TakenAt{
				Time:     time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
				Source:   SourceFilename,
				Reliable: true,
			},
		},
		{
			name:         "no provider metadata, whatsapp date-only filename convention",
			kind:         KindPhoto,
			filename:     "IMG-20190412-WA0001.jpg",
			providerMeta: Metadata{},
			providerOK:   false,
			mtime:        mtime,
			want: TakenAt{
				Time:     time.Date(2019, 4, 12, 0, 0, 0, 0, time.UTC),
				Source:   SourceFilename,
				Reliable: true,
			},
		},
		{
			// Unlike the EXIF/video case above, an implausible filename
			// date falls through to mtime rather than being kept.
			name:         "no provider metadata, implausible filename date falls back to mtime",
			kind:         KindPhoto,
			filename:     "1975-06-01.jpg",
			providerMeta: Metadata{},
			providerOK:   false,
			mtime:        mtime,
			want:         TakenAt{Time: mtime, Source: SourceMtime, Reliable: false},
		},
		{
			name:         "no provider metadata, unrecognized filename falls back to mtime",
			kind:         KindPhoto,
			filename:     "IMG_2019.jpg",
			providerMeta: Metadata{},
			providerOK:   false,
			mtime:        mtime,
			want:         TakenAt{Time: mtime, Source: SourceMtime, Reliable: false},
		},
		{
			name:         "sidecar with no metadata or filename date falls back to mtime",
			kind:         KindSidecar,
			filename:     "IMG_1234.xmp",
			providerMeta: Metadata{},
			providerOK:   false,
			mtime:        mtime,
			want:         TakenAt{Time: mtime, Source: SourceMtime, Reliable: false},
		},
	}
}
