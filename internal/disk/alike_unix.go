//go:build linux || darwin

package disk

import (
	"bytes"
	"io/fs"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// alike makes tmp like old, so that it can take its place, and reports
// whether it is: one name, the same owner and group, the same extended
// attributes (on Linux access lists are some).
func alike(tmp, old *os.File, fi fs.FileInfo) bool {
	was, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || was.Nlink != 1 {
		return false
	}
	ti, err := tmp.Stat()
	if err != nil {
		return false
	}
	if is, ok := ti.Sys().(*syscall.Stat_t); !ok || (is.Uid != was.Uid || is.Gid != was.Gid) && tmp.Chown(int(was.Uid), int(was.Gid)) != nil {
		return false
	}
	a, ok := attributes(old)
	if !ok {
		return false
	}
	b, ok := attributes(tmp)
	if !ok || len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || !bytes.Equal(v, w) {
			return false
		}
	}
	return true
}

func attributes(f *os.File) (map[string][]byte, bool) {
	fd := int(f.Fd())
	n, err := unix.Flistxattr(fd, nil)
	if err == unix.ENOTSUP {
		return nil, true
	}
	if err != nil {
		return nil, false
	}
	names := make([]byte, n)
	if n > 0 {
		if n, err = unix.Flistxattr(fd, names); err != nil {
			return nil, false
		}
	}
	out := map[string][]byte{}
	for name := range bytes.SplitSeq(names[:n], []byte{0}) {
		if len(name) == 0 {
			continue
		}
		size, err := unix.Fgetxattr(fd, string(name), nil)
		if err != nil {
			return nil, false
		}
		v := make([]byte, size)
		if size > 0 {
			if size, err = unix.Fgetxattr(fd, string(name), v); err != nil {
				return nil, false
			}
		}
		out[string(name)] = v[:size]
	}
	return out, true
}

func rename(d Dir, tmp, name string, _, _ *os.File) error { return d.Rename(tmp, name) }
