package tui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// goalDaemon is a fake daemon that stores session goals and answers goal
// checks with met.
type goalDaemon struct {
	mu    sync.Mutex
	goals map[string]*core.SessionGoal
	met   bool
	sent  []string // inputs submitted to sessions
}

func newGoalDaemon(t *testing.T) (*goalDaemon, *client.Client) {
	d := &goalDaemon{goals: map[string]*core.SessionGoal{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		p := strings.TrimPrefix(r.URL.Path, "/v1/")
		switch {
		case strings.HasSuffix(p, "/goal/check"):
			_ = json.NewEncoder(w).Encode(client.GoalCheck{Met: d.met, Reason: "two.txt is missing.", Tokens: 10})
		case strings.HasSuffix(p, "/goal") && r.Method == "PUT":
			g := d.goalIn(r)
			d.goals[strings.TrimSuffix(strings.TrimPrefix(p, "sessions/"), "/goal")] = g
			_ = json.NewEncoder(w).Encode(g)
		case strings.HasSuffix(p, "/goal") && r.Method == "PATCH":
			g := d.goalIn(r)
			id := strings.TrimSuffix(strings.TrimPrefix(p, "sessions/"), "/goal")
			cur := d.goals[id]
			if cur == nil || cur.Condition != g.Condition || cur.Driver != strings.TrimPrefix(g.Driver, core.GoalKept+"<") {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":{"code":"conflict","message":"cleared"}}`))
				return
			}
			cur.Status, cur.Turns, cur.Tokens = g.Status, g.Turns, g.Tokens
			if strings.HasPrefix(g.Driver, core.GoalKept) {
				cur.Driver = core.GoalKept
			}
			_ = json.NewEncoder(w).Encode(cur)
		case strings.HasSuffix(p, "/goal") && r.Method == "DELETE":
			delete(d.goals, strings.TrimSuffix(strings.TrimPrefix(p, "sessions/"), "/goal"))
			w.WriteHeader(http.StatusNoContent)
		case strings.HasPrefix(p, "sessions/") && r.Method == "GET":
			id := strings.TrimPrefix(p, "sessions/")
			_ = json.NewEncoder(w).Encode(core.Session{ID: id, Goal: d.goals[id]})
		case strings.HasPrefix(p, "agents/") && strings.HasSuffix(p, "/tasks"):
			var in client.TaskSubmit
			_ = json.NewDecoder(r.Body).Decode(&in)
			d.sent = append(d.sent, in.Input)
			_, _ = w.Write([]byte(`{"task_id":"tsk_next","state":"queued"}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	return d, client.New(srv.URL)
}

// goalIn is the goal of a request; one handed over by X has the driver
// "server<X", or "server" when it is set so.
func (d *goalDaemon) goalIn(r *http.Request) *core.SessionGoal {
	var in struct {
		core.SessionGoal
		HandOver bool `json:"hand_over"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.HandOver && r.Method == "PUT" {
		in.Driver = core.GoalKept
	} else if in.HandOver {
		in.Driver = core.GoalKept + "<" + in.Driver
	}
	return &in.SessionGoal
}

func (d *goalDaemon) goal(sid string) *core.SessionGoal {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.goals[sid]
}

// run executes cmd (and any batch it returns) and feeds the messages back,
// discarding the follow-up commands. Only commands that finish at once may
// be passed: no ticks.
func run(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	m, _ = runFollow(t, m, cmd)
	return m
}

// runFollow is run, also returning the follow-up commands.
func runFollow(t *testing.T, m model, cmd tea.Cmd) (model, []tea.Cmd) {
	t.Helper()
	if cmd == nil {
		return m, nil
	}
	var follow []tea.Cmd
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			var f []tea.Cmd
			m, f = runFollow(t, m, c)
			follow = append(follow, f...)
		}
	default:
		next, f := m.update(msg)
		m = *next
		if f != nil {
			follow = append(follow, f)
		}
	}
	return m, follow
}

func goalModel(c *client.Client, hub bool) model {
	o := plainOpts()
	o.Client, o.AgentHub, o.AgentID = c, hub, "agt_main"
	m := newModel(o)
	m.width, m.height = 100, 40
	return m
}

// The bug: /goal in a terminal showing a session whose goal another
// terminal set said "No goal set", and /goal clear could not stop it.
func TestGoalIsSharedAcrossTerminals(t *testing.T) {
	t.Parallel()
	d, c := newGoalDaemon(t)

	// Terminal A sets the goal on its conversation (ses_a).
	a := goalModel(c, false)
	a.sessionID = "ses_a"
	a.goal = &goalState{cond: "two.txt exists", set: time.Now()}
	a.running = true
	a = run(t, a, a.syncGoals())
	if g := d.goal("ses_a"); g == nil || g.Condition != "two.txt exists" || g.Driver != a.clientID || g.Status != core.GoalActive {
		t.Fatalf("stored goal = %+v", g)
	}
	if !a.goal.acked {
		t.Fatal("stored goal not acknowledged")
	}

	// Terminal B: `onlybash agents`, opens ses_a.
	b := goalModel(c, true)
	b = update(t, b, agentHubLoadedMsg{sessions: []hubSession{{SessionID: "ses_a", TaskID: "tsk_a", AgentID: "agt_main", Name: "cli", State: core.TaskRunning}}}, tea.KeyMsg{Type: tea.KeyEnter})
	b = run(t, b, b.fetchGoal("ses_a"))
	if !strings.Contains(b.goalIndicator(), "◎ /goal active") {
		t.Fatalf("indicator = %q", b.goalIndicator())
	}
	b = update(t, b, keyMsg("/"), keyMsg("g"), keyMsg("o"), keyMsg("a"), keyMsg("l"), tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyEnter})
	if b.info == nil || !strings.Contains(b.View(), "two.txt exists") || !strings.Contains(b.View(), "another terminal") {
		t.Fatalf("/goal sheet does not show the session's goal:\n%s", b.View())
	}
	b = update(t, b, keyMsg("esc"))

	// B clears it; A's loop stops at its next check and leaves the store alone.
	_, cmd := b.goalCommandCmd("clear")
	b = run(t, b, cmd)
	if d.goal("ses_a") != nil {
		t.Fatal("/goal clear in B did not clear the session's goal")
	}
	a.running = false
	a = run(t, a, a.afterTurnGoal(nil))
	if a.goal != nil || !strings.Contains(strings.Join(a.history, ""), "Goal cleared from another terminal") {
		t.Fatalf("A kept driving a cleared goal: %+v", a.goal)
	}
	if cmd := a.syncGoals(); cmd != nil {
		t.Fatal("A would delete a goal it no longer owns")
	}
}

// goalCommandCmd runs /goal args on a copy and returns it with its command.
func (m model) goalCommandCmd(args string) (model, tea.Cmd) {
	cmd := m.goalCommand(args)
	return m, cmd
}

// /goal clear typed during a turn acts at once instead of waiting in the
// queue behind the turn (and the next goal turn).
func TestGoalClearDuringTurnActsAtOnce(t *testing.T) {
	t.Parallel()
	m := goalModel(nil, false)
	m.goal = &goalState{cond: "x", set: time.Now()}
	m.running = true
	m.input.SetValue("/goal clear")
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.goal != nil || len(m.queued) != 0 {
		t.Fatalf("goal=%v queued=%v", m.goal, m.queued)
	}
}

// A terminal that opened a session from the agents hub drives a goal set
// there: it checks when the session's turn ends and sends the next turn.
func TestHubSessionDrivesItsGoal(t *testing.T) {
	t.Parallel()
	d, c := newGoalDaemon(t)
	m := goalModel(c, true)
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{{SessionID: "ses_h", TaskID: "tsk_1", AgentID: "agt_h", Name: "cli", State: core.TaskCompleted}}}, tea.KeyMsg{Type: tea.KeyEnter})
	m, cmd := m.goalCommandCmd("two.txt exists")
	if m.viewDrive == nil || m.goal != nil {
		t.Fatal("the goal should belong to the viewed session, not main")
	}
	m = run(t, m, cmd)
	m = run(t, m, m.syncGoals())
	if g := d.goal("ses_h"); g == nil || g.Driver != m.clientID {
		t.Fatalf("stored = %+v", g)
	}
	if len(d.sent) != 1 || d.sent[0] != goalPrompt("two.txt exists") {
		t.Fatalf("sent %q", d.sent)
	}
	now := time.Now()
	turn := func(id string) []replayTask {
		return []replayTask{{ID: "tsk_1", State: core.TaskCompleted, Started: now.Add(-time.Hour), Finished: now.Add(-time.Hour)},
			{ID: id, State: core.TaskCompleted, Started: now.Add(time.Second), Finished: now.Add(2 * time.Second),
				Events: []*core.Event{{Data: map[string]any{"used_tokens": float64(1000)}}}}}
	}
	// An earlier, already finished turn is not checked.
	if cmd := m.advanceViewGoal(turn("tsk_1")[:1]); cmd != nil {
		t.Fatal("checked a turn from before the goal")
	}
	checked := m.advanceViewGoal(turn("tsk_2")) // check → not met
	msg := checked().(goalCheckedMsg)
	m = run(t, m, m.applyGoalCheck(msg)) // sends the next turn
	if len(d.sent) != 2 || !strings.HasPrefix(d.sent[1], "Goal check: «two.txt exists» is not met yet") {
		t.Fatalf("no continuation sent: %q", d.sent)
	}
	d.mu.Lock()
	d.met = true
	d.mu.Unlock()
	m = run(t, m, m.advanceViewGoal(turn("tsk_3")))
	if m.viewDrive != nil || !strings.Contains(strings.Join(m.viewNotes, ""), "Goal achieved") ||
		!strings.Contains(strings.Join(m.viewNotes, ""), "2 turns · 2.0k tokens") {
		t.Fatalf("goal not achieved: %+v notes=%q", m.viewDrive, m.viewNotes)
	}
	m = run(t, m, m.syncGoals())
	if d.goal("ses_h") != nil {
		t.Fatal("achieved goal still stored")
	}
}

