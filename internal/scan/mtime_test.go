package scan

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/evsamsonov/fotorefile/internal/storage"
)

func TestFileUnchanged_MtimeTolerance(t *testing.T) {
	base := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	entry := storage.FileIndexEntry{Size: 100, Mtime: base}

	cases := []struct {
		name  string
		size  int64
		mtime time.Time
		want  bool
	}{
		{"exact match", 100, base, true},
		{"mtime +2s", 100, base.Add(2 * time.Second), true},
		{"mtime -2s", 100, base.Add(-2 * time.Second), true},
		{"mtime +2s+1ns", 100, base.Add(2*time.Second + time.Nanosecond), false},
		{"size differs", 101, base, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, fileUnchanged(tc.size, tc.mtime, entry))
		})
	}
}
