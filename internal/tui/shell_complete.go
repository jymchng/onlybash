package tui

// Help while a "!" line is typed, as in Claude Code's shell mode: Tab
// completes from the earlier "!" lines of the project (again for an older
// one), and a word with a slash lists the files and folders it can become. And
// what waits when respondToBashCommands is false: the output of the commands,
// for the next prompt.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/termtext"
)

// heldShellBytes bounds the output that waits for one prompt.
const heldShellBytes = 400 << 10

type shellAid struct {
	// What was typed before the first Tab, and what Tab put there since.
	typed, shown string

	word   typedWord
	dir    string // of entries, as typed
	loaded bool
	asked  string // the folder being listed, as typed and "\x00"
	all    []shellPath
	rows   []shellPath // those that word can become
	sel    int
	shut   bool // Esc, until the word changes

	held    []shellDoneMsg
	sending int // how many of held the turn being started has
	waiting []shellPost
	echo    string // the line of the command that runs, as it was drawn
	left    []leftShell

	cut  bool          // the command that runs is stopped for what waits
	over chan struct{} // closed when it has ended
	live *liveShell    // the command that runs, or ran last (shell_live.go)
	made string        // the session that was made for a command in the background
}

type shellPath struct {
	name   string
	folder bool
}

// shellPathsMsg are the files of a folder.
type shellPathsMsg struct {
	dir   string
	paths []shellPath
}

// typedWord is the last word of a command line as the shell reads it.
type typedWord struct {
	start int    // where it begins in the line
	text  string // without quotes and backslashes
	quote byte   // the quote still open at its end
	home  bool   // it begins with a ~ that the shell expands
}

// lastTypedWord finds the word at the end of line. What separates commands,
// redirects or assigns ends a word: "x=./a", "cat<./b".
func lastTypedWord(line string) typedWord {
	w := typedWord{}
	var text []byte
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case w.quote == 0 && strings.IndexByte(" \t\n;|&()<>=", c) >= 0:
			w, text = typedWord{start: i + 1}, text[:0]
		case w.quote == 0 && (c == '"' || c == '\''):
			w.quote = c
		case w.quote == c && c != 0:
			w.quote = 0
		case c == '\\' && w.quote != '\'' && i+1 < len(line) &&
			(w.quote == 0 || strings.IndexByte("\"\\$`", line[i+1]) >= 0):
			i++
			text = append(text, line[i])
		default:
			if c == '~' && i == w.start {
				w.home = true
			}
			text = append(text, c)
		}
	}
	w.text = string(text)
	return w
}

