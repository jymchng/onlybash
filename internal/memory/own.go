package memory

// The person's own instruction files may be links, also to a place outside
// the home folder, as in Claude Code: dotfiles are often kept that way. What a
// project brings along may not use that: see ownFiles.resolve.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Why a file of the person's own that is a link is not read.
var (
	errLinkCircle  = errors.New("a link that leads in a circle")
	errLinkLeaves  = errors.New("a link in a project that leads out of it")
	errLinkForeign = errors.New("a link to or through a place where another user may write")
	errLinkCrowded = errors.New("a link into a repository with more than " + strconv.Itoa(gitWorktrees) + " worktrees: whether this folder is one of them was not looked up")
	errLinkLarge   = errors.New("a link to a file larger than " + sizeText(maxFileBytes))
)

const maxLinks = 40 // on the way to one file

// refused is why a rule or the sandbox keeps a file out.
type refused string

func (r refused) Error() string { return string(r) }

// ownFiles reads the files of the person's own folder root.
type ownFiles struct {
	root string // the home folder or OnlyBash's, links resolved
	home string // the same as root, or the home folder
	run  *project
}

func newOwnFiles(root string, run *project) (o ownFiles, err error) {
	if o.root, err = filepath.EvalSymlinks(root); err != nil {
		return o, err
	}
	if o.root, err = filepath.Abs(o.root); err != nil {
		return o, err
	}
	o.home, o.run = o.root, run
	if run.home != "" {
		o.home = run.home
	}
	return o, nil
}

// place is where a path leads.
type place struct {
	path   string // without links
	info   fs.FileInfo
	linked bool // a link was on the way
	theirs bool // it is not the person's word but the project's, or that of a repository
}

// resolve follows the links of name, a path in root, one at a time. A link
// that the person made may lead anywhere. One that is in the project of the
// run, or in another repository, came with that project or can be changed by
// it, and must stay in it. Outside the home folder no other user may be able
// to change a link, a folder or the file on the way.
func (o ownFiles) resolve(name string) (place, error) {
	at := place{path: o.root}
	config := o.root // the folder of settings that name is in
	if first, _, ok := strings.Cut(filepath.ToSlash(name), "/"); ok {
		config = filepath.Join(o.root, first)
	}
	var stay []fs.FileInfo // the file has to be in all of these
	todo := pathParts(name)
	var jumps []jump
	for links := 0; len(todo) > 0; {
		for i := range jumps {
			if jumps[i].to == "" && jumps[i].left == len(todo) {
				jumps[i].to = at.path
			}
		}
		part := todo[0]
		todo = todo[1:]
		if part == ".." {
			at.path = filepath.Dir(at.path)
			info, err := os.Lstat(at.path)
			if err != nil {
				return at, err
			}
			at.info = info
			continue
		}
		next := filepath.Join(at.path, part)
		info, err := os.Lstat(next)
		if err != nil {
			return at, err
		}
		link := info.Mode()&fs.ModeSymlink != 0
		at.linked = at.linked || link
		if at.linked && ofSystem(next) && !ofSystem(o.root) {
			return at, errNotRegular
		}
		if at.linked && o.foreign(next, info) {
			return at, errLinkForeign
		}
		if !link {
			at.path, at.info = next, info
			continue
		}
		if links++; links > maxLinks {
			return at, errLinkCircle
		}
		stay = append(stay, o.bounds(at.path, next, config)...)
		at.theirs = at.theirs || o.run.theirs(next)
		target, err := os.Readlink(next)
		if err != nil {
			return at, err
		}
		volume := filepath.VolumeName(target)
		if runtime.GOOS == "windows" && strings.HasPrefix(filepath.ToSlash(volume), "//") {
			return at, errLinkForeign // another machine, which would get the person's credentials
		}
		if rest := target[len(volume):]; volume != "" || rest != "" && os.IsPathSeparator(rest[0]) {
			if volume == "" {
				volume = filepath.VolumeName(at.path)
			}
			at.path, target = volume+string(filepath.Separator), rest
		}
		jumps = append(jumps, jump{from: filepath.Dir(next), left: len(todo)})
		todo = append(pathParts(target), todo...)
	}
	if at.info == nil {
		return at, errNotRegular
	}
	for _, dir := range stay {
		if !inFolder(dir, at.path) {
			return at, errLinkLeaves
		}
	}
	if at.linked && o.run.crowded(at.path) {
		return at, errLinkCrowded
	}
	at.theirs = at.linked && (at.theirs || o.run.theirs(at.path)) || !o.run.chosen(jumps, at.path)
	return at, nil
}

// jump is a link on the way: the folder it is in, and where it led, "" for the
// end of the way. left is how much of the way is behind it.
type jump struct {
	from, to string
	left     int
}

// chosen reports whether the person named the file at path, or its folder: by a
// link from outside the repository that it is in. A repository that was only
// put into a folder of settings speaks for itself, and so does what its own
// links lead to, also over links of the person's. Without one it is the
// person's.
func (p *project) chosen(jumps []jump, path string) bool {
	root := p.repository(path)
	if root == "" {
		return true
	}
	for _, j := range jumps {
		if p.repository(j.from) != "" {
			return false
		}
		if j.to == "" {
			j.to = path
		}
		if !Within(root, j.from) && Within(root, j.to) {
			return true
		}
	}
	return false
}

// bounds are the folders that the link at path, in the folder dir, must not
// lead out of. A repository that is the folder of settings, or holds it, is
// the person's own, unless the run is in a checkout of it.
func (o ownFiles) bounds(dir, path, config string) (out []fs.FileInfo) {
	if o.run.holds(dir) {
		out = append(out, o.run.info)
	}
	c := checkoutOf(dir)
	if c != nil && (!Within(config, path) || !Within(c.root, config) || o.run.sameRepository(c)) {
		out = append(out, c.info)
	}
	return out
}

