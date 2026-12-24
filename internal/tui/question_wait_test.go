package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// arriving is a message that brings a permission prompt while the TUI runs,
// as the server's event does.
func arriving(t *testing.T, m model, task string) model {
	t.Helper()
	pq := q("touch b.txt\n\nDo you want to proceed?", "Bash command", false,
		"Yes", "Yes, and don't ask again for `touch` commands this session", "No, and tell OnlyBash what to do differently (esc)")
	pq["kind"] = core.QuestionPermission
	ev := questionEvent(pq)
	ev.TaskID = task
	if task != m.taskID { // read by the poll of the agents or the goal's run
		m.openQuestions(ev)
		ev = &core.Event{}
	}
	mm, _ := m.Update(eventMsg{ev: ev})
	m = mm.(model)
	if m.question == nil {
		t.Fatal("no prompt")
	}
	return m
}

func typing(t *testing.T, m model, text string) model {
	t.Helper()
	for _, r := range text {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		if r == '\r' {
			k = kEnter
		}
		mm, _ := m.Update(k) // as fast as they come: no pause passes
		m = mm.(model)
	}
	return m
}

func waitingModel() model {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.input.Width = 96
	m.running, m.taskID = true, "tsk_1"
	return m
}

const waitHint = "Send, clear or stash your draft (ctrl+s) to answer"

// The person's draft goes on under the prompt: neither its digits nor its
// Enter answer (card #276).
func TestPromptWaitsForTheDraft(t *testing.T) {
	t.Parallel()
	for name, task := range map[string]string{"main": "tsk_1", "a subagent or goal-max": "tsk_other"} {
		m := typing(t, waitingModel(), "I think ")
		m = arriving(t, m, task)
		m = typing(t, m, "2 files are missing")
		if m.question == nil || m.input.Value() != "I think 2 files are missing" {
			t.Fatalf("%s: question open %v, draft %q", name, m.question != nil, m.input.Value())
		}
		for _, width := range []int{100, 60} {
			m.width = width
			v := m.View()
			if !strings.Contains(v, "Do you want to proceed?") || !strings.Contains(v, waitHint) || !strings.Contains(v, "❯ I think 2 files are missing") ||
				strings.Contains(v, "❯ 1. Yes") || strings.Contains(v, "enter to submit") {
				t.Fatalf("%s, %d columns:\n%s", name, width, v)
			}
		}
		// Sending queues it; its Enter and one right after it do not answer.
		m = typing(t, m, "\r\r2\r")
		if m.question == nil || len(m.queued)+len(m.posted) != 1 || m.input.Value() != "" {
			t.Fatalf("%s: question open %v, queued %q, draft %q", name, m.question != nil, m.queuedTexts(), m.input.Value())
		}
		if v := m.View(); strings.Contains(v, waitHint) || !strings.Contains(v, "❯ 1. Yes") {
			t.Fatalf("%s: after sending:\n%s", name, v)
		}
		if m = pressKeys(t, m, kEnter); m.question != nil {
			t.Fatalf("%s: Enter after the pause did not answer", name)
		}
	}
}

func TestStashingOrClearingTheDraftFreesThePrompt(t *testing.T) {
	t.Parallel()
	for _, key := range []tea.KeyType{tea.KeyCtrlS, tea.KeyCtrlC, tea.KeyCtrlU} {
		m := arriving(t, typing(t, waitingModel(), "a draft"), "tsk_1")
		m = pressKeys(t, m, tea.KeyMsg{Type: key})
		if m.question == nil || !m.running || m.hasDraft() {
			t.Fatalf("%v: question open %v, running %v, draft %q", key, m.question != nil, m.running, m.input.Value())
		}
		m = pressKeys(t, m, keyRunes("1"))
		if m.question != nil {
			t.Fatalf("%v: 1 did not answer", key)
		}
		back := map[tea.KeyType]tea.KeyMsg{tea.KeyCtrlS: {Type: tea.KeyCtrlS}, tea.KeyCtrlC: kUp}
		if k, ok := back[key]; ok {
			if m = pressKeys(t, m, k); m.input.Value() != "a draft" {
				t.Errorf("%v: the draft came back as %q", key, m.input.Value())
			}
		}
	}
}

