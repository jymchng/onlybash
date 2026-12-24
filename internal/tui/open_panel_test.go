package tui

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// Every field of the model that takes keys while it is set makes a question
// wait. The fields are found, not listed: each pointer and switch is set in
// turn, and one that keeps a letter from being typed or ↑ from recalling a prompt
// has the keys. So a new panel is tried here too (card #312).
func TestQuestionWaitsForWhateverTakesKeys(t *testing.T) {
	t.Parallel()
	base := func() model {
		m := waitingModel()
		m.inputHistory = []string{"old words"}
		m.rootTasks = []string{"tsk_1"}
		m.subagents = []subagentEntry{{TaskID: "tsk_a", Name: "scout", State: core.TaskRunning}}
		return m
	}
	// set turns field i on, or reports that it is no pointer or switch.
	set := func(m *model, i int) bool {
		f := reflect.ValueOf(m).Elem().Field(i)
		f = reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
		switch {
		case f.Kind() == reflect.Pointer && f.IsNil() && f.Type().Elem().Kind() == reflect.Struct:
			f.Set(reflect.New(f.Type().Elem()))
		case f.Kind() == reflect.Bool && !f.Bool():
			f.SetBool(true)
		default:
			return false
		}
		return true
	}
	// press is the prompt line after a key; an empty panel may panic on it,
	// which shows as well that the key went there.
	press := func(m model, k tea.KeyMsg) (line string, next model) {
		defer func() {
			if recover() != nil {
				line, next = "panic", m
			}
		}()
		mm, _ := m.Update(k)
		return ptr(mm.(model)).input.Value(), mm.(model)
	}
	taking := map[string]bool{}
	for i, typ := 0, reflect.TypeOf(model{}); i < typ.NumField(); i++ {
		name := typ.Field(i).Name
		if name == "vim" {
			continue // its keys go to the prompt line, whose text is a draft
		}
		took := false
		for _, k := range []struct {
			key  tea.KeyMsg
			want string
		}{{keyRunes("z"), "z"}, {keyRunes("n"), "n"}, {kUp, "old words"}} {
			m := base()
			if name == "question" || !set(&m, i) {
				break
			}
			if line, _ := press(m, k.key); line != k.want {
				took = true
			}
		}
		if !took {
			continue
		}
		taking[name] = true
		for _, k := range []tea.KeyMsg{kEnter, keyRunes("1"), kDown} {
			m := base()
			set(&m, i)
			m.question = &questionSheet{approvalID: "apr_1", taskID: "tsk_1", ready: true,
				questions: []core.Question{{Kind: core.QuestionPermission, Options: []core.QuestionOption{{Label: "Yes"}, {Label: "No"}}}},
				cursor:    make([]int, 1), picked: []map[int]bool{{}}, other: make([]string, 1)}
			if !m.questionWaits() {
				t.Errorf("%s takes keys, but a question does not wait for it", name)
				break
			}
			if _, next := press(m, k); next.question == nil || next.question.cursor[0] != 0 {
				t.Errorf("%s: %q went to the question", name, k.String())
			}
		}
	}
	for _, name := range []string{"overlay", "picker", "autocompact", "memoryPanel", "pluginPanel", "skillsPanel", "bg", "info", "mcpPanel",
		"hooksPanel", "permPanel", "rewindPanel", "resumePanel", "find", "histSearch", "panelFocus", "bgFocus", "menuOpen", "mentionOpen"} {
		if !taking[name] {
			t.Errorf("%s is not seen to take keys", name)
		}
	}
}

const behindHint = "A question is waiting · close this to answer"

