package tui

// Keys of the prompt that Claude Code has besides the common ones: ctrl+t,
// alt+p, alt+t, shift+↑/↓, esc esc, ctrl+_, ctrl+y, alt+y, alt+d and the
// chords after ctrl+x.

import (
	"slices"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
)

const (
	// chordWait is how long ctrl+x waits for its second key.
	chordWait = 3 * time.Second
	// escTwiceWait is how soon the second esc must follow the first.
	escTwiceWait = time.Second
	// maxUndo bounds what ctrl+_ goes back through, and what alt+y does.
	maxUndo = 100
)

func (m *model) startChord() { m.chordX, m.chordAt = true, time.Now() }

// say shows a passing line above the prompt.
func (m *model) say(text string) { m.toast, m.toastUntil = text, time.Now().Add(4*time.Second) }

// promptKey runs a key that means the same whatever has the focus around the
// prompt. chord says that ctrl+x came before it.
func (m *model) promptKey(key string, chord bool) (tea.Cmd, bool) {
	if chord {
		switch key {
		case "enter":
			return m.queueSubmit()
		case "ctrl+e":
			return m.openExternalEditor(), true
		case "=":
			m.stepEffort(1)
			return nil, true
		case "-", "ctrl+_":
			m.stepEffort(-1)
			return nil, true
		case "a":
			if n := len(m.subagents); n > 0 {
				return m.viewAgent(m.subagents[n-1]), true
			}
			m.say(i18n.T("No subagent in this conversation yet"))
			return nil, true
		case "f":
			return m.nextPath(), true
		}
	}
	switch key {
	case "ctrl+o":
		return m.openTranscript(), true
	case "ctrl+t":
		m.todosHidden, m.todosPinned = m.todosShown(), !m.todosShown()
		if len(m.todos) == 0 {
			m.say(i18n.T("No tasks yet"))
		}
		return nil, true
	case "alt+p":
		return m.openModelPicker(), true
	case "alt+t":
		m.toggleThinking()
		return nil, true
	case "shift+up":
		m.stepEffort(1)
		return nil, true
	case "shift+down":
		m.stepEffort(-1)
		return nil, true
	}
	if m.vim != nil && m.vim.mode != vimInsert {
		return nil, false
	}
	switch key {
	case "ctrl+_":
		if n := len(m.undo); n > 0 {
			d := m.undo[n-1]
			m.undo = m.undo[:n-1]
			m.pasteHead, m.pasteTail = nil, slices.Clone(d.tail)
			m.setLiveLine(d.before, d.after)
			m.undone = true
			m.syncMenus()
		}
		return nil, true
	case "alt+d":
		rs, pos := []rune(m.input.Value()), m.input.Position()
		end := pos
		for end < len(rs) && !wordRune(rs[end]) {
			end++
		}
		for end < len(rs) && wordRune(rs[end]) {
			end++
		}
		m.setLiveLine(string(rs[:pos]), string(rs[end:]))
		m.syncMenus()
		return nil, true
	case "ctrl+y":
		m.yankAt = len(m.kills) - 1
		m.yank("")
		return nil, true
	case "alt+y":
		if m.yanked && len(m.kills) > 1 {
			old := m.kills[m.yankAt]
			m.yankAt = (m.yankAt + len(m.kills) - 1) % len(m.kills)
			m.yank(old)
		}
		return nil, true
	}
	return nil, false
}

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// yank puts the deleted text at yankAt in the place of old, just before the
// cursor.
func (m *model) yank(old string) {
	if m.yankAt < 0 {
		return
	}
	d := m.draftState()
	m.pasteHead = nil
	m.setLiveLine(strings.TrimSuffix(d.before, old)+m.kills[m.yankAt], d.after)
	m.yanked = true
	m.syncMenus()
}

// draftState is the prompt's text around the cursor.
type draftState struct {
	before, after string
	tail          []string
}

func (m *model) draftState() draftState {
	rs := []rune(m.input.Value())
	pos := min(m.input.Position(), len(rs))
	return draftState{strings.Join(append(slices.Clone(m.pasteHead), string(rs[:pos])), "\n"), string(rs[pos:]), slices.Clone(m.pasteTail)}
}

func (d *draftState) text() string {
	return d.before + d.after + "\n" + strings.Join(d.tail, "\n")
}

