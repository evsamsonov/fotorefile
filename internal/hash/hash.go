// Package hash implements content hashing used for duplicate detection.
//
// Partial hashes are cheap fingerprints computed for every scanned media
// file; full SHA-256 is computed lazily only for (size, partial_hash)
// collision candidates.
package hash

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
)

// PartialWindow is the head/tail window size for partial hashing (64 KiB).
const PartialWindow = 64 * 1024

// PartialHash returns the lowercase hex SHA-256 of first 64 KiB || last 64 KiB
// || little-endian uint64 size. Between 64 KiB and 128 KiB the windows overlap;
// that is intentional.
func PartialHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open file %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("stat file %q: %w", path, err)
	}
	return PartialHashReader(f, info.Size())
}

// PartialHashReader computes the partial hash from an already-open reader
// positioned at the start of the file. size must match the readable length.
func PartialHashReader(r io.ReadSeeker, size int64) (string, error) {
	if size < 0 {
		return "", fmt.Errorf("negative file size %d", size)
	}

	var first, last []byte
	switch {
	case size == 0:
	case size <= PartialWindow:
		buf := make([]byte, size)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", fmt.Errorf("read file for partial hash: %w", err)
		}
		first = buf
	case size <= 2*PartialWindow:
		buf := make([]byte, size)
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", fmt.Errorf("read file for partial hash: %w", err)
		}
		first = buf[:PartialWindow]
		last = buf[size-PartialWindow:]
	default:
		first = make([]byte, PartialWindow)
		if _, err := io.ReadFull(r, first); err != nil {
			return "", fmt.Errorf("read first %d bytes: %w", PartialWindow, err)
		}
		if _, err := r.Seek(-PartialWindow, io.SeekEnd); err != nil {
			return "", fmt.Errorf("seek to last %d bytes: %w", PartialWindow, err)
		}
		last = make([]byte, PartialWindow)
		if _, err := io.ReadFull(r, last); err != nil {
			return "", fmt.Errorf("read last %d bytes: %w", PartialWindow, err)
		}
	}

	h := sha256.New()
	_, _ = h.Write(first)
	_, _ = h.Write(last)
	var sizeLE [8]byte
	binary.LittleEndian.PutUint64(sizeLE[:], uint64(size))
	_, _ = h.Write(sizeLE[:])
	return hex.EncodeToString(h.Sum(nil)), nil
}

// FullHash returns the lowercase hex SHA-256 of the entire file.
func FullHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open file: %w", err)
	}
	defer func() { _ = f.Close() }()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %q: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
