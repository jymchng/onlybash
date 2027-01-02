package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// goalScript answers turns with a count and checks with verdicts in order; the
// last one stays.
type goalScript struct {
	mu       sync.Mutex
	verdicts []string
	turns    []string // the prompts of the turns
	checks   int
	hold     chan struct{} // when set, turns wait for it
	fail     error         // of the next turns
}

func (g *goalScript) fn(ctx context.Context, req model.Request) (*model.Response, error) {
	last := lastMessage(req)
	g.mu.Lock()
	if strings.Contains(last, "Reply with a JSON object") {
		defer g.mu.Unlock()
		v := g.verdicts[0]
		if len(g.verdicts) > 1 {
			g.verdicts = g.verdicts[1:]
		}
		g.checks++
		return say(v)
	}
	g.turns = append(g.turns, last)
	hold, fail := g.hold, g.fail
	g.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if fail != nil {
		return nil, fail
	}
	return say("worked")
}

func (g *goalScript) counts() (turns, checks int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.turns), g.checks
}

const (
	goalMissing = `{"met": false, "reason": "no test ran"}`
	goalMet     = `{"met": true, "reason": "tests pass"}`
)

func (w *wakeHarness) goal(sid string) *core.SessionGoal {
	w.t.Helper()
	s, err := w.srv.Store.GetSession(context.Background(), sid)
	if err != nil {
		w.t.Fatal(err)
	}
	return s.Goal
}

// goalCall sends a goal as a terminal does and returns the status.
func (w *wakeHarness) goalCall(method, sid, driver string, handOver bool) int {
	w.t.Helper()
	in := map[string]any{"condition": "the tests pass", "driver": driver}
	if handOver {
		in["hand_over"] = true
	}
	body, _ := json.Marshal(in)
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest(method, "/v1/sessions/"+sid+"/goal", strings.NewReader(string(body))))
	return rec.Code
}

// due runs what the keeper has set for now.
func (w *wakeHarness) due(sid string) {
	w.t.Helper()
	w.clock.Advance(goalSettle)
	eventually(w.t, "the keeper has looked", func() bool {
		w.srv.goals.mu.Lock()
		defer w.srv.goals.mu.Unlock()
		return w.srv.goals.busy == 0
	})
	w.quiet(sid)
}

// A goal that a terminal hands over goes on in the daemon until it is met.
func TestGoalGoesOnWithoutATerminal(t *testing.T) {
	g := &goalScript{verdicts: []string{goalMissing, goalMissing, goalMet}}
	w := newWakeHarness(t, g.fn)
	sid := w.session(interactive)
	w.background(sid, true)
	if code := w.goalCall("PUT", sid, "tui_a", false); code != http.StatusOK {
		t.Fatal(code)
	}
	w.due(sid)
	if turns, checks := g.counts(); turns != 1 || checks != 0 {
		t.Fatalf("the daemon drove a terminal's goal: %d turns, %d checks", turns, checks)
	}
	if code := w.goalCall("PATCH", sid, "tui_b", true); code != http.StatusConflict {
		t.Errorf("another terminal handed it over: %d", code)
	}
	if code := w.goalCall("PATCH", sid, "tui_a", true); code != http.StatusOK {
		t.Fatal(code)
	}
	w.due(sid)
	if turns, checks := g.counts(); turns != 3 || checks != 3 || w.goal(sid) != nil {
		t.Errorf("%d turns, %d checks, goal %+v", turns, checks, w.goal(sid))
	}
	if got := g.turns[1]; core.PersonsWords(got) != "/goal the tests pass" || !strings.Contains(got, "no test ran") {
		t.Errorf("the next turn read %q", got)
	}
	tasks := w.tasks(sid)
	if last := tasks[len(tasks)-1]; len(tasks) != 2 || last.Metadata[InteractiveKey] != "true" || last.Metadata[core.MetaWake] == "" {
		t.Errorf("%d tasks, the last with %v", len(tasks), last.Metadata)
	}
	// The terminal that had it can change nothing any more.
	if code := w.goalCall("PATCH", sid, "tui_a", false); code != http.StatusConflict {
		t.Errorf("the old driver wrote: %d", code)
	}
}

