package main

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
)

// programFile is the file this program was started from, as it was then.
type programFile struct {
	path string
	link string // as it was typed, when that is a link to path: an update may move it
	info os.FileInfo
}

var startedProgram = sync.OnceValue(func() (p programFile) {
	path, err := os.Executable()
	if err != nil {
		return p
	}
	if info, err := os.Stat(path); err == nil {
		p.path, p.info = path, info
		p.link = linkTo(os.Args[0], info)
	}
	return p
})

// linkTo is the link that name, a program's first argument, was found by;
// "" when it is none, or leads to another file than info.
func linkTo(name string, info os.FileInfo) string {
	found, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	if found, err = filepath.Abs(found); err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(found); err != nil || real == found {
		return ""
	}
	if now, err := os.Stat(found); err != nil || !os.SameFile(now, info) {
		return ""
	}
	return found
}

// now is where the program is started from now.
func (p programFile) now() string { return cmp.Or(p.link, p.path) }

// newProgram reports whether another file stands there now: an update.
func newProgram() bool { return startedProgram().changed() }

func (p programFile) changed() bool {
	if p.info == nil {
		return false
	}
	now, err := os.Stat(p.now())
	return err == nil && now.Mode().IsRegular() && now.Size() > 0 &&
		(!os.SameFile(now, p.info) || now.Size() != p.info.Size() || !now.ModTime().Equal(p.info.ModTime()))
}
