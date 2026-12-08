package media

import (
	"context"
	"errors"
	"time"
)

// Metadata is capture-date info from a Provider. Filename patterns and mtime
// are resolved later by DetermineTakenAt, not here.
type Metadata struct {
	TakenAt time.Time
	// HasSubSecond reports whether TakenAt's sub-second component was
	// actually present in the source metadata (e.g. EXIF
	// SubSecTimeOriginal), as opposed to being always-zero because the
	// underlying tag has no sub-second resolution (e.g. classic
	// QuickTime "mvhd" dates).
	HasSubSecond bool
	// HasOffset reports whether the source value carried an explicit UTC
	// offset. Video dates without one are instants and use the machine-local
	// wall clock; a recorded offset already identifies the intended local
	// components.
	HasOffset bool
}

// Provider extracts capture-date Metadata for a single media file.
//
// Extract's bool is whether a date tag was found: false with a nil error
// means none of the known tags. Implementations must be safe for concurrent use.
type Provider interface {
	Extract(ctx context.Context, path string) (Metadata, bool, error)
	Close() error
}

// ErrExiftoolNotFound is returned (wrapped) by NewExiftoolProvider when
// exiftool is not available in PATH. Callers should match it with
// errors.Is and fall back to a native metadata provider.
var ErrExiftoolNotFound = errors.New("exiftool: binary not found in PATH")
