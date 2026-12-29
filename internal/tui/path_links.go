package tui

// A path in an answer that names a file of the project is underlined, and a
// click shows the file beside the conversation (file_side.go). After Claude
// Code's documentation ("View a file beside the conversation"). mdInline
// finds what looks like a path and puts mdPathPen before it; whether the file
// is there is asked for what is on the screen only.

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// mdPathPen marks what looks like a path. As a style it changes nothing.
const mdPathPen = "\x1b[55m"

func pathByte(c byte, code bool) bool {
	return mdAlnum(c) || mdIn("/._-+@", c) || code && (c >= 0x80 || mdIn("[]()", c))
}

// pathRef is where the path that starts at s[i] ends, with a line behind it
// (app.go:12, app.go:12-20, app.go#L12), 0 for none. In code a name without
// a "/" or "." counts too: `Makefile`.
func pathRef(s string, i int, code bool) int {
	if i > 0 && (pathByte(s[i-1], false) || mdIn(`:\=#~$%&?`, s[i-1])) || !pathByte(s[i], code) || mdIn("-+@", s[i]) {
		return 0
	}
	j := i
	for j < len(s) && j-i <= mdLine && pathByte(s[j], code) {
		j++
	}
	rest := s[j:]
	for !code && j > i && s[j-1] == '.' { // the end of a sentence
		j--
	}
	name := s[i:j]
	if !code && !strings.Contains(name, "/") {
		if dot := strings.LastIndexByte(name, '.'); dot < 0 || dot == len(name)-1 {
			return 0
		}
	}
	if strings.HasPrefix(name, "//") || strings.HasPrefix(rest, "://") || strings.HasSuffix(name, "/") ||
		rest != "" && mdIn(`\*?{<$%=~`, rest[0]) || strings.Trim(name, "./") == "" {
		return 0
	}
	if n := len(pathLineRE.FindString(rest)); n > 0 && (n == len(rest) || !mdAlnum(rest[n])) && j == len(s)-len(rest) {
		j += n
	}
	return j
}

var (
	pathLineRE = lazyregexp.New(`^(?::[0-9]{1,7}(?:[-:][0-9]{1,7})?|#L[0-9]{1,7}(?:-L?[0-9]{1,7})?)`)
	pathPartRE = lazyregexp.New(`^(.*?)(?:(?::|#L)([0-9]+)(?:[-:]L?[0-9]+)?)?$`)
)

// pathParts takes the line from behind a path, 0 for none.
func pathParts(ref string) (name string, line int) {
	f := pathPartRE.FindStringSubmatch(ref)
	if f == nil {
		return ref, 0
	}
	line, _ = strconv.Atoi(f[2])
	return f[1], line
}

// linkedCall is RenderTool with marks before the paths in the preview.
func linkedCall(o *Options, name, preview string) string {
	st := stylesFor(o)
	if o.ScreenReader != "" || o.Plain || preview == "" {
		return RenderTool(o, name, preview)
	}
	return st.accent.Render("● ") + toolDisplayName(name) + dimPaths(st, "("+preview+")") + "\n"
}

// dimPaths draws a text in one row dimmed, with a mark before each path.
func dimPaths(st *styles, text string) string {
	var b textBuilder
	from := 0
	for i := 0; i < len(text) && !st.plain; {
		end := pathRef(text, i, false)
		if end == 0 {
			i++
			continue
		}
		if !strings.Contains(text[i:min(len(text), end+len("…"))], "…") { // cut: that is another name
			if from < i {
				b.WriteString(st.dim.Render(text[from:i]))
			}
			b.WriteString(mdPathPen + strings.TrimSuffix(st.dim.Render(text[i:end]), "\x1b[0m") + "\x1b[0m")
			from = end
		}
		i = end
	}
	if from < len(text) {
		b.WriteString(st.dim.Render(text[from:]))
	}
	return b.String()
}

// pathHit is what a path was found to be a moment ago.
type pathHit struct {
	file string // "" for no file of the project
	at   time.Time
}

const pathFresh = 5 * time.Second

// linksPaths reports that a click on a path can show the file.
func (m *model) linksPaths() bool {
	return m.showsFiles() && !envvar.Truthy(envvar.DisableMouse) && !envvar.Truthy(envvar.DisableMouseClicks)
}

// showsFiles reports that there is a place for a file, and that it is here.
func (m *model) showsFiles() bool {
	return m.side.window >= sideFits && !m.styles.plain && !m.opts.RemoteServer && m.opts.ScreenReader == ""
}

// projectFile finds the file that a path in an answer names: a regular file
// inside the project, "" for anything else.
func (m *model) projectFile(name string) string {
	s := m.side
	if hit, ok := s.paths[name]; ok && time.Since(hit.at) < pathFresh {
		return hit.file
	}
	if s.paths == nil || len(s.paths) > 1000 {
		s.paths = map[string]pathHit{}
	}
	dir := projectDir(&m.opts)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	file := fileInProject(dir, name)
	s.paths[name] = pathHit{file, time.Now()}
	return file
}

