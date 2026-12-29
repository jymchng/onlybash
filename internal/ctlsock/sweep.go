package ctlsock

import (
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Sweep removes the sockets that nobody serves any more: those of a daemon that
// was killed. Of a socket that is younger than an hour nothing is said, as another
// daemon may just be opening it.
func Sweep(now time.Time) (removed int) {
	paths, _ := filepath.Glob(filepath.Join(Dir(), "ses_*.sock"))
	for _, path := range paths {
		fi, err := os.Lstat(path)
		if err != nil || fi.Mode()&fs.ModeSocket == 0 || now.Sub(fi.ModTime()) < time.Hour {
			continue
		}
		c, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			_ = c.Close()
			continue
		}
		if errors.Is(err, syscall.ECONNREFUSED) && os.Remove(path) == nil {
			removed++
		}
	}
	return removed
}
