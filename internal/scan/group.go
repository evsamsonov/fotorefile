package scan

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

// MaxRelatedDateDelta is the maximum |Δtaken_at| between primary members
// of a RAW+JPEG or Live Photo group when both timestamps are reliable.
// Larger gaps refuse grouping: safer to keep files separate than to glue
// unrelated shots that share a basename after a camera counter reset.
const MaxRelatedDateDelta = 5 * time.Second

func proposeRelatedGroups(files []storage.FileRecord) []storage.RelatedGroupAssignment {
	type bucket struct {
		files []storage.FileRecord
	}

	buckets := map[string]*bucket{}
	order := make([]string, 0)
	for _, f := range files {
		key := relatedBucketKey(f.RelPath)
		b, ok := buckets[key]
		if !ok {
			b = &bucket{}
			buckets[key] = b
			order = append(order, key)
		}
		b.files = append(b.files, f)
	}

	var out []storage.RelatedGroupAssignment
	for _, key := range order {
		if g, ok := groupBucket(buckets[key].files); ok {
			out = append(out, g)
		}
	}
	return out
}

func relatedBucketKey(relPath string) string {
	rel := filepath.ToSlash(relPath)
	dir := filepath.ToSlash(filepath.Dir(rel))
	if dir == "." {
		dir = ""
	}
	name := filepath.Base(rel)
	ext := filepath.Ext(name)
	base := strings.ToLower(strings.TrimSuffix(name, ext))
	// NUL cannot occur in paths, so it prevents boundary collisions between
	// directory and basename components.
	return dir + "\x00" + base
}

func groupBucket(files []storage.FileRecord) (storage.RelatedGroupAssignment, bool) {
	var (
		raws     []storage.FileRecord
		photos   []storage.FileRecord
		videos   []storage.FileRecord
		sidecars []storage.FileRecord
	)
	for _, f := range files {
		switch media.Kind(f.Kind) {
		case media.KindRAW:
			raws = append(raws, f)
		case media.KindPhoto:
			photos = append(photos, f)
		case media.KindVideo:
			videos = append(videos, f)
		case media.KindSidecar:
			sidecars = append(sidecars, f)
		}
	}

	stills := livePhotoStills(photos)
	movs := livePhotoVideos(videos)

	// RAW + photo, same directory. A Live Photo movie sharing the
	// basename joins that group instead of being dropped, but only while
	// its date fits: a diverging movie must not cost the pair its group.
	if len(raws) > 0 && len(photos) > 0 {
		primaries := concatRecords(raws, photos)
		if datesCompatible(primaries) {
			if withMovs := concatRecords(primaries, movs); datesCompatible(withMovs) {
				primaries = withMovs
			}
			return storage.RelatedGroupAssignment{
				Kind:    storage.GroupKindRawJPEG,
				FileIDs: collectIDs(primaries, sidecars),
			}, true
		}
		// Date mismatch: do not glue RAW+photo; sidecars may still attach
		// to a single preferred main below.
	}

	if len(stills) > 0 && len(movs) > 0 {
		primaries := concatRecords(stills, movs)
		if datesCompatible(primaries) {
			return storage.RelatedGroupAssignment{
				Kind:    storage.GroupKindLivePhoto,
				FileIDs: collectIDs(primaries, sidecars),
			}, true
		}
	}

	// Sidecars attach to a preferred main; they never form a group by themselves.
	if len(sidecars) == 0 {
		return storage.RelatedGroupAssignment{}, false
	}
	main := preferredSidecarMain(raws, photos, videos)
	if main == nil {
		return storage.RelatedGroupAssignment{}, false
	}
	return storage.RelatedGroupAssignment{
		Kind:    storage.GroupKindSidecar,
		FileIDs: collectIDs([]storage.FileRecord{*main}, sidecars),
	}, true
}

func preferredSidecarMain(raws, photos, videos []storage.FileRecord) *storage.FileRecord {
	// First file in the earliest non-empty kind bucket wins ties.
	switch {
	case len(raws) > 0:
		return &raws[0]
	case len(photos) > 0:
		return &photos[0]
	case len(videos) > 0:
		return &videos[0]
	default:
		return nil
	}
}

func livePhotoStills(photos []storage.FileRecord) []storage.FileRecord {
	var out []storage.FileRecord
	for _, f := range photos {
		if isLivePhotoStillExt(f.RelPath) {
			out = append(out, f)
		}
	}
	return out
}

func livePhotoVideos(videos []storage.FileRecord) []storage.FileRecord {
	var out []storage.FileRecord
	for _, f := range videos {
		if isLivePhotoVideoExt(f.RelPath) {
			out = append(out, f)
		}
	}
	return out
}

func isLivePhotoStillExt(relPath string) bool {
	switch fileExtLower(relPath) {
	case "heic", "heif", "jpg", "jpeg":
		return true
	default:
		return false
	}
}

func isLivePhotoVideoExt(relPath string) bool {
	return fileExtLower(relPath) == "mov"
}

func fileExtLower(relPath string) string {
	ext := filepath.Ext(relPath)
	if ext == "" {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(ext, "."))
}

// Missing and unreliable taken_at values do not block grouping.
func datesCompatible(files []storage.FileRecord) bool {
	var times []time.Time
	for _, f := range files {
		if f.Reliable && !f.TakenAt.IsZero() {
			times = append(times, f.TakenAt)
		}
	}
	if len(times) < 2 {
		return true
	}
	minT, maxT := times[0], times[0]
	for _, t := range times[1:] {
		if t.Before(minT) {
			minT = t
		}
		if t.After(maxT) {
			maxT = t
		}
	}
	return maxT.Sub(minT) <= MaxRelatedDateDelta
}

func concatRecords(parts ...[]storage.FileRecord) []storage.FileRecord {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make([]storage.FileRecord, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// collectIDs concatenates FileIDs from parts, which callers must keep
// kind-disjoint (each file falls into exactly one of raws/photos/videos/
// sidecars in groupBucket): that partition is what makes a plain
// concatenation, with no de-dup, safe here.
func collectIDs(parts ...[]storage.FileRecord) []int64 {
	records := concatRecords(parts...)
	ids := make([]int64, len(records))
	for i, f := range records {
		ids[i] = f.ID
	}
	return ids
}