func fileInProject(dir, name string) string {
	if dir == "" || name == "" || strings.HasPrefix(name, "//") || strings.ContainsAny(name, "\\\x00") {
		return "" // \\server\share would send the person's name there
	}
	root := repoRoot(dir)
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		return ""
	}
	name = filepath.FromSlash(name)
	places := []string{filepath.Join(dir, name), filepath.Join(root, name)}
	if filepath.IsAbs(name) {
		places = []string{name}
	}
	for _, p := range places {
		// Before anything is asked of the disk: a path outside may be a
		// folder of another machine.
		if !within(root, p) && !within(real, p) {
			continue
		}
		if to, err := filepath.EvalSymlinks(p); err != nil || !within(real, to) {
			continue
		} else if info, err := os.Stat(to); err == nil && info.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

func within(dir, file string) bool {
	rel, err := filepath.Rel(dir, file)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// repoRoot is the folder of the git repository that dir is in, or dir.
func repoRoot(dir string) string {
	for at := dir; ; at = filepath.Dir(at) {
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			return at
		}
		if at == filepath.Dir(at) {
			return dir
		}
	}
}

// linkPaths underlines the paths on the screen that name a file.
func (m *model) linkPaths(screen string) string {
	if !strings.Contains(screen, mdPathPen) || !m.linksPaths() {
		return screen
	}
	parts := strings.Split(screen, mdPathPen)
	for i, p := range parts[1:] {
		text, rest, ok := strings.Cut(p, "\x1b[0m")
		if !ok || strings.Contains(text, "\n") {
			continue
		}
		words := strings.Split(text, " ")
		for k, w := range words {
			if name, _ := pathParts(stripANSI(w)); name != "" && m.projectFile(name) != "" {
				words[k] = "\x1b[4m" + w + "\x1b[24m"
			}
		}
		parts[i+1] = strings.Join(words, " ") + "\x1b[0m" + rest
	}
	return strings.Join(parts, "")
}

// pathSpan is a marked path of a row, from cell from up to cell to.
type pathSpan struct {
	text     string
	from, to int
}

func pathsIn(row string) (out []pathSpan) {
	at := 0
	parts := strings.Split(row, mdPathPen)
	for i, p := range parts {
		text := ""
		if i > 0 {
			text, _, _ = strings.Cut(p, "\x1b[0m")
		}
		col := at
		for _, w := range strings.Split(stripANSI(text), " ") {
			if n := ansi.StringWidth(w); n > 0 {
				out = append(out, pathSpan{w, col, col + n})
				col += n
			}
			col++
		}
		at += ansi.StringWidth(p)
	}
	return out
}

// pathAt is the path under a click, "" for none, with what of it is in the
// rows above and below.
func pathAt(lines []string, at spot) string {
	var hit pathSpan
	for _, s := range pathsIn(lines[at.line]) {
		if at.col >= s.from && at.col < s.to {
			hit = s
		}
	}
	if hit.text == "" {
		return ""
	}
	first := func(i int, s pathSpan) bool { // nothing stands before it
		return strings.TrimSpace(cutCells(stripANSI(lines[i]), 0, s.from)) == ""
	}
	last := func(i int, s pathSpan) bool {
		return s.to >= ansi.StringWidth(strings.TrimRight(stripANSI(lines[i]), " "))
	}
	text := hit.text
	for i, s := at.line, hit; i > 0 && first(i, s); i-- {
		above := pathsIn(lines[i-1])
		if len(above) == 0 || !last(i-1, above[len(above)-1]) {
			break
		}
		s = above[len(above)-1]
		text = s.text + text
	}
	for i, s := at.line, hit; i+1 < len(lines) && last(i, s); i++ {
		below := pathsIn(lines[i+1])
		if len(below) == 0 || !first(i+1, below[0]) {
			break
		}
		s = below[0]
		text += s.text
	}
	return text
}

// clickPath opens the path under a click.
func (m *model) clickPath(lines []string, at spot) (tea.Cmd, bool) {
	if !m.linksPaths() {
		return nil, false
	}
	joined := pathAt(lines, at)
	if joined == "" {
		return nil, false
	}
	for _, ref := range []string{joined, onePath(lines[at.line], at.col)} {
		name, line := pathParts(ref)
		if file := m.projectFile(name); file != "" {
			return m.openFile(file, name, line), true
		}
	}
	return nil, false
}

func onePath(row string, col int) string {
	for _, s := range pathsIn(row) {
		if col >= s.from && col < s.to {
			return s.text
		}
	}
	return ""
}

// nextPath is Ctrl+X F, the click's key: it opens the last path on the
// screen, and pressed again the one before.
func (m *model) nextPath() tea.Cmd {
	if !m.showsFiles() {
		if m.side.window < sideFits {
			m.say(i18n.F("A file opens beside the conversation from %d columns", sideFits))
		} else if m.opts.RemoteServer {
			m.say(i18n.T("The files are on the server's machine"))
		} else {
			m.say(i18n.T("No file opens beside the conversation in this mode"))
		}
		return nil
	}
	lines := m.displayLines()
	from, to := viewRange(len(lines), m.viewportHeight(), m.scroll)
	type found struct {
		file, name string
		line       int
	}
	var all []found
	for i := to - 1; i >= from; i-- {
		spans := pathsIn(lines[i])
		for k := len(spans) - 1; k >= 0; k-- {
			name, line := pathParts(spans[k].text)
			if file := m.projectFile(name); file != "" && !slices.Contains(all, found{file, name, line}) {
				all = append(all, found{file, name, line})
			}
		}
	}
	if len(all) == 0 {
		m.say(i18n.T("No path of a file of this project is on the screen"))
		return nil
	}
	n := 0
	if v := m.side.file; v != nil {
		n = v.nth % len(all)
	}
	cmd := m.openFile(all[n].file, all[n].name, all[n].line)
	m.side.file.nth = n + 1
	return cmd
}
