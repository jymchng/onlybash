package memory

// Instructions of the folders above a project (card #466), as in Claude
// Code: ~/work/CLAUDE.md counts for everything in ~/work, also outside git.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Why a file of a folder above is not read.
const aboveShared = "it is outside your home folder and other people may write there"

// Above are the folders above top, a full path with its links resolved,
// outermost first, without the root of the disk.
func Above(top string) (dirs []string) {
	if !filepath.IsAbs(top) {
		return nil
	}
	for p := filepath.Dir(top); filepath.Dir(p) != p; p = filepath.Dir(p) {
		dirs = append(dirs, p)
	}
	slices.Reverse(dirs)
	return dirs
}

// aboveFiles are the instruction files of the folders above. Those of the
// home folder that are the person's own keep that name, so that they count
// once, also when the home folder is behind a link.
func aboveFiles(userHome string, dirs []string) (out []File) {
	real, err := filepath.EvalSymlinks(userHome)
	for _, dir := range dirs {
		if userHome != "" && err == nil && dir == real {
			dir = userHome
		}
		for _, f := range folderFiles(dir) {
			f.Above = true
			out = append(out, f)
		}
	}
	return out
}

// refuseAbove says why f, of a folder above, is not read, or "". Nobody but
// the person and the administrator may be able to write it, except in the
// home folder.
func (l *loader) refuseAbove(f File) string {
	if home, err := filepath.EvalSymlinks(l.home); l.home != "" && err == nil {
		if root, err := filepath.EvalSymlinks(f.Root); err == nil && Within(home, root) {
			return ""
		}
	}
	at := f.Root
	for _, part := range append([]string{"."}, strings.Split(filepath.ToSlash(f.Name), "/")...) {
		at = filepath.Join(at, part)
		if info, err := os.Stat(at); err != nil || othersWrite(info) {
			return aboveShared
		}
	}
	return ""
}

// aboveRule says why a rule of a folder above is not loaded, or "": it needs
// the same yes as an import from there.
func (l *loader) aboveRule() string {
	switch {
	case l.Outside:
		return ""
	case l.Declined:
		return ImportDeclined
	}
	return ImportOutside
}
