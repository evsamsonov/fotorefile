package media

import "time"

// Source identifies which taken-at tier produced TakenAt.Time. Its values
// match the files.taken_at_source column.
type Source string

const (
	SourceEXIF     Source = "exif"
	SourceVideo    Source = "video"
	SourceFilename Source = "filename"
	SourceMtime    Source = "mtime"
)

// TakenAt is a file's capture time, which source produced it, and whether
// that time is trusted for layout.
type TakenAt struct {
	Time     time.Time
	Source   Source
	Reliable bool
}

// DetermineTakenAt picks capture time: provider metadata, then filename, then mtime.
//
// providerOK is Extract's bool: a metadata date tag was found (even if implausible).
// Implausible provider dates are kept with Reliable=false; implausible filename
// dates are discarded in favor of mtime. mtime is never Reliable.
//
// The returned Time is always a naive wall clock: the recorded components,
// with time.UTC only as a container for comparison and sorting.
func DetermineTakenAt(kind Kind, filename string, providerMeta Metadata, providerOK bool, mtime time.Time) TakenAt {
	if providerOK {
		t := normalizeProviderTime(kind, providerMeta)
		return TakenAt{
			Time:     t,
			Source:   providerSource(kind),
			Reliable: IsPlausible(t),
		}
	}

	if t, ok := ParseFilenameDate(filename); ok && IsPlausible(t) {
		return TakenAt{
			Time:     wallClock(t),
			Source:   SourceFilename,
			Reliable: true,
		}
	}

	t := wallClock(mtime.In(time.Local))
	return TakenAt{
		Time:     t,
		Source:   SourceMtime,
		Reliable: false,
	}
}

// normalizeProviderTime turns a provider date into a naive wall clock.
//
// EXIF dates keep the components the camera recorded, even when the tag also
// carries an offset. Video dates are normally instants (QuickTime mvhd stores
// UTC), so without an explicit offset their machine-local components are the
// best available wall clock; with an offset the recorded components already
// are the local wall clock.
func normalizeProviderTime(kind Kind, meta Metadata) time.Time {
	if kind == KindVideo && !meta.HasOffset {
		return wallClock(meta.TakenAt.In(time.Local))
	}
	return wallClock(meta.TakenAt)
}

func providerSource(kind Kind) Source {
	if kind == KindVideo {
		return SourceVideo
	}
	return SourceEXIF
}
