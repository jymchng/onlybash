package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// limited is a window whose turn a rate limit stopped that ends after in.
func limited(t *testing.T, in time.Duration) *notifyRig {
	r := newNotifyRig(t, focusHere)
	r.m.width, r.m.height = 100, 30
	r.m.sessionID = "ses_1"
	r.m.input.Focus()
	r.m.startTurn()
	r.limit("tsk_1", in)
	return r
}

func (r *notifyRig) limit(task string, in time.Duration) {
	r.update(turnStartedMsg{taskID: task})
	next, _ := r.m.handleEvent(&core.Event{Type: "task.failed", Data: map[string]any{
		"error": "chatgpt: HTTP 429 usage_limit_reached: used up", "retry_at": time.Now().Add(in).UTC().Format(time.RFC3339)}})
	r.m = *next
}

func (r *notifyRig) shows(text string) bool { return strings.Contains(stripANSI(r.m.View()), text) }

// look lets the clock stand at the end of the limit plus after.
func (r *notifyRig) look(after time.Duration) tea.Cmd {
	w := r.m.aside.limits.wait
	return r.m.lookAtLimit(w, w.ends.Add(after))
}

func TestGoesOnWhenTheLimitEnds(t *testing.T) {
	r := limited(t, 2*time.Hour)
	at := r.m.opts.clock(r.m.aside.limits.wait.ends)
	for _, width := range []int{100, 60} {
		r.m.width = width
		if !r.shows("Rate limit reached · it ends "+at) || !r.shows("Continuing automatically at "+at+" · esc to cancel") {
			t.Fatalf("%d columns:\n%s", width, stripANSI(r.m.View()))
		}
	}
	if r.shows("quota exhausted") {
		t.Error("also told to come back by hand")
	}
	r.m.aside.limits.wait.seen = r.m.aside.limits.wait.ends.Add(-limitLook)
	if r.look(-time.Second); r.m.running {
		t.Fatal("too early")
	}
	r.m.question = &questionSheet{}
	if r.look(limitSpare); r.m.running {
		t.Fatal("went on during a question")
	}
	r.m.question = nil

	var sent client.TaskSubmit
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		_ = json.NewDecoder(q.Body).Decode(&sent)
		_, _ = io.WriteString(w, `{"task_id":"tsk_2"}`)
	}))
	defer srv.Close()
	r.m.opts.Client, r.m.opts.AgentID = client.New(srv.URL), "agt_1"
	cmd := r.look(limitSpare)
	if cmd == nil || !r.m.running || !r.shows("Rate limit ended · Continuing automatically") {
		t.Fatalf("did not go on:\n%s", stripANSI(r.m.View()))
	}
	if afterwards(cmd); sent.Input != limitContinue || sent.SessionID != "ses_1" {
		t.Fatalf("sent %+v", sent)
	}
	// Three times without a word from the person, then no more.
	for i := range limitRepeats {
		if r.limit("tsk_x", time.Hour); (r.m.aside.limits.wait != nil) != (i < limitRepeats-1) {
			t.Fatalf("wait %d: %v", i+2, r.m.aside.limits.wait)
		}
		if r.m.aside.limits.wait != nil {
			r.m.aside.limits.wait.seen = r.m.aside.limits.wait.ends
			r.look(limitSpare)
		}
	}
	if !r.shows("Automatic continue stopped after repeated rate limits") {
		t.Errorf("not said:\n%s", stripANSI(r.m.View()))
	}
	r.m.startTurn()
	r.m.submitTyped("go on")
	if r.limit("tsk_y", time.Hour); r.m.aside.limits.wait == nil {
		t.Error("the person's message did not start the count anew")
	}
}

