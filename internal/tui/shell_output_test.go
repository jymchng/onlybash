package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// shellRun is a conversation with a turn that runs, and a daemon that keeps
// what it is asked.
type shellRun struct {
	t *testing.T
	m model

	follow int // so many answers have their own commands run too

	mu     sync.Mutex
	calls  []string // "METHOD path?query body"
	refuse string   // part of the paths answered with status
	status int
}

func newShellRun(t *testing.T) *shellRun {
	t.Helper()
	r := &shellRun{t: t, status: http.StatusConflict}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.calls = append(r.calls, req.Method+" "+req.URL.String()+" "+string(raw))
		if r.refuse != "" && strings.Contains(req.URL.Path, r.refuse) {
			w.WriteHeader(r.status)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client, o.AgentID = client.New(srv.URL), "agt_main"
	r.m = newModel(o)
	r.m.width, r.m.height = 100, 40
	r.m.sessionID, r.m.taskID, r.m.rootTasks, r.m.running = "ses_1", "tsk_1", []string{"tsk_1"}, true
	return r
}

// step goes on with next and lets cmd run, without what waits for the clock.
func (r *shellRun) step(next tea.Model, cmd tea.Cmd) {
	r.t.Helper()
	r.m = next.(model)
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if b, ok := msg.(tea.BatchMsg); ok {
			for _, c := range b {
				r.step(r.m, c)
			}
		} else if msg != nil {
			next, cmd := r.m.Update(msg)
			if r.m = next.(model); r.follow > 0 {
				r.follow--
				r.step(r.m, cmd)
			}
		}
	case <-time.After(time.Second):
	}
}

func (r *shellRun) clear() {
	r.t.Helper()
	r.m.execCommand("/clear")
	r.step(r.m.Update(tea.WindowSizeMsg{Width: 100, Height: 40}))
}

// ends is a "!" command that ends now.
func (r *shellRun) ends(command, stdout string) {
	r.t.Helper()
	r.m.shellRunning = true
	next, cmd := r.m.Update(shellDoneMsg{command: command, stdout: stdout})
	r.step(next, cmd)
}

func (r *shellRun) event(typ string, data map[string]any) {
	r.t.Helper()
	next, cmd := r.m.Update(eventMsg{ev: &core.Event{TaskID: "tsk_1", SessionID: "ses_1", Type: typ, Data: data}})
	r.step(next, cmd)
}

// sent are the requests that carry text.
func (r *shellRun) sent(text string) (out []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		if strings.Contains(c, text) {
			out = append(out, c)
		}
	}
	return out
}

// readAll answers the messages posted to the turn as a daemon whose turn read
// them.
func (r *shellRun) readAll() {
	var ids, texts []any
	for _, c := range r.sent("/v1/sessions/ses_1/messages") {
		_, rest, _ := strings.Cut(c, `"id":"`)
		id, _, _ := strings.Cut(rest, `"`)
		ids, texts = append(ids, id), append(texts, shellTurnInput(shellDoneMsg{command: "x", stdout: "read by the turn"}))
	}
	r.event("user.message", map[string]any{"ids": ids, "texts": texts})
}

// Card #473: the output of a "!" command that ended while a turn ran was
// shown, and the model never read it.
func TestShellOutputJoinsTheRunningTurn(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.ends("make one", "out one")
	r.ends("make two", strings.Repeat("y", 3*shellContextBytes))
	for _, text := range []string{"out one", "bytes truncated"} {
		got := r.sent(text)
		if len(got) != 1 || !strings.HasPrefix(got[0], "POST /v1/sessions/ses_1/messages?") || !strings.Contains(got[0], "task_id=tsk_1") {
			t.Fatalf("%q was sent as %.300q", text, got)
		}
		if len(got[0]) > 2*shellContextBytes {
			t.Fatalf("%d bytes were sent", len(got[0]))
		}
		// Output is not what the person wrote: it authorizes nothing.
		if !strings.Contains(got[0], "from_agent=true") {
			t.Fatalf("it counts as typed: %.200q", got[0])
		}
	}
	r.readAll()
	if h := stripANSI(strings.Join(r.m.history, "")); strings.Contains(h, "read by the turn") || strings.Contains(h, "bash-stdout") || strings.Count(h, "out one") != 1 {
		t.Fatalf("it is drawn twice:\n%.2000s", h)
	}
	r.event("task.completed", nil)
	if r.m.running || len(r.sent("out one")) != 1 {
		t.Fatalf("it is sent again: %.300q", r.sent("out one"))
	}
}

