package scan

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/storage"
)

const (
	defaultBatchSize = 64
	// maxReadErrorSamples caps paths retained in Report; all failures are logged.
	maxReadErrorSamples = 8
	// mtimeTolerance matches exFAT/FAT32's 2-second mtime resolution.
	// Exact equality would false-positive every file on those volumes
	// as "changed".
	mtimeTolerance = 2 * time.Second
)

// Options configures a Scan. Zero values select sensible defaults.
type Options struct {
	// Workers is the metadata worker pool size. Zero means
	// media.DefaultExiftoolPoolSize() (runtime.NumCPU()).
	Workers int
	// BatchSize is how many file rows are committed per SQLite
	// transaction. Zero means defaultBatchSize.
	BatchSize int
	// Provider, when non-nil, is used instead of creating one via
	// media.NewProviderWithFallback. The caller retains ownership and
	// must Close it; Scan will not close an injected Provider.
	Provider media.Provider
	// ProgressOut receives live progress lines. Nil means os.Stderr.
	ProgressOut io.Writer
}

// Scanner reads and writes scan state in a database.
type Scanner struct {
	db *storage.DB
}

type mediaItem struct {
	absPath string
	relPath string
	kind    media.Kind
	size    int64
	mtime   time.Time
}

func NewScanner(db *storage.DB) *Scanner {
	return &Scanner{db: db}
}

// Scan registers root, walks media, and updates the state DB.
//
// Unchanged files (same rel_path, size, mtime within ±mtimeTolerance) skip
// metadata/hash work. Files in the index but not on disk are marked missing.
// An interrupt loses at most the last uncommitted batch.
func (s *Scanner) Scan(ctx context.Context, root string, opts Options) (Report, error) {
	start := time.Now()

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return Report{}, fmt.Errorf("resolve path %q: %w", root, err)
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return Report{}, fmt.Errorf("stat %q: %w", absRoot, err)
	}
	if !info.IsDir() {
		return Report{}, fmt.Errorf("scan path %q is not a directory", absRoot)
	}

	src, err := s.db.UpsertSource(ctx, absRoot)
	if err != nil {
		return Report{}, fmt.Errorf("register source: %w", err)
	}
	slog.Info("Source registered", slog.Int64("id", src.ID), slog.String("root", absRoot))

	provider, native, closeProvider, err := resolveProvider(opts)
	if err != nil {
		return Report{}, fmt.Errorf("open metadata provider: %w", err)
	}
	if closeProvider {
		defer func() {
			if cerr := provider.Close(); cerr != nil {
				slog.Warn("Failed to close metadata provider", slog.Any("error", cerr))
			}
		}()
	}

	prog := newProgress(opts.ProgressOut)
	prog.setPhase(phaseWalk)

	items, nonMedia, err := s.walkMedia(ctx, absRoot, prog)
	if err != nil {
		return Report{}, fmt.Errorf("walk source: %w", err)
	}
	prog.setTotal(int64(len(items)))
	prog.setPhase(phaseProcess)
	prog.startedAt = time.Now()

	workers := opts.Workers
	if workers <= 0 {
		workers = media.DefaultExiftoolPoolSize()
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = defaultBatchSize
	}

	report := Report{
		SourceID:       src.ID,
		RootPath:       absRoot,
		ByKind:         make(map[media.Kind]KindStats),
		BySource:       make(map[media.Source]SourceStats),
		NonMedia:       nonMedia,
		NativeFallback: native,
	}

	err = s.processFiles(ctx, provider, src.ID, items, workers, batchSize, prog, &report)
	if err != nil {
		return Report{}, fmt.Errorf("process files: %w", err)
	}

	err = s.hashDuplicateCandidates(ctx, workers, batchSize, prog, &report)
	if err != nil {
		return Report{}, fmt.Errorf("hash duplicate candidates: %w", err)
	}

	err = s.finishScan(ctx, src.ID, len(items), nonMedia, start, prog, &report)
	if err != nil {
		return Report{}, fmt.Errorf("finish scan: %w", err)
	}
	return report, nil
}

