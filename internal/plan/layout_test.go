package plan_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/template"
)

func TestRecommendStructure(t *testing.T) {
	t.Parallel()

	tests := append(recommendStructureBasicCases(), recommendStructureFillCases()...)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			advice := plan.RecommendStructure(tt.files)
			assert.Equal(t, tt.wantRec, advice.Recommended)
			assert.Equal(t, []string{
				template.StructureYear,
				template.StructureYearMonth,
				template.StructureYearMonthDay,
			}, templatesOf(advice.Stats))
			if tt.check != nil {
				tt.check(t, advice)
			}
		})
	}
}

type recommendStructureCase struct {
	name    string
	files   []plan.File
	wantRec string
	check   func(t *testing.T, advice plan.StructureAdvice)
}

func recommendStructureBasicCases() []recommendStructureCase {
	return []recommendStructureCase{
		{
			name:    "empty_recommends_year",
			files:   nil,
			wantRec: template.StructureYear,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				assert.Len(t, advice.Stats, 3)
				for _, s := range advice.Stats {
					assert.Equal(t, 0, s.Folders)
					assert.Equal(t, 0, s.Max)
					assert.Equal(t, 0, s.P90)
					assert.Equal(t, 0.0, s.Median)
					assert.Empty(t, s.FullestFolder)
				}
			},
		},
		{
			name: "unreliable_ignored",
			files: []plan.File{
				file(1, 1, "a.jpg", "h1", tAt(2020, 1, 1, 12, 0, 0, 0), media.SourceMtime, false),
				file(2, 1, "b.jpg", "h2", tAt(2020, 1, 1, 12, 0, 0, 0), media.SourceMtime, false),
			},
			wantRec: template.StructureYear,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				assert.Equal(t, 0, advice.Stats[0].Folders)
			},
		},
		{
			name: "unreliable_group_ignored",
			files: func() []plan.File {
				raw := file(1, 1, "DCIM/IMG.CR2", "h1", tAt(2020, 1, 1, 12, 0, 0, 0), media.SourceMtime, false)
				raw.Kind = string(media.KindRAW)
				raw.GroupID = 3
				jpg := file(2, 1, "DCIM/IMG.JPG", "h2", tAt(2020, 1, 1, 12, 0, 0, 0), media.SourceMtime, false)
				jpg.GroupID = 3
				return []plan.File{raw, jpg}
			}(),
			wantRec: template.StructureYear,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				assert.Equal(t, 0, advice.Stats[0].Folders)
			},
		},
		{
			name: "unreliable_sidecar_counts_with_reliable_primary",
			files: func() []plan.File {
				jpg := file(1, 1, "DCIM/IMG.JPG", "h1", tAt(2020, 6, 1, 12, 0, 0, 0), media.SourceEXIF, true)
				jpg.GroupID = 1
				xmp := file(2, 1, "DCIM/IMG.xmp", "h2", tAt(1970, 1, 1, 0, 0, 0, 0), media.SourceMtime, false)
				xmp.GroupID = 1
				xmp.Kind = string(media.KindSidecar)
				return []plan.File{jpg, xmp}
			}(),
			wantRec: template.StructureYear,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				assert.Equal(t, 1, advice.Stats[0].Folders)
				assert.Equal(t, 2, advice.Stats[0].Max)
			},
		},
		{
			name: "sparse_recommends_year_month",
			// 50 files/month × 12 months = 600 in the year bucket (P90>400),
			// but each month stays at 50 (P90≤400).
			files:   spreadMonthly(2020, 12, 50),
			wantRec: template.StructureYearMonth,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				byTpl := statsByTemplate(advice.Stats)
				year := byTpl[template.StructureYear]
				month := byTpl[template.StructureYearMonth]
				assert.Equal(t, 1, year.Folders)
				assert.Equal(t, 600, year.Max)
				assert.Greater(t, year.P90, plan.MaxFolderFillP90)
				assert.Equal(t, 12, month.Folders)
				assert.Equal(t, 50, month.Max)
				assert.LessOrEqual(t, month.P90, plan.MaxFolderFillP90)
				assert.Equal(t, "2020/2020-01", month.FullestFolder)
				assert.Equal(t, 50, month.FullestCount)
			},
		},
		{
			name: "dense_recommends_day",
			// Two days in one month with 300 files each: month P90=600,
			// day P90=300 ≤ 400.
			files: append(
				repeatDay(2020, time.June, 1, 300),
				repeatDay(2020, time.June, 2, 300)...,
			),
			wantRec: template.StructureYearMonthDay,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				byTpl := statsByTemplate(advice.Stats)
				month := byTpl[template.StructureYearMonth]
				day := byTpl[template.StructureYearMonthDay]
				assert.Equal(t, 1, month.Folders)
				assert.Equal(t, 600, month.Max)
				assert.Greater(t, month.P90, plan.MaxFolderFillP90)
				assert.Equal(t, 2, day.Folders)
				assert.Equal(t, 300, day.Max)
				assert.LessOrEqual(t, day.P90, plan.MaxFolderFillP90)
				assert.Equal(t, "2020/2020-06/2020-06-01", day.FullestFolder)
			},
		},
	}
}

