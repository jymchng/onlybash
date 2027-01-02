package memory

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/filelist"
	"github.com/jymchng/onlybash/internal/frontmatter"
)

// The index of scoped instruction files (PRD-067): those of folders below
// the start directory, and rules with paths. They are not loaded; the prompt
// names each with the paths it covers, and the model reads what it needs.

// MaxIndexBytes bounds the index in the prompt.
const MaxIndexBytes = 4 * 1024

const (
	indexHeadBytes  = 4 * 1024 // read of each file
	indexFieldBytes = 160      // a description, a scope
	indexPathBytes  = 512      // a longer path is left out
	indexWait       = 500 * time.Millisecond
	indexScanLimit  = 30 * time.Second
	indexWalkLimit  = 20_000
	indexProjects   = 64 // remembered by one Indexer
	ruleDepth       = 4
	ruleFiles       = 200
	ruleEntries     = 5_000
)

var (
	nestedNames = []string{"AGENTS.md", "CLAUDE.md", "ONLYBASH.md"}
	ruleFolders = []string{".claude/rules", ".onlybash/rules"}
)

const userRules = ".claude/rules" // in the person's home folder

// Entry is one scoped instruction file.
type Entry struct {
	_    [0]func()
	File File
	// Path is relative to the start directory, with slashes; the person's own
	// rules have a full path.
	Path string
	// Scope is the paths it applies to: globs as written, or a directory.
	Scope       string
	Description string

	folder string // the rules folder it is in, as Path; "" for a nested file
	base   string // the folder that the patterns of a rule are relative to
	globs  []string
}

// Index is a project's scoped instruction files, in the order shown.
type Index struct {
	Dir     string // the start directory
	Entries []Entry
	// Above are the rules with paths of the folders above the project (see
	// AboveRules). The prompt does not name them.
	Above []Entry
	git   bool // listed by git
	// Unlisted keeps the entries out of the prompt; they load all the same.
	Unlisted bool
}

const indexHeader = "\n## Scoped instructions\n\nThese load by themselves when a command names a file that they are for. Read\none when you change such files in another way, as with a script."

// Prompt renders the index in at most limit bytes, or "" when it is empty or
// nothing fits. A workspace that does not hold the files (a run in a folder
// of its own) is told where the paths start.
func (x Index) Prompt(limit int, workspace string) string {
	text, _ := x.render(limit, x.header(workspace))
	return text
}

// Shown is how many entries Prompt has room for.
func (x Index) Shown(limit int) int {
	_, n := x.render(limit, x.header(x.Dir))
	return n
}

func (x Index) header(workspace string) string {
	if workspace != x.Dir {
		for _, e := range x.Entries {
			if p := filepath.FromSlash(e.Path); filepath.IsAbs(p) {
				continue
			} else if _, err := os.Stat(filepath.Join(workspace, p)); err != nil {
				return indexHeader + " Paths are\nrelative to " + strconv.Quote(x.Dir) + ".\n\n"
			}
		}
	}
	return indexHeader + "\n\n"
}

func (x Index) render(limit int, header string) (string, int) {
	if len(x.Entries) == 0 || x.Unlisted {
		return "", 0
	}
	ends := []int{len(header)} // the text's length with n entries
	var b calls.Builder
	b.WriteString(header)
	for _, e := range x.Entries {
		b.WriteString("- " + strconv.Quote(e.Path))
		if e.folder != "" { // a rule; the others are for their folder
			b.WriteString(" (" + e.Scope + ")")
		}
		b.WriteString("\n")
		if b.Len() > limit {
			break
		}
		ends = append(ends, b.Len())
	}
	n := len(ends) - 1
	if n == len(x.Entries) {
		return b.String(), n
	}
	for ; n > 0; n-- {
		more := x.more(n)
		if ends[n]+len(more) <= limit {
			return b.String()[:ends[n]] + more, n
		}
	}
	return "", 0
}