func (s *Scanner) walkMedia(ctx context.Context, absRoot string, prog *progress) ([]mediaItem, int, error) {
	var items []mediaItem
	nonMedia := 0

	err := filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("walk %q: %w", path, err)
		}
		if walkErr != nil {
			slog.Warn("Walk error", slog.String("path", path), slog.Any("error", walkErr))
			return nil // continue scanning
		}
		if d.IsDir() {
			return nil
		}

		kind, ok := media.Classify(d.Name())
		if !ok {
			nonMedia++
			return nil
		}

		info, err := d.Info()
		if err != nil {
			slog.Warn("Failed to stat media file during walk", slog.String("path", path), slog.Any("error", err))
			return nil
		}

		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			slog.Warn("Failed to resolve relative path", slog.String("path", path), slog.Any("error", err))
			return nil
		}

		items = append(items, mediaItem{
			absPath: path,
			relPath: rel,
			kind:    kind,
			size:    info.Size(),
			mtime:   info.ModTime(),
		})
		prog.addFound(1)
		return nil
	})
	if err != nil {
		return nil, 0, fmt.Errorf("walk %q: %w", absRoot, err)
	}
	return items, nonMedia, nil
}

func (s *Scanner) processFiles(
	ctx context.Context,
	provider media.Provider,
	sourceID int64,
	items []mediaItem,
	workers int,
	batchSize int,
	prog *progress,
	report *Report,
) error {
	index, err := s.db.LoadFileIndex(ctx, sourceID)
	if err != nil {
		return fmt.Errorf("load file index: %w", err)
	}

	seen := make(map[string]struct{}, len(items))
	toProcess := make([]mediaItem, 0, len(items))
	clearMissing := make([]string, 0)

	for _, item := range items {
		seen[item.relPath] = struct{}{}
		if entry, ok := index[item.relPath]; ok && fileUnchanged(item.size, item.mtime, entry) {
			report.SkippedUnchanged++
			prog.addSkipped(1)
			recordSkippedStats(report, item, entry)
			prog.fileDone(item.relPath, 0)
			if entry.Missing {
				// Reappearing unchanged files only need their missing flag cleared.
				clearMissing = append(clearMissing, item.relPath)
			}
			continue
		}
		toProcess = append(toProcess, item)
	}

	if err := s.db.ClearFilesMissing(ctx, sourceID, clearMissing); err != nil {
		return fmt.Errorf("clear missing files: %w", err)
	}

	if len(toProcess) > 0 {
		err = s.processChangedFiles(ctx, provider, sourceID, toProcess, workers, batchSize, prog, report)
		if err != nil {
			return fmt.Errorf("process changed files: %w", err)
		}
	}

	absent := make([]string, 0)
	for rel := range index {
		if _, ok := seen[rel]; !ok {
			absent = append(absent, rel)
		}
	}
	if _, err := s.db.MarkFilesMissing(ctx, sourceID, absent); err != nil {
		return fmt.Errorf("mark missing files: %w", err)
	}
	report.MarkedMissing = len(absent)
	return nil
}

func (s *Scanner) processChangedFiles(
	ctx context.Context,
	provider media.Provider,
	sourceID int64,
	items []mediaItem,
	workers int,
	batchSize int,
	prog *progress,
	report *Report,
) error {
	jobs := make(chan mediaItem)
	results := make(chan workResult, workers*2)

	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for item := range jobs {
				results <- processOne(ctx, provider, sourceID, item)
			}
		})
	}

	go func() {
		defer close(jobs)
		for _, item := range items {
			select {
			case <-ctx.Done():
				return
			case jobs <- item:
			}
		}
	}()

	go func() {
		wg.Wait()
		close(results)
	}()

	batch := make([]storage.FileRecord, 0, batchSize)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := s.db.UpsertFiles(ctx, batch); err != nil {
			return fmt.Errorf("upsert files: %w", err)
		}
		batch = batch[:0]
		return nil
	}

	for res := range results {
		applyWorkResult(prog, report, res)
		batch = append(batch, res.record)
		if len(batch) < batchSize {
			continue
		}
		if err := flush(); err != nil {
			// Keep workers from blocking on results after the writer returns.
			go drainWorkResults(results)
			return fmt.Errorf("write file batch: %w", err)
		}
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("process changed files: %w", err)
	}
	if err := flush(); err != nil {
		return fmt.Errorf("write file batch: %w", err)
	}
	return nil
}

