package tui

import (
	"bytes"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// What a person types while the program starts waits in the terminal, which
// still has the shell's modes: there Enter is the end of a line, "\n", and that
// is Ctrl+J to the prompt, a new line in the draft. So a prompt typed and sent
// during the start was never sent.

// earlyKeys knows whether what is read was typed before the program.
type earlyKeys struct {
	on     bool        // the next read is of what was typed before
	text   bool        // the reads before it had text
	broken bool        // and the end of a line
	enter  atomic.Bool // the next Ctrl+J is the Enter behind that
}

// begin is called when the terminal has the program's modes and before the first
// read: what can be read now was typed before.
func (r *escapeReader) begin() {
	if r != nil {
		r.early.on = waitReadable(r.f.Fd(), 0)
	}
}

// takeEarly looks at what one read gave of what was typed before the program had
// the terminal; full says that there may be more. It reads nothing itself: what
// does not fit into one read of Bubble Tea waits there for the next key.
func (r *escapeReader) takeEarly(full bool) {
	e := &r.early
	if !e.on {
		return
	}
	if full && waitReadable(r.f.Fd(), time.Millisecond) {
		e.text, e.broken = true, e.broken || bytes.IndexByte(r.pending, '\n') >= 0
		return
	}
	e.on = false
	if line, rest, ok := earlyLine(r.pending); ok && !e.broken && (e.text || len(line) > 0) {
		r.pending = append(append(line[:len(line):len(line)], '\n'), rest...)
		e.enter.Store(true)
	}
}

// earlyLine is the one line that b begins with, and what the terminal itself
// said behind it: its answers and focus reports come with the first read. Several
// lines may be a paste, which nothing marks as one yet: they stay a draft, so
// that nothing is sent line by line.
func earlyLine(b []byte) (line, rest []byte, ok bool) {
	line, rest, ok = bytes.Cut(b, []byte("\n"))
	rest = bytes.TrimLeft(rest, "\n")
	return line, rest, ok && bytes.IndexByte(rest, '\n') < 0 && (len(rest) == 0 || rest[0] == 0x1b)
}

// typed is what a message from the terminal means: a long paste has its text and an
// early line its Enter.
func (r *escapeReader) typed(p tea.Model, msg tea.Msg) tea.Msg {
	if r == nil {
		return msg
	}
	return r.early.enterFor(p, r.long.whole(msg))
}

// enterFor gives the end of an early line back as the Enter that it was, where
// that sends the prompt. It answers nothing: in a question, a list or a panel it
// stays what it is, and the line a draft.
func (e *earlyKeys) enterFor(p tea.Model, msg tea.Msg) tea.Msg {
	key, ok := msg.(tea.KeyMsg)
	if !ok || key.Type != tea.KeyCtrlJ || !e.enter.CompareAndSwap(true, false) {
		return msg
	}
	var m *model
	if r, ok := p.(*readerModel); ok {
		m = r.m
	} else {
		m = fromProgram(p)
	}
	if m == nil || m.question != nil || m.overlay != nil || m.confirming() || m.searching() {
		return msg
	}
	if _, panel := m.openPanel(); panel {
		return msg
	}
	return tea.KeyMsg{Type: tea.KeyEnter}
}
