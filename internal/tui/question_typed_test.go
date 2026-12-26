package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/mcp"
)

// slowly types a text with a pause before every key, as somebody who thinks.
func slowly(t *testing.T, m model, text string) model {
	t.Helper()
	for _, r := range text {
		k := keyRunes(string(r))
		switch r {
		case '\r':
			k = kEnter
		case ' ':
			k = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		}
		m = pressKeys(t, m, k)
	}
	return m
}

// What is typed into an open question goes to the prompt line and is seen;
// its Enter sends it, however long the pause was (card #449).
func TestTypingAtAQuestionIsADraft(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"also add 2 tests", "?why", "/status is what", "éa1"} {
		m := slowly(t, arriving(t, waitingModel(), "tsk_1"), text)
		if m.question == nil || m.composedInput() != text {
			t.Fatalf("%q: question open %v, draft %q", text, m.question != nil, m.composedInput())
		}
		for _, m.width = range []int{100, 60} {
			if v := m.View(); !strings.Contains(v, "Do you want to proceed?") || !strings.Contains(v, waitHint) || !strings.Contains(v, "❯ "+text) {
				t.Fatalf("%q, %d columns:\n%s", text, m.width, v)
			}
		}
	}
	m := slowly(t, arriving(t, waitingModel(), "tsk_1"), "also add 2 tests\r")
	if m.question == nil || len(m.queued)+len(m.posted) != 1 || m.hasDraft() {
		t.Fatalf("Enter: question open %v, queued %q, draft %q", m.question != nil, m.queuedTexts(), m.input.Value())
	}
	if m = slowly(t, m, "\r"); m.question != nil {
		t.Fatal("a second Enter does not answer")
	}
}

// A digit that comes too early to be an answer belongs to the text after it.
func TestDigitsBeforeTextAreKept(t *testing.T) {
	t.Parallel()
	if m := typing(t, arriving(t, waitingModel(), "tsk_1"), "10 files"); m.question == nil || m.input.Value() != "10 files" {
		t.Fatalf("question open %v, draft %q", m.question != nil, m.input.Value())
	}
	m := typing(t, arriving(t, waitingModel(), "tsk_1"), "1")
	if m = slowly(t, m, "1"); m.question != nil || m.hasDraft() {
		t.Fatalf("a digit by itself: question open %v, draft %q", m.question != nil, m.input.Value())
	}
}

func TestPasteAtAQuestionIsADraft(t *testing.T) {
	t.Parallel()
	for name, k := range map[string]tea.KeyMsg{
		"bracketed":           {Type: tea.KeyRunes, Runes: []rune("1"), Paste: true},
		"one burst":           {Type: tea.KeyRunes, Runes: []rune("2 files\nand 1\n")},
		"a digit and a break": {Type: tea.KeyRunes, Runes: []rune("1\n")},
		"a fast word":         {Type: tea.KeyRunes, Runes: []rune("enter")},
	} {
		m := pressKeys(t, arriving(t, waitingModel(), "tsk_1"), k)
		want := strings.TrimRight(string(k.Runes), "\n")
		if m.question == nil || strings.TrimRight(m.composedInput(), "\n") != want || len(m.queued)+len(m.posted) != 0 {
			t.Errorf("%s: question open %v, draft %q, queued %q", name, m.question != nil, m.composedInput(), m.queuedTexts())
		}
	}
}

// Text that has no place in the draft is no answer either: the Enter after it
// does nothing, and the hint says that one more does.
func TestEnterAfterTextWithoutAPlace(t *testing.T) {
	t.Parallel()
	const once = "Enter once more to answer"
	vim := waitingModel()
	vim.setEditorMode("vim")
	vim = slowly(t, vim, "")
	vim = pressKeys(t, vim, kEsc) // NORMAL: letters are commands there
	vim.running = true
	for name, m := range map[string]model{"space": waitingModel(), "vim": vim} {
		m = slowly(t, arriving(t, m, "tsk_1"), map[string]string{"space": " ", "vim": "test"}[name])
		if v := m.View(); m.question == nil || !strings.Contains(v, once) || strings.Contains(v, waitHint) {
			t.Fatalf("%s:\n%s", name, v)
		}
		if m = slowly(t, m, "\r"); m.question == nil || strings.Contains(m.View(), once) {
			t.Fatalf("%s: the first Enter: question open %v", name, m.question != nil)
		}
		if a := slowly(t, m, "\r"); a.question != nil {
			t.Fatalf("%s: the second Enter did not answer", name)
		}
	}
	m := pressKeys(t, slowly(t, arriving(t, waitingModel(), "tsk_1"), " "), kDown, kUp, kEnter)
	if m.question != nil {
		t.Fatal("an arrow does not make Enter an answer again")
	}
	if m = slowly(t, arriving(t, vim, "tsk_1"), "iadd"); m.question == nil || m.input.Value() != "add" {
		t.Fatalf("i in NORMAL mode: draft %q", m.input.Value())
	}
}

