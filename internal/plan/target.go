package plan

import (
	"fmt"
	"os"
	"path/filepath"
)

// EnsureTargetWritable creates targetRoot if needed and verifies it is a
// writable directory. It does not modify media files.
func EnsureTargetWritable(targetRoot string) error {
	if targetRoot == "" {
		return fmt.Errorf("target root is empty")
	}
	abs, err := filepath.Abs(targetRoot)
	if err != nil {
		return fmt.Errorf("target path: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil { //nolint:gosec // archive directories are meant to be browsable
		return fmt.Errorf("create target directory %q: %w", abs, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("stat target %q: %w", abs, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("target %q is not a directory", abs)
	}

	probe := filepath.Join(abs, ".fotorefile-write-probe")
	f, err := os.OpenFile(probe, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600) // exclusive create; no clobber
	if err != nil {
		return fmt.Errorf("target %q is not writable: %w", abs, err)
	}
	_ = f.Close()
	if err := os.Remove(probe); err != nil {
		return fmt.Errorf("cleanup write probe in %q: %w", abs, err)
	}
	return nil
}
