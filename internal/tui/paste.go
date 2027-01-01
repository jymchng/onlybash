package tui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// containsNewline reports whether s holds a line break.
func containsNewline(s string) bool {
	return strings.ContainsAny(s, "\n\r")
}

// splitLines breaks a pasted block into lines, dropping carriage returns and a
// single trailing newline so a paste ending in Enter does not submit an empty
// last line.
func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

// inputLines returns the visible input rows for the frame: the stacked paste
// lines plus the live input line.
//
//go:noinline
func (m *model) inputLines() []string {
	lines := append([]string{}, m.pasteHead...)
	lines = append(lines, m.input.Value())
	return append(lines, m.pasteTail...)
}

// toggleDraftStash keeps the editable tail separate from completed paste rows.
func (m *model) toggleDraftStash() {
	if len(m.pasteHead) > 0 || len(m.pasteTail) > 0 || m.input.Value() != "" {
		m.stashedDraft = m.inputLines()
		m.stashCursor = m.input.Position()
		m.stashedShell = m.shellMode
		if m.shellMode {
			m.leaveShellMode()
		}
		m.pasteHead, m.pasteTail = nil, nil
		m.input.Reset()
		m.menuOpen, m.mentionOpen = false, false
	} else if rows := m.stashedDraft; len(rows) > 0 {
		m.pasteHead = rows[:len(rows)-1]
		tail := rows[len(rows)-1]
		m.input.SetValue(tail)
		m.input.SetCursor(m.stashCursor)
		m.stashedDraft = nil
		_, _, _, tok := slashToken(tail, m.input.Position())
		m.menuOpen = tok && !m.opts.DisableSlashCommands && !m.shellMode
		_, m.mentionOpen = m.openMention()
		m.menuSel, m.mentionSel = 0, 0
		if m.menuOpen {
			m.markTop(true)
		}
		if m.stashedShell {
			m.enterShellMode()
		} else if m.shellMode {
			m.leaveShellMode()
		}
	}
}

// Claude Code keeps a paste in the prompt as typed text while it is short:
// at most pasteInlineNewlines line breaks and pasteInlineChars characters.
// A longer paste becomes one "[Pasted text #N +K lines]" token (K counts the
// line breaks; no "+K lines" when there are none) that stands for the text
// until it is sent. Measured against Claude Code 2.1.353: 3 lines inline, 4
// lines a token; 800 characters inline, 801 a token.
const (
	pasteInlineNewlines = 2
	pasteInlineChars    = 800
)

var pasteTokenRE = lazyregexp.New(`\[Pasted text #(\d+)(?: \+\d+ lines)?\]`)

func pasteToken(id int, text string) string {
	if n := strings.Count(text, "\n"); n > 0 {
		return fmt.Sprintf("[Pasted text #%d +%d lines]", id, n)
	}
	return fmt.Sprintf("[Pasted text #%d]", id)
}