// noteDraft follows what a key did to the prompt: old is what it was. A word
// typed is one step for ctrl+_.
func (m *model) noteDraft(old draftState, msg tea.KeyMsg) {
	m.typedEmoji(msg)
	key, now := msg.String(), m.draftState()
	if key != "ctrl+y" && key != "alt+y" {
		m.yanked = false
	}
	if key != "esc" {
		m.escAt = time.Time{}
	}
	if m.undone {
		m.undone, m.undoTyping = false, false
		return
	}
	if old.text() == now.text() {
		m.undoTyping = false
		return
	}
	if msg.Type == tea.KeyEnter && now.text() == "\n" {
		m.undo = nil // sent
		return
	}
	typed := (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace) && !msg.Alt && !msg.Paste
	if !typed || !m.undoTyping {
		m.undo = append(m.undo[max(0, len(m.undo)-maxUndo+1):], old)
	}
	m.undoTyping = typed && !strings.HasSuffix(now.before, " ")
	cut := ""
	switch key {
	case "ctrl+u", "ctrl+w", "alt+backspace":
		cut, _ = strings.CutPrefix(old.before, now.before)
	case "ctrl+k", "alt+d", "alt+delete":
		cut, _ = strings.CutSuffix(old.after, now.after)
	}
	if cut != "" {
		m.kills = append(m.kills[max(0, len(m.kills)-maxUndo+1):], cut)
	}
}

// escAgain is esc with nothing to stop or close: twice clears the draft, or
// on an empty prompt opens /rewind.
func (m *model) escAgain(both bool) tea.Cmd {
	draft := m.hasDraft()
	if draft && m.vim != nil {
		return nil
	}
	if !both && time.Since(m.escAt) > escTwiceWait {
		m.escAt = time.Now()
		if draft {
			m.toast, m.toastUntil = i18n.T("esc again to clear"), m.escAt.Add(escTwiceWait)
			return tea.Tick(escTwiceWait, func(time.Time) tea.Msg { return exitDisarmMsg{} })
		}
		return nil
	}
	m.escAt, m.toast = time.Time{}, ""
	if draft {
		m.clearDraft()
		return nil
	}
	m.scroll = 0 // its answer is seen
	return m.rewindCommand("")
}

// todosShown reports whether the task list stands above the prompt.
func (m *model) todosShown() bool {
	if m.todosPinned || m.todosHidden || m.viewKey != "" {
		return m.todosPinned
	}
	// The list shared with the agents also stands between turns, while
	// something in it is left to do.
	done, total := m.todoCounts()
	return m.animationVisible() || m.teamList && done < total
}

func (m *model) todoBlock() string {
	if !m.todosShown() || m.viewKey != "" {
		return ""
	}
	return RenderTodoBlock(&m.opts, m.todos)
}

// stepEffort moves to the next higher or lower effort level that the model
// takes, for this session. Without a level it starts between low and high.
func (m *model) stepEffort(by int) {
	id := m.opts.Model
	now := m.effortFor(m.provider, id)
	if now.from == envvar.EffortLevel {
		m.say(i18n.F("Effort is set by %s", envvar.EffortLevel))
		return
	}
	at := slices.Index(config.EffortLevels, firstNonEmptyStr(now.taken, "medium"))
	if at < 0 { // a level of one's own is above or below none
		at = slices.Index(config.EffortLevels, "medium")
	}
	next := ""
	for i := at + by; i >= 0 && i < len(config.EffortLevels) && next == ""; i += by {
		if l := config.EffortLevels[i]; m.opts.SavedEffort.Taken(m.provider, id, l) == l {
			next = l
		}
	}
	switch {
	case next == "" && m.opts.SavedEffort.Taken(m.provider, id, "max") == "":
		m.say(i18n.T("This model takes no effort level"))
		return
	case next == "":
		m.say(i18n.F("Effort is already %s", firstNonEmptyStr(now.taken, "medium")))
		return
	}
	set := func(m *model) tea.Cmd {
		m.opts.Effort, m.opts.EffortPicked = next, true
		m.say(i18n.F("Effort: %s for this session", next))
		return nil
	}
	if text := m.effortSwitchCost(next, true); text != "" {
		m.askSwitch(&switchAsk{title: i18n.F("Change the effort to %s?", next), text: text, keep: firstNonEmptyStr(now.level, "auto"),
			yes: set, no: func(*model) tea.Cmd { return nil }})
		return
	}
	set(m)
}

// toggleThinking turns the model's thinking off for this session, and on.
func (m *model) toggleThinking() {
	if !m.thinkingStops() {
		m.say(i18n.Look(noThinkingSwitch))
		return
	}
	m.opts.NoThinking = !m.opts.NoThinking
	said := i18n.T("Thinking on for this session")
	if m.opts.NoThinking {
		said = i18n.T("Thinking off for this session")
	}
	m.say(said)
}

var noThinkingSwitch = i18n.Mark("Thinking can't be turned off for this model")

// thinkingStops reports whether the switch does something.
func (m *model) thinkingStops() bool {
	return m.opts.NoThinking || m.opts.SavedEffort.ThinkingStops(m.provider, m.opts.Model)
}

func (m *model) thinkingState() string {
	if m.opts.NoThinking {
		return "off"
	}
	return "on"
}