// inFolder reports whether path, without links, is dir or below it. Compared
// as files: a name can be spelled in several ways.
func inFolder(dir fs.FileInfo, path string) bool {
	for p := path; ; p = filepath.Dir(p) {
		if info, err := os.Stat(p); err == nil && os.SameFile(info, dir) {
			return true
		}
		if filepath.Dir(p) == p {
			return false
		}
	}
}

// foreign reports whether somebody else can change what is at path. In the
// person's own folders only the owner counts, as for files that are no links.
func (o ownFiles) foreign(path string, info fs.FileInfo) bool {
	link := info.Mode()&fs.ModeSymlink != 0
	at := path
	if link {
		at = filepath.Dir(path) // where it is, not where it leads
	}
	home, err := os.Stat(o.home)
	if err != nil {
		return true
	}
	root, err := os.Stat(o.root)
	if err != nil {
		return true
	}
	if inFolder(home, at) || inFolder(root, at) {
		return !ownedLike(info, home)
	}
	switch {
	case link: // its mode says nothing
		return !ownedLike(info, nil)
	case info.IsDir() && (inFolder(info, o.home) || inFolder(info, o.root)):
		return false // all that is the person's is in it
	case info.IsDir() && info.Mode()&fs.ModeSticky != 0:
		return !ownedLike(info, nil) // as /tmp: others cannot replace what is the person's
	case !info.IsDir() && !info.Mode().IsRegular():
		return false // a device, a pipe: never read
	}
	return othersWrite(info)
}

func pathParts(path string) []string {
	return slices.DeleteFunc(strings.Split(filepath.ToSlash(path), "/"), func(s string) bool { return s == "" || s == "." })
}

// read reads the start of the file name. A link to a file of more than limit
// bytes is an error. refuse may be nil; it says why the file that a link
// leads to is not read.
func (o ownFiles) read(name string, limit int, refuse func(path string) string) (text string, at place, cut bool, err error) {
	if at, err = o.resolve(name); err != nil {
		return "", at, false, err
	}
	if at.linked {
		switch {
		case !at.info.Mode().IsRegular():
			return "", at, false, errNotRegular
		case at.info.Size() > int64(limit):
			return "", at, false, errLinkLarge
		}
		if refuse != nil {
			if why := refuse(at.path); why != "" {
				return "", at, false, refused(why)
			}
		}
	}
	dir, err := os.OpenRoot(filepath.Dir(at.path))
	if err != nil {
		return "", at, false, err
	}
	defer dir.Close()
	text, info, cut, err := readIn(dir, filepath.Base(at.path), limit)
	if err == nil && at.linked && !os.SameFile(info, at.info) {
		return "", at, false, errLinkForeign // changed since it was looked at
	}
	at.info = info
	return text, at, cut, err
}

// rules lists the Markdown files of the folder, also of folders that links
// lead to, and the links that cannot be followed.
func (o ownFiles) rules(ctx context.Context, folder string) (out []string) {
	visited := 0
	var seen []fs.FileInfo
	var visit func(name string, depth int)
	visit = func(name string, depth int) {
		at, err := o.resolve(filepath.FromSlash(name))
		if err != nil && at.linked {
			out = append(out, name)
		}
		if err != nil || !at.info.IsDir() {
			return
		}
		if slices.ContainsFunc(seen, func(s fs.FileInfo) bool { return os.SameFile(s, at.info) }) {
			return // each folder once, so a circle ends
		}
		seen = append(seen, at.info)
		entries, _ := os.ReadDir(at.path) // unreadable: the rest still counts
		for _, e := range entries {
			if visited++; ctx.Err() != nil || visited > ruleEntries || len(out) >= ruleFiles {
				return
			}
			p := name + "/" + e.Name()
			folder := e.IsDir()
			if e.Type()&fs.ModeSymlink != 0 {
				info, err := os.Stat(filepath.Join(at.path, e.Name()))
				folder = err == nil && info.IsDir()
			}
			switch {
			case folder && depth < ruleDepth:
				visit(p, depth+1)
			case !folder && strings.HasSuffix(p, ".md"):
				out = append(out, p)
			}
		}
	}
	visit(folder, 1)
	return out
}

// ownRules reads the rules of the home folder, or nil when that is a folder of
// the project: then they have the project's limits.
func ownRules(home string, dirs []string) *ownFiles {
	if slices.ContainsFunc(dirs, func(dir string) bool { return sameFolder(home, dir) }) {
		return nil
	}
	o, err := newOwnFiles(home, newProject(home, dirs))
	if err != nil {
		return nil
	}
	return &o
}

// ReadFile reads an instruction file as Load does, without its imports. own
// means that it is the person's word: not that of the administrator or of a
// project, also not of the run's project behind a link of the person's.
func (im Imports) ReadFile(f File) (text string, own bool, err error) {
	l := newLoader(context.Background(), []File{f}, im)
	if f.Scope != "User" || f.Text != "" {
		if f.Above && f.Text == "" {
			why := l.refuseAbove(f)
			if why == "" && f.isRule() {
				why = l.aboveRule()
			}
			if why != "" {
				return "", false, refused(why)
			}
		}
		text, _, err = f.Read()
		return text, false, err
	}
	text, at, _, err := l.readOwn(f)
	return text, err == nil && !at.theirs, err
}

func (l *loader) readOwn(f File) (text string, at place, cut bool, err error) {
	o, err := newOwnFiles(f.Root, l.run)
	if err != nil {
		return "", at, false, err
	}
	return o.read(f.Name, maxFileBytes, l.Refuse)
}
