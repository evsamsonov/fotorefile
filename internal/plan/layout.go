package plan

import (
	"math"
	"sort"
	"time"

	"github.com/evsamsonov/fotorefile/internal/template"
)

// MaxFolderFillP90 is the maximum acceptable 90th-percentile folder
// fill when recommending a structure preset. The coarsest granularity
// that still satisfies this bound is preferred.
const MaxFolderFillP90 = 400

var structurePresetsCoarseToFine = []string{
	template.StructureYear,
	template.StructureYearMonth,
	template.StructureYearMonthDay,
}

// FolderFillStats describes how files that land in dated folders would
// distribute under one structure template. An unreliable file is counted
// when a reliable group sibling pulls it into that folder.
type FolderFillStats struct {
	Template      string
	Folders       int
	Median        float64
	Max           int
	P90           int
	FullestFolder string
	FullestCount  int
}

type StructureAdvice struct {
	Recommended string
	Stats       []FolderFillStats
}

// RecommendStructure picks the coarsest preset with P90 ≤ MaxFolderFillP90; if none fit, day.
func RecommendStructure(files []File) StructureAdvice {
	dates := datedFolderTimes(files)

	stats := make([]FolderFillStats, 0, len(structurePresetsCoarseToFine))
	for _, tmpl := range structurePresetsCoarseToFine {
		stats = append(stats, evaluatePreset(tmpl, dates))
	}

	recommended := structurePresetsCoarseToFine[len(structurePresetsCoarseToFine)-1]
	for _, s := range stats {
		if s.P90 <= MaxFolderFillP90 {
			recommended = s.Template
			break
		}
	}

	return StructureAdvice{
		Recommended: recommended,
		Stats:       stats,
	}
}

// datedFolderTimes uses the cluster date for every member that will be laid out
// by that date. Unreliable singletons, and clusters with no reliable member, are omitted.
func datedFolderTimes(files []File) []time.Time {
	dates := make([]time.Time, 0, len(files))
	for _, members := range clusterByGroup(files) {
		takenAt, reliable := bestGroupDate(members)
		if !reliable {
			continue
		}
		for range members {
			dates = append(dates, takenAt)
		}
	}
	return dates
}

func evaluatePreset(tmpl string, dates []time.Time) FolderFillStats {
	counts := make(map[string]int, len(dates))
	for _, t := range dates {
		path := template.Render(tmpl, t, "", "")
		counts[path]++
	}

	if len(counts) == 0 {
		return FolderFillStats{Template: tmpl}
	}

	fills := make([]int, 0, len(counts))
	fullestPath := ""
	fullestCount := -1
	for path, n := range counts {
		fills = append(fills, n)
		if n > fullestCount || (n == fullestCount && (fullestPath == "" || path < fullestPath)) {
			fullestCount = n
			fullestPath = path
		}
	}
	sort.Ints(fills)

	return FolderFillStats{
		Template:      tmpl,
		Folders:       len(fills),
		Median:        medianInt(fills),
		Max:           fills[len(fills)-1],
		P90:           percentileNearestRank(fills, 90),
		FullestFolder: fullestPath,
		FullestCount:  fullestCount,
	}
}

func medianInt(sorted []int) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n%2 == 1 {
		return float64(sorted[n/2])
	}
	return float64(sorted[n/2-1]+sorted[n/2]) / 2
}

func percentileNearestRank(sorted []int, p float64) int {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	rank := min(max(int(math.Ceil(p/100*float64(n))), 1), n)
	return sorted[rank-1]
}