// Handed over in the middle of a turn, that turn itself goes on.
func TestGoalHandedOverDuringATurn(t *testing.T) {
	g := &goalScript{verdicts: []string{goalMissing, goalMet}}
	w := newWakeHarness(t, g.fn)
	sid := w.session(interactive)
	w.background(sid, true)
	g.hold = make(chan struct{})
	id := w.mustSubmit(sid, "work", interactive)
	eventually(t, "the turn asks the model", func() bool { n, _ := g.counts(); return n == 2 })
	w.goalCall("PUT", sid, "tui_a", false)
	w.goalCall("PATCH", sid, "tui_a", true)
	w.clock.Advance(goalSettle)
	close(g.hold)
	waitTask(t, w.srv, id)
	w.due(sid)
	if turns, checks := g.counts(); turns != 3 || checks != 2 || len(w.tasks(sid)) != 2 || w.goal(sid) != nil {
		t.Errorf("%d turns, %d checks, %d tasks, goal %+v", turns, checks, len(w.tasks(sid)), w.goal(sid))
	}
}

// The prompt that follows a new goal is its first turn: nothing is checked
// before it ends.
func TestGoalWaitsForItsPrompt(t *testing.T) {
	g := &goalScript{verdicts: []string{goalMet}}
	w := newWakeHarness(t, g.fn)
	sid := w.session(interactive)
	w.background(sid, true)
	w.goalCall("PUT", sid, "", true)
	w.clock.Advance(goalSettle / 2)
	if _, checks := g.counts(); checks != 0 {
		t.Fatal("checked before the prompt came")
	}
	waitTask(t, w.srv, w.mustSubmit(sid, "the goal's prompt", interactive))
	w.due(sid)
	if turns, checks := g.counts(); turns != 2 || checks != 1 || w.goal(sid) != nil {
		t.Errorf("%d turns, %d checks, goal %+v", turns, checks, w.goal(sid))
	}
}

// What pauses a goal, and what takes it up again.
func TestKeptGoalPauses(t *testing.T) {
	g := &goalScript{verdicts: []string{goalMissing}}
	w := newWakeHarness(t, g.fn)
	sid := w.session(interactive)
	status := func(want string) {
		t.Helper()
		eventually(t, "the goal is "+want, func() bool { s := w.goal(sid); return s != nil && s.Status == want })
	}

	// Neither in the background nor on a screen.
	w.goalCall("PUT", sid, "tui_a", true)
	w.due(sid)
	status(core.GoalPaused)
	if turns, checks := g.counts(); turns != 1 || checks != 0 {
		t.Fatalf("%d turns, %d checks unseen", turns, checks)
	}

	// A person's message takes it up, and stopping the turn pauses it.
	w.background(sid, true)
	g.mu.Lock()
	g.hold = make(chan struct{})
	g.mu.Unlock()
	id := w.mustSubmit(sid, "go on", interactive)
	status(core.GoalActive)
	eventually(t, "the turn asks the model", func() bool { n, _ := g.counts(); return n == 2 })
	w.srv.executor.Cancel(id)
	waitTask(t, w.srv, id)
	status(core.GoalPaused)

	// The provider is away: three more tries, each later, then it pauses.
	g.mu.Lock()
	g.hold, g.fail = nil, fmt.Errorf("%w: 529", model.ErrUnavailable)
	g.mu.Unlock()
	w.mustSubmit(sid, "again", interactive)
	for i, d := range goalWaits {
		w.quiet(sid)
		eventually(t, "a try is set", func() bool { return w.srv.goals.waits(sid) })
		before, _ := g.counts()
		w.clock.Advance(d - time.Second)
		if n, _ := g.counts(); n != before {
			t.Fatalf("try %d came early", i)
		}
		w.clock.Advance(time.Second)
		eventually(t, "the try", func() bool { n, _ := g.counts(); return n > before })
	}
	status(core.GoalPaused)
}

// A daemon that starts again goes on with the goal of the one before, once.
func TestGoalSurvivesTheDaemon(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	g := &goalScript{verdicts: []string{goalMissing}}
	w := newHarnessWith(t, g.fn, Options{StatePath: path})
	sid := w.session(interactive)
	w.background(sid, true)
	g.mu.Lock()
	g.hold = make(chan struct{})
	g.mu.Unlock()
	w.goalCall("PUT", sid, "", true)
	w.clock.Advance(goalSettle)
	eventually(t, "the next turn asks the model", func() bool { n, _ := g.counts(); return n == 2 })
	if err := w.srv.Close(); err != nil {
		t.Fatal(err)
	}

	after := &goalScript{verdicts: []string{goalMissing, goalMet}}
	n := newHarnessWith(t, after.fn, Options{StatePath: path})
	if s := n.goal(sid); s == nil || s.Status == core.GoalPaused || s.Driver != core.GoalKept {
		t.Fatalf("the goal is %+v", s)
	}
	n.srv.goals.start()
	n.due(sid)
	if turns, checks := after.counts(); turns != 1 || checks != 2 || n.goal(sid) != nil {
		t.Errorf("%d turns, %d checks, goal %+v", turns, checks, n.goal(sid))
	}
}

