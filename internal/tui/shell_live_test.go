package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ownshell"
)

// ownRun is a "!" command that runs in a model, with a daemon that takes it
// over, or refuses.
type ownRun struct {
	*shellRun
	taken chan *ownshell.Run
	ended chan tea.Msg
}

func startOwn(t *testing.T, session, line string, refuse bool) *ownRun {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a line for sh")
	}
	t.Setenv("SHELL", "/bin/sh")
	o := &ownRun{shellRun: newShellRun(t), taken: make(chan *ownshell.Run, 1), ended: make(chan tea.Msg, 1)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		o.mu.Lock()
		o.calls = append(o.calls, req.Method+" "+req.URL.String()+" "+string(raw))
		o.mu.Unlock()
		switch {
		case strings.HasSuffix(req.URL.Path, "/own-commands") && refuse:
			w.WriteHeader(http.StatusForbidden)
		case strings.HasSuffix(req.URL.Path, "/own-commands"):
			var in struct{ ID string }
			_ = json.Unmarshal(raw, &in)
			own, err := ownshell.Take(config.Home(), in.ID)
			if err != nil {
				t.Error(err)
			}
			o.taken <- own
		case req.Method == "POST" && strings.HasSuffix(req.URL.Path, "/sessions"):
			_, _ = w.Write([]byte(`{"session_id":"ses_made"}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	o.m.opts.Client = client.New(srv.URL)
	o.m.sessionID, o.m.taskID, o.m.rootTasks, o.m.running = session, "", nil, false
	run := o.m.startShell(line)
	go func() { o.ended <- run() }()
	t.Cleanup(func() { o.m.shellAid.live.stop() })
	return o
}

func (o *ownRun) screen() string { return stripANSI(o.m.conversationBody()) }

// printed waits until the command has written text.
func (o *ownRun) printed(text string) {
	o.t.Helper()
	l := o.m.shellAid.live
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		l.out.mu.Lock()
		got := l.out.stdout.String()
		l.out.mu.Unlock()
		if strings.Contains(got, text) {
			return
		}
		if time.Now().After(end) {
			o.t.Fatalf("never saw %q: %q", text, got)
		}
	}
}

// shellEnd runs cmd until a "!" command in it has ended.
func shellEnd(cmd tea.Cmd) (done shellDoneMsg, ok bool) {
	if cmd == nil {
		return done, false
	}
	switch msg := cmd().(type) {
	case shellDoneMsg:
		return msg, true
	case tea.BatchMsg:
		for _, c := range msg {
			if done, ok = shellEnd(c); ok {
				return done, true
			}
		}
	}
	return done, false
}

func received[T any](t *testing.T, what string, ch <-chan T) T {
	t.Helper()
	select {
	case got := <-ch:
		return got
	case <-time.After(20 * time.Second):
		t.Fatalf("no %s", what)
		panic("unreachable")
	}
}

func TestShellCommandShowsItsOutputWhileItRuns(t *testing.T) {
	o := startOwn(t, "ses_1", `printf '1\n2\n'; printf 'three \033[31mred\033[0m\n4\n5\n6\n7\n10%%\r20%%'; exec sleep 60`, false)
	o.printed("20%")
	live := o.m.shellAid.live
	live.began = time.Now().Add(-65 * time.Second)
	if got := o.screen(); !strings.Contains(got, "\n  ⎿  4\n     5\n     6\n     7\n     20%\n     … +3 lines (1m 5s)\n     (ctrl+b ") || strings.Contains(got, "     10%") {
		t.Errorf("the screen:\n%s", got)
	}
	if !o.m.animationDue() || o.m.animationVisible() {
		t.Error("nothing moves the time")
	}
	if !strings.Contains(stripANSI(o.m.View()), "esc to interrupt") {
		t.Error("the footer does not say how to stop it")
	}
	live.out.tail, live.out.lines = nil, 0
	if got := o.screen(); !strings.Contains(got, "\n  ⎿  Running… (1m 5s)\n     (ctrl+b ") {
		t.Errorf("without output:\n%s", got)
	}
	live.began = time.Now()
	if got := o.screen(); !strings.HasSuffix(got, "\n  ⎿  Running…\n") {
		t.Errorf("at the start:\n%s", got)
	}
}

func TestCtrlBMovesAShellCommand(t *testing.T) {
	for _, session := range []string{"ses_1", ""} {
		o := startOwn(t, session, `echo up; exec sleep 60`, false)
		o.printed("up")
		o.say("and now")
		o.follow = 9
		o.step(o.m.Update(tea.KeyMsg{Type: tea.KeyCtrlB}))
		own := received(t, "request", o.taken)
		id := "sh_" + own.ID
		if got := received(t, "end", o.ended); got != nil {
			t.Errorf("the terminal still says how it ended: %+v", got)
		}
		if said := saidInHistory(&o.m); o.m.shellRunning || !strings.Contains(said, "Command was manually backgrounded by user with ID: "+id) {
			t.Errorf("running %v:\n%s", o.m.shellRunning, said)
		}
		if session == "" && o.m.sessionID != "ses_made" {
			t.Errorf("the conversation is %q", o.m.sessionID)
		}
		// What waited goes now, and the model hears where the command is.
		if sent := o.turns(); len(sent) != 1 || !strings.Contains(sent[0], "and now") || !strings.Contains(sent[0], id) {
			t.Errorf("sent %q", sent)
		}
		own.Stop()
		own.Close()
	}
}

func TestCtrlBThatIsRefused(t *testing.T) {
	o := startOwn(t, "", `echo up; while [ ! -e '`+filepath.Join(t.TempDir(), "never")+`' ]; do sleep 0.1; done`, true)
	o.printed("up")
	o.step(o.m.Update(tea.KeyMsg{Type: tea.KeyCtrlB}))
	if !o.m.shellRunning || o.m.sessionID != "" || !strings.Contains(o.m.View(), "could not be moved") || len(o.sent("DELETE ")) != 1 {
		t.Errorf("running %v, %q:\n%s", o.m.shellRunning, o.calls, stripANSI(o.m.View()))
	}
	// It is still the terminal's, which can stop it.
	o.step(o.m.Update(tea.KeyMsg{Type: tea.KeyEsc}))
	if done := received(t, "end", o.ended).(shellDoneMsg); !done.stopped || done.stdout != "up\n" {
		t.Errorf("%+v", done)
	}
}

// The end that comes while the daemon is asked is the daemon's to tell, or the
// terminal's when it is refused.
func TestShellCommandEndsWhileItMoves(t *testing.T) {
	t.Parallel()
	for _, err := range []error{nil, io.ErrUnexpectedEOF} {
		r := newShellRun(t)
		r.m.running, r.m.taskID = false, ""
		l := r.m.newLiveShell("make")
		l.moving, r.m.shellAid.live, r.m.shellRunning = true, l, true
		r.step(r.m.Update(shellDoneMsg{command: "make", stdout: "it is built", live: l}))
		if len(r.turns()) != 0 || !r.m.shellRunning {
			t.Fatal("told at once")
		}
		r.step(r.m.Update(shellMovedMsg{live: l, from: "ses_1", session: "ses_1", id: "sh_1", err: err}))
		if n := len(r.turns()); (err != nil) != (n == 1) || r.m.shellRunning {
			t.Errorf("%v: %d turns, running %v", err, n, r.m.shellRunning)
		}
	}
}

func TestStoppedShellLineGoesBackIntoThePrompt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		key         tea.KeyType
		draft, wait string
		prompt      string
		gone        bool
	}{
		{key: tea.KeyEsc, prompt: "make all", gone: true},
		{key: tea.KeyCtrlC, prompt: "make all"},
		{key: tea.KeyEsc, draft: "my draft", prompt: "my draft"},
		{key: tea.KeyEsc, wait: "waits"},
	} {
		r := newShellRun(t)
		r.m.running, r.m.taskID = false, ""
		r.m.history = append(r.m.history, RenderShellCommand(&r.m.opts, "make all")+"  ⎿  built\n\n")
		r.m.history = append(r.m.history, RenderShellCommand(&r.m.opts, "make all")) // the same line before
		before := strings.Count(saidInHistory(&r.m), "! make all")
		r.m.startShell("make all") // and not run
		if c.wait != "" {
			r.say(c.wait)
		}
		r.m.input.SetValue(c.draft)
		r.step(r.m.Update(tea.KeyMsg{Type: c.key}))
		said := saidInHistory(&r.m)
		if r.m.input.Value() != c.prompt || r.m.shellMode != (c.prompt == "make all") || r.m.shellRunning {
			t.Errorf("%+v: the prompt has %q, shell mode %v", c, r.m.input.Value(), r.m.shellMode)
		}
		if c.gone == (strings.Count(said, "! make all") > before) || c.gone == strings.Contains(said, "Interrupted") {
			t.Errorf("%+v:\n%s", c, said)
		}
	}
}

// The end of a command that was stopped is not taken for that of the next.
func TestLateEndOfAStoppedShellCommand(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.m.running, r.m.taskID = false, ""
	r.m.startShell("first")
	first := r.m.shellAid.live
	r.m.interruptShell("esc")
	r.m.startShell("second")
	r.step(r.m.Update(shellDoneMsg{command: "first", stdout: "half", stopped: true, live: first}))
	if !r.m.shellRunning || len(r.turns()) != 0 {
		t.Errorf("running %v, sent %q", r.m.shellRunning, r.turns())
	}
}

// A command is the first thing in a conversation: no turn of the person's is
// there for the daemon to go on from, so the terminal starts the one that hears
// of its end.
func TestEndOfACommandBeforeTheFirstPrompt(t *testing.T) {
	t.Parallel()
	for _, made := range []string{"ses_1", ""} {
		r := newShellRun(t)
		r.m.running, r.m.taskID, r.m.rootTasks, r.m.serverWakes, r.m.shellAid.made = false, "", nil, true, made
		now, zero := time.Now(), 0
		r.step(r.m.Update(shellsMsg{session: "ses_1", shells: []client.Shell{{ID: "sh_1", Command: "make", State: "completed", Background: true, EndedAt: &now, ExitCode: &zero, WakeHeld: true}}}))
		if got := len(r.sent(core.WakeShellInput)); got > 1 || (got == 1) != (made != "") {
			t.Errorf("made %q: %d turns", made, got)
		}
		if said := saidInHistory(&r.m); strings.Contains(said, "with your next message") == (made != "") {
			t.Errorf("made %q:\n%s", made, said)
		}
	}
}
