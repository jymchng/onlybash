package memory

// Whose word a file is that a link or an import of the person's own leads to.
// The checkouts of one repository are one project. What a project writes about
// itself in .git only ever takes rights away: who claims to be the same
// repository has the project's limits, and nobody gets out of them by it.

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const (
	gitPointerBytes = 1 << 16 // of a file of git's that holds one path
	gitWorktrees    = 10_000  // looked at
)

// project is where a run is.
type project struct {
	root     string      // "" for none
	info     fs.FileInfo // of root
	start    string      // the folder it was started in
	home     string      // links resolved, "" for none
	checkout *checkout   // nil outside Git
	settings []string    // the person's folders of settings, links resolved
}

// newProject is about the project with these folders, as from Project.
func newProject(home string, dirs []string, settings ...string) *project {
	p := &project{}
	if real, err := filepath.EvalSymlinks(home); home != "" && err == nil {
		p.home = real
		settings = append(settings, filepath.Join(real, ".claude"), filepath.Join(real, ".codex"), filepath.Join(real, ".onlybash"))
	}
	for _, dir := range settings {
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			p.settings = append(p.settings, real)
		}
	}
	if len(dirs) == 0 {
		return p
	}
	p.root, p.start = dirs[0], dirs[len(dirs)-1]
	p.info, _ = os.Stat(p.root)
	p.checkout = checkoutOf(p.start)
	return p
}

// holds reports whether path, without links, is in the checkout of the run.
func (p *project) holds(path string) bool { return p.info != nil && inFolder(p.info, path) }

// has reports whether path, without links, is in the run's project: in any
// checkout of its repository.
func (p *project) has(path string) bool {
	if p.root == "" {
		return false
	}
	return p.holds(path) || p.sameRepository(path, checkoutOf(path))
}

// sameRepository compares the checkout c that holds path, nil for none, with
// the run's. Either of them may say so, and git's list of the worktrees: one
// whose .git file was changed or removed is still in it.
func (p *project) sameRepository(path string, c *checkout) bool {
	switch {
	case p.root == "":
		return false
	case c != nil && p.checkout != nil && (c.unsure || p.checkout.unsure || c.shares(p.checkout)):
		return true
	}
	return p.checkout.lists(path) || c.lists(p.start)
}

// above reports whether path is an instruction file, or beside one, of a
// folder that the run is in, as of an unpacked project without Git. The home
// folder and those that hold it are the person's.
func (p *project) above(path string) bool {
	if p.start == "" {
		return false
	}
	dir := filepath.Dir(path)
	for d := dir; filepath.Dir(d) != d; d = filepath.Dir(d) { // out of .claude/rules
		if strings.HasPrefix(filepath.Base(d), ".") {
			dir = filepath.Dir(d)
		}
	}
	info, err := os.Stat(dir)
	if err != nil || filepath.Dir(dir) == dir || p.home != "" && inFolder(info, p.home) {
		return false
	}
	return inFolder(info, p.start)
}

// theirs reports whether the text at path, without links, is the project's
// word and not the person's.
func (p *project) theirs(path string) bool { return p.has(path) || p.above(path) }

// limit is the folder that a file at path, without links, imports from
// without a question, as the person's own file led to it. "" is anywhere.
func (p *project) limit(path string) string {
	c := checkoutOf(path)
	switch {
	case p.holds(path):
		return p.start
	case c != nil && (p.sameRepository(path, c) || !p.isSettings(c)):
		return c.root
	case p.theirs(path):
		return p.start
	}
	return ""
}

// isSettings reports whether a folder of settings is in the checkout c, which
// is then the person's own.
func (p *project) isSettings(c *checkout) bool {
	return slices.ContainsFunc(p.settings, func(dir string) bool { return inFolder(c.info, dir) })
}

// checkout is a folder with a .git, and the folders of git's that it belongs to.
type checkout struct {
	root   string
	info   fs.FileInfo
	git    []string
	infos  []fs.FileInfo // of git
	unsure bool          // where it belongs cannot be read
}

// checkoutOf is the nearest checkout that path, without links, is in, or nil.
func checkoutOf(path string) *checkout {
	for dir := path; ; dir = filepath.Dir(dir) {
		marker := filepath.Join(dir, ".git")
		if _, err := os.Lstat(marker); err == nil {
			if info, err := os.Stat(dir); err == nil {
				c := &checkout{root: dir, info: info}
				c.read(marker)
				return c
			}
		}
		if filepath.Dir(dir) == dir {
			return nil
		}
	}
}

func (c *checkout) read(marker string) {
	dir := marker
	if info, err := os.Stat(marker); err != nil || !info.IsDir() {
		text, ok := pointer(c.root, ".git")
		if text, ok = strings.CutPrefix(text, "gitdir:"); ok {
			dir, ok = besides(c.root, strings.TrimSpace(text))
		}
		if !ok || !c.add(dir) {
			c.unsure = true
			return
		}
	}
	c.add(dir)
	if text, ok := pointer(dir, "commondir"); ok {
		if common, ok := besides(dir, text); !ok || !c.add(common) {
			c.unsure = true
		}
	}
	if up := filepath.Dir(dir); filepath.Base(up) == "worktrees" {
		c.add(filepath.Dir(up))
	}
}

func (c *checkout) add(dir string) bool {
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	if !slices.ContainsFunc(c.infos, func(i fs.FileInfo) bool { return os.SameFile(i, info) }) {
		c.git, c.infos = append(c.git, dir), append(c.infos, info)
	}
	return true
}

func (c *checkout) shares(d *checkout) bool {
	return slices.ContainsFunc(c.infos, func(a fs.FileInfo) bool {
		return slices.ContainsFunc(d.infos, func(b fs.FileInfo) bool { return os.SameFile(a, b) })
	})
}

// lists reports whether path is in a worktree that git keeps for c.
func (c *checkout) lists(path string) bool {
	if c == nil {
		return false
	}
	for _, git := range c.git {
		entries, _ := os.ReadDir(filepath.Join(git, "worktrees"))
		for _, e := range entries[:min(len(entries), gitWorktrees)] {
			at := filepath.Join(git, "worktrees", e.Name())
			text, ok := pointer(at, "gitdir")
			if !ok {
				continue
			}
			if text, ok = besides(at, text); !ok {
				continue
			}
			if info, err := os.Stat(filepath.Dir(text)); err == nil && inFolder(info, path) {
				return true
			}
		}
	}
	return false
}

// pointer reads a file of git's that holds one path.
func pointer(dir, name string) (string, bool) {
	text, cut, err := read(dir, name, gitPointerBytes)
	text = strings.TrimSpace(text)
	return text, err == nil && !cut && text != ""
}

// besides is the path that a file in dir names. Another machine is not asked:
// on Windows it would get the person's credentials.
func besides(dir, path string) (string, bool) {
	path = filepath.FromSlash(path)
	if runtime.GOOS == "windows" && strings.HasPrefix(path, `\\`) {
		return "", false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	return path, true
}

// ofSystem reports whether path, without links, is in a place where files are
// no files but what the system says, such as the environment of this program.
func ofSystem(path string) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	return slices.ContainsFunc([]string{"/proc", "/sys", "/dev"}, func(dir string) bool {
		info, err := os.Stat(dir)
		return Within(dir, path) || err == nil && inFolder(info, path)
	})
}
