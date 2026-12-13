//go:build darwin

package storage

import "golang.org/x/sys/unix"

// networkFilesystemName returns the filesystem type when Darwin reports it as a
// network filesystem, or "" for a local one.
func networkFilesystemName(st *unix.Statfs_t) string {
	name := fstypename(st)
	if isNetworkFilesystemName(name) {
		return name
	}
	return ""
}

// fstypename decodes the NUL-terminated filesystem type name.
func fstypename(st *unix.Statfs_t) string {
	buf := make([]byte, 0, len(st.Fstypename))
	for _, c := range st.Fstypename {
		if c == 0 {
			break
		}
		buf = append(buf, byte(c))
	}
	return string(buf)
}

func isNetworkFilesystemName(name string) bool {
	switch name {
	case "nfs", "smbfs", "afpfs", "webdav", "ftp":
		return true
	}
	return false
}
