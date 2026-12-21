// Package plan builds an organize plan over scanned files: destination
// paths, duplicate handling, unsorted policy, group integrity, and
// name-collision resolution. Prepare/Build do not modify the database
// or the filesystem. WritableBytes may stat paths so same-volume renames
// are not counted as bytes written.
package plan

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/evsamsonov/fotorefile/internal/media"
	"github.com/evsamsonov/fotorefile/internal/template"
)

type Mode string

const (
	ModeCopy Mode = "copy"
	ModeMove Mode = "move"
)

// DupPolicy controls non-canonical duplicates in ModeMove.
// In ModeCopy duplicates are never transferred (skip), regardless of policy.
type DupPolicy string

const (
	DupKeepInPlace      DupPolicy = "keep-in-place"
	DupMoveToDuplicates DupPolicy = "move-to-duplicates"
)

// UnsortedPolicy applies when File.Reliable is false.
type UnsortedPolicy string

const (
	UnsortedDir      UnsortedPolicy = "unsorted-dir"
	UnsortedParent   UnsortedPolicy = "unsorted-parent"
	UnsortedUseMtime UnsortedPolicy = "use-mtime-as-date"
)

// OpKind matches operations.op in the state database.
type OpKind string

const (
	OpCopy    OpKind = "copy"
	OpMove    OpKind = "move"
	OpMoveDup OpKind = "move_dup"
	OpSkipDup OpKind = "skip_dup"
)

// Category classifies why an operation exists (summary / TSV).
type Category string

const (
	CategoryDated            Category = "dated"
	CategoryUnsorted         Category = "unsorted"
	CategoryDuplicates       Category = "duplicates"
	CategoryAlreadyInArchive Category = "already_in_archive"
	CategorySkipDup          Category = "skip_dup"
)

// Options configures Build. SourceIDs are the media roots being organized;
// ArchiveHashes are full hashes confirmed in the archive inventory,
// ArchivePaths are occupied archive paths relative to TargetRoot, and the
// legacy ArchiveSourceIDs field remains for existing callers.
type Options struct {
	TargetRoot       string
	Mode             Mode
	LayoutTpl        string
	NameTpl          string
	DupPolicy        DupPolicy
	UnsortedPolicy   UnsortedPolicy
	SourceIDs        []int64
	ArchiveSourceIDs []int64
	ArchiveHashes    map[string]bool
	ArchivePaths     []string
}

// AbsPath is the absolute source path (root + rel). HasSubSecond reports
// whether TakenAt carries a real sub-second component from metadata; when
// false, TakenAt.Nanosecond() may still be used as a weak signal.
type File struct {
	ID       int64
	SourceID int64
	AbsPath  string
	RelPath  string
	// Parent is the immediate source folder name, or the source root's
	// basename for files at the root. Sanitized for filesystem use.
	Parent        string
	Size          int64
	Kind          string
	TakenAt       time.Time
	TakenAtSource string
	Reliable      bool
	FullHash      string
	GroupID       int64
	HasSubSecond  bool
}

// PlannedOp is one planned filesystem action (or an explicit skip).
type PlannedOp struct {
	FileID   int64
	SrcPath  string
	DstPath  string
	Op       OpKind
	Category Category
}

// Every file from organizing sources is counted in exactly one category bucket.
type Stats struct {
	Total              int
	Dated              int
	Unsorted           int
	Duplicates         int
	SkipDup            int
	AlreadyInArchive   int
	ArchiveConfirmed   int
	CollisionsResolved int
	ArchiveCollisions  int
	BytesToWrite       int64
}

type Result struct {
	Ops   []PlannedOp
	Stats Stats
}

