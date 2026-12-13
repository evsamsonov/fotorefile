package media

import (
	"errors"
	"fmt"
	"os"

	exif "github.com/dsoprea/go-exif/v3"
)

// ok is false, with a nil error, when no usable capture date is found.
// A real error is returned only for failures unrelated to EXIF content,
// such as the file not being readable at all.
func extractJPEGExifDate(path string) (Metadata, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return Metadata{}, false, fmt.Errorf("open %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	rawExif, err := exif.SearchAndExtractExifWithReader(f)
	if err != nil {
		if errors.Is(err, exif.ErrNoExif) {
			return Metadata{}, false, nil
		}
		// Any other failure here means the file starts with something
		// that looked like an EXIF signature but was not one, or a
		// malformed EXIF blob: treat it the same as "no EXIF found"
		// rather than a hard error, since this is a best-effort fallback.
		return Metadata{}, false, nil
	}

	tags, _, err := exif.GetFlatExifData(rawExif, nil)
	if err != nil {
		return Metadata{}, false, nil
	}

	return metadataFromNativeExifTags(tags)
}

// Native fallback reads DateTimeOriginal only; video dates come from the
// "mvhd" box parser instead of CreateDate/MediaCreateDate tags.
func metadataFromNativeExifTags(tags []exif.ExifTag) (Metadata, bool, error) {
	var dateRaw, subSecRaw string
	for _, tag := range tags {
		switch tag.TagName {
		case "DateTimeOriginal":
			dateRaw = tag.FormattedFirst
		case "SubSecTimeOriginal":
			subSecRaw = tag.FormattedFirst
		}
	}
	if dateRaw == "" {
		return Metadata{}, false, nil
	}

	takenAt, hasOffset, ok := parseExiftoolDate(dateRaw)
	if !ok {
		return Metadata{}, false, nil
	}

	if subSecRaw != "" {
		if d, ok := parseSubSecond(subSecRaw); ok {
			return Metadata{
				TakenAt:      takenAt.Add(d),
				HasSubSecond: true,
				HasOffset:    hasOffset,
			}, true, nil
		}
	}
	return Metadata{
		TakenAt:   takenAt,
		HasOffset: hasOffset,
	}, true, nil
}
