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
func DetermineTakenAt(kind Kind, filename string, providerMeta Metadata, providerOK bool, mtime time.Time) TakenAt {
	if providerOK {
		return TakenAt{
			Time:     providerMeta.TakenAt,
			Source:   providerSource(kind),
			Reliable: IsPlausible(providerMeta.TakenAt),
		}
	}

	if t, ok := ParseFilenameDate(filename); ok && IsPlausible(t) {
		return TakenAt{
			Time:     t,
			Source:   SourceFilename,
			Reliable: true,
		}
	}

	return TakenAt{
		Time:     mtime,
		Source:   SourceMtime,
		Reliable: false,
	}
}

func providerSource(kind Kind) Source {
	if kind == KindVideo {
		return SourceVideo
	}
	return SourceEXIF
}
