//go:build !windows

package memory

import (
	"io/fs"
	"os"
	"syscall"
)

// othersWrite reports whether somebody beside this user and the
// administrator can write what info describes. A group that has the number
// of the user is the user's alone, as most Linux systems make it.
func othersWrite(info fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return true
	}
	me := uint32(os.Getuid())
	if st.Uid != me && st.Uid != 0 {
		return true
	}
	mode := info.Mode().Perm()
	return mode&0o002 != 0 || mode&0o020 != 0 && st.Gid != 0 && st.Gid != me
}
