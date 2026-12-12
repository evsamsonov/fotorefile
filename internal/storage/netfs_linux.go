//go:build linux

package storage

import "golang.org/x/sys/unix"

// Filesystem magic numbers from statfs(2) and the kernel's magic.h. x/sys/unix
// does not export all of them, so they stay local to this check.
const (
	magicNFS  = 0x6969     // NFS
	magicSMB  = 0x517B     // SMB (old smbfs)
	magicCIFS = 0xFF534D42 // CIFS
	magicSMB2 = 0xFE534D42 // SMB2
)

// networkFilesystemName returns the filesystem type when the kernel reports it
// as a network filesystem, or "" for a local one.
func networkFilesystemName(st *unix.Statfs_t) string {
	return isNetworkFilesystemMagic(st.Type)
}

func isNetworkFilesystemMagic(magic int64) string {
	switch magic {
	case magicNFS:
		return "nfs"
	case magicSMB:
		return "smb"
	case magicCIFS:
		return "cifs"
	case magicSMB2:
		return "smb2"
	}
	return ""
}
