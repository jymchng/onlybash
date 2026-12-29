package tui

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// maxPastes bounds what notePaste keeps.
const maxPastes = 200

// provenance is what the prompt's text came from.
type provenance struct {
	pasted     []string // what came in without being typed
	pastesLost bool     // pasted was cut
	dropped    []string // paths pasted by themselves
	burst      string   // keys that came faster than a person types
	lastKey    time.Time
	spelling   *spelling // spellcheck.go; nil when it is off

	// Pasted pictures by the N of their [Image #N] (clipboard_image.go).
	pictures   map[int][]byte
	pictureSeq int
	pasting    bool                  // ctrl+v is reading the clipboard
	sendMarks  map[string]markedFile // by their marks (file_marks.go)

	// planMove is the next prompt, taken from an approved plan (plan_question.go).
	planMove *planMove

	noted *noticeLog // what the line above the prompt said (restart_cmd.go)
	typed *typedHistory
}

// Windows and some terminals send a paste as single keys. Keys closer together
// than burstGap, at least burstMin of them, are taken for one: a held key
// repeats every 30 ms, and nobody types that fast.
const (
	burstGap = 20 * time.Millisecond
	burstMin = 8
)

// noteInput sees every key that reaches the prompt.
func (m *provenance) noteInput(msg tea.KeyMsg, now time.Time) {
	if msg.Paste {
		m.endBurst()
		m.notePaste(normalizePaste(string(msg.Runes)))
		return
	}
	if now.Sub(m.lastKey) > burstGap {
		m.endBurst()
	}
	m.lastKey = now
	switch msg.Type {
	case tea.KeyRunes, tea.KeySpace:
		m.burst += string(msg.Runes)
	case tea.KeyEnter:
		m.burst += "\n"
	}
}

//go:noinline
func (m *provenance) endBurst() {
	if utf8.RuneCountInString(m.burst) >= burstMin {
		m.notePaste(m.burst)
	}
	m.burst = ""
}

// readClipboard is the text ctrl+v pastes.
var readClipboard = clipboard.ReadAll

// notePaste remembers text that came into the prompt without being typed. A
// path in it is not one the person named (PRD-073, section 2), unless the
// text is nothing but paths: that is a file dropped on the terminal.
func (m *provenance) notePaste(text string) {
	paths, only := findPaths(text)
	if only && !strings.Contains(text, "\n") {
		for _, p := range paths {
			m.dropped = append(m.dropped, p.path)
		}
		if !strings.Contains(text, "@") {
			return
		} // else it may be a pasted mention, which brings no file (fileMentions)
	}
	// Also without a slash: it may be the middle of a path.
	m.pasted = append(m.pasted, text)
	if n := len(m.pasted) - maxPastes; n > 0 {
		m.pasted = m.pasted[n:]
		m.pastesLost = true
	}
}

// namedFiles are the absolute paths the person typed or dropped in text, for
// core.MetaNamedFiles; "" for none.
func (m provenance) namedFiles(text string) string {
	m.endBurst() // on this copy: the burst may go on
	paths, _ := findPaths(text)
	var out []string
	bare := strings.NewReplacer(`\`, "", "'", "", `"`, "", "`", "").Replace
	for _, p := range paths {
		quoted := m.pastesLost || slices.ContainsFunc(m.pasted, func(s string) bool {
			s = bare(s)
			return strings.Contains(s, bare(p.word)) || strings.Contains(s, bare(p.path))
		})
		if (!quoted || slices.Contains(m.dropped, p.path)) && !slices.Contains(out, p.path) && len(out) < core.MaxNamedFiles {
			out = append(out, p.path)
		}
	}
	return strings.Join(out, "\n")
}

// foundPath is a path as it stood in the text, without quotes and
// backslashes, and what it means.
type foundPath struct {
	word, path string
	from, to   int // where it is in the text, with its quotes
}

// findPaths finds the absolute paths in text, as typed or as a terminal
// writes a dropped file: quoted, with backslashes, or as a file:// address.
// only reports that there is nothing else in it.
func findPaths(text string) (paths []foundPath, only bool) {
	only = true
	for i := 0; i < len(text); {
		if strings.IndexByte(" \t\r\n", text[i]) >= 0 {
			i++
			continue
		}
		start := i
		for i < len(text) && strings.IndexByte("([{<@", text[i]) >= 0 {
			i++
		}
		word, end := shellWord(text, i)
		p := absolutePath(word)
		if p == "" {
			only = false
		} else {
			paths = append(paths, foundPath{word: word, path: p, from: i, to: pathEnd(text, i, end)})
		}
		i = max(end, start+1)
	}
	return paths, only && len(paths) > 0
}

// pathEnd is the end of the word at i without the punctuation behind it.
func pathEnd(s string, i, end int) int {
	if strings.IndexByte("'\"`", s[i]) >= 0 {
		return end
	}
	return i + len(strings.TrimRight(s[i:end], ".,;:?!)]}>'\"`"))
}

// shellWord reads the word at i, without its quotes and backslashes, and
// returns where it ends. An unquoted one loses the punctuation behind it.
func shellWord(s string, i int) (string, int) {
	if i < len(s) && strings.IndexByte("'\"`", s[i]) >= 0 {
		var b textBuilder
		q := s[i]
		for at := i + 1; ; {
			n := strings.IndexByte(s[at:], q)
			if n < 0 {
				break // an apostrophe, not a quote
			}
			b.WriteString(s[at : at+n])
			at += n + 1
			if q == '\'' && strings.HasPrefix(s[at:], `\''`) { // the shell's way to write '
				b.WriteByte('\'')
				at += 3
				continue
			}
			return b.String(), at
		}
	}
	var b textBuilder
	at := i
	for ; at < len(s) && strings.IndexByte(" \t\r\n", s[at]) < 0; at++ {
		if s[at] == '\\' && runtime.GOOS != "windows" && at+1 < len(s) && s[at+1] != '\n' {
			at++
		}
		b.WriteByte(s[at])
	}
	return strings.TrimRight(b.String(), ".,;:?!)]}>'\"`"), at
}

// absolutePath is word as a clean absolute path, "" when it is none.
func absolutePath(word string) string {
	if rest, ok := strings.CutPrefix(word, "file://"); ok {
		if u, err := url.PathUnescape(strings.TrimPrefix(rest, "localhost")); err == nil {
			word = u
			if runtime.GOOS == "windows" {
				word = strings.TrimPrefix(word, "/") // /C:/x.png
			}
		}
	}
	if rest, ok := strings.CutPrefix(word, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		word = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(word) || strings.ContainsAny(word, "\n\x00") {
		return ""
	}
	return filepath.Clean(word)
}