// Attaching to a session must not remove a goal another terminal stored.
func TestAttachLeavesAnotherTerminalsGoal(t *testing.T) {
	t.Parallel()
	d, c := newGoalDaemon(t)
	d.goals["ses_x"] = &core.SessionGoal{Condition: "c", Status: core.GoalActive, Driver: "tui_other", SetAt: time.Now()}
	m := goalModel(c, false)
	m.sessionID = "ses_x"
	m = run(t, m, m.fetchGoal("ses_x"))
	if cmd := m.syncGoals(); cmd != nil {
		t.Fatal("sync would touch a goal this terminal did not set")
	}
	if m.mainRemote == nil || !strings.Contains(m.goalIndicator(), "active") {
		t.Fatalf("attached terminal does not show the goal: %q", m.goalIndicator())
	}
	if d.goal("ses_x") == nil {
		t.Fatal("goal removed")
	}
}

// Seen live: after another terminal cleared the goal, the driver's status
// update at its turn end stored the goal again, and the loop went on. A
// progress update must not recreate a cleared goal; it stops the driver.
func TestProgressUpdateDoesNotRecreateClearedGoal(t *testing.T) {
	t.Parallel()
	d, c := newGoalDaemon(t)
	a := goalModel(c, false)
	a.sessionID = "ses_a"
	a.goal = &goalState{cond: "c", set: time.Now()}
	a = run(t, a, a.syncGoals())
	if !a.goal.acked || d.goal("ses_a") == nil {
		t.Fatal("not stored")
	}
	d.mu.Lock()
	delete(d.goals, "ses_a") // cleared in another terminal
	d.mu.Unlock()
	a.goal.checking = true // the turn ended: status changes
	a = run(t, a, a.syncGoals())
	if d.goal("ses_a") != nil {
		t.Fatal("progress update recreated the cleared goal")
	}
	if a.goal != nil || !strings.Contains(strings.Join(a.history, ""), "Goal cleared from another terminal") {
		t.Fatalf("driver did not stop: %+v", a.goal)
	}
	if a.syncGoals() != nil {
		t.Fatal("stopped driver would still write")
	}
}

