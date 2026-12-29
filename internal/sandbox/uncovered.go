package sandbox

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// A file that commands may not write, in a folder where they may, is covered
// by a mount on that file. The cover goes when a program outside the sandbox
// puts another file in its place, as `git config` does; the kernel offers no
// cover for a name. A command that runs at that moment can then write the new
// file, until it ends: the next one has a new cover. So this is noticed, and
// said. Commands in the sandbox cannot replace such a file themselves.

// coveredFiles are those files as they are now.
func (p *Plan) coveredFiles() map[string]fs.FileInfo {
	var files map[string]fs.FileInfo
	for _, r := range p.Rules {
		if r.Access != AccessRead || p.Access(filepath.Dir(r.Path)) != AccessWrite {
			continue
		}
		if fi, err := os.Lstat(r.Path); err == nil && fi.Mode().IsRegular() {
			if files == nil {
				files = map[string]fs.FileInfo{}
			}
			files[r.Path] = fi
		}
	}
	return files
}

// uncovered are the files of before that are gone, or others now.
func uncovered(before map[string]fs.FileInfo) []string {
	var paths []string
	for path, was := range before {
		if fi, err := os.Lstat(path); err != nil || !os.SameFile(was, fi) {
			paths = append(paths, path)
		}
	}
	slices.Sort(paths)
	return paths
}