func recommendStructureFillCases() []recommendStructureCase {
	return []recommendStructureCase{
		{
			name: "small_archive_recommends_year",
			files: append(
				repeatDay(2019, time.March, 5, 40),
				repeatDay(2020, time.July, 10, 30)...,
			),
			wantRec: template.StructureYear,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				byTpl := statsByTemplate(advice.Stats)
				year := byTpl[template.StructureYear]
				assert.Equal(t, 2, year.Folders)
				assert.Equal(t, 40, year.Max)
				assert.LessOrEqual(t, year.P90, plan.MaxFolderFillP90)
				assert.Equal(t, "2019", year.FullestFolder)
				assert.Equal(t, 40, year.FullestCount)
			},
		},
		{
			name: "day_over_threshold_still_day",
			// Even the finest preset exceeds the threshold: still recommend day.
			files: append(
				repeatDay(2021, time.January, 1, plan.MaxFolderFillP90+50),
				repeatDay(2021, time.January, 2, plan.MaxFolderFillP90+50)...,
			),
			wantRec: template.StructureYearMonthDay,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				day := statsByTemplate(advice.Stats)[template.StructureYearMonthDay]
				assert.Equal(t, 2, day.Folders)
				assert.Greater(t, day.P90, plan.MaxFolderFillP90)
				assert.Equal(t, plan.MaxFolderFillP90+50, day.Max)
			},
		},
		{
			name: "p90_boundary_inclusive",
			// Exactly MaxFolderFillP90 on a single day → year (and finer) OK;
			// coarsest that fits is year.
			files:   repeatDay(2022, time.May, 15, plan.MaxFolderFillP90),
			wantRec: template.StructureYear,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				year := statsByTemplate(advice.Stats)[template.StructureYear]
				assert.Equal(t, plan.MaxFolderFillP90, year.P90)
				assert.Equal(t, plan.MaxFolderFillP90, year.Max)
				assert.Equal(t, float64(plan.MaxFolderFillP90), year.Median)
			},
		},
		{
			name: "median_even_folder_count",
			// Four months with fills 10/20/30/40: median=(20+30)/2=25.
			// Total 100 ≤ 400 → coarsest (year) still fits.
			files: append(
				append(
					repeatDay(2020, time.January, 1, 10),
					repeatDay(2020, time.February, 1, 20)...,
				),
				append(
					repeatDay(2020, time.March, 1, 30),
					repeatDay(2020, time.April, 1, 40)...,
				)...,
			),
			wantRec: template.StructureYear,
			check: func(t *testing.T, advice plan.StructureAdvice) {
				t.Helper()
				month := statsByTemplate(advice.Stats)[template.StructureYearMonth]
				assert.Equal(t, 4, month.Folders)
				assert.Equal(t, 25.0, month.Median) // (20+30)/2
				assert.Equal(t, 40, month.Max)
				assert.Equal(t, "2020/2020-04", month.FullestFolder)
			},
		},
	}
}

func statsByTemplate(stats []plan.FolderFillStats) map[string]plan.FolderFillStats {
	m := make(map[string]plan.FolderFillStats, len(stats))
	for _, s := range stats {
		m[s.Template] = s
	}
	return m
}

func templatesOf(stats []plan.FolderFillStats) []string {
	out := make([]string, len(stats))
	for i, s := range stats {
		out[i] = s.Template
	}
	return out
}

func repeatDay(year int, month time.Month, day, n int) []plan.File {
	out := make([]plan.File, 0, n)
	taken := tAt(year, month, day, 12, 0, 0, 0)
	base := int64(year)*1_000_000 + int64(month)*10_000 + int64(day)*1_000
	for i := range n {
		id := base*1000 + int64(i)
		out = append(out, file(
			id, 1,
			fmt.Sprintf("%04d/%02d/%02d/img_%04d.jpg", year, month, day, i),
			fmt.Sprintf("h-%d", id),
			taken,
			media.SourceEXIF,
			true,
		))
	}
	return out
}

func spreadMonthly(year, months, perMonth int) []plan.File {
	out := make([]plan.File, 0, months*perMonth)
	for m := 1; m <= months; m++ {
		out = append(out, repeatDay(year, time.Month(m), 15, perMonth)...)
	}
	return out
}
