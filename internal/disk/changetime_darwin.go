package disk

import (
	"io/fs"
	"syscall"
	"time"
)

// ChangeTime is when a file was last written, renamed or given another mode:
// unlike its own time, no program sets it.
func ChangeTime(fi fs.FileInfo) time.Time {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return time.Unix(int64(st.Ctimespec.Sec), int64(st.Ctimespec.Nsec))
	}
	return fi.ModTime()
}