// more says how many entries follow the first n, and a command that lists
// files of their kind.
func (x Index) more(n int) string {
	folders, names := map[string]bool{}, map[string]bool{}
	for _, e := range x.Entries[n:] {
		if e.folder != "" {
			folders[e.folder] = true
		} else {
			names[path.Base(e.Path)] = true
		}
	}
	var commands []string
	if len(folders) > 0 {
		commands = append(commands, "find "+strings.Join(sortedKeys(folders), " ")+" -name '*.md'")
	}
	if len(names) > 0 {
		if x.git {
			commands = append(commands, "git ls-files -co --exclude-standard '*"+strings.Join(sortedKeys(names), "' '*")+"'")
		} else {
			commands = append(commands, "find . -name "+strings.Join(sortedKeys(names), " -o -name "))
		}
	}
	return "(" + strconv.Itoa(len(x.Entries)-n) + " more not shown; find them with: " + strings.Join(commands, "; ") + ")\n"
}

//go:noinline
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Indexer finds projects' scoped instruction files. It waits a bounded time
// for each search, and remembers the last result for when one takes longer,
// so that a slow disk does not make the prompt alternate.
type Indexer struct {
	wait time.Duration
	scan func(ctx context.Context, dirs []string, tree *folders) (Index, error)

	mu       sync.Mutex
	projects map[string]*indexState
}

type indexState struct {
	last    Index
	tree    folders       // of the search in progress, or for the next one
	running chan struct{} // closed when the search in progress ends
}

func NewIndexer() *Indexer {
	return &Indexer{wait: indexWait, scan: scanIndex, projects: map[string]*indexState{}}
}

// Index returns the index for dirs (see Project), whose last is the start
// directory. After the wait it returns the previous one, or none, and the
// search goes on for the next call.
func (x *Indexer) Index(ctx context.Context, dirs []string) Index {
	if len(dirs) == 0 {
		return Index{}
	}
	key := dirs[len(dirs)-1]
	x.mu.Lock()
	st := x.projects[key]
	if st == nil {
		if len(x.projects) >= indexProjects {
			for k, old := range x.projects {
				if old.running == nil {
					delete(x.projects, k)
				}
			}
		}
		st = &indexState{}
		x.projects[key] = st
	}
	if st.running == nil {
		done := make(chan struct{})
		st.running = done
		scanCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), indexScanLimit)
		go func() {
			defer cancel()
			index, err := x.scan(scanCtx, dirs, &st.tree)
			x.mu.Lock()
			if err == nil {
				st.last = index
			}
			st.running = nil
			x.mu.Unlock()
			close(done)
		}()
	}
	done := st.running
	x.mu.Unlock()

	timer := time.NewTimer(x.wait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	case <-ctx.Done():
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	return st.last
}

func scanIndex(ctx context.Context, dirs []string, tree *folders) (Index, error) {
	start := dirs[len(dirs)-1]
	index := Index{Dir: start}
	for _, dir := range dirs {
		index.Entries = append(index.Entries, ruleIndex(ctx, start, dir, ruleFolders, nil)...)
	}
	sortEntries(index.Entries)
	if home, err := os.UserHomeDir(); err == nil && !slices.ContainsFunc(dirs, func(dir string) bool { return sameFolder(home, dir) }) {
		var own []Entry
		if files, err := newOwnFiles(home, newProject(home, dirs)); err == nil {
			own = ruleIndex(ctx, home, home, []string{userRules}, &files)
		}
		for i := range own {
			own[i].Path = path.Join(filepath.ToSlash(home), own[i].Path)
			own[i].folder = path.Join(filepath.ToSlash(home), own[i].folder)
			own[i].base = start
		}
		sortEntries(own)
		index.Entries = append(own, index.Entries...)
	}
	nested, git := nestedIndex(ctx, start, tree)
	index.Entries, index.git = append(index.Entries, nested...), git
	// A search cut short is not a result.
	return index, ctx.Err()
}

//go:noinline
func sortEntries(list []Entry) {
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i].Path, list[j].Path
		if da, db := strings.Count(a, "/"), strings.Count(b, "/"); da != db {
			return da < db
		}
		return a < b
	})
}

