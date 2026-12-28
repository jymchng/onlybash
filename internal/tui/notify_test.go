package tui

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func envOf(kv ...string) func(string) string {
	return func(k string) string {
		for i := 0; i < len(kv); i += 2 {
			if kv[i] == k {
				return kv[i+1]
			}
		}
		return ""
	}
}

// S72-1
func TestNotifySequences(t *testing.T) {
	const hi = "OnlyBash finished in web"
	for _, c := range []struct{ channel, plain, tmux string }{
		{"terminal_bell", "\a", "\a"},
		{"iterm2", "\x1b]9;" + hi + "\a", "\x1bPtmux;\x1b\x1b]9;" + hi + "\a\x1b\\"},
		{"iterm2_with_bell", "\x1b]9;" + hi + "\a\a", "\x1bPtmux;\x1b\x1b]9;" + hi + "\a\x1b\\\a"},
		{"ghostty", "\x1b]9;" + hi + "\a", "\x1bPtmux;\x1b\x1b]9;" + hi + "\a\x1b\\"},
		{"kitty", "\x1b]99;;" + hi + "\x1b\\", "\x1bPtmux;\x1b\x1b]99;;" + hi + "\x1b\x1b\\\x1b\\"},
		{"", "", ""},
	} {
		if got := (notifier{channel: c.channel}).sequence(noticeDone.text("/src/web")); got != c.plain {
			t.Errorf("%s: %q, want %q", c.channel, got, c.plain)
		}
		if got := (notifier{channel: c.channel, tmux: true}).sequence(noticeDone.text("/src/web")); got != c.tmux {
			t.Errorf("%s in tmux: %q, want %q", c.channel, got, c.tmux)
		}
	}
}

// S72-1: a folder's name cannot end the sequence or start another.
func TestNotifyFolderNames(t *testing.T) {
	for _, name := range []string{
		"a\x1b]52;c;ZXZpbA==\a", "a\x1b\\b", "a\u009cb\u009d52;", "a\x9cb\x9d", "a\nb\rc\x00", "a\u202eb\u200b", strings.Repeat("x\x1b", 200),
	} {
		got := noticeAsk.text("/src/" + name)
		if n := len([]rune(got)); n > len("OnlyBash needs an answer in ")+40 {
			t.Errorf("%q: %d characters", name, n)
		}
		for _, r := range got {
			if !unicode.IsPrint(r) {
				t.Errorf("%q: %q has %U", name, got, r)
			}
		}
	}
	for _, folder := range []string{"", "/", ".", "/src/\x1b"} {
		if got := noticeDone.text(folder); got != "OnlyBash finished" {
			t.Errorf("%q: %q", folder, got)
		}
	}
}

// S72-2
func TestNotifyChannel(t *testing.T) {
	for _, c := range []struct {
		name, setting string
		env           []string
		channel       string
		focus         focusState
	}{
		{"kitty", "", []string{"TERM", "xterm-kitty"}, "kitty", focusHere},
		{"ghostty over ssh", "auto", []string{"TERM", "xterm-ghostty"}, "ghostty", focusHere},
		{"iterm", "auto", []string{"TERM", "xterm-256color", "TERM_PROGRAM", "iTerm.app"}, "iterm2", focusHere},
		{"iterm over ssh", "auto", []string{"TERM", "xterm-256color", "LC_TERMINAL", "iTerm2"}, "iterm2", focusHere},
		{"kitty, tmux", "auto", []string{"TERM", "tmux-256color", "TERM_PROGRAM", "tmux", "TMUX", "x", "KITTY_WINDOW_ID", "1"}, "kitty", focusUnknown},
		{"ghostty, tmux", "auto", []string{"TERM", "tmux-256color", "TERM_PROGRAM", "tmux", "TMUX", "x", "GHOSTTY_RESOURCES_DIR", "/g"}, "ghostty", focusUnknown},
		{"kitty, screen", "auto", []string{"TERM", "screen", "STY", "x", "KITTY_WINDOW_ID", "1"}, "", focusUnknown},
		{"another terminal started from kitty", "auto", []string{"TERM", "xterm-256color", "TERM_PROGRAM", "vscode", "KITTY_WINDOW_ID", "1"}, "", focusUnknown},
		{"xterm", "auto", []string{"TERM", "xterm-256color"}, "", focusUnknown},
		{"Terminal.app", "", []string{"TERM", "xterm-256color", "TERM_PROGRAM", "Apple_Terminal"}, "", focusUnknown},
		{"console", "auto", []string{"TERM", "linux"}, "", focusUnknown},
		{"nothing set", "auto", nil, "", focusUnknown},
		{"unknown value", "loud", []string{"TERM", "xterm-kitty"}, "kitty", focusHere},
		{"bell anywhere", "terminal_bell", []string{"TERM", "xterm"}, "terminal_bell", focusUnknown},
		{"off", "notifications_disabled", []string{"TERM", "xterm-kitty"}, "", focusUnknown},
	} {
		n := newNotifier(c.setting, envOf(c.env...))
		if n.channel != c.channel || n.focus != c.focus {
			t.Errorf("%s: channel %q focus %d, want %q %d", c.name, n.channel, n.focus, c.channel, c.focus)
		}
	}
}

