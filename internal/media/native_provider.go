package media

import (
	"context"
	"fmt"
)

// nativeProvider extracts capture dates with pure Go parsing (no exiftool).
// Coverage is narrower: HEIC EXIF lives in an unparsed "meta" box; legacy
// AVI and other non-ISO-BMFF video have no "mvhd" box.
type nativeProvider struct{}

// NewNativeProvider returns a Provider that parses JPEG EXIF and ISO-BMFF
// mvhd dates in-process.
func NewNativeProvider() Provider {
	return nativeProvider{}
}

func (nativeProvider) Extract(ctx context.Context, path string) (Metadata, bool, error) {
	if err := ctx.Err(); err != nil {
		return Metadata{}, false, fmt.Errorf("extract metadata: %w", err)
	}

	switch extensionOf(path) {
	case "jpg", "jpeg":
		return extractJPEGExifDate(path)
	case "heic", "heif":
		// HEIC support requires parsing its ISO-BMFF "meta"/"iloc" item
		// structure, which is out of scope for this best-effort parser.
		return Metadata{}, false, nil
	default:
		takenAt, ok, err := extractMVHDDate(path)
		if !ok || err != nil {
			return Metadata{}, false, err
		}
		return Metadata{TakenAt: takenAt}, true, nil
	}
}

func (nativeProvider) Close() error {
	return nil
}
