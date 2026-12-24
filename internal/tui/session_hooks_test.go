package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func hookCalls(calls []string) (out []string) {
	for _, c := range calls {
		if rest, ok := strings.CutPrefix(c, "POST /v1/sessions/"); ok && strings.Contains(rest, "/hooks ") {
			out = append(out, strings.TrimSpace(rest))
		}
	}
	return out
}

// Leaving a conversation this terminal used says so once, with its reason;
// one that was only looked at, or lives in the background, does not end.
func TestLeavingEndsTheSession(t *testing.T) {
	t.Parallel()
	const end = `ses_old/hooks {"event":"SessionEnd","kind":"%","message":""}`
	for _, tc := range []struct {
		name string
		do   func(t *testing.T, m model) model
		used bool
		want string // the reason, or ""
		next string // the next prompt's session_start
	}{
		{"clear", func(t *testing.T, m model) model { return flowStep(t, m, m.execCommand("/clear")) }, true, "clear", "clear"},
		{"clear, only looked at", func(t *testing.T, m model) model { return flowStep(t, m, m.execCommand("/clear")) }, false, "", "clear"},
		{"resume", func(t *testing.T, m model) model {
			next, cmd := m.update(resumedMsg{id: "ses_new"})
			batch := cmd().(tea.BatchMsg)
			return flowStep(t, next.(model), batch[len(batch)-1])
		}, true, "resume", "resume"},
		{"branch", func(t *testing.T, m model) model { return update(t, m, branchedMsg{from: "ses_old", to: "ses_new"}) }, true, "", "fork"},
		{"attached", func(t *testing.T, m model) model {
			m.opts.Attached = true
			return flowStep(t, m, m.execCommand("/clear"))
		}, true, "", "clear"},
		{"exit", func(_ *testing.T, m model) model { endOnExit(context.Background(), m, false, false); return m }, true, "prompt_input_exit", ""},
		{"exit unused", func(_ *testing.T, m model) model { endOnExit(context.Background(), m, false, false); return m }, false, "", ""},
		{"terminal closed", func(_ *testing.T, m model) model {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			endOnExit(ctx, m, true, true)
			return m
		}, true, "other", ""},
		{"backgrounded", func(_ *testing.T, m model) model {
			m.backgrounded = &BackgroundedError{}
			endOnExit(context.Background(), m, false, false)
			return m
		}, true, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, calls := clearModel(t)
			m.used = tc.used
			m = tc.do(t, m)
			if tc.next != "" {
				endOnExit(context.Background(), m, false, false) // never twice
			}
			var want []string
			if tc.want != "" {
				want = []string{strings.Replace(end, "%", tc.want, 1)}
			}
			got := hookCalls(calls())
			if !slices.Equal(got, want) {
				t.Errorf("said %q, want %q", got, want)
			}
			if m.startSource != tc.next {
				t.Errorf("next start %q, want %q", m.startSource, tc.next)
			}
		})
	}
}

// The next prompt waits for the hooks of the conversation before, and says
// how its conversation starts, once.
func TestNextPromptSaysHowItStarts(t *testing.T) {
	t.Parallel()
	m, calls := clearModel(t)
	m.startSource, m.ending = "clear", make(chan struct{})
	done := make(chan struct{})
	submit := m.submit("hello")
	go func() { submit(); close(done) }()
	select {
	case <-done:
		t.Fatal("the prompt did not wait for the SessionEnd hooks")
	case <-time.After(100 * time.Millisecond):
	}
	close(m.ending)
	<-done
	if got := strings.Join(calls(), "\n"); !strings.Contains(got, `"session_start":"clear"`) {
		t.Errorf("sent %s", got)
	}
	m = update(t, m, turnStartedMsg{taskID: "tsk_1"})
	if m.startSource != "" || !m.used {
		t.Errorf("start %q used %v", m.startSource, m.used)
	}
	m.running, m.hooksOf = true, "SessionStart"
	m.interrupt()
	if m.startSource != "clear" {
		t.Errorf("stopped while its hooks ran, the next prompt says %q", m.startSource)
	}
}

