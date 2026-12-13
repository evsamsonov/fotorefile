package media

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDetermineTakenAt(t *testing.T) {
	fixedNow := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)
	withFixedNow(t, fixedNow)
	withLocalLocation(t, time.UTC)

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

func TestDetermineTakenAt_LocalWallClock(t *testing.T) {
	plus3 := time.FixedZone("UTC+3", 3*60*60)
	minus5 := time.FixedZone("UTC-5", -5*60*60)
	withFixedNow(t, time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC))

	tests := []struct {
		name         string
		kind         Kind
		filename     string
		providerMeta Metadata
		providerOK   bool
		mtime        time.Time
		local        *time.Location
		wantTime     time.Time
		wantSource   Source
		wantReliable bool
	}{
		{
			name:     "mtime uses UTC+3 wall clock across midnight",
			kind:     KindPhoto,
			filename: "random.jpg",
			// 2024-02-29 22:30 UTC is 2024-03-01 01:30 in UTC+3.
			mtime:        time.Date(2024, 2, 29, 22, 30, 0, 0, time.UTC),
			local:        plus3,
			wantTime:     time.Date(2024, 3, 1, 1, 30, 0, 0, time.UTC),
			wantSource:   SourceMtime,
			wantReliable: false,
		},
		{
			name:     "mtime uses UTC-5 wall clock across midnight",
			kind:     KindPhoto,
			filename: "random.jpg",
			// 2024-03-01 04:30 UTC is 2024-02-29 23:30 in UTC-5.
			mtime:        time.Date(2024, 3, 1, 4, 30, 0, 0, time.UTC),
			local:        minus5,
			wantTime:     time.Date(2024, 2, 29, 23, 30, 0, 0, time.UTC),
			wantSource:   SourceMtime,
			wantReliable: false,
		},
		{
			name:         "video without offset uses machine local wall clock",
			kind:         KindVideo,
			filename:     "clip.mp4",
			providerMeta: Metadata{TakenAt: time.Date(2024, 2, 29, 22, 30, 0, 0, time.UTC)},
			providerOK:   true,
			local:        plus3,
			wantTime:     time.Date(2024, 3, 1, 1, 30, 0, 0, time.UTC),
			wantSource:   SourceVideo,
			wantReliable: true,
		},
		{
			name:     "video with offset keeps recorded components",
			kind:     KindVideo,
			filename: "clip.mp4",
			providerMeta: Metadata{
				TakenAt:   time.Date(2019, 4, 12, 22, 30, 0, 0, plus3),
				HasOffset: true,
			},
			providerOK:   true,
			local:        minus5,
			wantTime:     time.Date(2019, 4, 12, 22, 30, 0, 0, time.UTC),
			wantSource:   SourceVideo,
			wantReliable: true,
		},
		{
			name:     "EXIF with offset keeps recorded components",
			kind:     KindPhoto,
			filename: "a.jpg",
			providerMeta: Metadata{
				TakenAt:   time.Date(2019, 4, 12, 14, 30, 59, 0, plus3),
				HasOffset: true,
			},
			providerOK:   true,
			local:        minus5,
			wantTime:     time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			wantSource:   SourceEXIF,
			wantReliable: true,
		},
		{
			name:         "filename date keeps recorded components",
			kind:         KindPhoto,
			filename:     "IMG_20190412_143059.jpg",
			mtime:        time.Date(2024, 2, 29, 22, 30, 0, 0, time.UTC),
			local:        plus3,
			wantTime:     time.Date(2019, 4, 12, 14, 30, 59, 0, time.UTC),
			wantSource:   SourceFilename,
			wantReliable: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withLocalLocation(t, tt.local)
			got := DetermineTakenAt(tt.kind, tt.filename, tt.providerMeta, tt.providerOK, tt.mtime)
			assert.Equal(t, tt.wantTime.Format("2006-01-02 15:04:05"), got.Time.Format("2006-01-02 15:04:05"))
			assert.Equal(t, time.UTC, got.Time.Location())
			assert.Equal(t, tt.wantSource, got.Source)
			assert.Equal(t, tt.wantReliable, got.Reliable)
		})
	}
}