// nestedIndex lists the instruction files of the folders below start.
func nestedIndex(ctx context.Context, start string, tree *folders) ([]Entry, bool) {
	specs, ok := tree.pathspecs(ctx, start)
	if !ok {
		return nil, false
	}
	files, git := filelist.Git(ctx, start, specs...)
	if !git {
		files = filelist.Walk(ctx, start, indexWalkLimit, indexWalkLimit)
	}
	root, err := os.OpenRoot(start)
	if err != nil {
		return nil, git
	}
	defer root.Close()

	var list []Entry
	listed := map[string]bool{} // git repeats a path with merge conflicts
	for _, p := range files {
		if !listed[p] && nestedPath(p) {
			listed[p] = true
			list = append(list, Entry{Path: p, File: File{Root: start, Name: filepath.FromSlash(p), Scope: "Indexed"}})
		}
	}
	sortEntries(list)
	out := list[:0]
	seen := map[string]*distinct{}
	for _, e := range list {
		if ctx.Err() != nil {
			break
		}
		dir := path.Dir(e.Path)
		if seen[dir] == nil {
			seen[dir] = &distinct{}
		}
		_, description, ok := indexHead(reader(root, nil), e.File.Name, indexHeadBytes, seen[dir])
		if !ok {
			continue
		}
		e.Scope, e.Description = cleanField(dir+"/"), description
		out = append(out, e)
	}
	return out, git
}

// nestedPath reports whether p is an instruction file of a folder below the
// start directory. Folders of other people's projects and dot folders (which
// a walk skips, and which hold tools' copies of the project) do not count.
func nestedPath(p string) bool {
	if len(p) > indexPathBytes || !strings.Contains(p, "/") {
		return false
	}
	parts := strings.Split(p, "/")
	for _, dir := range parts[:len(parts)-1] {
		if othersFolder(dir) {
			return false
		}
	}
	for _, name := range nestedNames {
		if parts[len(parts)-1] == name {
			return true
		}
	}
	return false
}

func sameFolder(a, b string) bool {
	x, err1 := os.Stat(a)
	y, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(x, y)
}

// ruleIndex lists the rules with paths in folders of dir, the start directory
// or one above. own is for the person's own.
func ruleIndex(ctx context.Context, start, dir string, folders []string, own *ownFiles) []Entry {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	up, err := filepath.Rel(start, dir)
	if err != nil {
		return nil
	}
	up = filepath.ToSlash(up)
	var out []Entry
	var seen distinct
	for _, folder := range folders {
		for _, p := range rulesIn(ctx, root, folder, own) {
			rel, name := path.Join(up, p), filepath.FromSlash(p)
			if len(rel) > indexPathBytes {
				continue
			}
			meta, description, ok := indexHead(reader(root, own), name, maxFileBytes, &seen)
			paths := rulePaths(meta)
			if !ok || len(paths) == 0 {
				continue
			}
			scope := cleanField(strings.Join(paths, ", "))
			if scope == "" {
				scope = up + "/"
			}
			out = append(out, Entry{
				File: File{Root: dir, Name: name, Scope: "Indexed"}, Path: rel, Scope: scope,
				Description: description, folder: path.Join(up, folder), base: dir, globs: paths,
			})
		}
	}
	return out
}

// rulesIn lists the Markdown files of a rules folder, and links to folders,
// which are followed in the person's own only.
func rulesIn(ctx context.Context, root *os.Root, folder string, own *ownFiles) []string {
	if own != nil {
		return own.rules(ctx, folder)
	}
	if _, err := root.Stat(folder); err != nil {
		if _, err := root.Lstat(folder); err == nil {
			return []string{folder} // a link that cannot be followed
		}
		return nil
	}
	var out []string
	visited := 0
	_ = fs.WalkDir(root.FS(), folder, func(p string, d fs.DirEntry, err error) error {
		if visited++; ctx.Err() != nil || visited > ruleEntries || len(out) >= ruleFiles {
			return fs.SkipAll
		}
		if err != nil {
			return nil // unreadable: the rest still counts
		}
		if d.IsDir() {
			if strings.Count(strings.TrimPrefix(p, folder), "/") >= ruleDepth {
				return fs.SkipDir
			}
			return nil
		}
		linked := false
		if d.Type()&fs.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(root.Name(), filepath.FromSlash(p)))
			linked = err == nil && info.IsDir()
		}
		if linked || strings.HasSuffix(p, ".md") {
			out = append(out, p)
		}
		return nil
	})
	return out
}

// rulePaths are the paths a rule is for; none means that it is always for
// the task.
func rulePaths(meta map[string]string) []string {
	for _, key := range []string{"paths", "globs"} {
		v := strings.TrimSpace(meta[key])
		if v != "" && !strings.HasPrefix(v, "[") {
			v = "[" + v + "]" // a string can name several, too
		}
		if paths := frontmatter.List(v); len(paths) > 0 {
			return paths
		}
	}
	return nil
}

