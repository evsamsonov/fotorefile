package apply

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// moveChangedCopyAside moves a changed archive copy into _conflicts/<time>/<rel>
// so the incoming file can take its place without overwriting or losing data.
func moveChangedCopyAside(rootPath, rel string) (string, error) {
	timestamp := time.Now().UTC().Format("20060102T150405Z")
	baseRel := filepath.ToSlash(filepath.Join("_conflicts", timestamp, filepath.FromSlash(rel)))
	oldRel := filepath.FromSlash(rel)

	for attempt := range 1000 {
		conflictRel := baseRel
		if attempt > 0 {
			ext := filepath.Ext(baseRel)
			stem := baseRel[:len(baseRel)-len(ext)]
			conflictRel = fmt.Sprintf("%s-%d%s", stem, attempt, ext)
		}
		err := renameRootedNoReplace(rootPath, oldRel, filepath.FromSlash(conflictRel))
		if err == nil {
			return conflictRel, nil
		}
		if errors.Is(err, ErrExists) {
			continue
		}
		return "", fmt.Errorf("move changed copy to %q: %w", conflictRel, err)
	}
	return "", fmt.Errorf("could not choose conflict path for %q", rel)
}

// restoreChangedCopy rolls back a conflict rename when the inventory status
// update fails, keeping the changed file at its original path for retry.
func restoreChangedCopy(rootPath, rel, conflictRel string) error {
	if err := renameRootedNoReplace(rootPath, filepath.FromSlash(conflictRel), filepath.FromSlash(rel)); err != nil {
		return fmt.Errorf("rename %q back to %q: %w", conflictRel, rel, err)
	}
	return nil
}
