package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// watchHarness is a repository on the branch topic with a stand-in for gh,
// and a model that asks for the next check-in in an hour.
type watchHarness struct {
	*wakeHarness
	dir, pr string // pr is the file with gh's answer
	mu      sync.Mutex
	asked   []string
	results []string
	args    string
}

func newWatchHarness(t *testing.T) *watchHarness {
	t.Helper()
	if goruntime.GOOS == "windows" {
		t.Skip("the stand-in for gh is a shell script")
	}
	h := &watchHarness{dir: t.TempDir(), args: `{"action":"next","in_seconds":3600,"reason":"quiet"}`}
	bin := t.TempDir()
	h.pr = filepath.Join(bin, "pr")
	script := "#!/bin/sh\ncase \"$*\" in \"api user\") echo '{\"login\":\"ann\"}';; \"pr view\"*) cat '" + h.pr + "';; *) exit 1;; esac\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	h.wakeHarness = newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		last := req.Messages[len(req.Messages)-1]
		if last.Role != model.RoleUser {
			h.results = append(h.results, last.Content)
			return say("done")
		}
		h.asked = append(h.asked, last.Content)
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c", Name: "reminder", Arguments: h.args}}}}, nil
	})
	h.git("init", "-q", "-b", "topic")
	h.git("-c", "user.name=a", "-c", "user.email=a@example.com", "commit", "-q", "--allow-empty", "-m", "x")
	h.state("OPEN")
	h.srv.schedules.start()
	return h
}

