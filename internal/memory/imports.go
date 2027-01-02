package memory

// Imports in instruction files, as in Claude Code: "@docs/rules.md" loads
// that file with the one that names it, and block HTML comments, which are
// notes for people, are left out.

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/frontmatter"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

const (
	importHops   = 4
	importFiles  = 200  // loaded for one prompt
	importLength = 4096 // of a path
)

// Why an import was not loaded.
const (
	ImportMissing  = "missing"
	ImportOutside  = "outside this folder: you have not agreed yet"
	ImportDeclined = "outside this folder: you said no"
	importNotFile  = "not a regular file"
	importNotText  = "not a text file"
	importTooDeep  = "more than four imports deep"
	importTooMany  = "too many imported files"
)

// Imports says what instruction files may import.
type Imports struct {
	// Dir is the start directory, links resolved. A project's file imports
	// from elsewhere only when the person agreed (Outside); Declined is a no.
	Dir               string
	Outside, Declined bool
	// Refuse says why a file is never loaded, or "". It is asked about the
	// path as written and about the file it leads to.
	Refuse func(path string) string
}

// Loaded is an instruction file with its text, or one left out.
type Loaded struct {
	_         [0]func()
	File      File
	Text      string
	Truncated bool   // Text is only the start
	Size      int64  // of the whole file, in bytes
	From      string // the importing file; "" for a file that is no import; the folder of a rule above that needs a yes
	Named     string // the path as written after the @
	Why       string // why it was left out; "" when it was loaded
}

// CutText says for a person what a file of size bytes lost: why it was left
// out, or that only its first loaded bytes were read.
func CutText(size, loaded int64, why string) string {
	switch {
	case why != "" && size > 0:
		return "not loaded (" + sizeText(size) + "): " + why
	case why != "":
		return "not loaded: " + why
	}
	return "only the first " + sizeText(loaded) + " of " + sizeText(size) + " loaded"
}

func sizeText(n int64) string {
	if n < 1000 {
		return strconv.FormatInt(n, 10) + " bytes"
	}
	return strconv.FormatInt((n+500)/1000, 10) + " kB"
}

// Large reports whether the file has more than LargeFileChars characters.
func (l Loaded) Large() bool {
	return l.Truncated || len(l.Text) > LargeFileChars && utf8.RuneCountInString(l.Text) > LargeFileChars
}

// Problem is CutText for l, a remark when it is large, or "".
func (l Loaded) Problem() string {
	if l.Why != "" || l.Truncated {
		return CutText(l.Size, int64(len(l.Text)), l.Why)
	}
	if l.Large() {
		return "large: " + strconv.Itoa(utf8.RuneCountInString(l.Text)) + " characters, sent with every request"
	}
	return ""
}

type loader struct {
	Imports
	ctx      context.Context
	home     string
	run      *project
	out      []Loaded
	seen     []fs.FileInfo // each file is taken once
	reported map[string]bool
	count    int
}

func newLoader(ctx context.Context, files []File, im Imports) *loader {
	l := &loader{Imports: im, ctx: ctx, reported: map[string]bool{}}
	l.home, _ = os.UserHomeDir()
	var settings []string
	for _, f := range files {
		if f.Scope == "User" && !sameFolder(f.Root, l.home) {
			settings = append(settings, f.Root) // OnlyBash's own folder
		}
	}
	slices.Sort(settings)
	_, dirs := Project(im.Dir)
	l.run = newProject(l.home, dirs, slices.Compact(settings)...)
	return l
}

// rights say what a file may import without a question.
type rights struct {
	own bool   // from anywhere: it is the person's own
	dir string // else from this folder
}

// rightsOf are those of a file at path, without links, that the person's own
// file led to. Another repository has its own limits, as the project has.
func (l *loader) rightsOf(path string) rights {
	if dir := l.run.limit(path); dir != "" {
		return rights{dir: dir}
	}
	return rights{own: true}
}

