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
	gitWorktrees    = 500     // that a repository may list, to be read
)

// project is where a run is.
type project struct {
	root     string      // "" for none
	info     fs.FileInfo // of root
	start    string      // the folder it was started in
	home     string      // links resolved, "" for none
	checkout *checkout   // nil outside Git
	settings []string    // the person's folders of settings, links resolved
	outer    []*checkout // those that checkout is in, without the person's own
	listings map[string]listing
}

// listing is what git says about the worktrees of one repository.
type listing struct {
	trees []fs.FileInfo
	long  bool // more than gitWorktrees
}

// newProject is about the project with these folders, as from Project.
func newProject(home string, dirs []string, settings ...string) *project {
	p := &project{listings: map[string]listing{}}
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
	p.outer = p.around(p.checkout)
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
	return p.holds(path) || p.sameRepository(checkoutOf(path))
}

// sameRepository compares the checkout c of a file, nil for none, with the
// run's. One that is in another, as a submodule or only as a folder, goes
// with it. The list of worktrees is asked of the repository that the person's
// file is in: a run whose .git file was changed or removed is still in it. A
// list in the run's repository counts for nothing by itself, since it could
// name any folder of the person's.
func (p *project) sameRepository(c *checkout) bool {
	if p.root == "" || c == nil {
		return false
	}
	outer := p.around(c)
	if p.joins(c, p.checkout) ||
		slices.ContainsFunc(outer, func(o *checkout) bool { return p.joins(o, p.checkout) }) ||
		slices.ContainsFunc(p.outer, func(o *checkout) bool { return p.joins(c, o) }) {
		return true
	}
	for _, a := range outer {
		for _, b := range p.outer { // two folders of one checkout are no worktrees of each other
			if !os.SameFile(a.info, b.info) && p.joins(a, b) {
				return true
			}
		}
	}
	return slices.ContainsFunc(append(outer, c), func(o *checkout) bool {
		listed, long := p.listedBy(o)
		return listed || long
	})
}

// joins reports whether two checkouts are of one repository, or may be, or one
// is a submodule of the other's. The repository of the person's settings does
// not take its submodules with it.
func (p *project) joins(a, b *checkout) bool {
	switch {
	case a == nil || b == nil:
		return false
	case a.unsure || b.unsure || shares(a.infos, b.infos):
		return true
	}
	return !p.isSettings(a) && !p.isSettings(b) && shares(append(slices.Clip(a.infos), a.owners...), append(slices.Clip(b.infos), b.owners...))
}

// around are the checkouts that c is in, without those with the person's
// settings, such as a home folder in Git.
func (p *project) around(c *checkout) (out []*checkout) {
	for c != nil && filepath.Dir(c.root) != c.root {
		if c = checkoutOf(filepath.Dir(c.root)); c != nil && !p.isSettings(c) {
			out = append(out, c)
		}
	}
	return out
}

// crowded reports whether the repository of the file at path lists more
// worktrees than are looked at, so that nobody knows if the run is in one.
func (p *project) crowded(path string) bool {
	c := checkoutOf(path)
	if c == nil || p.root == "" || p.holds(path) || p.joins(c, p.checkout) {
		return false
	}
	listed, long := p.listedBy(c)
	return long && !listed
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
	case c != nil && (p.sameRepository(c) || !p.isSettings(c)):
		return c.root
	case p.theirs(path):
		return p.start
	}
	return ""
}

// repository is the top of the repository that holds path, without links, or ""
// for none and for the person's own.
func (p *project) repository(path string) string {
	if c := checkoutOf(path); c != nil && !p.isSettings(c) {
		return c.root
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
	owners []fs.FileInfo // the repositories that it is a submodule of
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
	// A submodule's is in modules/NAME of its repository's, or of a worktree's.
	for _, git := range slices.Clone(c.git) {
		if real, err := filepath.EvalSymlinks(git); err == nil {
			git = real
		}
		for at := filepath.Dir(git); filepath.Dir(at) != at; at = filepath.Dir(at) {
			if name := filepath.Base(at); name != "modules" && name != "worktrees" {
				continue
			}
			owner := filepath.Dir(at)
			if head, err := os.Stat(filepath.Join(owner, "HEAD")); err != nil || !head.Mode().IsRegular() {
				continue
			}
			if info, err := os.Stat(owner); err == nil {
				c.owners = append(c.owners, info)
			}
		}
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

func shares(a, b []fs.FileInfo) bool {
	return slices.ContainsFunc(a, func(i fs.FileInfo) bool {
		return slices.ContainsFunc(b, func(j fs.FileInfo) bool { return os.SameFile(i, j) })
	})
}

// listedBy reports whether the run is in a worktree that git keeps for c, and
// whether c has more of them than are looked at.
func (p *project) listedBy(c *checkout) (listed, long bool) {
	for _, git := range c.git {
		l, known := p.listings[git]
		if !known { // once for a run
			l = worktreesOf(git)
			p.listings[git] = l
		}
		long = long || l.long
		listed = listed || slices.ContainsFunc(l.trees, func(tree fs.FileInfo) bool { return inFolder(tree, p.start) })
	}
	return listed, long
}

func worktreesOf(git string) (l listing) {
	dir, err := os.Open(filepath.Join(git, "worktrees"))
	if err != nil {
		return l
	}
	defer dir.Close()
	names, _ := dir.Readdirnames(gitWorktrees + 1)
	if len(names) > gitWorktrees {
		return listing{long: true}
	}
	for _, name := range names {
		at := filepath.Join(git, "worktrees", name)
		text, ok := pointer(at, "gitdir")
		if !ok {
			continue
		}
		if text, ok = besides(at, text); !ok {
			continue
		}
		if info, err := os.Stat(filepath.Dir(text)); err == nil {
			l.trees = append(l.trees, info)
		}
	}
	return l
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