// normalizePaste turns CRLF and lone CR line breaks into LF.
func normalizePaste(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// typedLine is typed or pasted text for a field of one line: the ends of its lines
// and other control characters, which would break the screen, are spaces.
func typedLine(runes []rune) string {
	return vimOneLine(strings.TrimRight(normalizePaste(string(runes)), "\n"))
}

// handlePaste puts a bracketed paste into the prompt as Claude Code does. It
// reports false for a short single-line paste, which the text input inserts
// itself.
func (m *model) handlePaste(raw string) bool {
	text := normalizePaste(raw)
	// "paste again to expand": the same text pasted while its token is in
	// the prompt replaces the token with the text.
	if m.expandPaste(text) {
		return true
	}
	ins := text
	if strings.Count(text, "\n") > pasteInlineNewlines || utf8.RuneCountInString(text) > pasteInlineChars {
		if m.pastes == nil {
			m.pastes = map[int]string{}
		}
		m.pasteSeq++
		m.pastes[m.pasteSeq] = text
		ins = pasteToken(m.pasteSeq, text)
	} else if !strings.Contains(text, "\n") {
		return false
	}
	rs := []rune(m.input.Value())
	cur := min(m.input.Position(), len(rs))
	m.setLiveLine(string(rs[:cur])+ins, string(rs[cur:]))
	return true
}

// setLiveLine sets the live input to before+after with the cursor between
// them; line breaks in before move the completed lines up into pasteHead.
func (m *model) setLiveLine(before, after string) {
	lines := strings.Split(before, "\n")
	m.pasteHead = append(m.pasteHead, lines[:len(lines)-1]...)
	last := spacedTabs(lines[len(lines)-1])
	m.input.SetValue(last + spacedTabs(after))
	m.input.SetCursor(utf8.RuneCountInString(last))
}

// expandPaste replaces the first token in the prompt that stands for text
// with the text itself.
func (m *model) expandPaste(text string) bool {
	if !expandable(text) {
		return false
	}
	for i, row := range m.pasteHead {
		if loc := m.tokenOf(row, text); loc != nil {
			rows := strings.Split(row[:loc[0]]+text+row[loc[1]:], "\n")
			head := append([]string{}, m.pasteHead[:i]...)
			head = append(head, rows...)
			m.pasteHead = append(head, m.pasteHead[i+1:]...)
			return true
		}
	}
	for i, row := range m.pasteTail {
		if loc := m.tokenOf(row, text); loc != nil {
			rows := strings.Split(row[:loc[0]]+text+row[loc[1]:], "\n")
			tail := append([]string{}, m.pasteTail[:i]...)
			tail = append(tail, rows...)
			m.pasteTail = append(tail, m.pasteTail[i+1:]...)
			return true
		}
	}
	if v := m.input.Value(); m.tokenOf(v, text) != nil {
		loc := m.tokenOf(v, text)
		m.setLiveLine(v[:loc[0]]+text, v[loc[1]:])
		return true
	}
	return false
}

// expandable is false for a text that would make each key slow: every key
// draws all lines of the prompt.
func expandable(text string) bool { return len(text) <= 256<<10 }

func (m *model) mayExpandPaste() bool {
	for id := range m.pasteIDs() {
		if expandable(m.pastes[id]) {
			return true
		}
	}
	return false
}

// tokenOf finds the token in row that stands for the pasted text.
func (m *model) tokenOf(row, text string) []int {
	for _, loc := range pasteTokenRE.FindAllStringSubmatchIndex(row, -1) {
		id, _ := strconv.Atoi(row[loc[2]:loc[3]])
		if c, ok := m.pastes[id]; ok && c == text {
			return loc
		}
	}
	return nil
}

// hasPasteToken reports whether the prompt holds a paste token.
func (m *model) hasPasteToken() bool { return len(m.pasteIDs()) > 0 }

// pasteIDs are the pastes whose tokens are in the prompt.
func (m *model) pasteIDs() map[int]bool {
	var ids map[int]bool
	for _, row := range m.inputLines() {
		for _, loc := range pasteTokenRE.FindAllStringSubmatchIndex(row, -1) {
			if id, _ := strconv.Atoi(row[loc[2]:loc[3]]); m.pastes[id] != "" {
				if ids == nil {
					ids = map[int]bool{}
				}
				ids[id] = true
			}
		}
	}
	return ids
}

// expandPastes swaps each paste token for its text: what is sent. A token
// typed by hand, with no paste behind it, stays as typed.
func (m *model) expandPastes(s string) string {
	return expandTokens(s, m.unmarkedPastes())
}

// pasteTokenKey makes a paste or image token act as one character, as in Claude
// Code: backspace just after it deletes it whole, and ← / → step over it.
func (m *model) pasteTokenKey(key string) bool {
	if key != "backspace" && key != "left" && key != "right" {
		return false
	}
	v := m.input.Value()
	rs := []rune(v)
	cur := min(m.input.Position(), len(rs))
	before, after := string(rs[:cur]), string(rs[cur:])
	if m.fileMarkKey(key, v, len(before)) {
		return true
	}
	locs := imageTokenRE.FindAllStringSubmatchIndex(v, -1)
	images := len(locs)
	for i, loc := range append(locs, pasteTokenRE.FindAllStringSubmatchIndex(v, -1)...) {
		id, _ := strconv.Atoi(v[loc[2]:loc[3]])
		_, ok := m.pastes[id]
		if i < images {
			_, ok = m.pictures[id]
		}
		if !ok {
			continue
		}
		tok := v[loc[0]:loc[1]]
		switch {
		case key == "right" && loc[0] == len(before):
			m.input.SetCursor(cur + utf8.RuneCountInString(tok))
			return true
		case loc[1] == len(before) && key == "left":
			m.input.SetCursor(cur - utf8.RuneCountInString(tok))
			return true
		case loc[1] == len(before) && key == "backspace":
			m.input.SetValue(v[:loc[0]] + after)
			m.input.SetCursor(utf8.RuneCountInString(v[:loc[0]]))
			return true
		}
	}
	return false
}

// setComposed puts a whole prompt, line breaks and all, back in the input
// (history recall): the earlier lines go to pasteHead.
func (m *model) setComposed(text string) {
	m.pasteHead, m.pasteTail = nil, nil
	m.setLiveLine(normalizePaste(text), "")
}

// rowUp moves the cursor to the line above in a prompt of several lines,
// keeping its column where the line is long enough (Claude Code's ↑). It
// reports false on the first line, where ↑ recalls history.
func (m *model) rowUp() bool {
	if len(m.pasteHead) == 0 {
		return false
	}
	col := m.input.Position()
	m.pasteTail = append([]string{m.input.Value()}, m.pasteTail...)
	m.editRow(m.popHead(), col)
	return true
}

// rowDown moves the cursor to the line below; false on the last line.
func (m *model) rowDown() bool {
	if len(m.pasteTail) == 0 {
		return false
	}
	col := m.input.Position()
	m.pasteHead = append(m.pasteHead, m.input.Value())
	next := m.pasteTail[0]
	m.pasteTail = m.pasteTail[1:]
	m.editRow(next, col)
	return true
}

func (m *model) popHead() string {
	last := m.pasteHead[len(m.pasteHead)-1]
	m.pasteHead = m.pasteHead[:len(m.pasteHead)-1]
	return last
}

// editRow makes line the row being edited, with the cursor at col (or its
// end when shorter). The row is set with the width limit lifted, so a line
// that came from a paste is never cut.
func (m *model) editRow(line string, col int) {
	line = spacedTabs(line)
	if n := utf8.RuneCountInString(line); n > m.input.CharLimit && m.input.CharLimit > 0 {
		m.input.CharLimit = n
	}
	m.input.SetValue(line)
	m.input.SetCursor(min(col, utf8.RuneCountInString(line)))
}

// rowKey edits across the lines of a prompt as Claude Code does: ctrl+j, and
// enter after a "\", breaks the line at the cursor; backspace at a line's
// start joins it to the line above, delete at its end joins the line below; ←
// at a line's start goes to the end of the line above, → at its end to the
// start of the next.
func (m *model) rowKey(key string) bool {
	v := m.input.Value()
	pos, n := m.input.Position(), utf8.RuneCountInString(v)
	switch key {
	case "enter":
		rs := []rune(v)
		if pos == 0 || rs[pos-1] != '\\' {
			return false
		}
		m.setLiveLine(string(rs[:pos-1])+"\n", string(rs[pos:]))
		return true
	case "ctrl+j":
		rs := []rune(v)
		m.setLiveLine(string(rs[:pos])+"\n", string(rs[pos:]))
		return true
	case "backspace":
		if pos != 0 || len(m.pasteHead) == 0 {
			return false
		}
		prev := m.popHead()
		m.editRow(prev+v, utf8.RuneCountInString(prev))
		return true
	case "delete":
		if pos != n || len(m.pasteTail) == 0 {
			return false
		}
		next := m.pasteTail[0]
		m.pasteTail = m.pasteTail[1:]
		m.editRow(v+next, pos)
		return true
	case "left":
		if pos != 0 || len(m.pasteHead) == 0 {
			return false
		}
		m.pasteTail = append([]string{v}, m.pasteTail...)
		prev := m.popHead()
		m.editRow(prev, utf8.RuneCountInString(prev))
		return true
	case "right":
		if pos != n || len(m.pasteTail) == 0 {
			return false
		}
		return m.rowDown() && m.setCursor0()
	}
	return false
}

func (m *model) setCursor0() bool {
	m.input.SetCursor(0)
	return true
}

// shownLines is shownText for a text of several lines.
func shownLines(text string) string {
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = shownText(lines[i])
	}
	return strings.Join(lines, "\n")
}
