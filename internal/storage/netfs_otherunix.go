//go:build unix && !darwin && !linux

package storage

import "golang.org/x/sys/unix"

// networkFilesystemName has no portable classification on other unix systems.
func networkFilesystemName(*unix.Statfs_t) string {
	return ""
}
