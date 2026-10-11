package plan

import (
	"slices"
	"sort"
	"time"

	"github.com/evsamsonov/fotorefile/internal/media"
)

// pickCanonicals returns full_hash → file ID of the canonical copy among
// organizing files that share that hash (groups of size ≥ 2). Unique
// hashes are omitted (every unique file is implicitly canonical).
func pickCanonicals(files []File) map[string]int64 {
	byHash := make(map[string][]File)
	for _, f := range files {
		if f.FullHash == "" {
			continue
		}
		byHash[f.FullHash] = append(byHash[f.FullHash], f)
	}

	out := make(map[string]int64)
	for hash, group := range byHash {
		if len(group) < 2 {
			continue
		}
		best := group[0]
		for _, f := range group[1:] {
			if richer(f, best) {
				best = f
			}
		}
		out[hash] = best.ID
	}
	return out
}

// Smaller AbsPath, then smaller ID, so the pick does not follow input order.
func richer(a, b File) bool {
	if a.Reliable != b.Reliable {
		return a.Reliable
	}
	ra, rb := mediaSourceRank(a.TakenAtSource), mediaSourceRank(b.TakenAtSource)
	if ra != rb {
		return ra > rb
	}
	if a.AbsPath != b.AbsPath {
		return a.AbsPath < b.AbsPath
	}
	return a.ID < b.ID
}

func kindRank(kind string) int {
	// RAW > photo > video > sidecar; higher rank wins as group primary.
	switch media.Kind(kind) {
	case media.KindRAW:
		return 4
	case media.KindPhoto:
		return 3
	case media.KindVideo:
		return 2
	case media.KindSidecar:
		return 1
	default:
		return 0
	}
}

// bestGroupDate returns the TakenAt used for layout/name of a related
// group: the best reliable member's time, or if none are reliable the
// primary's TakenAt (caller applies unsorted policy).
func bestGroupDate(members []File) (t time.Time, reliable bool) {
	var (
		found bool
		best  File
	)
	for _, f := range members {
		if !f.Reliable {
			continue
		}
		if !found || richer(f, best) {
			best = f
			found = true
		}
	}
	if found {
		return best.TakenAt, true
	}
	p := primaryOf(members)
	return p.TakenAt, false
}

// primaryOf picks the member whose basename supplies {orig}.
func primaryOf(members []File) File {
	best := members[0]
	for _, f := range members[1:] {
		if preferredPrimary(f, best) {
			best = f
		}
	}
	return best
}

func preferredPrimary(a, b File) bool {
	ka, kb := kindRank(a.Kind), kindRank(b.Kind)
	if ka != kb {
		return ka > kb
	}
	if a.AbsPath != b.AbsPath {
		return a.AbsPath < b.AbsPath
	}
	return a.ID < b.ID
}

func clusterByGroup(files []File) [][]File {
	grouped := make(map[int64][]File)
	var groupOrder []int64
	var singles []File

	for _, f := range files {
		if f.GroupID == 0 {
			singles = append(singles, f)
			continue
		}
		if _, ok := grouped[f.GroupID]; !ok {
			groupOrder = append(groupOrder, f.GroupID)
		}
		grouped[f.GroupID] = append(grouped[f.GroupID], f)
	}
	slices.Sort(groupOrder)

	out := make([][]File, 0, len(groupOrder)+len(singles))
	for _, id := range groupOrder {
		members := grouped[id]
		sort.SliceStable(members, func(i, j int) bool {
			return members[i].AbsPath < members[j].AbsPath
		})
		out = append(out, members)
	}
	for _, f := range singles {
		out = append(out, []File{f})
	}
	return out
}