// The free-text row and the comment keep their text, and nothing of it goes
// to the prompt line.
func TestQuestionKeepsItsOwnText(t *testing.T) {
	t.Parallel()
	m := waitingModel()
	mm, _ := m.Update(eventMsg{ev: questionEvent(q("Which?", "DB", false, "one", "two"))})
	m = slowly(t, pressKeys(t, mm.(model), kDown, kDown), "my 2 own")
	if m.question == nil || m.question.other[0] != "my 2 own" || m.hasDraft() {
		t.Fatalf("free text: draft %q", m.input.Value())
	}
}

// The cost of a switch and the pages where hooks, servers and plugins are
// approved take no Enter for a yes after text either.
func TestPanelsThatDecideTakeNoTypedEnter(t *testing.T) {
	t.Parallel()
	const once = "Enter once more to choose"
	said := ""
	ask := waitingModel()
	ask.askSwitch(&switchAsk{title: "Change?", yes: func(*model) tea.Cmd { said = "yes"; return nil }})
	page := &hooks.Source{Path: "x", Hash: "h", ApprovalHash: "h"}
	hook := waitingModel()
	hook.hooksPanel = &hooksSheet{page: page}
	server := waitingModel()
	server.mcpStatus = []mcp.Status{{Name: "repo", State: mcp.StateIdle}}
	server.mcpPanel = &mcpSheet{page: "repo"}
	for name, m := range map[string]model{"switch": ask, "hooks": hook, "server": server} {
		press := func(k tea.KeyMsg) {
			if m.switchAsk != nil {
				m.switchAsk.pauseEnds = time.Time{}
			}
			mm, _ := m.Update(k)
			m = mm.(model)
		}
		press(keyRunes("a"))
		press(keyRunes("y"))
		if v := m.View(); !strings.Contains(v, once) {
			t.Errorf("%s: no word about it:\n%s", name, v)
		}
		press(kEnter)
		if _, open := m.openPanel(); !open || said != "" || m.hooksPanel != nil && m.hooksPanel.page == nil || strings.Contains(m.View(), once) {
			t.Errorf("%s: the Enter after text chose", name)
		}
	}
	ask.switchAsk.pauseEnds = time.Time{}
	if ask.Update(kEnter); said != "yes" {
		t.Error("Enter alone does not answer")
	}
}

// What the person sends goes to the end of the conversation, a command too;
// what comes by itself leaves the view where it is (card #449).
func TestSentLineGoesToTheEnd(t *testing.T) {
	t.Parallel()
	for _, line := range []string{"/recap", "/nosuchcommand", "!true", "a prompt"} {
		for _, running := range []bool{false, true} {
			m := waitingModel()
			m.running = running
			m.history = append(m.history, strings.Repeat("a line\n", 200))
			m.scroll = 60
			m = slowly(t, m, line)
			m.menuOpen, m.mentionOpen = false, false
			if m.scroll == 0 {
				t.Fatalf("%q: typing moved the view", line)
			}
			if m = slowly(t, m, "\r"); m.scroll != 0 {
				t.Errorf("%q, running %v: still %d lines up", line, running, m.scroll)
			}
		}
	}
	m := waitingModel()
	m.running = false
	m.history = append(m.history, strings.Repeat("a line\n", 200))
	m.scroll = 60
	if e := pressKeys(t, m, kEsc, kEsc); e.scroll != 0 {
		t.Errorf("esc esc: still %d lines up", e.scroll)
	}
	if m = slowly(t, m, "\r"); m.scroll == 0 {
		t.Error("Enter on an empty prompt moved the view")
	}
	mm, _ := m.Update(bgMsg(func(m *model) tea.Cmd { m.sessionReply("/recap", "by itself", false); return nil }))
	if mm.(model).scroll <= 60 {
		t.Error("what came by itself moved the lines on screen")
	}
}
