package sandbox

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// A cover on a file is lost when the file is replaced by rename, as a renewed
// login is, and there is none on a file that is made after the command
// started. So a file with a secret is hidden with the folder it is in: what
// the cover of a folder does not show stays out of sight, whatever its name.

// probeFolder, in OnlyBash's folder, is where the probe tries a forbidden write.
const probeFolder = "sandbox"

// maxShown is how many entries of a folder are shown one by one.
const maxShown = 100

// Link is a symbolic link that is shown in a hidden folder.
type Link struct {
	Path   string `json:"path"`
	Target string `json:"target"`
}

// hideHome hides OnlyBash's folder, the first of c.Private, but for what
// c.Shown names in it and what commands may write there.
func (b *planner) hideHome() error {
	if len(b.c.Private) == 0 || len(b.c.Secrets) == 0 {
		return nil
	}
	home, _, exists, err := realPath(b.c.Private[0])
	if err != nil || !exists {
		return err
	}
	if b.access(home) == AccessHidden {
		return nil // as filesystem.denyRead asks
	}
	b.home = home
	if err := os.MkdirAll(filepath.Join(home, probeFolder), 0o700); err != nil {
		return errs.Errorf("sandbox: %w", err)
	}
	b.set(home, AccessHidden)
	b.show(filepath.Join(home, probeFolder))
	for _, d := range b.work {
		if d != home && within(home, d) {
			b.open(d)
		}
	}
	for path, a := range b.rules {
		if a == AccessWrite && path != home && within(home, path) {
			b.opened[path] = true
		}
	}
	for _, p := range b.c.Private[1:] {
		if real, _, exists, err := realPath(p); err == nil && exists && real != home && within(home, real) {
			b.open(real)
		}
	}
	for _, name := range b.c.Shown {
		top, _, _ := strings.Cut(name, "/")
		if fi, err := os.Lstat(filepath.Join(home, top)); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
			name = top // kept elsewhere, and only the link is hidden here
		}
		dir := filepath.Dir(filepath.Join(home, name))
		if !strings.Contains(name, "*") {
			b.show(filepath.Join(home, name))
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return errs.Errorf("sandbox: %w", err)
		}
		for _, e := range entries {
			if ok, _ := filepath.Match(filepath.Base(name), e.Name()); ok && !strings.HasPrefix(e.Name(), ".") {
				b.show(filepath.Join(dir, e.Name()))
			}
		}
	}
	return nil
}

// hideAround hides the folder of file, which has a secret or will have one,
// and shows what else is in it now. It reports false when that cannot be done:
// commands write there, everything of the person is there, or it is too much.
func (b *planner) hideAround(file string) bool {
	dir := filepath.Dir(file)
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() || dir == b.userHome || within(dir, b.userHome) || b.access(dir) != AccessRead {
		return false
	}
	for path, a := range b.rules {
		if a == AccessWrite && within(dir, path) {
			return false
		}
	}
	if slices.ContainsFunc(b.work, func(d string) bool { return within(dir, d) || within(d, dir) }) {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) > maxShown {
		return false
	}
	b.set(dir, AccessHidden)
	for _, e := range entries {
		// Also a copy of the secret that is about to take its place.
		if name := strings.TrimPrefix(e.Name(), "."); !strings.HasPrefix(name, strings.TrimPrefix(filepath.Base(file), ".")) {
			b.show(filepath.Join(dir, e.Name()))
		}
	}
	return true
}

// access is what path gets from its own rule, or from one above it.
func (b *planner) access(path string) Access {
	if a, ok := b.rules[path]; ok {
		return a
	}
	return b.inherited(path)
}

// show lets path, in a folder that is hidden, be read if it is there. It may
// be gone, or be another file, when the command starts.
func (b *planner) show(path string) {
	fi, err := os.Lstat(path)
	switch {
	case err != nil:
	case fi.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if l := (Link{Path: path, Target: target}); err == nil && !slices.Contains(b.links, l) {
			b.links = append(b.links, l)
		}
	case fi.IsDir() || fi.Mode().IsRegular():
		b.siblings = append(b.siblings, path)
		b.open(path)
	}
}

// linksIn are the links that a cover of dir shows.
func (p *Plan) linksIn(dir string) []Link {
	return slices.DeleteFunc(slices.Clone(p.Links), func(l Link) bool { return !within(dir, l.Path) })
}

// hideFiles hides the files of paths that are no folders, with their folder
// where that can be done.
func (b *planner) hideFiles(paths []string) {
	for _, p := range paths {
		real, links, exists, err := realPath(p)
		if err != nil || b.trustLinks(links) != nil || b.opened[real] || b.home != "" && within(b.home, real) {
			continue
		}
		if exists {
			if fi, err := os.Lstat(real); err != nil || fi.IsDir() || b.access(real) != AccessHidden || b.inherited(real) == AccessHidden {
				continue // a folder, opened by the person, or out of sight with another
			}
		} else if slices.Contains(b.c.AllowRead, p) {
			continue
		}
		b.hideAround(real)
	}
}