// A turn that is about to end takes nothing more: the output starts the next.
func TestShellOutputStartsTheNextTurn(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.refuse = "/messages"
	r.ends("make one", "out one")
	r.ends("make two", "out two")
	if len(r.sent("/tasks")) != 0 {
		t.Fatal("a second turn started beside the first")
	}
	r.follow = 2
	r.event("task.completed", nil)
	started := slices.DeleteFunc(r.sent("out one"), func(c string) bool { return strings.Contains(c, "/messages") })
	if len(started) != 1 || !strings.Contains(started[0], "out two") {
		t.Fatalf("the next turn: %.500q", started)
	}
	if n := strings.Count(started[0], "out one") + strings.Count(started[0], "out two"); n != 2 {
		t.Fatalf("%d outputs in %.800q", n, started[0])
	}
}

// After a turn that the person stopped nothing starts by itself: the output
// goes with the next prompt.
func TestShellOutputWaitsAfterAStop(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.refuse = "/messages"
	r.ends("make one", "out one")
	r.event("task.cancelled", nil)
	if r.m.running {
		t.Fatal("a turn started")
	}
	md := map[string]string{}
	r.m.shellAid.send(md)
	if !strings.Contains(md[core.MetaShellOutput], "out one") {
		t.Fatalf("%q", md)
	}
}

// A command that was stopped is sent nowhere.
func TestStoppedShellCommandIsNotSent(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.m.shellRunning = true
	r.m.interruptShell("esc")
	next, cmd := r.m.Update(shellDoneMsg{command: "sleep 9", stdout: "half"})
	r.step(next, cmd)
	r.event("task.completed", nil)
	if got := r.sent("half"); len(got) > 0 {
		t.Fatalf("%q", got)
	}
}

// With respondToBashCommands false the output waits for the next prompt. What
// waits goes into its conversation when the person leaves it.
func TestWaitingShellOutputStaysWithItsConversation(t *testing.T) {
	t.Parallel()
	off := false
	waiting := func(t *testing.T) *shellRun {
		r := newShellRun(t)
		r.m.opts.Screen = &config.Settings{RespondToBashCommands: &off}
		r.m.running, r.m.taskID = false, ""
		r.ends("make one", "out one")
		r.ends("make two", "out two")
		return r
	}
	kept := func(t *testing.T, r *shellRun) {
		t.Helper()
		for _, text := range []string{"out one", "out two"} {
			if got := r.sent(text); len(got) != 1 || !strings.HasPrefix(got[0], "POST /v1/sessions/ses_1/shell-output ") {
				t.Fatalf("%s: %.300q", text, got)
			}
		}
		md := map[string]string{}
		if r.m.shellAid.send(md); len(md) > 0 {
			t.Fatalf("another conversation gets it: %q", md)
		}
	}
	t.Run("clear", func(t *testing.T) {
		t.Parallel()
		r := waiting(t)
		r.clear()
		kept(t, r)
	})
	t.Run("resume", func(t *testing.T) {
		t.Parallel()
		r := waiting(t)
		next, cmd := r.m.Update(resumedMsg{id: "ses_2", command: "/resume ses_2"})
		r.step(next, cmd)
		kept(t, r)
	})
	t.Run("exit", func(t *testing.T) {
		t.Parallel()
		r := waiting(t)
		keepShellOnExit(t.Context(), &r.m, false)
		kept(t, r)
	})
	// Card #483: the turn may be stopped, by itself or by another client, before
	// it reads what it was given.
	t.Run("exit during a turn", func(t *testing.T) {
		t.Parallel()
		r := newShellRun(t)
		r.ends("make one", "out one")
		before := r.sent("out one")
		if len(before) != 1 {
			t.Fatalf("posted: %q", before)
		}
		keepShellOnExit(t.Context(), &r.m, false)
		got := r.sent("out one")
		if len(got) != 2 || !strings.HasPrefix(got[1], "POST /v1/sessions/ses_1/shell-output?id=msg_") {
			t.Fatalf("%.300q", got)
		}
		if id := strings.TrimPrefix(strings.Fields(got[1])[1], "/v1/sessions/ses_1/shell-output?id="); !strings.Contains(before[0], id) {
			t.Fatalf("%s is not the id of %s", id, before[0])
		}
	})
	t.Run("not kept", func(t *testing.T) {
		t.Parallel()
		r := waiting(t)
		r.refuse, r.status = "/shell-output", http.StatusNotFound // an older daemon
		r.clear()
		if h := strings.Join(strings.Fields(stripANSI(r.m.View())), " "); !strings.Contains(h, "output of 2 commands") {
			t.Fatalf("nobody is told:\n%s", h)
		}
	})
}

// Output that comes after a tool call of the agent stands under its own
// command.
func TestLateShellOutputStandsUnderItsCommand(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	_ = r.m.startShell("make one")
	r.m.shellCancel()
	r.m.history = append(r.m.history, "● Bash(go test)\n")
	r.ends("make one", "out one")
	h := stripANSI(strings.Join(r.m.history, ""))
	if own, tool := strings.Index(h, "out one"), strings.Index(h, "Bash(go test)"); own < 0 || tool < own {
		t.Fatalf("%s", h)
	}
}
