package cli

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"

	"github.com/evsamsonov/fotorefile/internal/hash"
	"github.com/evsamsonov/fotorefile/internal/inventory"
	"github.com/evsamsonov/fotorefile/internal/plan"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

type planRunner struct {
	db      *storage.DB
	f       *planFlags
	warning string
}

func newPlanRunner(db *storage.DB, f *planFlags) *planRunner {
	return &planRunner{
		db: db,
		f:  f,
	}
}

func (r *planRunner) run(cmd *cobra.Command) error {
	ctx := cmd.Context()

	prepared, err := r.prepare(ctx)
	if err != nil {
		return fmt.Errorf("prepare: %w", err)
	}
	if r.warning != "" {
		if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", r.warning); err != nil {
			return fmt.Errorf("write warning: %w", err)
		}
	}

	roots, err := loadSourceRoots(ctx, r.db)
	if err != nil {
		return fmt.Errorf("load sources: %w", err)
	}

	if r.f.dryRun {
		if err := writeDryRunReport(cmd.OutOrStdout(), 0, prepared, roots); err != nil {
			return fmt.Errorf("write dry-run: %w", err)
		}
		return nil
	}

	if err := r.checkDiskSpace(prepared.Options.TargetRoot, prepared.Result.Stats.BytesToWrite); err != nil {
		return fmt.Errorf("check disk space: %w", err)
	}

	if err := plan.EnsureTargetWritable(prepared.Options.TargetRoot); err != nil {
		return fmt.Errorf("ensure target: %w", err)
	}

	saved, err := r.materialize(ctx, prepared)
	if err != nil {
		return fmt.Errorf("materialize: %w", err)
	}

	if err := writePlanCreatedSummary(cmd.OutOrStdout(), saved, prepared, roots); err != nil {
		return fmt.Errorf("write summary: %w", err)
	}
	return nil
}

// prepare validates and builds a plan without persisting it.
func (r *planRunner) prepare(ctx context.Context) (plan.Prepared, error) {
	var opts plan.Options
	var err error

	if r.f.nonInteractive() {
		opts, err = r.optionsFromNonInteractive(ctx)
		if err != nil {
			return plan.Prepared{}, fmt.Errorf("options: %w", err)
		}
	} else {
		opts, err = newPlanWizard(r.db, r.f).run(ctx)
		if err != nil {
			return plan.Prepared{}, fmt.Errorf("wizard: %w", err)
		}
	}

	files, err := plan.LoadFiles(ctx, r.db, opts.SourceIDs, nil)
	if err != nil {
		return plan.Prepared{}, fmt.Errorf("load files: %w", err)
	}
	if len(files) == 0 {
		return plan.Prepared{}, fmt.Errorf("no media files in selected sources")
	}

	inv := inventory.New(r.db)
	if err := r.resolveArchiveInventory(ctx, inv, files, &opts); err != nil {
		return plan.Prepared{}, err
	}
	warning, err := inv.DeploymentWarning(ctx, opts.TargetRoot)
	if err != nil {
		return plan.Prepared{}, fmt.Errorf("check archive warning: %w", err)
	}
	r.warning = warning

	prepared, err := plan.Prepare(files, opts)
	if err != nil {
		return plan.Prepared{}, fmt.Errorf("build plan: %w", err)
	}

	slog.Info("Plan built",
		slog.Int("ops", len(prepared.Result.Ops)),
		slog.Int64("bytes", prepared.Result.Stats.BytesToWrite),
		slog.String("mode", string(opts.Mode)),
		slog.Bool("dry_run", r.f.dryRun),
	)
	return prepared, nil
}

