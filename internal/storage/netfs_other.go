//go:build !unix

package storage

// requireLocalFilesystem is a no-op where filesystem types are not classified.
func requireLocalFilesystem(string) error {
	return nil
}
