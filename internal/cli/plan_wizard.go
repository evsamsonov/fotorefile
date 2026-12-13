package cli

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"

	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/storage"
	"github.com/evsamsonov/fotorefile/internal/template"
)

const customSentinel = "__custom__"

type planWizard struct {
	db *storage.DB
	f  *planFlags
}

func newPlanWizard(db *storage.DB, f *planFlags) *planWizard {
	return &planWizard{
		db: db,
		f:  f,
	}
}

func (w *planWizard) run(ctx context.Context) (plan.Options, error) {
	sources, err := w.db.ListSources(ctx)
	if err != nil {
		return plan.Options{}, fmt.Errorf("list sources: %w", err)
	}
	if len(sources) == 0 {
		return plan.Options{}, fmt.Errorf("no sources registered; run scan first")
	}

	state, err := w.seedState(ctx, sources)
	if err != nil {
		return plan.Options{}, err
	}

	files, err := w.loadFiles(ctx, sources)
	if err != nil {
		return plan.Options{}, err
	}

	if err := runWizardForm(sources, files, &state); err != nil {
		return plan.Options{}, err
	}
	return state.toOptions()
}

func (w *planWizard) seedState(ctx context.Context, sources []storage.SourceSummary) (wizardState, error) {
	f := w.f
	s := wizardState{
		target:       f.target,
		mode:         plan.ModeCopy,
		layoutChoice: template.DefaultStructure,
		nameChoice:   template.DefaultName,
		dupPolicy:    plan.DupKeepInPlace,
		unsorted:     plan.UnsortedUseMtime,
	}
	if f.modeSet {
		mode, err := parseMode(f.mode)
		if err != nil {
			return s, err
		}
		s.mode = mode
	}
	if f.layoutSet {
		layout, err := resolveLayoutTpl(f.layout)
		if err != nil {
			return s, err
		}
		s.layoutChoice = layout
	}
	if f.nameSet {
		name, err := resolveNameTpl(f.name)
		if err != nil {
			return s, err
		}
		s.nameChoice = name
	}
	if f.dupPolicySet {
		dup, err := parseDupPolicy(f.dupPolicy)
		if err != nil {
			return s, err
		}
		s.dupPolicy = dup
	}
	if f.unsortedSet {
		u, err := parseUnsortedPolicy(f.unsortedPolicy)
		if err != nil {
			return s, err
		}
		s.unsorted = u
	}
	if f.sourceSet {
		ids, err := resolveSourceRefs(ctx, w.db, f.sources)
		if err != nil {
			return s, err
		}
		s.sourceIDs = ids
	} else if len(sources) == 1 {
		s.sourceIDs = []int64{sources[0].ID}
	}
	if len(f.archiveSources) > 0 {
		ids, err := resolveSourceRefs(ctx, w.db, f.archiveSources)
		if err != nil {
			return s, err
		}
		s.archiveIDs = ids
	}
	return s, nil
}

func (w *planWizard) loadFiles(ctx context.Context, sources []storage.SourceSummary) ([]plan.File, error) {
	ids := make([]int64, len(sources))
	for i, src := range sources {
		ids[i] = src.ID
	}
	files, err := plan.LoadFiles(ctx, w.db, ids, nil)
	if err != nil {
		return nil, fmt.Errorf("load files: %w", err)
	}
	return files, nil
}

func runWizardForm(sources []storage.SourceSummary, files []plan.File, s *wizardState) error {
	form := huh.NewForm(
		sourcesGroup(sources, s),
		archivesGroup(sources, s),
		targetModeGroup(s),
		layoutSelectGroup(files, s),
		layoutCustomGroup(s),
		nameSelectGroup(files, s),
		nameCustomGroup(s),
		dupPolicyGroup(files, s),
		unsortedPolicyGroup(s),
		confirmGroup(files, s),
	)
	if err := form.Run(); err != nil {
		return fmt.Errorf("run form: %w", err)
	}
	return nil
}

func sourcesGroup(sources []storage.SourceSummary, s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewMultiSelect[int64]().
			Title("Organizing sources").
			Description("Select one or more scanned sources to organize").
			Options(sourceOptions(sources)...).
			Value(&s.sourceIDs).
			Validate(func(v []int64) error {
				if len(v) == 0 {
					return fmt.Errorf("select at least one source")
				}
				return nil
			}),
	)
}