// Output that is not a terminal gets nothing, whatever the setting says.
func TestNotifyNeedsATerminal(t *testing.T) {
	t.Setenv("TERM", "xterm-kitty")
	var out bytes.Buffer
	m := newModel(Options{Out: &out, NotifChannel: "terminal_bell"})
	if m.notify.channel != "" {
		t.Fatalf("channel %q for a buffer", m.notify.channel)
	}
}

// notifyRig is a model whose terminal is a buffer.
type notifyRig struct {
	t   *testing.T
	m   model
	out *bytes.Buffer
}

func newNotifyRig(t *testing.T, focus focusState) *notifyRig {
	t.Helper()
	out := &bytes.Buffer{}
	m := newModel(Options{Plain: true, Out: out, Workspace: "/src/web"})
	m.notify = &notifier{channel: "ghostty", focus: focus, lastKey: time.Now()}
	return &notifyRig{t: t, m: m, out: out}
}

func (r *notifyRig) update(msg tea.Msg) {
	next, _ := r.m.Update(msg)
	r.m = next.(model)
}

// turn runs one turn that ends with err.
func (r *notifyRig) turn(err error) {
	r.m.startTurn()
	r.update(resultMsg{res: &client.TaskResult{Output: "ok"}, err: err})
}

// due delivers the notice a timer would bring, and returns what was written.
func (r *notifyRig) due(msg noticeMsg) string {
	r.t.Helper()
	r.out.Reset()
	next, cmd := r.m.Update(msg)
	r.m = next.(model)
	if cmd != nil {
		cmd()
	}
	return r.out.String()
}

func (r *notifyRig) done() string { return r.due(noticeMsg{kind: noticeDone, turn: r.m.turn}) }

// S72-3
func TestNotifyFollowsFocus(t *testing.T) {
	r := newNotifyRig(t, focusHere)
	r.turn(nil)
	if got := r.done(); got != "" {
		t.Fatalf("focused: wrote %q", got)
	}
	const want = "\x1b]9;OnlyBash finished in web: ok\a"
	for range 2 {
		r.update(tea.BlurMsg{})
		r.turn(nil)
		if got := r.done(); got != want {
			t.Fatalf("away: wrote %q", got)
		}
		r.turn(nil)
		if got := r.done(); got != "" {
			t.Fatalf("second notice of one absence: %q", got)
		}
		r.update(tea.FocusMsg{})
	}
}

// S72-3: planning, which the tests above stand in for.
func TestNotifyIsPlanned(t *testing.T) {
	plan := func(focus focusState, change func(m *model)) tea.Cmd {
		r := newNotifyRig(t, focus)
		r.m.startTurn()
		after := r.m
		after.running = false
		change(&after)
		return after.noticeDue(&r.m)
	}
	fail := func(m *model) { m.notify.turnEnd = turnFailed }
	if plan(focusHere, fail) != nil {
		t.Fatal("planned while focused")
	}
	if plan(focusAway, func(m *model) { m.notify.turnEnd = turnStopped }) != nil {
		t.Fatal("planned after an interrupt")
	}
	if plan(focusAway, func(m *model) {}) == nil || plan(focusUnknown, fail) == nil {
		t.Fatal("a finished turn planned nothing")
	}
	cmd := plan(focusAway, fail)
	if cmd == nil {
		t.Fatal("a failed turn planned nothing")
	}
	if msg, ok := cmd().(noticeMsg); !ok || msg.kind != noticeFailed {
		t.Fatalf("a failed turn planned %#v", msg)
	}
}

