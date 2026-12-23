package tui

// ctrl+r reverse search through the input history (PRD-051), as in a shell:
// a line above the prompt reads `(reverse-i-search)'query': match`; typing
// narrows (case-insensitive substring, newest first); ctrl+r steps to the
// next older match; enter puts the match in the input without sending it;
// esc or ctrl+g restores the draft; tab switches between this project's
// history and every project's.

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// historySearchLimit bounds the entries a search looks through.
const historySearchLimit = 5000

type historySearch struct {
	query   string
	all     bool     // every project, not only this one
	entries []string // newest first, without repeats
	pos     int      // index in entries of the shown match, -1 for none
	draft   string
	vim     bool // opened by / in vim's NORMAL mode
}

// openHistorySearch starts a search, keeping the draft to restore.
func (m *model) openHistorySearch() {
	hs := &historySearch{draft: strings.Join(m.inputLines(), "\n"), pos: -1}
	m.histSearch = hs
	m.loadSearchEntries()
	hs.find(0)
}

// loadSearchEntries reads the scope's entries from the history file, and
// falls back to what this TUI holds when there is no file.
func (m *model) loadSearchEntries() {
	hs := m.histSearch
	project := m.historyProject()
	if hs.all {
		project = ""
	}
	seen := map[string]bool{}
	hs.entries = hs.entries[:0]
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			hs.entries = append(hs.entries, s)
		}
	}
	for _, e := range readHistoryBackward(m.opts.HistoryFile, project, historySearchLimit) {
		add(e.Display)
	}
	for i := len(m.inputHistory) - 1; i >= 0; i-- {
		add(m.inputHistory[i])
	}
}

// find shows the first match at or after index from (older), keeping the
// current one when there is none.
func (hs *historySearch) find(from int) {
	q := strings.ToLower(hs.query)
	for i := max(0, from); i < len(hs.entries); i++ {
		if strings.Contains(strings.ToLower(hs.entries[i]), q) {
			hs.pos = i
			return
		}
	}
	if from == 0 {
		hs.pos = -1
	}
}

func (hs *historySearch) match() string {
	if hs.pos < 0 || hs.pos >= len(hs.entries) {
		return ""
	}
	return hs.entries[hs.pos]
}

// handleHistorySearchKey runs one key of an open search.
func (m *model) handleHistorySearchKey(msg tea.KeyMsg) tea.Cmd {
	hs := m.histSearch
	switch msg.String() {
	case "esc", "ctrl+g", "ctrl+c":
		m.histSearch = nil
		m.setComposed(hs.draft)
		m.input.CursorEnd()
	case "enter", "right", "end":
		m.histSearch = nil
		if s := hs.match(); s != "" {
			m.showHistory(s)
		} else {
			m.setComposed(hs.draft)
		}
	case "ctrl+r", "up":
		hs.find(hs.pos + 1)
	case "tab":
		hs.all = !hs.all
		m.loadSearchEntries()
		hs.find(0)
	case "backspace", "ctrl+h":
		if r := []rune(hs.query); len(r) > 0 {
			hs.query = string(r[:len(r)-1])
			hs.find(0)
		}
	case "ctrl+u":
		hs.query = ""
		hs.find(0)
	default:
		if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
			hs.query += string(msg.Runes)
			if msg.Type == tea.KeySpace && len(msg.Runes) == 0 {
				hs.query += " "
			}
			hs.find(0)
		}
	}
	return nil
}

// historySearchLine draws the search above the prompt, the matched text in
// the accent colour.
func (m model) historySearchLine(width int) string {
	hs := m.histSearch
	label := "(reverse-i-search)"
	if hs.all {
		label = "(reverse-i-search, all projects)"
	}
	if hs.query != "" && hs.pos < 0 {
		label = "(failing " + strings.TrimPrefix(label, "(")
	}
	match := strings.ReplaceAll(hs.match(), "\n", " ⏎ ")
	head := label + "'" + hs.query + "': "
	match = clipRunes(match, max(10, width-len([]rune(head))-1))
	if i := strings.Index(strings.ToLower(match), strings.ToLower(hs.query)); hs.query != "" && i >= 0 {
		match = match[:i] + m.styles.accent.Render(match[i:i+len(hs.query)]) + match[i+len(hs.query):]
	}
	hint := m.styles.dim.Render("  ctrl+r older · enter edit · tab scope · esc cancel")
	if hs.vim && hs.query == "" {
		hint = m.styles.dim.Render("  for commands: esc, then i, then /")
	}
	return m.styles.dim.Render(head) + match + "\n" + hint + "\n"
}
