package media

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClassify(t *testing.T) {
	tests := []struct {
		name     string
		filename string
		wantKind Kind
		wantOK   bool
	}{
		{"jpeg photo", "IMG_1234.jpg", KindPhoto, true},
		{"jpeg photo alt spelling", "IMG_1234.jpeg", KindPhoto, true},
		{"heic photo", "IMG_1234.heic", KindPhoto, true},
		{"png photo", "screenshot.png", KindPhoto, true},
		{"webp photo", "IMG_1234.webp", KindPhoto, true},

		{"cr2 raw", "IMG_1234.CR2", KindRAW, true},
		{"dng raw", "IMG_1234.dng", KindRAW, true},
		{"nef raw", "IMG_1234.nef", KindRAW, true},

		{"mp4 video", "clip.mp4", KindVideo, true},
		{"mov video", "clip.mov", KindVideo, true},
		{"mkv video", "clip.mkv", KindVideo, true},

		{"xmp sidecar", "IMG_1234.xmp", KindSidecar, true},
		{"aae sidecar", "IMG_1234.aae", KindSidecar, true},
		{"thm sidecar", "IMG_1234.THM", KindSidecar, true},

		{"upper case extension classified", "IMG_1234.JPG", KindPhoto, true},
		{"mixed case extension classified", "IMG_1234.HeIc", KindPhoto, true},

		{"non-media pdf rejected", "report.pdf", "", false},
		{"non-media zip rejected", "archive.zip", "", false},

		{"no extension rejected", "IMG_1234", "", false},
		{"empty name rejected", "", "", false},
		{"dotfile with no real extension rejected", ".hidden", "", false},
		{"trailing dot with no extension rejected", "IMG_1234.", "", false},

		{"full path considers only final extension", "/Volumes/DiskA/DCIM/IMG_1234.jpeg", KindPhoto, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKind, gotOK := Classify(tt.filename)
			assert.Equal(t, tt.wantKind, gotKind)
			assert.Equal(t, tt.wantOK, gotOK)
		})
	}
}
