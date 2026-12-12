package media

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"time"
)

// Seconds between the QuickTime epoch (1904-01-01 UTC) and the Unix epoch.
const macEpochToUnixOffset = 2082844800

// ISO-BMFF box headers contain a 4-byte size and a 4-byte type.
const isoBoxHeaderSize = 8

// extractMVHDDate reads mvhd creation_time from an ISO-BMFF file. ok is
// false with a nil error when the file is not ISO-BMFF or has no top-level
// "moov"/"mvhd" box, mirroring "no date tags found".
func extractMVHDDate(path string) (time.Time, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("open %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return time.Time{}, false, fmt.Errorf("stat %q: %w", path, err)
	}

	moovStart, moovEnd, ok, err := findBox(f, 0, info.Size(), "moov")
	if err != nil || !ok {
		return time.Time{}, false, err
	}

	mvhdStart, mvhdEnd, ok, err := findBox(f, moovStart, moovEnd, "mvhd")
	if err != nil || !ok {
		return time.Time{}, false, err
	}

	return parseMVHDCreationTime(f, mvhdStart, mvhdEnd)
}

// Malformed or truncated input returns ok=false without error.
// Scans only direct child boxes within [rangeStart, rangeEnd).
func findBox(
	r io.ReadSeeker, rangeStart, rangeEnd int64, want string,
) (contentStart, contentEnd int64, ok bool, err error) {
	pos := rangeStart
	for pos < rangeEnd {
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return 0, 0, false, fmt.Errorf("seek to box header at %d: %w", pos, err)
		}

		header := make([]byte, isoBoxHeaderSize)
		if _, err := io.ReadFull(r, header); err != nil {
			return 0, 0, false, nil
		}

		size := int64(binary.BigEndian.Uint32(header[:4]))
		boxType := string(header[4:8])
		headerSize := int64(isoBoxHeaderSize)

		switch size {
		case 0:
			// A zero size extends the box to the end of its enclosing range.
			size = rangeEnd - pos
		case 1:
			// A size of one indicates a following 64-bit extended size.
			ext := make([]byte, 8)
			if _, err := io.ReadFull(r, ext); err != nil {
				return 0, 0, false, nil
			}
			extSize := binary.BigEndian.Uint64(ext)
			if extSize > math.MaxInt64 {
				// A size above MaxInt64 cannot describe a real box.
				return 0, 0, false, nil
			}
			size = int64(extSize)
			headerSize = isoBoxHeaderSize + 8
		}

		if size < headerSize || pos+size > rangeEnd {
			return 0, 0, false, nil
		}

		if boxType == want {
			return pos + headerSize, pos + size, true, nil
		}
		pos += size
	}
	return 0, 0, false, nil
}

// Version 0 stores creation_time as 32-bit seconds; version 1 as 64-bit.
func parseMVHDCreationTime(r io.ReadSeeker, start, end int64) (time.Time, bool, error) {
	if _, err := r.Seek(start, io.SeekStart); err != nil {
		return time.Time{}, false, fmt.Errorf("seek to mvhd content: %w", err)
	}

	versionAndFlags := make([]byte, 4)
	if _, err := io.ReadFull(r, versionAndFlags); err != nil {
		return time.Time{}, false, nil
	}
	version := versionAndFlags[0]

	var creationTime uint64
	switch version {
	case 1:
		buf := make([]byte, 8)
		if end-start < 4+8 {
			return time.Time{}, false, nil
		}
		if _, err := io.ReadFull(r, buf); err != nil {
			return time.Time{}, false, nil
		}
		creationTime = binary.BigEndian.Uint64(buf)
	default:
		// Unknown version bytes use the 32-bit creation_time layout (version 0).
		buf := make([]byte, 4)
		if end-start < 4+4 {
			return time.Time{}, false, nil
		}
		if _, err := io.ReadFull(r, buf); err != nil {
			return time.Time{}, false, nil
		}
		creationTime = uint64(binary.BigEndian.Uint32(buf))
	}

	if creationTime > math.MaxInt64 {
		return time.Time{}, false, nil
	}
	unixSeconds := int64(creationTime) - macEpochToUnixOffset
	return time.Unix(unixSeconds, 0).UTC(), true, nil
}
