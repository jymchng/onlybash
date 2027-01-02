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

// ownedLike reports whether what info describes belongs to this user, the
// administrator, or the owner of home, which may be nil.
func ownedLike(info, home fs.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	if st.Uid == uint32(os.Getuid()) || st.Uid == 0 {
		return true
	}
	if home == nil {
		return false
	}
	of, ok := home.Sys().(*syscall.Stat_t)
	return ok && st.Uid == of.Uid
}
