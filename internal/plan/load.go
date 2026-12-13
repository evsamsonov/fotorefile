package plan

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/evsamsonov/fotorefile/internal/storage"
	"github.com/evsamsonov/fotorefile/internal/template"
)

// LoadFiles loads non-missing rows for organizing and archive sources and
// converts them to File values suitable for Build. Archive files are included
// so Build can exclude content already present in the reference archive.
func LoadFiles(ctx context.Context, db *storage.DB, sourceIDs, archiveSourceIDs []int64) ([]File, error) {
	seen := make(map[int64]bool, len(sourceIDs)+len(archiveSourceIDs))
	ids := make([]int64, 0, len(sourceIDs)+len(archiveSourceIDs))
	for _, id := range sourceIDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, id := range archiveSourceIDs {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no source IDs to load")
	}

	out := make([]File, 0)
	for _, id := range ids {
		src, err := db.GetSource(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("get source: %w", err)
		}
		recs, err := db.ListFilesBySource(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("list files: %w", err)
		}
		out = append(out, FilesFromRecords(src.RootPath, recs)...)
	}
	return out, nil
}

func FilesFromRecords(rootPath string, recs []storage.FileRecord) []File {
	out := make([]File, 0, len(recs))
	for _, r := range recs {
		out = append(out, File{
			ID:            r.ID,
			SourceID:      r.SourceID,
			AbsPath:       filepath.Join(rootPath, filepath.FromSlash(r.RelPath)),
			RelPath:       r.RelPath,
			Parent:        sourceParent(rootPath, r.RelPath),
			Size:          r.Size,
			Kind:          r.Kind,
			TakenAt:       r.TakenAt,
			TakenAtSource: r.TakenAtSource,
			Reliable:      r.Reliable,
			FullHash:      r.FullHash,
			GroupID:       r.GroupID,
			HasSubSecond:  r.TakenAt.Nanosecond() != 0, // no DB column; non-zero ns is a weak proxy
		})
	}
	return out
}

// sourceParent returns the sanitized immediate folder name for relPath, or the
// source root's basename for files at the root.
func sourceParent(rootPath, relPath string) string {
	rel := filepath.FromSlash(relPath)
	dir := filepath.Dir(rel)
	parent := filepath.Base(dir)
	if dir == "." || parent == "." {
		parent = filepath.Base(filepath.Clean(rootPath))
	}
	parent = template.SanitizeToken(parent)
	if parent == "" {
		return "root"
	}
	return parent
}