// S72-4
func TestNotifyWithoutFocusReports(t *testing.T) {
	r := newNotifyRig(t, focusUnknown)
	r.turn(nil)
	if got := r.done(); got != "" {
		t.Fatalf("a key was just pressed: wrote %q", got)
	}
	r.m.notify.lastKey = time.Now().Add(-awayAfter)
	if got := r.done(); got == "" {
		t.Fatal("30 s without a key: nothing written")
	}
	r.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if r.m.notify.away() || r.m.notify.sent[noticeDone] {
		t.Fatal("a key does not end the absence")
	}
}

// S72-5
func TestNotifyOnlyWhenNothingIsLeft(t *testing.T) {
	for name, busy := range map[string]func(m *model){
		"next turn":         func(m *model) { m.running = true },
		"goal":              func(m *model) { m.goal = &goalState{cond: "x"} },
		"goal-max":          func(m *model) { m.flow = &flowState{run: &core.WorkflowRun{State: core.WorkflowRunning}} },
		"shell":             func(m *model) { m.shellRunning = true },
		"compaction":        func(m *model) { m.compacting = true },
		"queued message":    func(m *model) { m.queued = []string{"next"} },
		"a turn came since": func(m *model) { m.turn++ },
	} {
		r := newNotifyRig(t, focusAway)
		r.turn(nil)
		msg := noticeMsg{kind: noticeDone, turn: r.m.turn}
		busy(&r.m)
		if cmd := r.m.sendNotice(msg); cmd != nil {
			t.Errorf("%s: a notice was sent", name)
		}
	}
	r := newNotifyRig(t, focusAway)
	r.m.goal = &goalState{cond: "x", paused: true}
	r.m.flow = &flowState{run: &core.WorkflowRun{State: core.WorkflowPaused}}
	r.turn(nil)
	if r.done() == "" {
		t.Error("a paused goal waits for the person, but nothing was sent")
	}
}

// S72-5: each way a turn ends.
func TestNotifyTurnEnds(t *testing.T) {
	const secret = "no key\x1b]52;c;ZXZpbA==\a"
	failed := map[string]tea.Msg{
		"result": resultMsg{err: errors.New(secret)},
		"submit": turnErrMsg{err: errors.New(secret)},
	}
	for name, msg := range failed {
		r := newNotifyRig(t, focusAway)
		r.m.startTurn()
		r.update(msg)
		if r.m.notify.turnEnd != turnFailed {
			t.Errorf("%s: turnEnd %d", name, r.m.notify.turnEnd)
		}
		if got := r.due(noticeMsg{kind: noticeFailed, turn: r.m.turn}); got != "\x1b]9;OnlyBash stopped with an error in web\a" {
			t.Errorf("%s: wrote %q", name, got)
		}
	}
	for typ, want := range map[string]turnEnd{"task.failed": turnFailed, "task.cancelled": turnStopped} {
		r := newNotifyRig(t, focusAway)
		r.m.startTurn()
		next, _ := r.m.handleEvent(&core.Event{Type: typ, Data: map[string]any{"error": secret}})
		if got := next.notify.turnEnd; got != want {
			t.Errorf("%s: turnEnd %d, want %d", typ, got, want)
		}
	}
	r := newNotifyRig(t, focusAway)
	r.m.startTurn()
	r.m.interrupt()
	if r.m.notify.turnEnd != turnStopped {
		t.Error("an interrupt is not marked")
	}
}

// S72-5
func TestNotifyQuestion(t *testing.T) {
	r := newNotifyRig(t, focusAway)
	r.m.startTurn()
	before := r.m
	r.m.openQuestions(&core.Event{Data: map[string]any{"approval_id": "apr_1", "questions": []core.Question{{
		Kind: core.QuestionPermission, Question: "rm\x1b]0;x\a", Options: []core.QuestionOption{{Label: "Yes"}, {Label: "No"}}}}}})
	cmd := r.m.noticeDue(&before)
	if cmd == nil {
		t.Fatal("a question planned nothing")
	}
	msg := cmd().(noticeMsg)
	if got := r.due(msg); got != "\x1b]9;OnlyBash needs an answer in web: rm\\u001b]0;x\\u0007\a" {
		t.Fatalf("wrote %q", got)
	}
	r.m.notify.sent = [noticeKinds]bool{}
	r.m.question = nil
	if got := r.due(msg); got != "" {
		t.Fatalf("answered, yet wrote %q", got)
	}
}
