package tui

import (
	"bytes"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #464: a terminal that knows OSC 7501 gets the state, and the title is
// without the sign; another one gets nothing but the question.
func TestProgramStatus(t *testing.T) {
	var out bytes.Buffer
	m := newModel(Options{Plain: true, Out: &out, SessionTitle: "Fix it"})
	m.tab = new(tabTitle)
	step := func(what, want string, change func()) {
		t.Helper()
		before := m.tab.state
		change()
		m.showTitle()
		if cmd := m.showStatus(); cmd != nil {
			out.Reset()
			cmd()
			if out.String() != statusPrefix+"state="+m.tab.state+":app=onlybash\x1b\\" {
				t.Errorf("%s: written %q", what, out.String())
			}
		}
		got := m.tab.state
		if got == before {
			got = ""
		}
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	step("a terminal that did not answer", "", func() { m.startTurn() })
	if m.tab.shown != tabWorking+"Fix it" {
		t.Errorf("title %q", m.tab.shown)
	}
	step("it answers", "working", func() { m = update(t, m, statusKnownMsg{}) })
	if m.tab.shown != "Fix it" {
		t.Errorf("title %q", m.tab.shown)
	}
	step("nothing new", "", func() {})
	ask := func(kind string) func() {
		return func() {
			m.question = &questionSheet{approvalID: kind, questions: []core.Question{{Question: "Go?", Kind: kind}}}
		}
	}
	step("a permission", "blocked:kind=permission", ask(core.QuestionPermission))
	step("a question", "blocked:kind=question", ask(""))
	step("answered", "working", func() { m.question = nil })
	step("done", "done", func() { m = update(t, m, resultMsg{res: &client.TaskResult{Output: "ok"}}) })
	step("the next turn", "working", func() { m.startTurn() })
	step("failed", "error", func() { m = update(t, m, resultMsg{err: errors.New("no")}) })
	step("another conversation", "idle", func() { m.conv++ })
}

// The terminal's answer is no key; what is typed around it is kept.
func TestStatusAnswerIsNoKey(t *testing.T) {
	for _, answer := range []string{"\x1b]7501;?\x1b\\", "\x1b]7501;?\a", "\x1b]7501;?:v=2\x1b\\"} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		in := newEscapeReader(r)
		in.status = make(chan bool, 1)
		if _, err := w.WriteString("a" + answer + "b"); err != nil {
			t.Fatal(err)
		}
		_ = w.Close()
		buf := make([]byte, 64)
		n, _ := in.Read(buf)
		if string(buf[:n]) != "ab" {
			t.Errorf("%q: keys %q", answer, buf[:n])
		}
		select {
		case <-in.status:
		case <-time.After(time.Second):
			t.Errorf("%q was not taken", answer)
		}
		_ = r.Close()
	}
}