// write is path in the place of w, as the shell reads it back.
func (w typedWord) write(path string, folder bool) string {
	var b strings.Builder
	switch w.quote {
	case '\'':
		b.WriteString("'" + strings.ReplaceAll(path, "'", `'\''`))
	case '"':
		b.WriteString(`"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(path))
	default:
		for i, r := range path {
			plain := r >= 0x80 || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' ||
				strings.ContainsRune("/._-+,:@%^", r) || r == '~' && (i > 0 || w.home)
			if !plain {
				b.WriteByte('\\')
			}
			b.WriteRune(r)
		}
	}
	if !folder {
		if w.quote != 0 {
			b.WriteByte(w.quote)
		}
		b.WriteByte(' ')
	}
	return b.String()
}

// folder is the part of the word up to its last slash, and the name after it.
func (w typedWord) split() (folder, name string) {
	at := strings.LastIndexByte(w.text, '/') + 1
	return w.text[:at], w.text[at:]
}

func (a *shellAid) open() bool { return len(a.rows) > 0 && !a.shut }

func (a *shellAid) closePaths() {
	a.word, a.dir, a.loaded, a.asked, a.all, a.rows, a.sel, a.shut = typedWord{}, "", false, "", nil, nil, 0, false
}

// syncShellPaths follows the word that is typed in shell mode. It returns the
// command that lists its folder, when that is another one.
func (m *model) syncShellPaths() tea.Cmd {
	a := m.shellAid
	line := m.input.Value()
	if !m.shellMode || m.mentionOpen || m.input.Position() != len([]rune(line)) {
		a.closePaths()
		return nil
	}
	w := lastTypedWord(line)
	if !strings.Contains(w.text, "/") {
		a.closePaths()
		return nil
	}
	if w == a.word {
		return nil
	}
	a.word, a.sel, a.shut = w, 0, false
	dir, _ := w.split()
	if a.loaded && a.dir == dir {
		a.filter()
		return nil
	}
	a.rows = nil
	if a.asked == dir+"\x00" {
		return nil
	}
	a.asked = dir + "\x00"
	from := filepath.FromSlash(dir)
	if rest, ok := strings.CutPrefix(dir, "~/"); ok && w.home {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		from = filepath.Join(home, filepath.FromSlash(rest))
	} else if !filepath.IsAbs(from) {
		from = filepath.Join(m.shellDir(), from)
	}
	return func() tea.Msg { return shellPathsMsg{dir: dir, paths: listShellPaths(from)} }
}

// listShellPaths are the entries of a folder; none when it cannot be read. A
// name that a line of the prompt cannot hold is left out.
func listShellPaths(dir string) (out []shellPath) {
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		name, folder := f.Name(), f.IsDir()
		if termtext.Printable(name) != name {
			continue
		}
		if f.Type()&os.ModeSymlink != 0 {
			to, err := os.Stat(filepath.Join(dir, name))
			folder = err == nil && to.IsDir()
		}
		out = append(out, shellPath{name: name, folder: folder})
	}
	return out
}

// listed takes the files of a folder, unless another one is wanted by now.
func (a *shellAid) listed(msg shellPathsMsg) {
	if a.asked != msg.dir+"\x00" {
		return
	}
	a.dir, a.all, a.loaded, a.asked = msg.dir, msg.paths, true, ""
	a.filter()
}

// filter keeps the paths that go on from the word. Hidden ones need their dot.
func (a *shellAid) filter() {
	_, name := a.word.split()
	low := strings.ToLower(name)
	a.rows = nil
	for _, p := range a.all {
		if len(a.rows) < mentionFileRows && strings.HasPrefix(strings.ToLower(p.name), low) && (p.name[0] != '.' || name != "") {
			a.rows = append(a.rows, p)
		}
	}
	if len(a.rows) == 1 && a.rows[0].name == name && !a.rows[0].folder {
		a.rows = nil // it is written out
	}
	a.sel = min(a.sel, max(0, len(a.rows)-1))
}

// shellPathMenu is the list above the prompt, "" when there is none.
func (m *model) shellPathMenu(width int) string {
	a := m.shellAid
	if !a.open() {
		return ""
	}
	dir, _ := a.word.split()
	rows := make([]mention, len(a.rows))
	for i, p := range a.rows {
		rows[i] = mention{Token: dir + p.name, Description: "file"}
		if p.folder {
			rows[i] = mention{Token: dir + p.name + "/", Description: "folder"}
		}
	}
	return mentionMenu(rows, a.sel, width, m.styles)
}

// shellCompleteKey handles the keys of completion in shell mode, and reports
// whether it took key. Enter is not one: it runs the line.
func (m *model) shellCompleteKey(key string) bool {
	a := m.shellAid
	if !m.shellMode {
		return false
	}
	if a.open() {
		switch key {
		case "up":
			a.sel = max(0, a.sel-1)
			return true
		case "down":
			a.sel = min(len(a.rows)-1, a.sel+1)
			return true
		case "esc":
			a.shut = true
			return true
		case "tab":
			dir, _ := a.word.split()
			p := a.rows[a.sel]
			path := dir + p.name
			if p.folder {
				path += "/"
			}
			m.input.SetValue(m.input.Value()[:a.word.start] + a.word.write(path, p.folder))
			m.input.CursorEnd()
			return true
		}
		return false
	}
	if key != "tab" || m.composedInput() == "" {
		return false
	}
	if a.asked == "" { // else its files are on their way
		m.completeShellLine()
	}
	return true
}

// completeShellLine puts the newest earlier "!" line that begins with what is
// typed into the prompt, or the next older one after itself.
func (m *model) completeShellLine() {
	a, now := m.shellAid, m.composedInput()
	if now != a.shown {
		a.typed, a.shown = now, ""
	}
	var lines []string
	for i := len(m.inputHistory) - 1; i >= 0; i-- {
		line, ok := strings.CutPrefix(m.inputHistory[i], "!")
		if line = strings.TrimSpace(line); ok && line != a.typed && strings.HasPrefix(line, a.typed) && !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	if at := slices.Index(lines, a.shown) + 1; at < len(lines) {
		a.shown = lines[at]
		m.setComposed(a.shown)
		m.input.CursorEnd()
	}
}

// hold keeps a command and its output for the next prompt.
func (a *shellAid) hold(d shellDoneMsg) {
	a.held = append(a.held, d)
	size := 0
	for i := len(a.held) - 1; i >= 0; i-- {
		h := &a.held[i]
		size += min(len(h.stdout), shellContextBytes) + min(len(h.stderr), shellContextBytes)
		if size > heldShellBytes && h.stdout+h.stderr != "" {
			h.stdout, h.stderr = "(output left out: much more followed it)", ""
		}
	}
}

// send puts what is held into the metadata of the turn being started.
func (a *shellAid) send(metadata map[string]string) {
	a.sending = len(a.held)
	if a.sending == 0 {
		return
	}
	texts := make([]string, len(a.held))
	for i, d := range a.held {
		texts[i] = shellTurnInput(d)
	}
	if b, err := json.Marshal(texts); err == nil {
		metadata[core.MetaShellOutput] = string(b)
	}
}

// sent forgets what the started turn has. A turn that did not start leaves
// them for the next one.
func (a *shellAid) sent() {
	a.held, a.sending = a.held[min(a.sending, len(a.held)):], 0
}