// Progress waits for the first store, so it cannot overtake it.
func TestGoalProgressWaitsForStore(t *testing.T) {
	t.Parallel()
	_, c := newGoalDaemon(t)
	m := goalModel(c, false)
	m.sessionID = "ses_a"
	m.goal = &goalState{cond: "c", set: time.Now()}
	put := m.syncGoals()
	if put == nil {
		t.Fatal("no first store")
	}
	m.goal.checking = true
	if m.syncGoals() != nil {
		t.Fatal("progress sent before the store was acknowledged")
	}
	m = run(t, m, put)
	if m.syncGoals() == nil {
		t.Fatal("progress not sent after the store")
	}
}

// A new goal on a viewed session must not carry the previous goal's
// "Goal achieved" / "not met" lines: they are about the old condition, and
// they stayed pinned under the transcript while the new goal ran (seen
// live: "✔ Goal achieved" above a fresh "◎ /goal active").
func TestNewGoalClearsPreviousNotes(t *testing.T) {
	t.Parallel()
	d, c := newGoalDaemon(t)
	m := goalModel(c, true)
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{{SessionID: "ses_h", TaskID: "tsk_1", AgentID: "agt_h", Name: "cli", State: core.TaskCompleted}}}, tea.KeyMsg{Type: tea.KeyEnter})
	if m.viewKey == "" {
		t.Fatal("no session viewed")
	}
	m.viewNotes = []string{"✔ Goal achieved (2h 5m · 1 turn · 214.0k tokens)\n\n"}
	m.viewDrive = nil
	// The first goal's turn is done; setting a new one starts its own notes.
	m, _ = m.goalCommandCmd("second condition")
	notes := strings.Join(m.viewNotes, "")
	if strings.Contains(notes, "Goal achieved") {
		t.Fatalf("the previous goal's note carried over:\n%s", notes)
	}
	if !strings.Contains(notes, "/goal second condition") || !strings.Contains(notes, "Goal set: second condition") {
		t.Fatalf("the new goal's notes are missing:\n%s", notes)
	}
	_ = d
}

// Esc and ctrl+c stop a turn on the server, not only in this terminal; the
// queue than runs as the next turn instead of cancelling the turn to "send
// now" as ctrl+c used to.
func TestCtrlCWithQueueStopsTurnAndKeepsQueue(t *testing.T) {
	t.Parallel()
	var cancelled []string
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/tasks/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/cancel") {
			cancelled = append(cancelled, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/tasks/"), "/cancel"))
			_, _ = io.WriteString(w, `{}`)
			return
		}
		http.NotFound(w, r)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.running, m.taskID, m.sessionID = true, "tsk_live", "ses_live"
	m.queued = []string{"next question"}
	next, cmd := m.update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = *next
	if m.running || m.steerPending {
		t.Fatal("ctrl+c with a queue should stop the turn, not switch to send-now")
	}
	if cmd == nil {
		t.Fatal("ctrl+c did not stop the turn")
	}
	cmd()
	if len(cancelled) != 1 || cancelled[0] != "tsk_live" {
		t.Fatalf("cancel requests: %v", cancelled)
	}
	if len(m.queued) != 1 {
		t.Fatalf("queue lost: %q", m.queued)
	}
}
