package tui

// A prompt is sent as it was seen (card #282). Claude Code's "Invisible
// characters in prompts": pasted text can hold characters a terminal draws as
// nothing; they are removed on Enter, before anything is sent.

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// removedToast is how long the notice stays above the prompt.
const removedToast = 10 * time.Second

// cleanDraft removes the invisible characters from the prompt line and the
// pastes it stands for. It reports true when the prompt must not be sent
// yet: it is a command or a shell line, or nothing is left, so the person
// looks at what it became and presses Enter again.
func (m *model) cleanDraft() bool {
	removed := 0
	clean := func(s string) string {
		s, n := termtext.Visible(s)
		removed += n
		return s
	}
	for _, rows := range [][]string{m.pasteHead, m.pasteTail} {
		for i := range rows {
			rows[i] = clean(rows[i])
		}
	}
	if v := m.input.Value(); clean(v) != v {
		before, _ := termtext.Visible(string([]rune(v)[:m.input.Position()]))
		v, _ = termtext.Visible(v)
		m.editRow(v, utf8.RuneCountInString(before))
	}
	for id := range m.pasteIDs() {
		m.pastes[id] = clean(m.pastes[id])
	}
	if removed == 0 {
		if strings.HasSuffix(m.toast, reviewHint()) {
			m.toast = "" // it has been looked at
		}
		return false
	}
	text := m.expandPastes(m.composedInput())
	again := m.shellMode || text == "" || runsSomething(text)
	m.noteRemoved(removed, again && text != "")
	return again
}

// runsSomething reports a text that is a command or a shell line.
func runsSomething(text string) bool {
	text = strings.TrimSpace(text)
	return strings.HasPrefix(text, "/") || strings.HasPrefix(text, "!")
}

// reviewHint is shorter than Claude Code's "review your prompt", to fit in 60
// columns.
func reviewHint() string { return i18n.T(" · review · enter to send") }

func removedNotice(n int, again bool) string {
	if again {
		return i18n.N(n, "Removed %d invisible character", "Removed %d invisible characters") + reviewHint()
	}
	return i18n.N(n, "Removed %d invisible character from your prompt", "Removed %d invisible characters from your prompt")
}

func (m *model) noteRemoved(n int, again bool) {
	m.toast, m.toastUntil = removedNotice(n, again), time.Now().Add(removedToast)
}

// cleanInitialPrompt does the same for the prompt given on the command line:
// one that would be a command goes into the prompt line instead.
func (m *model) cleanInitialPrompt() {
	text, n := termtext.Visible(m.opts.InitialPrompt)
	if n == 0 {
		return
	}
	again := strings.TrimSpace(text) == "" || runsSomething(text)
	m.noteRemoved(n, again && strings.TrimSpace(text) != "")
	if again {
		m.setComposed(text)
		text = ""
	}
	m.opts.InitialPrompt = text
}

// cleanHubText does it for a task or reply typed in the agents hub.
func (m *model) cleanHubText(text string) (cleaned string, again bool) {
	text, n := termtext.Visible(text)
	if n == 0 {
		return text, false
	}
	again = strings.TrimSpace(text) == "" || runsSomething(text)
	m.overlay.notice = removedNotice(n, again && strings.TrimSpace(text) != "")
	return text, again
}
