//go:build e2e

package e2e_test

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	exif "github.com/dsoprea/go-exif/v3"
	exifcommon "github.com/dsoprea/go-exif/v3/common"
)

// Minimal valid 1x1 JPEG (same shape as internal/cli applyMinimalJPEG).
var minimalJPEG = []byte{
	0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46, 0x49, 0x46, 0x00, 0x01,
	0x01, 0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x00, 0xff, 0xdb, 0x00, 0x43,
	0x00, 0x08, 0x06, 0x06, 0x07, 0x06, 0x05, 0x08, 0x07, 0x07, 0x07, 0x09,
	0x09, 0x08, 0x0a, 0x0c, 0x14, 0x0d, 0x0c, 0x0b, 0x0b, 0x0c, 0x19, 0x12,
	0x13, 0x0f, 0x14, 0x1d, 0x1a, 0x1f, 0x1e, 0x1d, 0x1a, 0x1c, 0x1c, 0x20,
	0x24, 0x2e, 0x27, 0x20, 0x22, 0x2c, 0x23, 0x1c, 0x1c, 0x28, 0x37, 0x29,
	0x2c, 0x30, 0x31, 0x34, 0x34, 0x34, 0x1f, 0x27, 0x39, 0x3d, 0x38, 0x32,
	0x3c, 0x2e, 0x33, 0x34, 0x32, 0xff, 0xc0, 0x00, 0x0b, 0x08, 0x00, 0x01,
	0x00, 0x01, 0x01, 0x01, 0x11, 0x00, 0xff, 0xc4, 0x00, 0x1f, 0x00, 0x00,
	0x01, 0x05, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08,
	0x09, 0x0a, 0x0b, 0xff, 0xc4, 0x00, 0xb5, 0x10, 0x00, 0x02, 0x01, 0x03,
	0x03, 0x02, 0x04, 0x03, 0x05, 0x05, 0x04, 0x04, 0x00, 0x00, 0x01, 0x7d,
	0x01, 0x02, 0x03, 0x00, 0x04, 0x11, 0x05, 0x12, 0x21, 0x31, 0x41, 0x06,
	0x13, 0x51, 0x61, 0x07, 0x22, 0x71, 0x14, 0x32, 0x81, 0x91, 0xa1, 0x08,
	0x23, 0x42, 0xb1, 0xc1, 0x15, 0x52, 0xd1, 0xf0, 0x24, 0x33, 0x62, 0x72,
	0x82, 0x09, 0x0a, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x25, 0x26, 0x27, 0x28,
	0x29, 0x2a, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x43, 0x44, 0x45,
	0x46, 0x47, 0x48, 0x49, 0x4a, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58, 0x59,
	0x5a, 0x63, 0x64, 0x65, 0x66, 0x67, 0x68, 0x69, 0x6a, 0x73, 0x74, 0x75,
	0x76, 0x77, 0x78, 0x79, 0x7a, 0x83, 0x84, 0x85, 0x86, 0x87, 0x88, 0x89,
	0x8a, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98, 0x99, 0x9a, 0xa2, 0xa3,
	0xa4, 0xa5, 0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6,
	0xb7, 0xb8, 0xb9, 0xba, 0xc2, 0xc3, 0xc4, 0xc5, 0xc6, 0xc7, 0xc8, 0xc9,
	0xca, 0xd2, 0xd3, 0xd4, 0xd5, 0xd6, 0xd7, 0xd8, 0xd9, 0xda, 0xe1, 0xe2,
	0xe3, 0xe4, 0xe5, 0xe6, 0xe7, 0xe8, 0xe9, 0xea, 0xf1, 0xf2, 0xf3, 0xf4,
	0xf5, 0xf6, 0xf7, 0xf8, 0xf9, 0xfa, 0xff, 0xda, 0x00, 0x08, 0x01, 0x01,
	0x00, 0x00, 0x3f, 0x00, 0x7b, 0xdf, 0xff, 0xd9,
}

func contentBytes(spec string) ([]byte, error) {
	spec = strings.TrimSpace(spec)
	switch {
	case spec == "" || strings.HasPrefix(spec, "photo:"):
		label := strings.TrimPrefix(spec, "photo:")
		if label == "" {
			label = "default"
		}
		return labeledJPEG(label), nil
	case strings.HasPrefix(spec, "exif:"):
		return jpegWithExif(strings.TrimPrefix(spec, "exif:"))
	case strings.HasPrefix(spec, "fixture:"):
		return readFixture(strings.TrimPrefix(spec, "fixture:"))
	case strings.HasPrefix(spec, "bytes:"):
		label := strings.TrimPrefix(spec, "bytes:")
		return []byte("non-media-" + label), nil
	case strings.HasPrefix(spec, "pad:"):
		body := strings.TrimPrefix(spec, "pad:")
		label := ""
		if i := strings.IndexByte(body, '#'); i >= 0 {
			label = body[i+1:]
			body = body[:i]
		}
		n, err := strconv.Atoi(body)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("pad size %q: want non-negative integer[, #label]", spec)
		}
		// JPEG-shaped header so the file is still classified by extension,
		// then zero-fill to the requested size for disk-space scenarios.
		out := make([]byte, n)
		copy(out, minimalJPEG)
		if n >= 2 {
			out[n-2] = 0xff
			out[n-1] = 0xd9
		}
		if label != "" {
			start := len(minimalJPEG)
			end := n - 2
			if start > end {
				start = 0
			}
			if start < end {
				copy(out[start:end], []byte(label))
			}
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unknown content spec %q (want photo:/exif:/fixture:/bytes:/pad:)", spec)
	}
}

