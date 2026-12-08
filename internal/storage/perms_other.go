//go:build !unix

package storage

// chmodDatabase is a no-op where POSIX modes do not apply.
func chmodDatabase(string) error {
	return nil
}