func TestAfterALongSleepEnterGoesOn(t *testing.T) {
	r := limited(t, time.Hour)
	r.look(limitSpare)
	if r.m.running || !r.shows("The rate limit has ended") || !r.shows("Enter to continue · esc to cancel") {
		t.Fatalf("slept an hour:\n%s", stripANSI(r.m.View()))
	}
	r.update(tea.KeyMsg{Type: tea.KeyEnter})
	if !r.m.running {
		t.Fatal("Enter did not go on")
	}
	r = limited(t, 20*time.Minute)
	if r.look(limitSpare); !r.m.running {
		t.Fatal("asked after a short sleep")
	}
	r = limited(t, 2*time.Hour)
	r.look(-time.Hour) // awake again before the end
	r.m.aside.limits.wait.seen = r.m.aside.limits.wait.ends
	if r.look(limitSpare); !r.m.running {
		t.Fatal("asked although the sleep was over before the end")
	}
}

func TestWhatEndsTheWaitForALimit(t *testing.T) {
	for name, end := range map[string]func(*notifyRig){
		"esc":    func(r *notifyRig) { r.update(tea.KeyMsg{Type: tea.KeyEsc}) },
		"ctrl+c": func(r *notifyRig) { r.update(tea.KeyMsg{Type: tea.KeyCtrlC}) },
		"prompt": func(r *notifyRig) {
			r.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("hi")})
			r.update(tea.KeyMsg{Type: tea.KeyEnter})
			r.m.running = false
		},
		"/model": func(r *notifyRig) { r.update(modelSetMsg{provider: "p", model: "other"}) },
		"/clear": func(r *notifyRig) { r.m.sessionID = "" },
		"the setting": func(r *notifyRig) {
			off := false
			r.m.opts.Screen = &config.Settings{AutoContinueAtUsageLimit: &off}
		},
	} {
		r := limited(t, time.Hour)
		w := r.m.aside.limits.wait
		end(r)
		if r.shows("Continuing automatically") {
			t.Errorf("%s: still waiting:\n%s", name, stripANSI(r.m.View()))
		}
		w.seen = w.ends
		if r.m.lookAtLimit(w, w.ends.Add(time.Minute)); r.m.running {
			t.Errorf("%s: went on", name)
		}
		if name == "esc" {
			if !r.shows("Automatic continue cancelled") {
				t.Error("the cancel is not said")
			}
			r.m.startTurn()
			if r.limit("tsk_2", time.Hour); r.m.aside.limits.wait != nil {
				t.Error("waits again for the end that was cancelled")
			}
		}
	}
}

func TestNoWaitForALimit(t *testing.T) {
	if r := limited(t, 25*time.Hour); r.m.aside.limits.wait != nil {
		t.Error("waits longer than a day")
	}
	if r := limited(t, -time.Minute); r.m.aside.limits.wait != nil {
		t.Error("waits for what is over")
	}
	r := newNotifyRig(t, focusHere)
	off := false
	r.m.opts.Screen = &config.Settings{AutoContinueAtUsageLimit: &off}
	r.m.startTurn()
	if r.limit("tsk_1", time.Hour); r.m.aside.limits.wait != nil {
		t.Error("waits although it is turned off")
	}
	// Without a time, and for a turn that another window sent.
	r = newNotifyRig(t, focusHere)
	r.m.startTurn()
	r.update(turnStartedMsg{taskID: "tsk_1"})
	r.m.handleEvent(&core.Event{Type: "task.failed", Data: map[string]any{"error": "HTTP 429"}})
	if r.m.aside.limits.wait != nil {
		t.Error("guessed a time")
	}
	r.m.startTurn()
	r.m.taskID = "tsk_2"
	r.m.handleEvent(&core.Event{Type: "task.failed", Data: map[string]any{"error": "HTTP 429", "retry_at": time.Now().Add(time.Hour).Format(time.RFC3339)}})
	if r.m.aside.limits.wait != nil {
		t.Error("two windows would go on")
	}
}

func TestGoalGoesOnAfterTheLimit(t *testing.T) {
	r := newNotifyRig(t, focusHere)
	r.m.goal = &goalState{cond: "done"}
	r.m.startTurn()
	r.limit("tsk_1", time.Hour)
	if !r.m.goal.paused {
		t.Fatal("the goal goes on during the wait")
	}
	r.m.aside.limits.wait.seen = r.m.aside.limits.wait.ends
	if r.look(limitSpare); r.m.goal.paused || !r.m.running {
		t.Error("the goal does not go on")
	}
}
