//go:build linux

package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsNetworkFilesystemMagic(t *testing.T) {
	tests := []struct {
		name  string
		magic int64
		want  string
	}{
		{name: "nfs", magic: 0x6969, want: "nfs"},
		{name: "cifs", magic: 0xFF534D42, want: "cifs"},
		{name: "smb2", magic: 0xFE534D42, want: "smb2"},
		{name: "smb", magic: 0x517B, want: "smb"},
		{name: "ext4", magic: 0xEF53, want: ""},
		{name: "tmpfs", magic: 0x01021994, want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isNetworkFilesystemMagic(tt.magic))
		})
	}
}