func (r *planRunner) resolveArchiveInventory(
	ctx context.Context,
	inv *inventory.Service,
	files []plan.File,
	opts *plan.Options,
) error {
	archive, found, err := inv.Find(ctx, opts.TargetRoot)
	if err != nil {
		return fmt.Errorf("find archive: %w", err)
	}
	if !found {
		return nil
	}
	rows, err := r.db.ListArchiveFiles(ctx, archive.ID)
	if err != nil {
		return fmt.Errorf("list archive inventory: %w", err)
	}
	if err := r.ensureFullHashes(ctx, files, rows); err != nil {
		return err
	}
	incoming := make(map[string]int64, len(files))
	for _, f := range files {
		if f.FullHash != "" {
			incoming[f.FullHash] = f.Size
		}
	}
	if len(incoming) > 0 {
		confirmed, err := inv.PlanningHashes(ctx, archive, incoming, !r.f.dryRun)
		if err != nil {
			return fmt.Errorf("check archive inventory: %w", err)
		}
		opts.ArchiveHashes = confirmed
	}
	// Re-read after the confirmation pass: rows whose copy was just marked
	// missing are no longer occupied, while changed rows still are.
	rows, err = r.db.ListArchiveFiles(ctx, archive.ID)
	if err != nil {
		return fmt.Errorf("list archive inventory: %w", err)
	}
	for _, row := range rows {
		if row.Status != storage.ArchiveStatusMissing {
			opts.ArchivePaths = append(opts.ArchivePaths, row.RelPath)
		}
	}
	return nil
}

// ensureFullHashes computes full hashes lazily for organizing files that do
// not have one yet when the archive inventory has entries to compare against.
// Files whose scan found no duplicate candidates store no full hash; top-up
// deduplication still needs it, so compute and cache it here.
func (r *planRunner) ensureFullHashes(
	ctx context.Context,
	files []plan.File,
	rows []storage.ArchiveFile,
) error {
	if len(rows) == 0 {
		return nil
	}
	updates := make(map[int64]string)
	for i := range files {
		if files[i].FullHash != "" {
			continue
		}
		sum, err := hash.FullHash(files[i].AbsPath)
		if err != nil {
			slog.Warn("Failed to compute full hash for planning",
				slog.String("path", files[i].AbsPath),
				slog.Any("error", err),
			)
			continue
		}
		files[i].FullHash = sum
		updates[files[i].ID] = sum
	}
	if !r.f.dryRun {
		if err := r.db.SetFullHashes(ctx, updates); err != nil {
			return fmt.Errorf("save full hashes: %w", err)
		}
	}
	return nil
}

func (r *planRunner) materialize(ctx context.Context, prepared plan.Prepared) (storage.Plan, error) {
	opts := prepared.Options
	if _, err := inventory.New(r.db).Register(ctx, opts.TargetRoot); err != nil {
		return storage.Plan{}, fmt.Errorf("register archive: %w", err)
	}
	ops := make([]storage.CreateOpInput, len(prepared.Result.Ops))
	for i, op := range prepared.Result.Ops {
		ops[i] = storage.CreateOpInput{
			FileID:   op.FileID,
			SrcPath:  op.SrcPath,
			DstPath:  op.DstPath,
			Op:       string(op.Op),
			Category: string(op.Category),
		}
	}
	saved, err := r.db.CreatePlan(ctx, storage.CreatePlanInput{
		Mode:               string(opts.Mode),
		TargetRoot:         opts.TargetRoot,
		LayoutTpl:          opts.LayoutTpl,
		NameTpl:            opts.NameTpl,
		DupPolicy:          string(opts.DupPolicy),
		UnsortedPolicy:     string(opts.UnsortedPolicy),
		SourceIDs:          opts.SourceIDs,
		CollisionsResolved: prepared.Result.Stats.CollisionsResolved,
		Ops:                ops,
	})
	if err != nil {
		return storage.Plan{}, fmt.Errorf("create plan: %w", err)
	}
	return saved, nil
}

func (r *planRunner) optionsFromNonInteractive(ctx context.Context) (plan.Options, error) {
	sourceIDs, err := resolveSourceRefs(ctx, r.db, r.f.sources)
	if err != nil {
		return plan.Options{}, fmt.Errorf("source: %w", err)
	}
	rawTarget := r.f.target
	if r.f.archiveSet {
		rawTarget = r.f.archive
	}
	absTarget, err := filepath.Abs(rawTarget)
	if err != nil {
		return plan.Options{}, fmt.Errorf("archive: %w", err)
	}
	r.f.target = absTarget
	opts, err := optionsFromFlags(r.f, sourceIDs)
	if err != nil {
		return plan.Options{}, fmt.Errorf("flags: %w", err)
	}
	return opts, nil
}

