// Package media holds the metadata-extraction building blocks shared by
// the scan pipeline: extension-based classification, EXIF/exiftool and
// native metadata providers, and filename date parsing.
package media

import (
	"path/filepath"
	"strings"
)

// Kind identifies the media category of a scanned file. Its values match
// the files.kind column of the state database.
type Kind string

const (
	KindPhoto   Kind = "photo"
	KindRAW     Kind = "raw"
	KindVideo   Kind = "video"
	KindSidecar Kind = "sidecar"
)

// PhotoExtensions (and the RAW/Video/Sidecar lists) are lower-case, without a
// leading dot. Classify snapshots them at init; later mutations do not affect it.
var (
	PhotoExtensions = []string{
		"jpg", "jpeg", "png", "heic", "heif", "avif", "tiff", "tif", "bmp", "gif", "webp",
	}
	RAWExtensions = []string{
		"dng", "cr2", "cr3", "nef", "arw", "orf", "rw2", "raf", "pef", "srw",
	}
	VideoExtensions = []string{
		"mp4", "mov", "m4v", "avi", "mkv", "mts", "m2ts", "3gp", "mpg", "mpeg", "wmv", "webm",
	}
	SidecarExtensions = []string{
		"xmp", "aae", "thm",
	}
)

var extensionKind = buildExtensionKind()

func buildExtensionKind() map[string]Kind {
	kinds := map[Kind][]string{
		KindPhoto:   PhotoExtensions,
		KindRAW:     RAWExtensions,
		KindVideo:   VideoExtensions,
		KindSidecar: SidecarExtensions,
	}

	m := make(map[string]Kind)
	for kind, extensions := range kinds {
		for _, ext := range extensions {
			m[ext] = kind
		}
	}
	return m
}

// Classify maps a file's extension to Kind. ok is false when the extension is
// unrecognized or missing.
func Classify(name string) (kind Kind, ok bool) {
	ext := extensionOf(name)
	if ext == "" {
		return "", false
	}
	kind, ok = extensionKind[ext]
	return kind, ok
}

func extensionOf(name string) string {
	ext := filepath.Ext(name)
	if ext == "" {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(ext, "."))
}
