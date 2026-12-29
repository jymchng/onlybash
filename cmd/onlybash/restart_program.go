package main

import (
	"os"
	"sync"
)

// programFile is the file this program was started from, as it was then.
type programFile struct {
	path string
	info os.FileInfo
}

var startedProgram = sync.OnceValue(func() (p programFile) {
	path, err := os.Executable()
	if err != nil {
		return p
	}
	if info, err := os.Stat(path); err == nil {
		p.path, p.info = path, info
	}
	return p
})

// newProgram reports whether another file stands there now: an update.
func newProgram() bool { return startedProgram().changed() }

func (p programFile) changed() bool {
	if p.info == nil {
		return false
	}
	now, err := os.Stat(p.path)
	return err == nil && now.Mode().IsRegular() && now.Size() > 0 &&
		(!os.SameFile(now, p.info) || now.Size() != p.info.Size() || !now.ModTime().Equal(p.info.ModTime()))
}