// With nothing typed yet, a key on its way when the prompt appears is not
// an answer, nor is text that goes on; esc is.
func TestPromptTakesOnlyEscAtFirst(t *testing.T) {
	t.Parallel()
	m := typing(t, arriving(t, waitingModel(), "tsk_1"), "\r1fix the 2 tests\r")
	if m.question == nil {
		t.Fatal("typing answered the prompt")
	}
	m.question.pauseEnds = time.Time{}
	if m = typing(t, m, "fix\r"); m.question == nil {
		t.Fatal("the Enter after typed text answered the prompt")
	}
	m.question.pauseEnds = time.Time{}
	for _, paste := range []tea.KeyMsg{{Type: tea.KeyRunes, Runes: []rune("1"), Paste: true}, {Type: tea.KeyRunes, Runes: []rune("2 files\n")}} {
		if m = pressKeys(t, m, paste); m.question == nil {
			t.Fatalf("pasted text %q answered the prompt", string(paste.Runes))
		}
	}
	m = arriving(t, waitingModel(), "tsk_1")
	mm, _ := m.Update(kEsc)
	if mm.(model).question != nil {
		t.Fatal("esc did not count")
	}
}

// The pause begins when the prompt comes into view.
func TestPromptPausesWhenTheHubCloses(t *testing.T) {
	t.Parallel()
	m := waitingModel()
	m.overlay = &overlayState{}
	m = arriving(t, m, "tsk_1")
	if m.question.ready {
		t.Fatal("a prompt behind the hub takes keys")
	}
	m.overlay = nil
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if m = typing(t, mm.(model), "\r"); m.question == nil {
		t.Fatal("the key that followed the hub answered")
	}
}

// Text looked for in the history or the conversation is typing too, and what
// it finds is a draft.
func TestPromptWaitsForASearch(t *testing.T) {
	t.Parallel()
	m := waitingModel()
	m.inputHistory = []string{"2 old words"}
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyCtrlR})
	m = arriving(t, m, "tsk_1")
	if m = typing(t, m, "2"); m.question == nil || !strings.Contains(m.View(), "Close the search to answer") {
		t.Fatalf("question open %v:\n%s", m.question != nil, m.View())
	}
	m.histSearch = nil
	m.showHistory("2 old words")
	if m = typing(t, m, "1"); m.question == nil || m.input.Value() != "2 old words1" {
		t.Fatalf("recalled text: question open %v, draft %q", m.question != nil, m.input.Value())
	}
}

// esc on a draft stops the turn as always; its prompt goes, the draft stays.
func TestInterruptKeepsTheDraft(t *testing.T) {
	t.Parallel()
	m := arriving(t, typing(t, waitingModel(), "a draft"), "tsk_1")
	mm, _ := m.Update(kEsc)
	m = mm.(model)
	if m.question != nil || m.running || m.input.Value() != "a draft" {
		t.Fatalf("question open %v, running %v, draft %q", m.question != nil, m.running, m.input.Value())
	}
	m = waitingModel()
	m = arriving(t, typing(t, m, "a draft"), "tsk_1")
	mm, _ = m.Update(eventMsg{ev: &core.Event{Type: "task.failed", TaskID: "tsk_1", Data: map[string]any{"error": "x"}}})
	if m = mm.(model); m.input.Value() != "a draft" {
		t.Fatalf("the turn's end took the draft: %q", m.input.Value())
	}
}

// With vim keys, in INSERT and in NORMAL mode, neither 2, Enter nor esc meant
// for the draft answers the prompt, and a cleared draft leaves no half
// command behind.
func TestPromptWaitsForAVimDraft(t *testing.T) {
	for _, mode := range []string{"INSERT", "NORMAL"} {
		drafting := func() model {
			m := vimModel(t, nil)
			m.running, m.taskID = true, "tsk_1"
			m = vimType(t, m, "a draft")
			if mode == "NORMAL" {
				m = vimType(t, m, "<esc>")
			}
			m = arriving(t, m, "tsk_1")
			if m = vimType(t, m, "2<esc>2"); m.question == nil || !m.running || !m.hasDraft() {
				t.Fatalf("%s: question open %v, running %v, draft %q", mode, m.question != nil, m.running, m.input.Value())
			}
			return m
		}
		cleared := vimSend(drafting(), tea.KeyMsg{Type: tea.KeyCtrlC})
		if cleared.question == nil || cleared.hasDraft() || len(cleared.vim.pend) != 0 {
			t.Fatalf("%s: after ctrl+c: question open %v, draft %q, keys %q", mode, cleared.question != nil, cleared.input.Value(), cleared.vim.pend)
		}
		m := vimType(t, drafting(), "<esc><enter>2<enter>")
		if m.question == nil || m.hasDraft() || len(m.queued)+len(m.posted) != 1 {
			t.Fatalf("%s: after sending: question open %v, draft %q, queued %q", mode, m.question != nil, m.input.Value(), m.queuedTexts())
		}
	}
}