// Load reads files and what they import. Imports follow the file that names
// them; a file that is there twice, or empty, is not repeated.
func Load(ctx context.Context, files []File, im Imports) []Loaded {
	l := newLoader(ctx, files, im)
	type base struct {
		file    Loaded
		real    string
		imports []string
		may     rights
	}
	var bases []base
	for _, f := range files { // first, so that none of them counts as an import
		if ctx.Err() != nil {
			return nil
		}
		if f.Text != "" {
			bases = append(bases, base{file: Loaded{File: f, Text: f.Text, Size: int64(len(f.Text))}})
			continue
		}
		if f.Above {
			if _, err := os.Lstat(f.Path()); err != nil {
				continue
			}
			if why := l.refuseAbove(f); why != "" {
				bases = append(bases, base{file: Loaded{File: f, Why: why}})
				continue
			}
		}
		var text string
		var info fs.FileInfo
		var truncated, linked, theirs bool
		var err error
		if f.Scope == "User" {
			var at place
			text, at, truncated, err = l.readOwn(f)
			info, linked, theirs = at.info, at.linked, at.theirs
		} else {
			text, info, truncated, err = readFile(f.Root, f.Name)
		}
		if err != nil {
			if _, there := os.Lstat(f.Path()); there == nil {
				out := Loaded{File: f, Why: unread(err)}
				if errors.Is(err, errLinkLarge) {
					out.Size = info.Size()
				}
				bases = append(bases, base{file: out})
			}
			continue
		}
		if f.isRule() {
			if _, body, err := frontmatter.Split(text); err == nil {
				text = body // a description is for a list of rules
			}
		}
		if strings.TrimSpace(text) == "" || !l.isNew(info) {
			continue
		}
		if f.Above && f.isRule() {
			if why := l.aboveRule(); why != "" {
				bases = append(bases, base{file: Loaded{File: f, From: f.Root, Named: filepath.ToSlash(f.Name), Why: why}})
				continue
			}
		}
		b := base{file: Loaded{File: f, Truncated: truncated, Size: info.Size()}, real: f.Path(), may: rights{own: f.Scope != "Project", dir: l.Dir}}
		if p, err := filepath.EvalSymlinks(b.real); err == nil {
			b.real = p
		}
		if linked {
			if b.may = l.rightsOf(b.real); theirs && b.may.own {
				b.may = rights{dir: l.Dir}
			}
		} else if f.Scope == "User" {
			if dir := l.run.repository(b.real); dir != "" {
				b.may = rights{dir: dir}
			}
		}
		b.file.Text, b.imports = parse(text, truncated)
		bases = append(bases, b)
	}
	for _, b := range bases {
		l.out = append(l.out, b.file)
		l.follow(b.imports, b.real, b.file.File.Scope, b.may, 1)
	}
	return l.out
}

func readFile(dir, name string) (string, fs.FileInfo, bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", nil, false, err
	}
	defer root.Close()
	return readIn(root, name, maxFileBytes)
}

func (l *loader) isNew(info fs.FileInfo) bool {
	if l.known(info) {
		return false
	}
	l.seen = append(l.seen, info)
	return true
}

func (l *loader) known(info fs.FileInfo) bool {
	return slices.ContainsFunc(l.seen, func(s fs.FileInfo) bool { return os.SameFile(s, info) })
}

// follow loads the imports named in the file from, which has these rights.
func (l *loader) follow(named []string, from, scope string, may rights, hop int) {
	for _, name := range named {
		if l.ctx.Err() != nil {
			return
		}
		path, real, name := l.find(name, filepath.Dir(from))
		if path == "" {
			continue
		}
		in := Loaded{File: File{Root: filepath.Dir(path), Name: filepath.Base(path), Scope: scope}, From: from, Named: name}
		var info fs.FileInfo
		if real == "" {
			if in.Why = ImportMissing; !strings.ContainsAny(name, "/.") {
				continue // "@someone" names no file
			}
		} else {
			var err error
			info, err = os.Stat(real)
			switch {
			case err != nil:
				in.Why = ImportMissing
			case l.known(info):
				continue
			default:
				in.File.Root, in.File.Name = filepath.Dir(real), filepath.Base(real)
				in.Why = l.refusal(path, real, info, may, hop)
			}
		}
		var imports []string
		if in.Why == "" {
			dir, file := in.File.Root, in.File.Name
			if !may.own && Within(may.dir, real) {
				// Opened from that folder, so that a link put there since the
				// check cannot lead out of it.
				dir = may.dir
				file, _ = filepath.Rel(dir, real)
			}
			text, got, truncated, err := readFile(dir, file)
			switch {
			case err != nil:
				in.Why = ImportMissing
			case !isText(text):
				in.Why = importNotText
			case !l.isNew(got):
				continue
			default:
				l.count++
				in.Truncated, in.Size = truncated, got.Size()
				in.Text, imports = parse(text, truncated)
			}
		}
		if in.Why != "" {
			if l.reported[in.File.Path()] {
				continue
			}
			l.reported[in.File.Path()] = true
		}
		l.out = append(l.out, in)
		// What a file of a project names is that project's word, whoever
		// imported the file.
		next := may
		if may.own && len(imports) > 0 {
			next = l.rightsOf(real)
		}
		l.follow(imports, real, scope, next, hop+1)
	}
}