// wholeRules lists the rules of a folder of dir that are for every task, and
// those that cannot be read, so that this is said. own is for the person's own.
func wholeRules(dir, folder string, own *ownFiles) []string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	var out []string
	read := reader(root, own)
	for _, p := range rulesIn(context.Background(), root, folder, own) {
		text, _, _, err := read(filepath.FromSlash(p), maxFileBytes)
		if err == nil {
			if meta, _, err := frontmatter.Split(text); err == nil && len(rulePaths(meta)) > 0 {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// isRule reports whether f is from a rules folder.
func (f File) isRule() bool {
	name := filepath.ToSlash(f.Name)
	return slices.ContainsFunc(ruleFolders, func(dir string) bool { return strings.HasPrefix(name, dir+"/") })
}

// unread says for a person why a file that is there was not read.
func unread(err error) string {
	var why refused
	switch {
	case errors.As(err, &why), errors.Is(err, errLinkLeaves), errors.Is(err, errLinkForeign), errors.Is(err, errLinkLarge), errors.Is(err, errLinkCircle), errors.Is(err, errLinkCrowded):
		return err.Error()
	case errors.Is(err, syscall.ELOOP):
		return errLinkCircle.Error()
	case errors.Is(err, errNotRegular):
		return importNotFile
	case errors.Is(err, fs.ErrPermission):
		return "no permission to read it"
	case errors.Is(err, fs.ErrNotExist):
		return "a link that leads nowhere"
	case strings.Contains(err.Error(), "escapes"):
		return "a link with a full path, or one that leads out of the folder"
	}
	return "it cannot be read"
}

// distinct holds the files already listed for one directory.
type distinct []struct {
	text string
	info fs.FileInfo
	cut  bool
}

// add reports whether the file differs from those before it. Of files longer
// than what is read, only links to one file are known to be the same.
func (d *distinct) add(text string, info fs.FileInfo, cut bool) bool {
	for _, o := range *d {
		if os.SameFile(o.info, info) || !cut && !o.cut && o.text == text {
			return false
		}
	}
	*d = append(*d, struct {
		text string
		info fs.FileInfo
		cut  bool
	}{text, info, cut})
	return true
}

type readFunc func(name string, limit int) (text string, info fs.FileInfo, cut bool, err error)

// reader reads the files of root, those of the person's own through links.
func reader(root *os.Root, own *ownFiles) readFunc {
	return func(name string, limit int) (string, fs.FileInfo, bool, error) {
		if own == nil {
			return readIn(root, name, limit)
		}
		text, at, cut, err := own.read(name, limit, nil)
		return text, at.info, cut, err
	}
}

// indexHead reads the start of a file for its frontmatter and description.
// ok is false for one to leave out: empty, not regular, outside root, or the
// same as one in seen.
func indexHead(read readFunc, name string, limit int, seen *distinct) (meta map[string]string, description string, ok bool) {
	text, info, cut, err := read(name, limit)
	if err != nil || strings.TrimSpace(text) == "" || !seen.add(text, info, cut) {
		return nil, "", false
	}
	meta, body, err := frontmatter.Split(text)
	if err != nil {
		meta, body = nil, text
	}
	if description = cleanField(meta["description"]); description == "" {
		description = cleanField(firstHeading(body))
	}
	return meta, description, true
}

// firstHeading is the text of the first Markdown heading, else the first
// line with text.
func firstHeading(body string) string {
	first, fenced := "", false
	for _, line := range strings.Split(strings.TrimPrefix(body, "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
			continue
		}
		if line == "" || strings.Trim(line, "-") == "" {
			continue
		}
		if title := strings.TrimLeft(line, "#"); !fenced && title != line && strings.HasPrefix(title, " ") {
			if title = strings.TrimSpace(strings.TrimRight(title, "# ")); title != "" {
				return title
			}
			continue
		}
		if first == "" {
			first = line
		}
	}
	return first
}

// cleanField puts repository text on one line of at most indexFieldBytes,
// without control or invisible formatting characters.
func cleanField(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r) || unicode.IsControl(r):
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "\uFFFD"))
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= indexFieldBytes {
		return s
	}
	const ellipsis = "…"
	cut := 0
	for i := range s {
		if i > indexFieldBytes-len(ellipsis) {
			break
		}
		cut = i
	}
	return strings.TrimSpace(s[:cut]) + ellipsis
}
