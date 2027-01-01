package tui

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
)

// A file dropped into a conversation on another computer shows as a mark in
// the prompt, [File keys.txt → gpu], before anything is sent: a terminal
// writes a dropped file as its path, and a path copied out of an answer looks
// the same. Only what has a mark on Enter goes there. A path is text.

// markedFile is what a mark stands for: the file as it was then. If it has
// something else in it on Enter, or a link leads elsewhere, it stays here.
type markedFile struct {
	path, place string
	fileSeen
}

// fileSeen is what was found behind a path.
type fileSeen struct {
	link string // where it leads, if it goes through a link
	last bool   // the file itself is one
	sum  [sha256.Size]byte
}

// fileMarksMsg names the files of a pasted text that can go to place.
type fileMarksMsg struct {
	text, place string
	conv        int
	files       []foundPath
	seen        []fileSeen // of files
	why         []string   // of those that cannot
}

// markFiles looks at a text pasted into the prompt: nil unless it is nothing
// but paths and the conversation is on another computer.
func (m *model) markFiles(raw string) tea.Cmd {
	text, place, c := normalizePaste(raw), m.signInPlace(), m.opts.Client
	paths, only := findPaths(text)
	if place == "" || c == nil || !only || strings.Contains(text, "\n") || m.shellMode || m.viewedEntry() != nil {
		return nil
	}
	if first := m.inputLines()[0]; strings.HasPrefix(first, "/") {
		if name, _, _ := strings.Cut(first, " "); !m.isPrompt(name) {
			return nil // the path is for the command
		}
	}
	msg, stays := fileMarksMsg{text: text, place: place, conv: m.conv}, m.staysHere()
	return func() tea.Msg {
		for _, p := range paths {
			if _, err := os.Lstat(p.path); err != nil {
				continue // a path of the other computer
			}
			_, seen, why := readToSend(p.path, stays)
			if why != "" {
				msg.why = append(msg.why, stayed(p.path, place, why))
				continue
			}
			msg.files, msg.seen = append(msg.files, p), append(msg.seen, seen)
		}
		ctx, cancel := context.WithTimeout(context.Background(), clipboardWait)
		defer cancel()
		if len(msg.files)+len(msg.why) == 0 || !c.TakesFiles(ctx) {
			return nil // as text; filesToSend says that they stay
		}
		return msg
	}
}

// applyFileMarks puts the marks where the text was pasted. If it is no longer
// there, or was sent, it stays text.
func (m *model) applyFileMarks(msg fileMarksMsg) {
	if msg.conv != m.conv || msg.place != m.signInPlace() {
		return
	}
	for _, why := range msg.why {
		m.pictureNotice(why)
	}
	if len(msg.files) == 0 {
		return
	}
	marked, end := "", 0
	for i, f := range msg.files {
		marked += msg.text[end:f.from] + m.markFor(markedFile{f.path, msg.place, msg.seen[i]})
		end = f.to
	}
	marked += msg.text[end:]
	v, pasted := m.input.Value(), spacedTabs(msg.text)
	if !strings.Contains(v, pasted) {
		pasted = inputRow(msg.text)
	}
	if at := strings.LastIndex(v, pasted); at >= 0 {
		cur := len(string([]rune(v)[:min(m.input.Position(), utf8.RuneCountInString(v))]))
		if cur >= at+len(pasted) {
			cur += len(marked) - len(pasted)
		} else if cur > at {
			cur = at + len(marked)
		}
		v = v[:at] + marked + v[at+len(pasted):]
		m.input.SetValue(v)
		m.input.SetCursor(utf8.RuneCountInString(v[:cur]))
	} else if !replaceLast(m.pasteHead, pasted, marked) && !replaceLast(m.pasteTail, pasted, marked) {
		return
	}
	for _, f := range msg.files { // typed later, the path is one that was typed
		m.dropped = slices.DeleteFunc(m.dropped, func(p string) bool { return p == f.path })
	}
	goes := i18n.F("Goes to %s with this prompt: %s", msg.place, joinPaths(&msg))
	if m.width > 0 && utf8.RuneCountInString(goes) > m.width-2 {
		m.tellFiles([]string{goes})
		return
	}
	m.toast, m.toastUntil = goes, time.Now().Add(8*time.Second)
}

