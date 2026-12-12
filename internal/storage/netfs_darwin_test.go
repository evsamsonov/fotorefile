//go:build darwin

package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsNetworkFilesystemName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{name: "nfs", want: true},
		{name: "smbfs", want: true},
		{name: "afpfs", want: true},
		{name: "webdav", want: true},
		{name: "ftp", want: true},
		{name: "apfs", want: false},
		{name: "hfs", want: false},
		{name: "exfat", want: false},
		{name: "", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isNetworkFilesystemName(tt.name))
		})
	}
}
