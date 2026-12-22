package memory

import (
	"context"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/filelist"
	"github.com/jymchng/onlybash/internal/frontmatter"
)

// The index of scoped instruction files (PRD-067): those of folders below
// the start directory, and rules folders. They are not loaded; the prompt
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

// Entry is one scoped instruction file.
type Entry struct {
	File File
	// Path is relative to the start directory, with slashes.
	Path string
	// Scope is the paths it applies to: globs as written, or a directory.
	Scope       string
	Description string

	folder string // the rules folder it is in, as Path; "" for a nested file
}

// Index is a project's scoped instruction files, in the order shown.
type Index struct {
	Dir     string // the start directory
	Entries []Entry
	git     bool // listed by git
}

const indexHeader = "\n## Scoped instructions\n\nThese project instruction files are not loaded. Each applies to the paths\nshown; read it with bash when working there."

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
			if _, err := os.Stat(filepath.Join(workspace, filepath.FromSlash(e.Path))); err != nil {
				return indexHeader + " Paths are\nrelative to " + strconv.Quote(x.Dir) + ".\n\n"
			}
		}
	}
	return indexHeader + "\n\n"
}

func (x Index) render(limit int, header string) (string, int) {
	if len(x.Entries) == 0 {
		return "", 0
	}
	ends := []int{len(header)} // the text's length with n entries
	var b strings.Builder
	b.WriteString(header)
	for _, e := range x.Entries {
		b.WriteString("- " + strconv.Quote(e.Path) + " (" + e.Scope + ")")
		if e.Description != "" {
			b.WriteString(": " + e.Description)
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
	scan func(ctx context.Context, dirs []string) (Index, error)

	mu       sync.Mutex
	projects map[string]*indexState
}

type indexState struct {
	last    Index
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
			index, err := x.scan(scanCtx, dirs)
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

func scanIndex(ctx context.Context, dirs []string) (Index, error) {
	start := dirs[len(dirs)-1]
	index := Index{Dir: start}
	for _, dir := range dirs {
		index.Entries = append(index.Entries, ruleIndex(ctx, start, dir)...)
	}
	sortEntries(index.Entries)
	nested, git := nestedIndex(ctx, start)
	index.Entries, index.git = append(index.Entries, nested...), git
	// A search cut short is not a result.
	return index, ctx.Err()
}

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
func nestedIndex(ctx context.Context, start string) ([]Entry, bool) {
	var specs []string
	for _, name := range nestedNames {
		specs = append(specs, "*"+name)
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
			list = append(list, Entry{Path: p, File: File{start, filepath.FromSlash(p), "Indexed"}})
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
		_, description, ok := indexHead(root, e.File.Name, seen[dir])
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
		if strings.HasPrefix(dir, ".") || dir == "vendor" || dir == "node_modules" || dir == "third_party" {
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

// ruleIndex lists the rules folders of dir, the start directory or one above.
func ruleIndex(ctx context.Context, start, dir string) []Entry {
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
	for _, folder := range ruleFolders {
		count, visited := 0, 0
		_ = fs.WalkDir(root.FS(), folder, func(p string, d fs.DirEntry, err error) error {
			if visited++; ctx.Err() != nil || visited > ruleEntries {
				return fs.SkipAll
			}
			if err != nil {
				return nil // unreadable or missing: the rest still counts
			}
			depth := strings.Count(strings.TrimPrefix(p, folder), "/")
			if d.IsDir() {
				if depth >= ruleDepth {
					return fs.SkipDir
				}
				return nil
			}
			rel := path.Join(up, p)
			if !strings.HasSuffix(p, ".md") || len(rel) > indexPathBytes {
				return nil
			}
			if count++; count > ruleFiles {
				return fs.SkipAll
			}
			name := filepath.FromSlash(p)
			meta, description, ok := indexHead(root, name, &seen)
			if !ok {
				return nil
			}
			globs := meta["paths"]
			if globs == "" {
				globs = meta["globs"]
			}
			scope := cleanField(strings.Join(frontmatter.List(globs), ", "))
			if scope == "" {
				scope = up + "/"
			}
			out = append(out, Entry{
				File: File{dir, name, "Indexed"}, Path: rel, Scope: scope,
				Description: description, folder: path.Join(up, folder),
			})
			return nil
		})
	}
	return out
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

// indexHead reads the start of a file for its frontmatter and description.
// ok is false for one to leave out: empty, not regular, outside root, or the
// same as one in seen.
func indexHead(root *os.Root, name string, seen *distinct) (meta map[string]string, description string, ok bool) {
	text, info, cut, err := readIn(root, name, indexHeadBytes)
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
