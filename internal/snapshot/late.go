package snapshot

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/jymchng/onlybash/internal/disk"
)

// changedAfter are the names below root that changed after over and by now. A
// turn is over before its files are read, so in between a person can edit one:
// that is not to be thrown away as the turn's. Both times are fileClock's; a time
// later than now is that of a disk with another clock, which says nothing. On a
// virtual machine whose processors' clocks differ, a file that the turn wrote in
// its last 0.1 s can be among them: then a rewind asks once too often.
func changedAfter(root string, names map[string]change, over, now time.Time) []string {
	in := func(fi fs.FileInfo) bool {
		at := disk.ChangeTime(fi)
		return at.After(over) && !at.After(now)
	}
	var late []string
	folders := map[string]bool{}
	for name := range names {
		if fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name))); err == nil {
			if in(fi) {
				late = append(late, name)
			}
			continue
		}
		// It is gone: the folder it was in knows when.
		for dir := path.Dir(name); ; dir = path.Dir(dir) {
			known, ok := folders[dir]
			if !ok {
				fi, err := os.Lstat(filepath.Join(root, filepath.FromSlash(dir)))
				if err != nil && dir != "." && dir != "/" {
					continue
				}
				known = err == nil && in(fi)
				folders[dir] = known
			}
			if known {
				late = append(late, name)
			}
			break
		}
	}
	slices.Sort(late)
	return late
}

// fileClock is the time that a file written now gets. It can differ from
// time.Now by many milliseconds, so the times of files are compared with it.
// It is zero when nothing can be written: then nothing counts as late.
func (m *Manager) fileClock() time.Time {
	f, err := os.CreateTemp(filepath.Join(m.dir, "snapshots"), "clock-*.tmp")
	if err != nil {
		return time.Time{}
	}
	defer os.Remove(f.Name())
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return time.Time{}
	}
	return disk.ChangeTime(fi)
}