func archivesGroup(sources []storage.SourceSummary, s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewMultiSelect[int64]().
			Title("Existing archive (optional)").
			Description("Reference sources: matching content is left untouched").
			OptionsFunc(func() []huh.Option[int64] {
				return archiveOptions(sources, s.sourceIDs)
			}, &s.sourceIDs).
			Value(&s.archiveIDs),
	).WithHideFunc(func() bool {
		return len(archiveOptions(sources, s.sourceIDs)) == 0
	})
}

func targetModeGroup(s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewInput().
			Title("Target directory").
			Value(&s.target).
			Validate(func(v string) error {
				if strings.TrimSpace(v) == "" {
					return fmt.Errorf("target is required")
				}
				return nil
			}),
		huh.NewSelect[plan.Mode]().
			Title("Transfer mode").
			Options(
				huh.NewOption("Copy", plan.ModeCopy),
				huh.NewOption("Move", plan.ModeMove),
			).
			Value(&s.mode),
	)
}

func layoutSelectGroup(files []plan.File, s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewSelect[string]().
			Title("Folder structure").
			Description("Forecast from scanned dates; recommended preset is marked").
			OptionsFunc(func() []huh.Option[string] {
				return layoutOptions(files, s.sourceIDs)
			}, &s.sourceIDs).
			Value(&s.layoutChoice),
	)
}

func layoutCustomGroup(s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewInput().
			Title("Custom layout template").
			Description("Tokens: {yyyy} {mm} {dd} …").
			Value(&s.customLayout).
			Validate(func(v string) error {
				_, err := resolveLayoutTpl(v)
				return err
			}),
	).WithHideFunc(func() bool {
		return s.layoutChoice != customSentinel
	})
}

func nameSelectGroup(files []plan.File, s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewSelect[string]().
			Title("Filename template").
			DescriptionFunc(func() string {
				tpl := s.resolvedName()
				if tpl == "" {
					tpl = template.DefaultName
				}
				previews := plan.PreviewNames(files, s.sourceIDs, tpl, 4)
				if len(previews) == 0 {
					return "No files to preview"
				}
				return "Preview:\n" + strings.Join(previews, "\n")
			}, &s.nameChoice).
			Options(
				huh.NewOption(template.NameDateTimeOrig+" (default)", template.NameDateTimeOrig),
				huh.NewOption(template.NameDateTime, template.NameDateTime),
				huh.NewOption(template.NameKeepOriginal+" (keep original)", template.NameKeepOriginal),
				huh.NewOption("Custom template…", customSentinel),
			).
			Value(&s.nameChoice),
	)
}

func nameCustomGroup(s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewInput().
			Title("Custom name template").
			Value(&s.customName).
			Validate(func(v string) error {
				_, err := resolveNameTpl(v)
				return err
			}),
	).WithHideFunc(func() bool {
		return s.nameChoice != customSentinel
	})
}

func dupPolicyGroup(files []plan.File, s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewSelect[plan.DupPolicy]().
			Title("Duplicate policy").
			DescriptionFunc(func() string {
				scale := plan.ScaleDuplicates(files, s.sourceIDs)
				return fmt.Sprintf("Scale: %d groups, %d files, %s",
					scale.Groups, scale.Files, formatBytes(scale.Bytes))
			}, &s.sourceIDs).
			Options(
				huh.NewOption("Keep duplicates in place (skip)", plan.DupKeepInPlace),
				huh.NewOption("Move duplicates to _duplicates/", plan.DupMoveToDuplicates),
			).
			Value(&s.dupPolicy),
	).WithHideFunc(func() bool {
		return s.mode == plan.ModeCopy
	})
}

func unsortedPolicyGroup(s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewSelect[plan.UnsortedPolicy]().
			Title("Unreliable dates (mtime-only)").
			DescriptionFunc(func() string {
				if s.mode == plan.ModeCopy {
					return "In copy mode duplicates are never copied."
				}
				return ""
			}, &s.mode).
			Options(
				huh.NewOption("Use mtime as date (default)", plan.UnsortedUseMtime),
				huh.NewOption("Put in _unsorted/", plan.UnsortedDir),
				huh.NewOption("Put in _unsorted/<source folder>/", plan.UnsortedParent),
			).
			Value(&s.unsorted),
	)
}