func labeledJPEG(label string) []byte {
	return injectJPEGComment(minimalJPEG, label)
}

// injectJPEGComment inserts a COM segment after SOI so payloads stay
// JPEG-shaped but differ for every distinct label (not a single XOR byte).
func injectJPEGComment(jpeg []byte, label string) []byte {
	if label == "" || len(jpeg) < 2 {
		out := make([]byte, len(jpeg))
		copy(out, jpeg)
		return out
	}
	payload := []byte(label)
	comLen := uint16(2 + len(payload))
	com := make([]byte, 0, 4+len(payload))
	com = append(com, 0xff, 0xfe)
	com = binary.BigEndian.AppendUint16(com, comLen)
	com = append(com, payload...)

	out := make([]byte, 0, 2+len(com)+len(jpeg)-2)
	out = append(out, jpeg[0], jpeg[1]) // SOI
	out = append(out, com...)
	out = append(out, jpeg[2:]...)
	return out
}

// jpegWithExif builds a JPEG with DateTimeOriginal and optional SubSecTimeOriginal.
// Spec forms: "2019:04:12 14:30:59", "2019:04:12 14:30:59.123",
// or with a uniqueness label "2019:04:12 14:30:59#a" / "2019:04:12 14:30:59.100#b".
func jpegWithExif(spec string) ([]byte, error) {
	spec = strings.TrimSpace(spec)
	label := ""
	if i := strings.IndexByte(spec, '#'); i >= 0 {
		label = spec[i+1:]
		spec = spec[:i]
	}
	datePart := spec
	subSec := ""
	if i := strings.LastIndex(spec, "."); i > 0 && len(spec)-i-1 <= 3 && isDigits(spec[i+1:]) {
		datePart = spec[:i]
		subSec = spec[i+1:]
	}
	if len(datePart) != len("2006:01:02 15:04:05") {
		return nil, fmt.Errorf("exif datetime %q: want YYYY:MM:DD HH:MM:SS[.sss]", spec)
	}

	im, err := exifcommon.NewIfdMappingWithStandard()
	if err != nil {
		return nil, err
	}
	ti := exif.NewTagIndex()
	if err := exif.LoadStandardTags(ti); err != nil {
		return nil, err
	}

	rootIb := exif.NewIfdBuilder(im, ti, exifcommon.IfdStandardIfdIdentity, binary.BigEndian)
	exifIb := exif.NewIfdBuilder(im, ti, exifcommon.IfdExifStandardIfdIdentity, binary.BigEndian)
	if err := exifIb.AddStandardWithName("DateTimeOriginal", datePart); err != nil {
		return nil, fmt.Errorf("add DateTimeOriginal: %w", err)
	}
	if subSec != "" {
		if err := exifIb.AddStandardWithName("SubSecTimeOriginal", subSec); err != nil {
			return nil, fmt.Errorf("add SubSecTimeOriginal: %w", err)
		}
	}
	if err := rootIb.AddChildIb(exifIb); err != nil {
		return nil, err
	}

	ibe := exif.NewIfdByteEncoder()
	exifData, err := ibe.EncodeToExif(rootIb)
	if err != nil {
		return nil, fmt.Errorf("encode exif: %w", err)
	}

	payload := append([]byte("Exif\x00\x00"), exifData...)
	app1 := make([]byte, 0, 4+len(payload))
	app1 = append(app1, 0xff, 0xe1)
	app1 = binary.BigEndian.AppendUint16(app1, uint16(2+len(payload)))
	app1 = append(app1, payload...)

	out := make([]byte, 0, 2+len(app1)+len(minimalJPEG)-2)
	out = append(out, 0xff, 0xd8)
	out = append(out, app1...)
	out = append(out, minimalJPEG[2:]...)
	if label != "" {
		out = injectJPEGComment(out, label)
	}
	return out, nil
}

func readFixture(name string) ([]byte, error) {
	name = strings.TrimSpace(name)
	path := filepath.Join(moduleRoot(), "testdata", "media", name)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read fixture %q: %w", name, err)
	}
	return data, nil
}

func writeTreeFile(root, rel, contentSpec, mtimeSpec, modeSpec string) error {
	data, err := contentBytes(contentSpec)
	if err != nil {
		return err
	}
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if strings.TrimSpace(modeSpec) != "" {
		v, err := strconv.ParseUint(strings.TrimSpace(modeSpec), 8, 32)
		if err != nil {
			return fmt.Errorf("mode %q: %w", modeSpec, err)
		}
		mode = os.FileMode(v)
	}
	// Write readable first so chmod 000 still leaves content on disk.
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	if mtimeSpec = strings.TrimSpace(mtimeSpec); mtimeSpec != "" {
		// mtime column is UTC so plan destinations are timezone-independent.
		t, err := time.ParseInLocation("2006-01-02 15:04:05", mtimeSpec, time.UTC)
		if err != nil {
			return fmt.Errorf("mtime %q: %w", mtimeSpec, err)
		}
		if err := os.Chtimes(path, t, t); err != nil {
			return err
		}
	}
	if mode != 0o644 {
		if err := os.Chmod(path, mode); err != nil {
			return err
		}
	}
	return nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
