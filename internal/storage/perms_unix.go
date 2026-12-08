//go:build unix

package storage

import (
	"fmt"
	"os"
)

// chmodDatabase restricts the state database to the owner: it holds absolute
// paths of the user's disks, which are not public information. chmod rather
// than the create mode alone also covers databases created by older versions.
func chmodDatabase(path string) error {
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("restrict database file %q to owner: %w", path, err)
	}
	return nil
}
