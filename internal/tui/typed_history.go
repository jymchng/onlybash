package tui

// What the prompt history keeps beside the text: the conversation a prompt
// was sent in, and what was pasted into it (card #454).

import (
	"strconv"
	"strings"
	"time"
)

// pasteHistoryMax is the size of the pastes that are kept of one prompt. A
// prompt with more keeps none: a part of one must not be sent as the whole.
const pasteHistoryMax = 256 << 10

// typedHistory is what was typed in this terminal in the conversation conv.
type typedHistory struct {
	conv    int
	entries []historyEntry // oldest first
	// unsaved are not in the file yet: the first prompt of a conversation
	// waits for the session it starts.
	unsaved []historyEntry
	draft   string // what ↑ replaced
}

// loadPrompts reads what ↑ goes through.
func (m *model) loadPrompts() {
	m.inputHistory = nil
	for _, e := range loadInputHistory(m.opts.HistoryFile, m.historyProject()) {
		m.inputHistory = append(m.inputHistory, m.adoptPastes(e))
	}
}

// typedHere is what was typed here in the conversation on screen.
func (m *model) typedHere() *typedHistory {
	if m.typed.conv != m.conv {
		m.typed.conv, m.typed.entries = m.conv, nil
	}
	return m.typed
}

// keepTyped takes down what was typed.
func (m *model) keepTyped(text string) {
	e := historyEntry{Display: text, Project: m.historyProject(), Timestamp: time.Now().UnixMilli(), Pastes: m.pastesOf(text)}
	t := m.typedHere()
	t.entries = append(t.entries, e)
	// The file outlives the pictures: in another session the token would mean
	// another picture.
	for _, id := range m.picturesIn(text) {
		e.Display = strings.ReplaceAll(e.Display, imageToken(id), "")
	}
	e.Display = m.withPaths(e.Display)
	if strings.TrimSpace(e.Display) != "" {
		t.unsaved = append(t.unsaved, e)
	}
	if m.sessionID != "" {
		m.saveTyped()
	}
}

// saveTyped writes what waited to the file.
func (m *model) saveTyped() {
	for _, e := range m.typed.unsaved {
		e.Session = m.sessionID
		appendHistory(m.opts.HistoryFile, e)
	}
	m.typed.unsaved = nil
}

// typedDue saves the first prompt once its session is known, or once nothing
// is coming that could name one.
func (m *model) typedDue() {
	if m.typed != nil && len(m.typed.unsaved) > 0 && (m.sessionID != "" || !m.running) {
		m.saveTyped()
	}
}

// pastesOf is what the paste tokens in text stand for, or nil.
func (m *model) pastesOf(text string) map[int]string {
	var out map[int]string
	size := 0
	for _, sub := range pasteTokenRE.FindAllStringSubmatch(text, -1) {
		id, _ := strconv.Atoi(sub[1])
		paste, ok := m.pastes[id]
		if !ok {
			continue
		}
		if out == nil {
			out = map[int]string{}
		}
		if size += len(paste); size > pasteHistoryMax {
			return nil
		}
		out[id] = paste
	}
	return out
}

// expandTokens swaps each paste token of text for what pastes has for it.
func expandTokens(text string, pastes map[int]string) string {
	return pasteTokenRE.ReplaceAllStringFunc(text, func(token string) string {
		id, _ := strconv.Atoi(pasteTokenRE.FindStringSubmatch(token)[1])
		if paste, ok := pastes[id]; ok {
			return paste
		}
		return token
	})
}

// adoptPastes makes the pastes of an earlier entry this terminal's own and
// returns its text with their numbers here.
func (m *model) adoptPastes(e historyEntry) string {
	if len(e.Pastes) == 0 {
		return e.Display
	}
	if m.pastes == nil {
		m.pastes = map[int]string{}
	}
	ids := map[int]int{}
	return pasteTokenRE.ReplaceAllStringFunc(e.Display, func(token string) string {
		id, _ := strconv.Atoi(pasteTokenRE.FindStringSubmatch(token)[1])
		paste, ok := e.Pastes[id]
		if !ok || m.pastes[id] == paste {
			return token
		}
		if ids[id] == 0 {
			m.pasteSeq++
			ids[id], m.pastes[m.pasteSeq] = m.pasteSeq, paste
		}
		return pasteToken(ids[id], paste)
	})
}