// inputRow is a line as the text input keeps it when it is typed there.
func inputRow(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		} else if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func joinPaths(msg *fileMarksMsg) string {
	var out []string
	for i, f := range msg.files {
		text := shownText(f.path)
		if to := msg.seen[i].link; to != "" {
			text = i18n.F("%s (a link to %s)", text, shownText(to))
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

func replaceLast(rows []string, old, with string) bool {
	for i, row := range slices.Backward(rows) {
		if at := strings.LastIndex(row, old); at >= 0 {
			rows[i] = row[:at] + with + row[at+len(old):]
			return true
		}
	}
	return false
}

// markFor is the mark of a file: another one for another file of that name.
func (m *model) markFor(file markedFile) string {
	short := func(path string) string {
		return ansi.Truncate(strings.NewReplacer("[", "(", "]", ")").Replace(shownText(filepath.Base(path))), 40, "…")
	}
	name, place := short(file.path), file.place
	if file.last {
		name = i18n.F("%s (a link to %s)", name, short(file.link))
	}
	for n := 1; ; n++ {
		mark := fmt.Sprintf("[File %s → %s]", name, shownText(place))
		if n > 1 {
			mark = fmt.Sprintf("[File %s #%d → %s]", name, n, shownText(place))
		}
		f, taken := m.sendMarks[mark]
		if taken && (f.path != file.path || f.place != place) {
			continue
		}
		if m.sendMarks == nil {
			m.sendMarks = map[string]markedFile{}
		}
		m.sendMarks[mark] = file
		return mark
	}
}

type placedMark struct {
	markedFile
	from, to int
}

// filesIn are the marks in text, in their order. One typed by hand, with no
// file behind it, is text.
func (m *model) filesIn(text string) []placedMark {
	var out []placedMark
	for mark, f := range m.sendMarks {
		for at := 0; ; {
			i := strings.Index(text[at:], mark)
			if i < 0 {
				break
			}
			out = append(out, placedMark{f, at + i, at + i + len(mark)})
			at += i + len(mark)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].from < out[j].from })
	return out
}

// filesToSend are the files that go with a prompt to another computer; nil
// when the conversation is here. A mark for another place becomes its path.
func (m *model) filesToSend(text string) (string, *sending) {
	place := m.signInPlace()
	marks := m.filesIn(text)
	if len(marks) > 0 {
		m.toast = "" // that they go; what became of them is said next
	}
	for _, f := range slices.Backward(marks) {
		if f.place != place {
			text = text[:f.from] + promptPath(f.path) + text[f.to:]
			if place != "" {
				m.tellFiles([]string{stayed(f.path, place, i18n.T("Copy it there first."))})
			}
		}
	}
	if place == "" {
		return text, nil
	}
	if m.spare == nil {
		m.spare = &spareNames{}
	}
	s := &sending{place: place, stays: m.staysHere(), spare: m.spare}
	for _, f := range m.filesIn(text) {
		s.files = append(s.files, &sentFile{markedFile: f.markedFile, from: f.from, to: f.to, id: newSendID()})
	}
	paths, _ := findPaths(text)
	for _, p := range paths { // dropped, but without a mark
		if _, err := os.Stat(p.path); err == nil && slices.Contains(m.dropped, p.path) {
			m.tellFiles([]string{stayed(p.path, place, i18n.T("Copy it there first."))})
			m.dropped = slices.DeleteFunc(slices.Clone(m.dropped), func(d string) bool { return d == p.path })
		}
	}
	return text, s
}

// withPaths is text for the history file: in another session a mark would
// stand for nothing.
func (m *model) withPaths(text string) string {
	for _, f := range slices.Backward(m.filesIn(text)) {
		text = text[:f.from] + promptPath(f.path) + text[f.to:]
	}
	return text
}

// unmarkedPastes are the long pastes, which the prompt shows only as a token:
// a mark inside one is not seen, so it sends nothing.
func (m *model) unmarkedPastes() map[int]string {
	out := m.pastes
	if len(m.sendMarks) > 0 {
		out = maps.Clone(m.pastes)
	}
	for id, text := range out {
		for _, f := range slices.Backward(m.filesIn(text)) {
			text = text[:f.from] + strings.Replace(text[f.from:f.to], "→", "->", 1) + text[f.to:]
			out[id] = text
		}
	}
	return out
}

// fileMarkKey makes a mark act as one character (pasteTokenKey). at is the
// byte of v where the cursor is.
func (m *model) fileMarkKey(key, v string, at int) bool {
	for _, f := range m.filesIn(v) {
		switch {
		case key == "right" && f.from == at:
			m.input.SetCursor(utf8.RuneCountInString(v[:f.to]))
		case key == "left" && f.to == at:
			m.input.SetCursor(utf8.RuneCountInString(v[:f.from]))
		case key == "backspace" && f.to == at:
			m.toast = "" // that it goes
			m.input.SetValue(v[:f.from] + v[f.to:])
			m.input.SetCursor(utf8.RuneCountInString(v[:f.from]))
		default:
			continue
		}
		return true
	}
	return false
}