func resolveSourceRefs(ctx context.Context, db *storage.DB, refs []string) ([]int64, error) {
	ids := make([]int64, 0, len(refs))
	seen := make(map[int64]bool, len(refs))
	for _, ref := range refs {
		src, err := db.ResolveSource(ctx, ref)
		if err != nil {
			return nil, fmt.Errorf("resolve source %q: %w", ref, err)
		}
		if seen[src.ID] {
			continue
		}
		seen[src.ID] = true
		ids = append(ids, src.ID)
	}
	return ids, nil
}

func (r *planRunner) checkDiskSpace(target string, need int64) error {
	avail, err := plan.FreeBytes(target)
	if err != nil {
		// Free-space detection is best effort and must not block planning.
		slog.Warn("Could not determine free disk space", slog.String("target", target), slog.Any("error", err))
		return nil
	}
	if need <= avail {
		return nil
	}
	msg := fmt.Sprintf(
		"Not enough free space: need %s, available %s",
		formatBytes(need),
		formatBytes(avail),
	)
	if r.f.nonInteractive() {
		return fmt.Errorf("%s", msg)
	}
	// Ask before saving when the plan was not confirmed with --yes.
	ok, err := confirmSpaceShortageInteractive(msg)
	if err != nil {
		return fmt.Errorf("confirm space: %w", err)
	}
	if !ok {
		return fmt.Errorf("%s; plan cancelled", msg)
	}
	slog.Warn(msg + "; proceeding after confirmation")
	return nil
}

func confirmSpaceShortageInteractive(msg string) (bool, error) {
	var ok bool
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Not enough free space").
				Description(msg + "\nCreate the plan anyway?").
				Affirmative("Yes, create plan").
				Negative("Cancel").
				Value(&ok),
		),
	)
	if err := form.Run(); err != nil {
		return false, fmt.Errorf("run confirm: %w", err)
	}
	return ok, nil
}

func writePlanCreatedSummary(
	w io.Writer,
	saved storage.Plan,
	p plan.Prepared,
	roots map[int64]string,
) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Plan #%d created (status=%s). Disk files were not modified.\n",
		saved.ID, saved.Status)
	writePlanParams(&b, p.Options, roots)
	writePlanCategoryBreakdown(&b, p.Result.Stats)
	writePlanSpaceLine(&b, p.Options.TargetRoot, p.Result.Stats.BytesToWrite)
	fmt.Fprintf(&b, "Next:\n  fotorefile plan show %d\n  fotorefile apply %d\n",
		saved.ID, saved.ID)
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