// Cleared, or taken over by a terminal, while a turn works: it ends unchecked.
func TestKeptGoalThatGoes(t *testing.T) {
	for name, act := range map[string]func(w *wakeHarness, sid string){
		"cleared":  func(w *wakeHarness, sid string) { w.goalCall("DELETE", sid, "", false) },
		"replaced": func(w *wakeHarness, sid string) { w.goalCall("PUT", sid, "tui_b", false) },
	} {
		t.Run(name, func(t *testing.T) {
			g := &goalScript{verdicts: []string{goalMissing}}
			w := newWakeHarness(t, g.fn)
			sid := w.session(interactive)
			w.background(sid, true)
			g.hold = make(chan struct{})
			w.goalCall("PUT", sid, "", true)
			w.clock.Advance(goalSettle)
			eventually(t, "the next turn asks the model", func() bool { n, _ := g.counts(); return n == 2 })
			act(w, sid)
			close(g.hold)
			w.due(sid)
			if turns, checks := g.counts(); turns != 2 || checks != 1 {
				t.Errorf("%d turns, %d checks", turns, checks)
			}
		})
	}
}

// A turn that goes on with the goal, in a new turn and within one, may do what
// the person's own could: the flags kept from it hold, and the mode is the one
// the session has now, not the one that turn began in.
func TestGoalTurnsKeepModeAndFlags(t *testing.T) {
	commands := []string{"touch by-flag", "touch by-settings", "touch free"}
	byFlag, bySettings := `own rules (--disallowedTools)`, `in --settings`
	for name, c := range map[string]struct {
		mode core.PermissionMode // chosen after the person's turn
		free string              // what the ordinary command hears
	}{
		"bypass": {core.PermBypass, `"exit_code"`},
		"plan":   {core.PermPlan, "Plan mode is on"},
	} {
		t.Run(name, func(t *testing.T) {
			g := &goalScript{verdicts: []string{goalMissing, goalMissing, goalMet}}
			var mu sync.Mutex
			var heard [][]string // by turn, what each command said
			w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
				last := req.Messages[len(req.Messages)-1]
				mu.Lock()
				defer mu.Unlock()
				switch {
				case len(req.Tools) == 0 || len(heard) == 0 && !strings.Contains(last.Content, "Goal check"):
					return g.fn(ctx, req) // a check, or the person's turn
				case last.Role == model.RoleTool:
					heard[len(heard)-1] = append(heard[len(heard)-1], last.Content)
				default:
					heard = append(heard, nil)
				}
				n := len(heard[len(heard)-1])
				if n == len(commands) {
					return say("tried")
				}
				return toolCall(fmt.Sprintf("c%d_%d", len(heard), n), "bash", map[string]any{"command": commands[n]}), nil
			})
			body, _ := json.Marshal(map[string]any{"input": "hello", "execution": map[string]any{"permission_mode": core.PermBypass}, "metadata": map[string]string{
				InteractiveKey: "true", "disallowed_tools": "Bash(touch by-flag)", "settings": `{"permissions":{"deny":["Bash(touch by-settings)"]}}`}})
			rec := httptest.NewRecorder()
			w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/agents/"+w.agent.ID+"/tasks", strings.NewReader(string(body))))
			var sent struct {
				TaskID string `json:"task_id"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &sent); err != nil || sent.TaskID == "" {
				t.Fatal(rec.Code, rec.Body)
			}
			sid := waitTask(t, w.srv, sent.TaskID).SessionID
			w.quiet(sid)
			w.background(sid, true)
			rec = httptest.NewRecorder()
			w.h.ServeHTTP(rec, httptest.NewRequest("PATCH", "/v1/sessions/"+sid, strings.NewReader(`{"permission_mode":"`+string(c.mode)+`"}`)))
			if rec.Code != http.StatusOK {
				t.Fatal(rec.Code, rec.Body)
			}
			w.goalCall("PUT", sid, "", true)
			w.due(sid)
			if len(heard) != 2 || w.goal(sid) != nil {
				t.Fatalf("%d turns for the goal, now %+v", len(heard), w.goal(sid))
			}
			for turn, said := range heard {
				for i, want := range []string{byFlag, bySettings, c.free} {
					if i >= len(said) || !strings.Contains(said[i], want) {
						t.Errorf("turn %d, %s: no %q in %.200q", turn+1, commands[i], want, said)
					}
				}
			}
			if s, err := w.srv.Store.GetSession(context.Background(), sid); err != nil || s.PermissionMode != c.mode {
				t.Errorf("the session's mode is %v (%v), want %s", s.PermissionMode, err, c.mode)
			}
		})
	}
}

// Only a person takes up a paused goal: a program of the agent, a message and
// another conversation leave it as it is, and nothing is checked.
func TestOnlyThePersonTakesUpAGoal(t *testing.T) {
	g := &goalScript{verdicts: []string{goalMissing}}
	w := newWakeHarness(t, g.fn)
	from := ""
	w.srv.API.SetPersonCheck(func(*http.Request) string { return from })
	sid, other := w.session(interactive), w.session(interactive)
	w.background(sid, true)
	if code := w.goalCall("PUT", sid, "tui_a", true); code != http.StatusOK {
		t.Fatal(code)
	}
	w.srv.goals.pause(context.Background(), sid)

	message := func(sender string) {
		tasks := w.tasks(sid)
		r := &recipient{Recipient: runtime.Recipient{SessionID: sid}, agentID: w.agent.ID, last: tasks[len(tasks)-1]}
		if _, err := w.srv.executor.startTurnWith(context.Background(), r, "hi", sender, turnStart{extra: map[string]string{InteractiveKey: "true"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		what string
		do   func()
	}{
		{"a program with -p --resume", func() {
			from = api.FromCommand
			w.mustSubmit(sid, "hi", map[string]string{"await_background_agents": "true"})
		}},
		{"a program through the API", func() { from = api.FromCommand; w.mustSubmit(sid, "hi", interactive) }},
		{"a program that cannot be seen", func() { from = api.FromHidden; w.mustSubmit(sid, "hi", interactive) }},
		{"onlybash msg", func() { message("a script") }},
		{"another conversation", func() { message(other) }},
	} {
		turns, checks := g.counts()
		c.do()
		from = ""
		eventually(t, c.what+" has its turn", func() bool { n, _ := g.counts(); return n > turns })
		w.quiet(sid)
		w.due(sid)
		if n, m := g.counts(); n != turns+1 || m != checks || w.goal(sid) == nil || w.goal(sid).Status != core.GoalPaused {
			t.Errorf("%s: %d turns, %d checks, goal %+v", c.what, n-turns, m-checks, w.goal(sid))
		}
	}
	from = api.FromCommand
	if code := w.goalCall("PATCH", sid, "tui_a", true); code != http.StatusForbidden || w.goal(sid).Status != core.GoalPaused {
		t.Errorf("a program set it going: %d %+v", code, w.goal(sid))
	}
	from = ""
	w.mustSubmit(sid, "go on", interactive)
	eventually(t, "the person's prompt takes it up", func() bool { _, n := g.counts(); return n > 0 })
}

// The terminals that show an idle session hear how its goal ended: there is no
// turn whose events would tell them.
func TestTheEndOfAnIdleGoalIsTold(t *testing.T) {
	g := &goalScript{verdicts: []string{`{"met":true,"reason":"it is there"}`}}
	w := newWakeHarness(t, g.fn)
	sid := w.session(interactive)
	w.background(sid, true)
	told := make(chan api.Notification, 8)
	next := w.srv.executor.onChange
	w.srv.executor.onChange = func(n api.Notification) {
		if n.Type == "goal.checked" {
			told <- n
		}
		if next != nil {
			next(n)
		}
	}
	if code := w.goalCall("PUT", sid, "tui_a", true); code != http.StatusOK {
		t.Fatal(code)
	}
	w.due(sid)
	select {
	case n := <-told:
		if n.SessionID != sid || n.Goal == nil || !n.Goal.Met || n.Goal.Reason != "it is there" || n.Goal.Turns != 1 || w.goal(sid) != nil {
			t.Errorf("%+v %+v, goal %+v", n, n.Goal, w.goal(sid))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("nobody was told")
	}
}