// What was typed in a panel stays, and the keys meant for it answer nothing,
// nor does the one more esc that leaves it.
func TestPanelKeepsItsKeysWhenAQuestionComes(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		open func(*model)
		more string
		want string
	}{
		"/export": {func(m *model) {
			m.info = &infoSheet{tabs: []string{"Export"}, export: &exportView{naming: true, name: "my-notes"}}
		}, ".md", "my-notes.md"},
		"/changelog":    {func(m *model) { m.execCommand("/changelog") }, "2", "⌕ 2"},
		"/permissions":  {func(m *model) { m.permPanel = &permSheet{tab: 1, form: &permForm{list: "allow", input: "Bash"}} }, "(ls 1)", "Bash(ls 1)"},
		"/usage":        {func(m *model) { m.openInfo("Usage") }, "1", "Usage"},
		"the agent hub": {func(m *model) { m.overlay = &overlayState{} }, "", ""},
	} {
		m := waitingModel()
		c.open(&m)
		m = arriving(t, m, "tsk_1")
		m = typing(t, m, c.more)
		for _, width := range []int{100, 60} {
			m.width = width
			if v := stripANSI(m.View()); !strings.Contains(v, c.want) || !strings.Contains(v, behindHint) || strings.Contains(v, "Do you want to proceed?") {
				t.Fatalf("%s, %d columns:\n%s", name, width, v)
			}
		}
		m = pressKeys(t, m, kDown)
		for i := 0; m.questionWaits() && i < 5; i++ {
			mm, _ := m.Update(kEsc)
			m = mm.(model)
		}
		mm, _ := m.Update(kEsc)
		if m = typing(t, mm.(model), "\r"); m.question == nil || m.questionWaits() {
			t.Fatalf("%s: closing it answered the question", name)
		}
		if v := stripANSI(m.View()); !strings.Contains(v, "❯ 1. Yes") || strings.Contains(v, behindHint) {
			t.Fatalf("%s: after closing:\n%s", name, v)
		}
		if m = pressKeys(t, m, kEnter); m.question != nil {
			t.Fatalf("%s: Enter after the pause did not answer", name)
		}
	}
}

// The (y/n) of a command comes first, and ctrl+c still stops the turn.
func TestQuestionWaitsForAYesOrNo(t *testing.T) {
	t.Parallel()
	m := waitingModel()
	m.confirmRestart = true
	m = pressKeys(t, arriving(t, m, "tsk_1"), keyRunes("n"), kEnter)
	if m.confirmRestart || m.question == nil {
		t.Fatalf("restart asked %v, question open %v", m.confirmRestart, m.question != nil)
	}
	m = waitingModel()
	m.confirmRestart = true
	m = arriving(t, m, "tsk_1")
	if v := m.View(); !strings.Contains(v, "Answer the (y/n) above first") {
		t.Fatalf("no word of it:\n%s", v)
	}
	if m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyCtrlC}); m.running {
		t.Fatal("ctrl+c did not stop the turn")
	}
}

// PgUp and PgDn scroll with a question open, as the line there says.
func TestPagesScrollBehindAQuestion(t *testing.T) {
	t.Parallel()
	m := waitingModel()
	m.history = []string{strings.Repeat("a line\n", 200)}
	m = arriving(t, m, "tsk_1")
	_ = m.View() // a page is what was last drawn
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyPgUp})
	if m.scroll == 0 || !strings.Contains(m.View(), "PgDn or scroll down to follow") {
		t.Fatalf("scroll %d:\n%s", m.scroll, m.View())
	}
	if m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyPgDown}); m.scroll != 0 || m.question == nil {
		t.Fatalf("scroll %d, question open %v", m.scroll, m.question != nil)
	}
	m.scroll = 20
	m.openInfo("Usage")
	if v := m.View(); strings.Contains(v, "PgDn") || !strings.Contains(v, "scroll down to follow") {
		t.Fatalf("a panel has the keys:\n%s", v)
	}
}

// The time limit's advice is whole in a narrow window, and the clock stops
// for a person who is writing or in a panel.
func TestTimeLimitWaitsForWhoIsThere(t *testing.T) {
	t.Parallel()
	limited := func(m model) model {
		m = arriving(t, m, "tsk_1")
		m.question.deadline = time.Now().Add(2 * time.Minute)
		mm, _ := m.Update(nil)
		return mm.(model)
	}
	m := waitingModel()
	m.width = 60
	m = limited(m)
	v := stripANSI(m.View())
	if !m.question.counting() || !strings.Contains(strings.Join(strings.Fields(v), " "), "↑/↓ to keep it waiting") {
		t.Fatalf("the advice is cut:\n%s", v)
	}
	for _, line := range strings.Split(v, "\n") {
		if strings.Contains(line, "automatically") && len([]rune(line)) > 60 {
			t.Fatalf("too long: %q", line)
		}
	}
	panel := waitingModel()
	panel.openInfo("Usage")
	for name, m := range map[string]model{"a draft": typing(t, waitingModel(), "a draft"), "a panel": panel} {
		if m = limited(m); m.question.counting() {
			t.Errorf("%s: the clock goes on", name)
		}
	}
}