func writeDryRunReport(
	w io.Writer,
	planID int64,
	p plan.Prepared,
	roots map[int64]string,
) error {
	var b strings.Builder
	if planID > 0 {
		fmt.Fprintf(&b, "Plan #%d dry-run (no disk changes).\n", planID)
	} else {
		b.WriteString("Dry-run plan (not saved to database; no disk changes).\n")
	}
	writePlanParams(&b, p.Options, roots)
	writePlanCategoryBreakdown(&b, p.Result.Stats)
	writePlanSpaceLine(&b, p.Options.TargetRoot, p.Result.Stats.BytesToWrite)

	transfer := 0
	for _, op := range p.Result.Ops {
		if op.DstPath == "" {
			continue
		}
		fmt.Fprintf(&b, "  %s  %s → %s  [%s]\n", op.Op, op.SrcPath, op.DstPath, op.Category)
		transfer++
		if transfer >= 20 { // cap listed ops so large plans stay readable on a terminal
			remaining := 0
			for _, o := range p.Result.Ops {
				if o.DstPath != "" {
					remaining++
				}
			}
			if remaining > 20 {
				fmt.Fprintf(&b, "  … and %d more transfer operations\n", remaining-20)
			}
			break
		}
	}
	if transfer == 0 {
		b.WriteString("  (no transfer operations; only skips)\n")
	}
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

func writePlanParams(b *strings.Builder, opts plan.Options, roots map[int64]string) {
	fmt.Fprintf(b, "Parameters:\n")
	writeSourceRole(b, "organize", opts.SourceIDs, roots)
	fmt.Fprintf(b, "  archive:\n")
	fmt.Fprintf(b, "    %s\n", opts.TargetRoot)
	if len(opts.ArchiveSourceIDs) > 0 {
		writeSourceRole(b, "legacy archive sources", opts.ArchiveSourceIDs, roots)
	}
	fmt.Fprintf(b, "  mode=%s  target=%s\n", opts.Mode, opts.TargetRoot)
	fmt.Fprintf(b, "  layout=%s\n", opts.LayoutTpl)
	fmt.Fprintf(b, "  name=%s\n", opts.NameTpl)
	fmt.Fprintf(b, "  dup_policy=%s  unsorted_policy=%s\n",
		opts.DupPolicy, opts.UnsortedPolicy)
}

func writeSourceRole(
	b *strings.Builder,
	role string,
	ids []int64,
	roots map[int64]string,
) {
	fmt.Fprintf(b, "  %s:\n", role)
	if len(ids) == 0 {
		fmt.Fprintf(b, "    (none)\n")
		return
	}
	for _, id := range ids {
		if root := roots[id]; root != "" {
			fmt.Fprintf(b, "    #%d  %s\n", id, root)
			continue
		}
		fmt.Fprintf(b, "    #%d\n", id)
	}
}

func loadSourceRoots(ctx context.Context, db *storage.DB) (map[int64]string, error) {
	list, err := db.ListSources(ctx)
	if err != nil {
		return nil, fmt.Errorf("list sources: %w", err)
	}
	roots := make(map[int64]string, len(list))
	for _, src := range list {
		roots[src.ID] = src.RootPath
	}
	return roots, nil
}

func writePlanCategoryBreakdown(b *strings.Builder, s plan.Stats) {
	notCopied := s.SkipDup + s.AlreadyInArchive
	fmt.Fprintf(b, "By category (sum must equal total files=%d):\n", s.Total)
	fmt.Fprintf(b, "  dated structure:     %d\n", s.Dated)
	fmt.Fprintf(b, "  _unsorted/:          %d\n", s.Unsorted)
	fmt.Fprintf(b, "  _duplicates/:        %d\n", s.Duplicates)
	fmt.Fprintf(b, "  not copied:          %d\n", notCopied)
	fmt.Fprintf(b, "    keep-in-place dups: %d\n", s.SkipDup)
	fmt.Fprintf(b, "    already in archive: %d\n", s.AlreadyInArchive)
	fmt.Fprintf(b, "    confirmed by check: %d\n", s.ArchiveConfirmed)
	sum := s.Dated + s.Unsorted + s.Duplicates + notCopied
	fmt.Fprintf(b, "  category sum:        %d\n", sum)
	fmt.Fprintf(b, "  name collisions:     %d\n", s.CollisionsResolved)
	fmt.Fprintf(b, "  archive collisions:  %d\n", s.ArchiveCollisions)
}

func writePlanSpaceLine(b *strings.Builder, target string, need int64) {
	availStr := "unknown"
	if avail, err := plan.FreeBytes(target); err == nil {
		availStr = formatBytes(avail)
	}
	fmt.Fprintf(b, "Space: need %s / available %s\n", formatBytes(need), availStr)
}

func formatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func resolvePlanID(ctx context.Context, db *storage.DB, arg string) (int64, error) {
	if strings.TrimSpace(arg) == "" {
		p, err := db.LatestPlan(ctx)
		if err != nil {
			return 0, fmt.Errorf("latest plan: %w", err)
		}
		return p.ID, nil
	}
	id, err := strconv.ParseInt(arg, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid plan id %q: %w", arg, err)
	}
	return id, nil
}
