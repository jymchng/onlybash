package tui

// The setting spellcheck underlines the words of the prompt that aspell,
// hunspell or ispell do not know. A checker runs for new words only, one at a
// time and for a moment.

import (
	"context"
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/spell"
)

const (
	spellPause   = 400 * time.Millisecond // after typing
	spellMost    = 500                    // words at a time
	spellFails   = 2                      // in a row
	spellTooSlow = 3
)

type spelling struct {
	unknown      map[string]bool // by word; false is known
	running, off bool
	fails, slow  int
	checker      *spell.Checker
	pen          string // the escape codes that begin the underline
}

type spelledMsg struct {
	words, unknown []string
	err            error
}

// newSpelling is nil unless the setting is on.
func newSpelling(o *Options) *spelling {
	if s := o.screen().Spellcheck; s == nil || !s.Enabled || o.Plain {
		return nil
	}
	return &spelling{unknown: map[string]bool{}}
}

// checkSpelling asks about the words that no answer is there for.
func (m *model) checkSpelling() tea.Cmd {
	s := m.spelling
	if s == nil || s.running || s.off || !m.spells() {
		return nil
	}
	var ask []string
	for i, line := range m.inputLines() {
		for _, w := range m.finished(i, line) {
			if _, known := s.unknown[w.Text]; !known && len(ask) < spellMost {
				s.unknown[w.Text] = false // once
				ask = append(ask, w.Text)
			}
		}
	}
	if len(ask) == 0 {
		return nil
	}
	if s.checker == nil {
		c, err := spell.Find(m.opts.screen().Spellcheck.Checker, m.opts.screen().Spellcheck.Language)
		if err != nil {
			m.stopSpelling(err)
			return nil
		}
		s.checker = c
	}
	s.running = true
	checker := s.checker
	return func() tea.Msg {
		time.Sleep(spellPause)
		unknown, err := checker.Unknown(context.Background(), ask)
		return spelledMsg{ask, unknown, err}
	}
}

// spells reports whether the prompt is text now.
func (m *model) spells() bool {
	return !m.shellMode && !m.vimSelecting() && !(m.find != nil && m.find.active) && m.histSearch == nil
}

func (m *model) stopSpelling(err error) {
	m.spelling.off = true
	m.toast, m.toastUntil = shownText(err.Error()), time.Now().Add(8*time.Second)
}

func (m *model) spelled(msg spelledMsg) {
	s := m.spelling
	s.running = false
	switch {
	case errors.Is(msg.err, context.DeadlineExceeded): // the words stay unmarked
		if s.slow++; s.slow >= spellTooSlow {
			m.stopSpelling(errors.New(i18n.T("spelling is no longer checked: the checker takes too long")))
		}
	case msg.err != nil:
		for _, w := range msg.words {
			delete(s.unknown, w) // the next try asks again
		}
		if s.fails++; s.fails >= spellFails {
			m.stopSpelling(msg.err)
		}
	default:
		s.fails = 0
		for _, w := range msg.unknown {
			s.unknown[w] = true
		}
	}
}

// finished are the words of a line of the prompt without the one being typed.
func (m *model) finished(line int, text string) []spell.Word {
	words := spell.Words(text)
	if line != len(m.pasteHead) {
		return words
	}
	at := m.input.Position()
	for i, w := range words {
		if w.To == at {
			return append(words[:i:i], words[i+1:]...)
		}
	}
	return words
}

// underline marks the unknown words in rows, which show line of the prompt;
// texts are the same rows as plain text.
func (m *model) underline(rows []string, line int, text string, texts []string) []string {
	s := m.spelling
	if s == nil || !m.spells() {
		return rows
	}
	var marks []spell.Word
	for _, w := range m.finished(line, text) {
		if s.unknown[w.Text] {
			marks = append(marks, w)
		}
	}
	if len(marks) == 0 {
		return rows
	}
	if s.pen == "" {
		style := m.styles.red.lipgloss()
		if c := m.opts.screen().Spellcheck.Color; themeColour(c) != "" {
			style = lipgloss.NewStyle().Foreground(lipgloss.Color(themeColour(c)))
		} else if c := themeColour("ansi:" + c); c != "" {
			style = lipgloss.NewStyle().Foreground(lipgloss.Color(c))
		}
		s.pen, _, _ = strings.Cut(style.Underline(true).Render("x"), "x")
	}
	out := append([]string(nil), rows...)
	from := 0
	for i := range min(len(rows), len(texts)) {
		row := []rune(texts[i])
		left := 0
		if line+i == 0 && len(m.pasteHead) == 0 {
			left = ansi.StringWidth(m.input.Prompt)
		}
		for _, w := range marks {
			a, b := max(w.From-from, 0), min(w.To-from, len(row))
			if a < b {
				out[i] = penOver(out[i], s.pen, left+ansi.StringWidth(string(row[:a])), left+ansi.StringWidth(string(row[:b])))
			}
		}
		from += len(row)
	}
	return out
}

// penOver writes the cells a to b of a row with pen on; the cursor in them
// keeps its own look.
func penOver(row, pen string, a, b int) string {
	if pen == "" {
		return row
	}
	var out strings.Builder
	in, at := false, 0
	for state := byte(0); row != ""; {
		seq, width, n, next := ansi.DecodeSequence(row, state, nil)
		row, state = row[n:], next
		if width > 0 && in != (at >= a && at < b) {
			if in = !in; in {
				out.WriteString(pen)
			} else {
				out.WriteString("\x1b[0m")
			}
		}
		out.WriteString(seq)
		if in && (seq == "\x1b[0m" || seq == "\x1b[m") {
			out.WriteString(pen)
		}
		at += width
	}
	if in {
		out.WriteString("\x1b[0m")
	}
	return out.String()
}