func confirmGroup(files []plan.File, s *wizardState) *huh.Group {
	return huh.NewGroup(
		huh.NewConfirm().
			Title("Build this plan?").
			DescriptionFunc(func() string {
				return confirmDescription(files, s)
			}, s).
			Affirmative("Yes, build plan").
			Negative("Cancel").
			Value(&s.confirm),
	)
}

func layoutOptions(files []plan.File, sourceIDs []int64) []huh.Option[string] {
	advice := plan.RecommendStructure(filterSources(files, sourceIDs))
	opts := make([]huh.Option[string], 0, len(advice.Stats)+1)
	for _, st := range advice.Stats {
		opts = append(opts, huh.NewOption(formatLayoutOption(st, advice.Recommended), st.Template))
	}
	opts = append(opts, huh.NewOption("Custom template…", customSentinel))
	return opts
}

func formatLayoutOption(st plan.FolderFillStats, recommended string) string {
	mark := ""
	if st.Template == recommended {
		mark = "  ← recommended"
	}
	if st.Folders == 0 {
		return fmt.Sprintf("%s  (no reliable dates)%s", st.Template, mark)
	}
	return fmt.Sprintf("%s  — folders=%d median=%.0f max=%d p90=%d fullest=%s%s",
		st.Template, st.Folders, st.Median, st.Max, st.P90, st.FullestFolder, mark)
}

func sourceOptions(sources []storage.SourceSummary) []huh.Option[int64] {
	opts := make([]huh.Option[int64], 0, len(sources))
	for _, src := range sources {
		label := fmt.Sprintf("#%d  %s  (%d files)", src.ID, src.RootPath, src.FileCount)
		opts = append(opts, huh.NewOption(label, src.ID))
	}
	return opts
}

func archiveOptions(sources []storage.SourceSummary, organizing []int64) []huh.Option[int64] {
	org := make(map[int64]bool, len(organizing))
	for _, id := range organizing {
		org[id] = true
	}
	opts := make([]huh.Option[int64], 0, len(sources))
	for _, src := range sources {
		if org[src.ID] {
			continue
		}
		label := fmt.Sprintf("#%d  %s  (%d files)", src.ID, src.RootPath, src.FileCount)
		opts = append(opts, huh.NewOption(label, src.ID))
	}
	return opts
}

func confirmDescription(files []plan.File, s *wizardState) string {
	layout := s.resolvedLayout()
	name := s.resolvedName()
	opts := plan.Options{
		TargetRoot:       s.target,
		Mode:             s.mode,
		LayoutTpl:        layout,
		NameTpl:          name,
		DupPolicy:        s.dupPolicy,
		UnsortedPolicy:   s.unsorted,
		SourceIDs:        s.sourceIDs,
		ArchiveSourceIDs: s.archiveIDs,
	}
	ids := make([]int64, 0, len(s.sourceIDs)+len(s.archiveIDs))
	ids = append(ids, s.sourceIDs...)
	ids = append(ids, s.archiveIDs...)
	prepared, err := plan.Prepare(filterSources(files, ids), opts)
	var need int64
	statsLine := ""
	if err != nil {
		statsLine = "preview error: " + err.Error()
	} else {
		need = prepared.Result.Stats.BytesToWrite
		st := prepared.Result.Stats
		statsLine = fmt.Sprintf("ops=%d dated=%d unsorted=%d dups=%d skip=%d archive=%d",
			st.Total, st.Dated, st.Unsorted, st.Duplicates, st.SkipDup, st.AlreadyInArchive)
	}
	availStr := "unknown"
	shortage := ""
	if avail, ferr := plan.FreeBytes(s.target); ferr == nil {
		availStr = formatBytes(avail)
		if need > avail {
			shortage = "\nWARNING: not enough free space — confirm only if you accept this risk"
		}
	}
	return fmt.Sprintf(
		"sources=%s archives=%s\nmode=%s layout=%s name=%s\n%s\nspace: need %s / available %s%s",
		joinIDs(s.sourceIDs), joinIDs(s.archiveIDs),
		s.mode, layout, name, statsLine,
		formatBytes(need), availStr, shortage,
	)
}

func filterSources(files []plan.File, ids []int64) []plan.File {
	want := make(map[int64]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	out := make([]plan.File, 0, len(files))
	for _, f := range files {
		if want[f.SourceID] {
			out = append(out, f)
		}
	}
	return out
}

func joinIDs(ids []int64) string {
	if len(ids) == 0 {
		return "-"
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}