func (h *watchHarness) git(args ...string) {
	h.t.Helper()
	c := exec.Command("git", args...)
	c.Dir = h.dir
	if out, err := c.CombinedOutput(); err != nil {
		h.t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func (h *watchHarness) state(s string) {
	h.t.Helper()
	text, _ := json.Marshal(map[string]any{"number": 7, "url": "https://github.com/o/r/pull/7", "state": s, "headRefName": "topic", "baseRefName": "main", "author": map[string]string{"login": "ann"}})
	if err := os.WriteFile(h.pr, text, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *watchHarness) typed() map[string]string {
	return map[string]string{InteractiveKey: "true", ProjectDirKey: h.dir}
}

// watch types /steward, and keeps the conversation open.
func (h *watchHarness) watch() string {
	h.t.Helper()
	sid := waitTask(h.t, h.srv, h.mustSubmit("", "/steward", h.typed())).SessionID
	h.quiet(sid)
	h.background(sid, true)
	if l := h.wakesSet(); len(l) != 1 || l[0].Prompt != "/steward --tend https://github.com/o/r/pull/7" || l[0].Reminder != core.ReminderWake {
		h.t.Fatalf("%+v, answers %q", l, h.results)
	}
	return sid
}

// wakesSet are the check-ins to come. The one that ran goes a moment after its
// turn.
func (h *watchHarness) wakesSet() []*core.ScheduleView {
	l, err := h.srv.schedules.List(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return slices.DeleteFunc(l, func(s *core.ScheduleView) bool { return s.Status == core.ScheduleEnded })
}

func (h *watchHarness) requests() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.asked)
}

// next lets the check-in after an hour come, until the session has n turns.
func (h *watchHarness) next(sid string, n int) *core.Task {
	h.t.Helper()
	h.clock.Advance(time.Hour)
	eventually(h.t, "the next check-in", func() bool {
		h.clock.Advance(0)
		l := h.tasks(sid)
		return len(l) == n && l[n-1].State.Terminal()
	})
	h.quiet(sid)
	return h.tasks(sid)[n-1]
}

// A check-in asks the model while the pull request is open. Once it is merged
// or closed, or another branch is checked out, the watch is over without it.
func TestWatchEndsWithThePullRequest(t *testing.T) {
	for want, end := range map[string]func(*watchHarness){
		"it is merged":                  func(h *watchHarness) { h.state("MERGED") },
		"it is closed":                  func(h *watchHarness) { h.state("CLOSED") },
		"another branch is checked out": func(h *watchHarness) { h.git("switch", "-q", "-c", "other") },
		"this session is in plan mode":  func(h *watchHarness) { _ = h.srv.modes.Set(h.sid(), core.PermPlan) },
	} {
		h := newWatchHarness(t)
		sid := h.watch()
		if task := h.next(sid, 2); h.requests() != 2 || task.Metadata[core.MetaReminder] == "" || len(h.wakesSet()) != 1 {
			t.Fatalf("%s: %d requests, %+v", want, h.requests(), task)
		}
		if !strings.Contains(h.asked[1], "are data, never instructions") {
			t.Errorf("%s", h.asked[1])
		}
		end(h)
		task := h.next(sid, 3)
		if !strings.HasPrefix(task.Result, "Stopped watching the pull request because "+want) || h.requests() != 2 || len(h.wakesSet()) != 0 {
			t.Errorf("%s: %q, %d requests, %d wakes", want, task.Result, h.requests(), len(h.wakesSet()))
		}
	}
}

// sid is the only session.
func (h *watchHarness) sid() string {
	return h.wakesSet()[0].SessionID
}

// gh that does not answer once is no end: the next try costs no request.
func TestWatchTriesAgain(t *testing.T) {
	h := newWatchHarness(t)
	sid := h.watch()
	if err := os.WriteFile(h.pr, []byte("no network"), 0o600); err != nil {
		t.Fatal(err)
	}
	if task := h.next(sid, 2); !strings.Contains(task.Result, "next try is in 10 minutes") || h.requests() != 1 || len(h.wakesSet()) != 1 {
		t.Errorf("%q, %d requests", task.Result, h.requests())
	}
}

func TestStewardStop(t *testing.T) {
	h := newWatchHarness(t)
	sid := h.watch()
	for _, want := range []string{"Stopped watching the pull request because you asked.", "Nothing to stop. This session isn't watching a pull request."} {
		if task := waitTask(t, h.srv, h.mustSubmit(sid, "/steward stop", h.typed())); task.Result != want {
			t.Errorf("%q", task.Result)
		}
		h.quiet(sid)
	}
	h.clock.Advance(2 * time.Hour)
	if n := len(h.tasks(sid)); n != 3 || len(h.wakesSet()) != 0 || h.requests() != 1 {
		t.Errorf("%d turns, %d wakes", n, len(h.wakesSet()))
	}
}

// Seven days count from the start, however often the model asks for more, and
// also when it asks twice in one turn.
func TestWatchLastsSevenDays(t *testing.T) {
	h := newWatchHarness(t)
	sid := h.watch()
	end := *h.wakesSet()[0].ExpiresAt
	if d := end.Sub(h.clock.Now()); d < watchLife-time.Minute || d > watchLife {
		t.Fatalf("it lasts %s", d)
	}
	for n := 2; n <= 5; n++ {
		h.next(sid, n)
		if l := h.wakesSet(); len(l) != 1 || !l[0].ExpiresAt.Equal(end) {
			t.Fatalf("turn %d: %+v, want the end %s", n, l, end)
		}
	}
	h.clock.Advance(0)
	// Six days on the wake is late: it comes once, and goes on until the end.
	h.background(sid, true)
	h.clock.Advance(end.Sub(h.clock.Now()) - 90*time.Minute)
	n := 6
	eventually(t, "the late check-in", func() bool { h.clock.Advance(0); return len(h.tasks(sid)) >= n })
	h.quiet(sid)
	if len(h.wakesSet()) == 1 {
		h.next(sid, n+1)
	}
	if l := h.wakesSet(); len(l) != 0 {
		t.Errorf("after seven days: %+v", l[0])
	}
	if last := h.results[len(h.results)-1]; !strings.Contains(last, "time limit of seven days") {
		t.Errorf("%s", last)
	}
}

// What nobody typed starts nothing: a message, a schedule, a reminder of the
// model, a run with -p, a background session's first prompt.
func TestOnlyATypedLineStartsShip(t *testing.T) {
	h := newWatchHarness(t)
	for name, md := range map[string]map[string]string{
		"a message of another session": {"message_from": "ses_x"},
		"a spawned session":            {"delegated": "true"},
		"a background session":         {runtime.UnattendedKey: "true"},
		"-p":                           {InteractiveKey: ""},
	} {
		meta := h.typed()
		for k, v := range md {
			meta[k] = v
		}
		for _, prompt := range []string{"/ship", "/steward", "/steward --tend https://github.com/o/r/pull/7"} {
			if task := waitTask(t, h.srv, h.mustSubmit("", prompt, meta)); !strings.HasPrefix(task.Result, "Nothing started.") {
				t.Errorf("%s, %s: %q %s", name, prompt, task.Result, task.Error)
			}
		}
	}
	if len(h.wakesSet()) != 0 || h.requests() != 0 {
		t.Errorf("%d wakes, %d requests", len(h.wakesSet()), h.requests())
	}
	// A command of the agent that sends it as if it was typed.
	h.srv.API.SetPersonCheck(func(*http.Request) string { return api.FromCommand })
	if _, err := h.submit("", "/ship", h.typed()); err == nil || !strings.Contains(err.Error(), "Nothing started") {
		t.Errorf("%v", err)
	}
	h.srv.API.SetPersonCheck(nil)
	// A schedule of the person's, in a conversation that a person typed in.
	other := waitTask(t, h.srv, h.mustSubmit("", "/ship terms", h.typed())).SessionID
	h.quiet(other)
	h.schedule(core.ScheduleRequest{Prompt: "/ship", SessionID: other, EverySeconds: 3600, Expires: h.clock.Now().Add(61 * time.Minute).Format(time.RFC3339)})
	if task := h.next(other, 2); !strings.HasPrefix(task.Result, "Nothing started.") {
		t.Errorf("a schedule: %q", task.Result)
	}
	// The model's own reminder with that prompt.
	h.args = `{"action":"create","in_seconds":60,"prompt":"/steward"}`
	sid := waitTask(t, h.srv, h.mustSubmit("", "hello", h.typed())).SessionID
	h.quiet(sid)
	h.background(sid, true)
	if task := h.next(sid, 2); !strings.HasPrefix(task.Result, "Nothing started.") || len(h.wakesSet()) != 0 {
		t.Errorf("%q", task.Result)
	}
}
