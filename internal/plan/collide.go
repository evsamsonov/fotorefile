package plan

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// resolveCollisions disambiguates paths within each case-insensitive collision group.
// Lowest AbsPath keeps its path; others try a sub-second stem suffix, then _01/_02 counters.
// A suffix applied to one member of a related group is applied to siblings that share its stem,
// so RAW+JPEG stay on one basename.
func resolveCollisions(placed []placedFile) (int, error) {
	groups := collisionGroups(placed)
	if len(groups) == 0 {
		return 0, nil
	}

	counts := pathCounts(placed)
	adjusted := 0
	for _, idxs := range groups {
		sort.SliceStable(idxs, func(a, b int) bool {
			return placed[idxs[a]].file.AbsPath < placed[idxs[b]].file.AbsPath
		})
		collisionSet := make(map[int]bool, len(idxs))
		for _, idx := range idxs {
			collisionSet[idx] = true
		}
		for rank, idx := range idxs {
			if rank == 0 {
				continue
			}
			if !stillCollides(placed, idx, idxs) {
				continue
			}
			mates := stemMates(placed, idx, collisionSet)
			n, err := renameMates(placed, mates, counts)
			if err != nil {
				return 0, err
			}
			adjusted += n
		}
	}
	return adjusted, nil
}

func collisionGroups(placed []placedFile) [][]int {
	byKey := make(map[string][]int)
	for i, p := range placed {
		if p.op.DstPath == "" {
			continue
		}
		// Collision keys are lowercased for case-insensitive filesystems.
		key := pathKey(p.op.DstPath)
		byKey[key] = append(byKey[key], i)
	}
	keys := make([]string, 0, len(byKey))
	for k, idxs := range byKey {
		if len(idxs) > 1 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([][]int, 0, len(keys))
	for _, k := range keys {
		out = append(out, byKey[k])
	}
	return out
}

func pathCounts(placed []placedFile) map[string]int {
	counts := make(map[string]int, len(placed))
	for _, p := range placed {
		if p.op.DstPath == "" {
			continue
		}
		counts[pathKey(p.op.DstPath)]++
	}
	return counts
}

func stillCollides(placed []placedFile, idx int, idxs []int) bool {
	key := pathKey(placed[idx].op.DstPath)
	for _, other := range idxs {
		if other != idx && pathKey(placed[other].op.DstPath) == key {
			return true
		}
	}
	return false
}

func stemMates(placed []placedFile, idx int, collisionSet map[int]bool) []int {
	mates := []int{idx}
	groupID := placed[idx].file.GroupID
	if groupID == 0 {
		return mates
	}
	dir, stem, _ := splitDest(placed[idx].op.DstPath)
	for i := range placed {
		if i == idx || collisionSet[i] || placed[i].file.GroupID != groupID {
			continue
		}
		otherDir, otherStem, _ := splitDest(placed[i].op.DstPath)
		if sameStemPart(otherDir, dir) && sameStemPart(otherStem, stem) {
			mates = append(mates, i)
		}
	}
	return mates
}

// sameStemPart compares name parts after NFC normalization so composed and
// decomposed spellings of the same name group together, matching pathKey.
func sameStemPart(a, b string) bool {
	return strings.EqualFold(norm.NFC.String(a), norm.NFC.String(b))
}

func renameMates(placed []placedFile, mates []int, counts map[string]int) (int, error) {
	oldKeys := make([]string, len(mates))
	for i, idx := range mates {
		oldKeys[i] = pathKey(placed[idx].op.DstPath)
	}
	suffix, ok := pickSuffix(placed, mates, counts)
	if !ok {
		return 0, fmt.Errorf("resolve name collision for %q", placed[mates[0]].op.DstPath)
	}
	n := 0
	for i, idx := range mates {
		dir, stem, ext := splitDest(placed[idx].op.DstPath)
		newPath := filepath.Join(dir, stem+suffix+ext)
		if newPath == placed[idx].op.DstPath {
			continue
		}
		newKey := pathKey(newPath)
		counts[oldKeys[i]]--
		if counts[oldKeys[i]] == 0 {
			delete(counts, oldKeys[i])
		}
		counts[newKey]++
		placed[idx].op.DstPath = newPath
		n++
	}
	return n, nil
}

func pickSuffix(placed []placedFile, mates []int, counts map[string]int) (string, bool) {
	f := placed[mates[0]].file
	if hasUsableSubSecond(f) {
		suffix := fmt.Sprintf("_%03d", f.TakenAt.Nanosecond()/1_000_000)
		if suffixAvailable(placed, mates, suffix, counts) {
			return suffix, true
		}
	}
	for n := 1; n < 10000; n++ {
		suffix := fmt.Sprintf("_%02d", n)
		if suffixAvailable(placed, mates, suffix, counts) {
			return suffix, true
		}
	}
	return "", false
}

func suffixAvailable(placed []placedFile, mates []int, suffix string, counts map[string]int) bool {
	mateOn := make(map[string]int, len(mates))
	for _, idx := range mates {
		mateOn[pathKey(placed[idx].op.DstPath)]++
	}
	seen := make(map[string]struct{}, len(mates))
	for _, idx := range mates {
		dir, stem, ext := splitDest(placed[idx].op.DstPath)
		key := pathKey(filepath.Join(dir, stem+suffix+ext))
		if _, dup := seen[key]; dup {
			return false
		}
		seen[key] = struct{}{}
		if counts[key]-mateOn[key] > 0 {
			return false
		}
	}
	return true
}

func splitDest(dst string) (dir, stem, ext string) {
	dir = filepath.Dir(dst)
	base := filepath.Base(dst)
	ext = filepath.Ext(base)
	stem = strings.TrimSuffix(base, ext)
	return dir, stem, ext
}

func pathKey(p string) string {
	return strings.ToLower(norm.NFC.String(filepath.Clean(p)))
}