func (l *loader) refusal(path, real string, info fs.FileInfo, may rights, hop int) string {
	if l.Refuse != nil {
		for _, p := range []string{path, real} {
			if why := l.Refuse(p); why != "" {
				return why
			}
		}
	}
	switch {
	case !info.Mode().IsRegular(), ofSystem(real) && !ofSystem(l.Dir):
		return importNotFile
	case !may.own && !l.Outside && !Within(may.dir, real):
		if l.Declined {
			return ImportDeclined
		}
		return ImportOutside
	case hop > importHops:
		return importTooDeep
	case l.count >= importFiles:
		return importTooMany
	}
	return ""
}

// find is the file an import names: its path, where that leads with links
// resolved ("" when nothing is there), and the name without the punctuation
// that followed it. The path is "" for a name that cannot be one.
func (l *loader) find(name, dir string) (path, real, as string) {
	for _, n := range []string{name, strings.TrimRight(name, ".,;:!?)]}>*_'\"")} {
		if n == "" {
			break
		}
		p := filepath.FromSlash(n)
		if rest, ok := strings.CutPrefix(n, "~/"); ok {
			if l.home == "" {
				break
			}
			p = filepath.Join(l.home, filepath.FromSlash(rest))
		} else if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		path, as = filepath.Clean(p), n
		if real, err := filepath.EvalSymlinks(path); err == nil {
			if abs, err := filepath.Abs(real); err == nil {
				return path, abs, as
			}
		}
	}
	return path, "", as
}

// Within reports whether path is dir or below it; both have links resolved.
func Within(dir, path string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

func isText(s string) bool {
	return !strings.Contains(s, "\x00") && strings.HasPrefix(http.DetectContentType([]byte(s)), "text/")
}

var (
	fenceOpen    = lazyregexp.New("^[ \t>]*(?:(?:[-*+]|[0-9]+[.)])[ \t]+)*(`{3,}|~{3,})([^\n]*)")
	commentStart = lazyregexp.New(`^ {0,3}<!--`)
)

// parse returns text without its block comments, and the paths it imports.
// Both leave fenced code alone. cut says that the end of the text is missing.
func parse(text string, cut bool) (string, []string) {
	if !strings.Contains(text, "<!--") && !strings.Contains(text, "@") {
		return text, nil
	}
	var out, prose calls.Builder
	var imports []string
	flush := func() {
		imports = append(imports, importsIn(prose.String())...)
		prose.Reset()
	}
	fence := ""
	for text != "" {
		line := text
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			line = text[:i+1]
		}
		m := fenceOpen.FindStringSubmatch(line)
		switch {
		case fence != "":
			mark := strings.TrimSpace(strings.TrimLeft(line, " \t>"))
			if len(mark) >= len(fence) && strings.Trim(mark, fence[:1]) == "" {
				fence = ""
			}
		case m != nil && (m[1][0] == '~' || !strings.Contains(m[2], "`")):
			flush()
			fence = m[1]
		case commentStart.MatchString(line):
			start := strings.Index(text, "<!--") + len("<!--")
			end := strings.Index(text[start:], "-->")
			if end < 0 && cut {
				flush()
				return out.String(), imports
			}
			if end >= 0 {
				flush()
				text = text[start+end+len("-->"):]
				if rest, after, _ := strings.Cut(text, "\n"); strings.TrimSpace(rest) == "" {
					text = after
				}
				continue
			}
			prose.WriteString(line)
		case strings.TrimSpace(line) == "":
			flush()
		default:
			prose.WriteString(line)
		}
		out.WriteString(line)
		text = text[len(line):]
	}
	flush()
	return out.String(), imports
}

// importsIn lists the @paths of one paragraph, outside its code spans. "\ "
// is a space in a path.
func importsIn(s string) []string {
	var out []string
	space := true // before s[i]
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\':
			i, space = i+2, false
			continue
		case c == '`':
			n := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
			i, space = i+n, false
			for j := i; j < len(s); {
				if s[j] != '`' {
					j++
					continue
				}
				k := len(s[j:]) - len(strings.TrimLeft(s[j:], "`"))
				if j += k; k == n {
					i = j
					break
				}
			}
			continue
		case c == '@' && space:
			var path calls.Builder
			j := i + 1
			for ; j < len(s) && s[j] != '`' && !unicode.IsSpace(rune(s[j])); j++ {
				if s[j] == '\\' && j+1 < len(s) && s[j+1] == ' ' {
					j++
				}
				path.WriteByte(s[j])
			}
			if p := path.String(); importable(p) {
				out = append(out, p)
			}
			i, space = j, false
			continue
		}
		space = c == ' ' || c == '\t' || c == '\n' || c == '\r'
		i++
	}
	return out
}

func importable(p string) bool {
	if p == "" || len(p) > importLength || strings.ContainsAny(p[:1], `"'@`) {
		return false
	}
	// On Windows a path has forward slashes, and one to another machine
	// would send it the person's credentials.
	return runtime.GOOS != "windows" || !strings.Contains(p, `\`) && !strings.HasPrefix(p, "//")
}