func Build(files []File, opts Options) (Result, error) {
	if err := validateOptions(opts); err != nil {
		return Result{}, err
	}

	archiveHashes := archiveHashSet(files, opts)
	organizing := organizingFiles(files, toIDSet(opts.SourceIDs))

	canonical := pickCanonicals(organizing)

	ops := make([]PlannedOp, 0, len(organizing))
	placeable := make([]File, 0, len(organizing))
	sizes := make(map[int64]int64, len(organizing))
	archiveConfirmed := 0
	for _, f := range organizing {
		sizes[f.ID] = f.Size
		if archiveHit(f, opts.ArchiveHashes) {
			archiveConfirmed++
		}
	}

	// A related group stays in one directory. Archive and duplicate policies
	// apply to a whole cluster only when every member qualifies; a mixed
	// cluster is laid out together.
	for _, members := range clusterByGroup(organizing) {
		switch {
		case allMatch(members, func(f File) bool { return archiveHit(f, archiveHashes) }):
			for _, f := range members {
				ops = append(ops, PlannedOp{
					FileID:   f.ID,
					SrcPath:  f.AbsPath,
					Op:       OpSkipDup,
					Category: CategoryAlreadyInArchive,
				})
			}
		case allMatch(members, func(f File) bool { return nonCanonical(f, canonical) }):
			for _, f := range members {
				op, cat, dst := duplicateOp(f, opts)
				ops = append(ops, PlannedOp{
					FileID:   f.ID,
					SrcPath:  f.AbsPath,
					DstPath:  dst,
					Op:       op,
					Category: cat,
				})
			}
		default:
			placeable = append(placeable, members...)
		}
	}

	placed, err := assignDestinations(placeable, opts)
	if err != nil {
		return Result{}, err
	}
	// Duplicate move targets under _duplicates/ also participate in
	// case-insensitive collision resolution with dated/unsorted paths.
	dupPlaced := duplicatePlaced(ops, organizing)
	allPlaced := make([]placedFile, 0, len(placed)+len(dupPlaced))
	allPlaced = append(allPlaced, placed...)
	allPlaced = append(allPlaced, dupPlaced...)
	allPlaced = append(allPlaced, reservedDestinations(allPlaced, opts)...)
	collisions, archiveCollisions, err := resolveCollisions(allPlaced)
	if err != nil {
		return Result{}, err
	}

	for _, p := range allPlaced {
		if p.reserved {
			continue
		}
		if p.op.Category == CategoryDuplicates {
			replaceOp(&ops, p.op)
			continue
		}
		ops = append(ops, p.op)
	}

	for _, op := range ops {
		if err := ensureWithinTarget(opts.TargetRoot, op.DstPath); err != nil {
			return Result{}, err
		}
	}

	sort.SliceStable(ops, func(i, j int) bool {
		if ops[i].SrcPath != ops[j].SrcPath {
			return ops[i].SrcPath < ops[j].SrcPath
		}
		return ops[i].FileID < ops[j].FileID
	})

	stats := Summarize(ops, sizes, collisions)
	stats.ArchiveConfirmed = archiveConfirmed
	stats.ArchiveCollisions = archiveCollisions
	return Result{
		Ops:   ops,
		Stats: stats,
	}, nil
}

// reservedDestinations models occupied archive paths as collision participants:
// inventory rows with a known path and files already present at a planned
// destination. The cheap Lstat catches files the inventory has not seen yet.
func reservedDestinations(placed []placedFile, opts Options) []placedFile {
	seen := make(map[string]bool)
	var out []placedFile
	add := func(path string) {
		if path == "" {
			return
		}
		key := pathKey(path)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, placedFile{
			op:       PlannedOp{DstPath: path},
			reserved: true,
		})
	}
	for _, rel := range opts.ArchivePaths {
		add(filepath.Join(opts.TargetRoot, filepath.FromSlash(rel)))
	}
	for _, p := range placed {
		if p.op.DstPath == "" {
			continue
		}
		if _, err := os.Lstat(p.op.DstPath); err == nil {
			add(p.op.DstPath)
		}
	}
	return out
}

func archiveHashSet(files []File, opts Options) map[string]bool {
	out := collectArchiveHashes(files, toIDSet(opts.ArchiveSourceIDs))
	for h := range opts.ArchiveHashes {
		out[h] = true
	}
	return out
}

func organizingFiles(files []File, sourceSet map[int64]bool) []File {
	out := make([]File, 0, len(files))
	for _, f := range files {
		if sourceSet[f.SourceID] {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].AbsPath < out[j].AbsPath
	}) // stable order makes canonical picks and output reproducible
	return out
}

func duplicatePlaced(ops []PlannedOp, files []File) []placedFile {
	byID := make(map[int64]File, len(files))
	for _, f := range files {
		byID[f.ID] = f
	}
	out := make([]placedFile, 0)
	for _, op := range ops {
		if op.Category != CategoryDuplicates || op.DstPath == "" {
			continue
		}
		out = append(out, placedFile{file: byID[op.FileID], op: op})
	}
	return out
}

func archiveHit(f File, archiveHashes map[string]bool) bool {
	return f.FullHash != "" && archiveHashes[f.FullHash]
}

func nonCanonical(f File, canonical map[string]int64) bool {
	if f.FullHash == "" {
		return false
	}
	canonID, dupGroup := canonical[f.FullHash]
	return dupGroup && canonID != f.ID
}

func allMatch(members []File, pred func(File) bool) bool {
	for _, f := range members {
		if !pred(f) {
			return false
		}
	}
	return true
}