func (s *Scanner) hashDuplicateCandidates(
	ctx context.Context,
	workers int,
	batchSize int,
	prog *progress,
	report *Report,
) error {
	candidates, err := s.db.ListFullHashCandidates(ctx)
	if err != nil {
		return fmt.Errorf("list full-hash candidates: %w", err)
	}
	if len(candidates) == 0 {
		slog.Info("No full-hash candidates")
		return nil
	}

	slog.Info("Computing full hashes for duplicate candidates", slog.Int("count", len(candidates)))
	prog.beginPhase(phaseHash, int64(len(candidates)))

	results := startFullHashWorkers(ctx, workers, candidates)
	err = s.collectFullHashes(ctx, batchSize, prog, report, results)
	if err != nil {
		return fmt.Errorf("collect full hashes: %w", err)
	}
	return nil
}

func (s *Scanner) collectFullHashes(
	ctx context.Context,
	batchSize int,
	prog *progress,
	report *Report,
	results <-chan fullHashResult,
) error {
	updates := make(map[int64]string, batchSize)
	flush := func() error {
		if len(updates) == 0 {
			return nil
		}
		if err := s.db.SetFullHashes(ctx, updates); err != nil {
			return fmt.Errorf("save full hashes: %w", err)
		}
		updates = make(map[int64]string, batchSize)
		return nil
	}

	for res := range results {
		err := applyFullHashResult(res, updates, batchSize, flush, report)
		if err != nil {
			// Keep workers from blocking on results after the writer returns.
			go drainFullHashResults(results)
			return fmt.Errorf("apply full hash: %w", err)
		}
		delta := int64(0)
		if res.readErr != nil {
			delta = 1
		}
		prog.fileDone(res.path, delta)
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("collect full hashes: %w", err)
	}
	err := flush()
	if err != nil {
		return fmt.Errorf("flush full hashes: %w", err)
	}
	return nil
}

func (s *Scanner) finishScan(
	ctx context.Context,
	sourceID int64,
	mediaCount int,
	nonMedia int,
	start time.Time,
	prog *progress,
	report *Report,
) error {
	if err := s.groupRelatedFiles(ctx, sourceID, report); err != nil {
		return fmt.Errorf("group related files: %w", err)
	}

	dupFiles, dupGroups, dupBytes, err := s.db.DuplicateStats(ctx)
	if err != nil {
		return fmt.Errorf("duplicate stats: %w", err)
	}
	report.DupFiles = dupFiles
	report.DupGroups = dupGroups
	report.DupBytes = dupBytes

	prog.finish()

	if err := s.db.MarkSourceScanned(ctx, sourceID, time.Now()); err != nil {
		return fmt.Errorf("mark source scanned: %w", err)
	}

	report.Duration = time.Since(start)
	slog.Info("Scan finished",
		slog.Int64("source_id", sourceID),
		slog.Int("media", mediaCount),
		slog.Int("non_media", nonMedia),
		slog.Int("skipped_unchanged", report.SkippedUnchanged),
		slog.Int("marked_missing", report.MarkedMissing),
		slog.Int("errors", report.ReadErrors),
		slog.Int("related_groups", report.RelatedGroups),
		slog.Int("dup_files", report.DupFiles),
		slog.Int("dup_groups", report.DupGroups),
		slog.Duration("duration", report.Duration),
	)
	return nil
}

func (s *Scanner) groupRelatedFiles(ctx context.Context, sourceID int64, report *Report) error {
	files, err := s.db.ListFilesBySource(ctx, sourceID)
	if err != nil {
		return fmt.Errorf("list source files: %w", err)
	}
	groups := proposeRelatedGroups(files)
	if err := s.db.ReplaceRelatedGroupsForSource(ctx, sourceID, groups); err != nil {
		return fmt.Errorf("replace related groups: %w", err)
	}
	report.RelatedGroups = len(groups)
	slog.Info("Related file groups rebuilt",
		slog.Int64("source_id", sourceID),
		slog.Int("groups", len(groups)),
	)
	return nil
}

func resolveProvider(opts Options) (provider media.Provider, native bool, closeProvider bool, err error) {
	if opts.Provider != nil {
		return opts.Provider, false, false, nil
	}
	poolSize := opts.Workers
	if poolSize <= 0 {
		poolSize = media.DefaultExiftoolPoolSize()
	}
	provider, native, err = media.NewProviderWithFallback(poolSize)
	if err != nil {
		return nil, false, false, fmt.Errorf("create metadata provider: %w", err)
	}
	return provider, native, true, nil
}