func TestHookNotices(t *testing.T) {
	t.Parallel()
	ask := &core.Event{Data: map[string]any{"approval_id": "apr_1", "questions": []core.Question{{
		Kind: core.QuestionPermission, Question: "rm x", Options: []core.QuestionOption{{Label: "Yes"}}}}}}
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	for _, tc := range []struct {
		name  string
		msg   hookNoticeMsg
		setup func(m *model)
		want  string // in what the server is told
		again bool   // asked again later
	}{
		{"permission", hookNoticeMsg{kind: "permission_prompt", asked: "apr_1", since: ago(6 * time.Second)}, func(m *model) { m.openQuestions(ask) },
			`"kind":"permission_prompt","message":"OnlyBash needs your permission"`, false},
		{"permission, typing", hookNoticeMsg{kind: "permission_prompt", asked: "apr_1", since: ago(6 * time.Second)}, func(m *model) {
			m.openQuestions(ask)
			m.notify.lastKey = ago(time.Second)
		}, "", true},
		{"permission, answered", hookNoticeMsg{kind: "permission_prompt", asked: "apr_1", since: ago(6 * time.Second)}, func(*model) {}, "", false},
		{"idle", hookNoticeMsg{kind: "idle_prompt", since: ago(time.Minute)}, func(*model) {}, `"kind":"idle_prompt"`, false},
		{"idle, typed since", hookNoticeMsg{kind: "idle_prompt", since: ago(time.Minute)}, func(m *model) { m.notify.lastKey = ago(time.Second) }, "", false},
		{"idle, works again", hookNoticeMsg{kind: "idle_prompt", since: ago(time.Minute)}, func(m *model) { m.running = true }, "", false},
		{"idle, cleared", hookNoticeMsg{kind: "idle_prompt", since: ago(time.Minute)}, func(m *model) { m.conv++ }, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, calls := clearModel(t)
			m.notify = &notifier{lastKey: ago(time.Hour)} // notifications_disabled
			tc.msg.turn, tc.msg.conv = m.turn, m.conv
			tc.setup(&m)
			cmd := m.sendHookNotice(tc.msg)
			if tc.again != (cmd != nil && tc.want == "") {
				t.Fatalf("asked again: %v", cmd != nil)
			}
			if tc.want == "" {
				return
			}
			if cmd == nil {
				t.Fatal("nothing was said")
			}
			cmd()
			if got := strings.Join(hookCalls(calls()), "\n"); !strings.Contains(got, tc.want) {
				t.Errorf("said %q", got)
			}
		})
	}
}

// What is planned: a new question, and the end of work a person did not stop.
func TestHookNoticesArePlanned(t *testing.T) {
	t.Parallel()
	m, _ := clearModel(t)
	idle := m
	m.running = true
	busy := m
	if idle.hookNotice(&busy) == nil {
		t.Error("the end of a turn planned nothing")
	}
	if busy.hookNotice(&idle) != nil || idle.hookNotice(&idle) != nil {
		t.Error("planned without a reason")
	}
	idle.notify.turnEnd = turnStopped
	if idle.hookNotice(&busy) != nil {
		t.Error("an interrupted turn planned one")
	}
	asked := busy
	asked.question = &questionSheet{approvalID: "apr_1"}
	if asked.hookNotice(&busy) == nil {
		t.Error("a question planned nothing")
	}
}

func TestAgentsViewNotices(t *testing.T) {
	t.Parallel()
	m, calls := clearModel(t)
	before := []hubSession{{SessionID: "a", State: core.TaskRunning}, {SessionID: "b", State: core.TaskRunning, Title: "Docs"},
		{SessionID: "c", State: core.TaskRunning}, {SessionID: "d", State: core.TaskRunning, Host: "box"}}
	after := []hubSession{{SessionID: "a", State: core.TaskWaitingApproval}, {SessionID: "b", State: core.TaskCompleted, Title: "Docs"},
		{SessionID: "c", State: core.TaskRunning}, {SessionID: "d", State: core.TaskCompleted, Host: "box"}, {SessionID: "new", State: core.TaskCompleted}}
	flowStep(t, m, m.hubNotices(before, after))
	want := []string{`a/hooks {"event":"Notification","kind":"agent_needs_input","message":"a needs your input"}`,
		`b/hooks {"event":"Notification","kind":"agent_completed","message":"Docs finished"}`}
	if got := hookCalls(calls()); !slices.Equal(got, want) {
		t.Errorf("said %q", got)
	}
}

func TestHookMessagesAreShownWhole(t *testing.T) {
	t.Parallel()
	m, _ := clearModel(t)
	m.width, m.answer = 60, "an answer of the turn before"
	long := "failed (exit code 1): " + strings.Repeat("word ", 30) + "END"
	m.applyHookEvent(&core.Event{Type: "hook.finished", Data: map[string]any{"event": "SessionStart", "message": long}})
	m = update(t, m, sessionEndedMsg{messages: []string{"SessionEnd hook: cannot\x1b[2J save"}},
		compactDoneMsg{res: &client.CompactResult{HookMessages: []string{"PreCompact hook: late"}}})
	h := strings.Join(m.history, "")
	for _, want := range []string{"SessionStart hook: failed", "END", "cannot", "PreCompact hook: late"} {
		if !strings.Contains(h, want) {
			t.Errorf("no %q in\n%s", want, h)
		}
	}
	if strings.Contains(h, "turn before") {
		t.Error("the last answer is there twice")
	}
	if strings.Contains(h, "\x1b[2J") {
		t.Error("a control sequence reached the terminal")
	}
}