func ensureWithinTarget(root, dst string) error {
	if dst == "" {
		return nil
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(dst))
	if err != nil {
		return fmt.Errorf("destination %q: %w", dst, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("destination %q is outside target %q", dst, root)
	}
	return nil
}

func replaceOp(ops *[]PlannedOp, updated PlannedOp) {
	for i := range *ops {
		if (*ops)[i].FileID == updated.FileID {
			(*ops)[i] = updated
			return
		}
	}
}

func validateOptions(opts Options) error {
	if opts.TargetRoot == "" {
		return fmt.Errorf("target root is empty")
	}
	switch opts.Mode {
	case ModeCopy, ModeMove:
	default:
		return fmt.Errorf("invalid mode %q", opts.Mode)
	}
	layout := opts.LayoutTpl
	if layout == "" {
		layout = template.DefaultStructure
	}
	name := opts.NameTpl
	if name == "" {
		name = template.DefaultName
	}
	if err := template.Validate(layout, template.KindPath); err != nil {
		return fmt.Errorf("layout template: %w", err)
	}
	if err := template.Validate(name, template.KindName); err != nil {
		return fmt.Errorf("name template: %w", err)
	}
	switch opts.UnsortedPolicy {
	case "", UnsortedDir, UnsortedParent, UnsortedUseMtime:
	default:
		return fmt.Errorf("invalid unsorted policy %q", opts.UnsortedPolicy)
	}
	if opts.Mode == ModeMove {
		switch opts.DupPolicy {
		case DupKeepInPlace, DupMoveToDuplicates:
		default:
			return fmt.Errorf("invalid dup policy %q", opts.DupPolicy)
		}
	}
	if len(opts.SourceIDs) == 0 {
		return fmt.Errorf("no source IDs")
	}
	// A source listed as its own archive matches every hashed file against itself.
	if overlap := overlappingIDs(opts.SourceIDs, opts.ArchiveSourceIDs); len(overlap) > 0 {
		return fmt.Errorf("source and archive-source overlap: %v", overlap)
	}
	return nil
}

func overlappingIDs(a, b []int64) []int64 {
	set := toIDSet(a)
	var out []int64
	seen := make(map[int64]bool)
	for _, id := range b {
		if set[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

func toIDSet(ids []int64) map[int64]bool {
	m := make(map[int64]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func collectArchiveHashes(files []File, archiveSet map[int64]bool) map[string]bool {
	out := make(map[string]bool)
	for _, f := range files {
		if archiveSet[f.SourceID] && f.FullHash != "" {
			out[f.FullHash] = true
		}
	}
	return out
}

func duplicateOp(f File, opts Options) (OpKind, Category, string) {
	if opts.Mode == ModeCopy || opts.DupPolicy == DupKeepInPlace {
		return OpSkipDup, CategorySkipDup, ""
	}
	dst := filepath.Join(opts.TargetRoot, "_duplicates", filepath.FromSlash(f.RelPath))
	return OpMoveDup, CategoryDuplicates, dst
}

func Summarize(ops []PlannedOp, sizes map[int64]int64, collisions int) Stats {
	var s Stats
	s.Total = len(ops)
	s.CollisionsResolved = collisions
	for _, op := range ops {
		switch op.Category {
		case CategoryDated:
			s.Dated++
		case CategoryUnsorted:
			s.Unsorted++
		case CategoryDuplicates:
			s.Duplicates++
		case CategoryAlreadyInArchive:
			s.AlreadyInArchive++
		case CategorySkipDup:
			s.SkipDup++
		}
	}
	s.BytesToWrite = WritableBytes(ops, sizes)
	return s
}

// WritableBytes is the number of bytes apply will write. Same-volume moves
// are renames and contribute nothing. When the volume cannot be determined,
// the file size is counted.
func WritableBytes(ops []PlannedOp, sizes map[int64]int64) int64 {
	var n int64
	for _, op := range ops {
		switch op.Op {
		case OpCopy:
			n += sizes[op.FileID]
		case OpMove, OpMoveDup:
			same, err := sameVolume(op.SrcPath, op.DstPath)
			if err != nil || !same {
				n += sizes[op.FileID]
			}
		}
	}
	return n
}

func layoutTpl(opts Options) string {
	if opts.LayoutTpl == "" {
		return template.DefaultStructure
	}
	return opts.LayoutTpl
}

func nameTpl(opts Options) string {
	if opts.NameTpl == "" {
		return template.DefaultName
	}
	return opts.NameTpl
}

func unsortedPolicy(opts Options) UnsortedPolicy {
	if opts.UnsortedPolicy == "" {
		return UnsortedUseMtime
	}
	return opts.UnsortedPolicy
}

func transferOp(mode Mode) OpKind {
	if mode == ModeCopy {
		return OpCopy
	}
	return OpMove
}

func originalBasename(relPath string) string {
	base := filepath.Base(relPath)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func fileExt(relPath string) string {
	return filepath.Ext(filepath.Base(relPath))
}

// hasUsableSubSecond reports whether the capture time carries sub-second
// precision. An mtime has nanoseconds set by the filesystem, not by the camera,
// so using them would make collision suffixes depend on the scanning machine.
func hasUsableSubSecond(f File) bool {
	if media.Source(f.TakenAtSource) == media.SourceMtime {
		return false
	}
	return f.HasSubSecond || f.TakenAt.Nanosecond() != 0
}

func mediaSourceRank(src string) int {
	// Higher rank = richer taken-at source (EXIF/video > filename > mtime).
	switch media.Source(src) {
	case media.SourceEXIF, media.SourceVideo:
		return 3
	case media.SourceFilename:
		return 2
	case media.SourceMtime:
		return 1
	default:
		return 0
	}
}
