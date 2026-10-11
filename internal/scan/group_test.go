package scan

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

func TestProposeRelatedGroups(t *testing.T) {
	base := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	for _, tt := range relatedGroupCases(base) {
		t.Run(tt.name, func(t *testing.T) {
			got := proposeRelatedGroups(tt.files)
			require.Len(t, got, tt.wantCount, "got %#v", got)
			if tt.wantCount == 0 {
				return
			}
			g := got[0]
			assert.Equal(t, tt.wantKind, g.Kind)
			assert.Equal(t, tt.wantIDs, g.FileIDs)
		})
	}
}

type relatedGroupCase struct {
	name      string
	files     []storage.FileRecord
	wantKind  string
	wantCount int
	wantIDs   []int64
}

func relatedGroupCases(base time.Time) []relatedGroupCase {
	return []relatedGroupCase{
		{
			name: "raw+jpeg same dir",
			files: []storage.FileRecord{
				fileRec(1, "vacation/IMG_1234.CR2", media.KindRAW, base, true),
				fileRec(2, "vacation/IMG_1234.JPG", media.KindPhoto, base.Add(2*time.Second), true),
			},
			wantKind:  storage.GroupKindRawJPEG,
			wantCount: 1,
			wantIDs:   []int64{1, 2},
		},
		{
			name: "livephoto heic+mov",
			files: []storage.FileRecord{
				fileRec(10, "roll/IMG_1234.HEIC", media.KindPhoto, base, true),
				fileRec(11, "roll/IMG_1234.MOV", media.KindVideo, base.Add(time.Second), true),
			},
			wantKind:  storage.GroupKindLivePhoto,
			wantCount: 1,
			wantIDs:   []int64{10, 11},
		},
		{
			name: "sidecar attaches to raw",
			files: []storage.FileRecord{
				fileRec(20, "raw/IMG_1234.CR2", media.KindRAW, base, true),
				fileRec(21, "raw/IMG_1234.xmp", media.KindSidecar, time.Time{}, false),
			},
			wantKind:  storage.GroupKindSidecar,
			wantCount: 1,
			wantIDs:   []int64{20, 21},
		},
		{
			name: "same basename different dirs not grouped",
			files: []storage.FileRecord{
				fileRec(30, "a/IMG_1234.CR2", media.KindRAW, base, true),
				fileRec(31, "b/IMG_1234.JPG", media.KindPhoto, base, true),
			},
			wantCount: 0,
		},
		{
			name: "raw+jpeg dates diverge",
			files: []storage.FileRecord{
				fileRec(40, "shot/IMG_1234.CR2", media.KindRAW, base, true),
				fileRec(41, "shot/IMG_1234.JPG", media.KindPhoto, base.Add(10*time.Second), true),
			},
			wantCount: 0,
		},
		{
			name: "livephoto dates diverge",
			files: []storage.FileRecord{
				fileRec(50, "live/IMG_1234.HEIC", media.KindPhoto, base, true),
				fileRec(51, "live/IMG_1234.MOV", media.KindVideo, base.Add(30*time.Second), true),
			},
			wantCount: 0,
		},
		{
			name: "raw+jpeg+livephoto mov all compatible dates",
			files: []storage.FileRecord{
				fileRec(90, "trip/IMG_1234.CR2", media.KindRAW, base, true),
				fileRec(91, "trip/IMG_1234.HEIC", media.KindPhoto, base.Add(time.Second), true),
				fileRec(92, "trip/IMG_1234.MOV", media.KindVideo, base.Add(2*time.Second), true),
			},
			wantKind:  storage.GroupKindRawJPEG,
			wantCount: 1,
			wantIDs:   []int64{90, 91, 92},
		},
		{
			name: "raw+jpeg keeps pair when livephoto mov date diverges",
			files: []storage.FileRecord{
				fileRec(93, "trip2/IMG_1234.CR2", media.KindRAW, base, true),
				fileRec(94, "trip2/IMG_1234.HEIC", media.KindPhoto, base.Add(time.Second), true),
				fileRec(95, "trip2/IMG_1234.MOV", media.KindVideo, base.Add(30*time.Second), true),
			},
			wantKind:  storage.GroupKindRawJPEG,
			wantCount: 1,
			wantIDs:   []int64{93, 94},
		},
		{
			name: "raw+jpeg with sidecar",
			files: []storage.FileRecord{
				fileRec(60, "p/IMG_1.CR2", media.KindRAW, base, true),
				fileRec(61, "p/IMG_1.JPG", media.KindPhoto, base, true),
				fileRec(62, "p/IMG_1.xmp", media.KindSidecar, time.Time{}, false),
			},
			wantKind:  storage.GroupKindRawJPEG,
			wantCount: 1,
			wantIDs:   []int64{60, 61, 62},
		},
		{
			name: "unreliable dates still group by basename+dir",
			files: []storage.FileRecord{
				fileRec(70, "u/IMG_9.CR2", media.KindRAW, base, false),
				fileRec(71, "u/IMG_9.JPG", media.KindPhoto, base.Add(time.Hour), false),
			},
			wantKind:  storage.GroupKindRawJPEG,
			wantCount: 1,
			wantIDs:   []int64{70, 71},
		},
		{
			name: "orphan sidecar alone is not a group",
			files: []storage.FileRecord{
				fileRec(80, "alone/IMG_1.xmp", media.KindSidecar, time.Time{}, false),
			},
			wantCount: 0,
		},
	}
}

func fileRec(id int64, rel string, kind media.Kind, taken time.Time, reliable bool) storage.FileRecord {
	return storage.FileRecord{
		ID:       id,
		RelPath:  rel,
		Kind:     string(kind),
		TakenAt:  taken,
		Reliable: reliable,
	}
}
