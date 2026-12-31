package tui

import (
	"encoding/json"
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

// pick presses a digit in the open menu once it takes keys.
func pick(r *notifyRig, digit string) tea.Cmd {
	r.shows("") // drawn once
	r.m.question.ready, r.m.question.pauseEnds = true, time.Time{}
	next, cmd := r.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(digit)})
	r.m = next.(model)
	return cmd
}

func TestLimitMenu(t *testing.T) {
	r := limited(t, time.Hour)
	at := r.m.opts.clock(r.m.aside.limits.wait.ends)
	r.m.limitCommand()
	for _, width := range []int{100, 60} {
		r.m.width = width
		if !r.shows("The rate limit ends at "+at) || !r.shows("1. Don't continue automatically") || r.shows("Type something") {
			t.Fatalf("%d columns:\n%s", width, stripANSI(r.m.View()))
		}
	}
	pick(r, "1")
	if r.m.aside.limits.wait != nil || r.m.question != nil || !r.shows("Automatic continue cancelled") {
		t.Fatalf("still waits:\n%s", stripANSI(r.m.View()))
	}
	r.m.limitCommand()
	if pick(r, "1") == nil || r.m.limitWaiting() == nil || !r.shows("Continuing automatically at "+at) {
		t.Fatalf("does not wait:\n%s", stripANSI(r.m.View()))
	}
	r.m.aside.limits.wait.seen = r.m.aside.limits.wait.ends
	if r.look(limitSpare); !r.m.running {
		t.Fatal("did not go on")
	}
	r.m.limitCommand()
	if r.m.question != nil || !r.shows("A turn is running") {
		t.Error("a menu during a turn")
	}
	r.m.running = false
	r.m.limitCommand()
	if r.m.question != nil || !r.shows("No rate limit with a known end") {
		t.Error("a menu without a limit")
	}
}

// The setting is about waits that nobody asked for.
func TestLimitMenuWithTheSettingOff(t *testing.T) {
	r := newNotifyRig(t, focusHere)
	off := false
	r.m.width, r.m.height = 100, 30
	r.m.opts.Screen = &config.Settings{AutoContinueAtUsageLimit: &off}
	r.m.startTurn()
	r.limit("tsk_1", time.Hour)
	r.m.limitCommand()
	if r.m.question == nil {
		t.Fatalf("no menu:\n%s", stripANSI(r.m.View()))
	}
	if pick(r, "1"); r.m.limitWaiting() == nil {
		t.Error("does not wait")
	}
}

func TestSummaryOfAnOldConversation(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	compacts, first := 0, "hello"
	tokens, age, state := 250_000, 30*time.Hour, core.TaskCompleted
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := time.Now().Add(-age)
		switch {
		case strings.HasSuffix(r.URL.Path, "/compact"):
			compacts++
			_ = json.NewEncoder(w).Encode(map[string]any{"tokens_before": tokens, "tokens_after": 9000})
		case strings.HasSuffix(r.URL.Path, "/events"):
			_ = json.NewEncoder(w).Encode(map[string]any{"events": []core.Event{{Type: "context.usage", At: at, Data: map[string]any{"context_tokens": tokens, "provider": "p"}}}})
		case strings.HasSuffix(r.URL.Path, "/tasks"):
			_ = json.NewEncoder(w).Encode(map[string]any{"tasks": []core.Task{{ID: "tsk_1", SessionID: "ses_1", State: state, CreatedAt: at}}})
		case strings.HasSuffix(r.URL.Path, "/transcript"):
			_ = json.NewEncoder(w).Encode(map[string]any{"entries": []any{map[string]any{"role": "user", "content": first, "timestamp": time.Now().Add(-time.Hour)}}})
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	open := func() *notifyRig {
		r := newNotifyRig(t, focusHere)
		r.m.width, r.m.height, r.m.sessionID, r.m.startSource = 100, 40, "ses_1", "resume"
		r.m.opts.Client = client.New(srv.URL)
		return r
	}
	r := open()
	look := func(r *notifyRig) bool {
		cmd := r.m.lookAtResumed()
		if cmd == nil {
			return false
		}
		msg := cmd()
		if msg != nil {
			r.update(msg)
		}
		return msg != nil
	}
	if !look(r) || !r.shows("This conversation has 250.0k tokens") || !r.shows("1. Resume from a summary") || !r.shows("2. Resume all of it") {
		t.Fatalf("not offered:\n%s", stripANSI(r.m.View()))
	}
	cmd := pick(r, "1")
	if cmd == nil || !r.m.compacting {
		t.Fatal("no summary is made")
	}
	r.update(summaryOf(cmd))
	if compacts != 1 || r.m.compacting || !r.shows("Resumed from a summary to save usage · 250.0k → 9.0k tokens of messages") {
		t.Fatalf("%d summaries:\n%s", compacts, stripANSI(r.m.View()))
	}
	r = open()
	look(r)
	if pick(r, "2"); compacts != 1 || r.m.question != nil {
		t.Error("all of it was to stay")
	}
	r = open()
	r.m.input.SetValue("hello")
	if look(r); r.m.question != nil {
		t.Error("asked while the person writes")
	}
	for name, change := range map[string]func(){
		"short": func() { tokens = 90_000 }, "young": func() { age = 50 * time.Minute }, "at work": func() { state = core.TaskRunning },
		"summarised since": func() {
			first = "This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\nSummary:\nall of it"
		},
	} {
		tokens, age, state, first = 250_000, 30*time.Hour, core.TaskCompleted, "hello"
		change()
		if look(open()) {
			t.Errorf("%s: offered", name)
		}
	}
	tokens, age, state, first = 250_000, 30*time.Hour, core.TaskCompleted, "hello"
	off := false
	r = open()
	if r.m.opts.Screen = &(config.Settings{IdleCompaction: &off}); look(r) {
		t.Error("offered although it is turned off")
	}
}

// summaryOf runs cmd and returns the end of a compaction in it.
func summaryOf(cmd tea.Cmd) (done tea.Msg) {
	switch msg := cmd().(type) {
	case compactDoneMsg:
		return msg
	case tea.BatchMsg:
		for _, c := range msg {
			if c != nil && done == nil {
				done = summaryOf(c)
			}
		}
	}
	return done
}
