package tui

import (
	"context"
	"encoding/json"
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
	llm "github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/server"
)

// clearTurn submits text as the terminal would, waits for the end of the task
// and takes over its session.
func clearTurn(t *testing.T, c *client.Client, m model, text string) model {
	t.Helper()
	msg := m.submit(text)()
	started, ok := msg.(turnStartedMsg)
	if !ok {
		t.Fatalf("submit %q: %+v", text, msg)
	}
	m.taskID, m.rootTasks = started.taskID, append(m.rootTasks, started.taskID)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		task, err := c.GetTask(ctx, started.taskID)
		if err != nil {
			t.Fatal(err)
		}
		if task.State.Terminal() {
			next, cmd := m.update(sessionLearnedMsg{taskID: task.ID, sessionID: task.SessionID})
			m = flowStep(t, next.(model), cmd)
			m.taskID, m.running = "", false
			return m
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// At the wire, against a real server: what the model gets after /clear holds
// nothing said before, /clear makes no session of its own, the model chosen
// for the conversation stays, and /resume gets everything back.
func TestClearStartsAnEmptyContext(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	script := llm.NewScript()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Provider, cfg.Model = "fake", "fake-1"
	srv, err := server.New(context.Background(), cfg, server.Options{Version: "clear-test", Provider: script})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { _ = srv.Close(); ts.CloseClientConnections(); ts.Close() })
	c := client.New(ts.URL)
	wire := func() string {
		reqs := script.Requests()
		if len(reqs) == 0 {
			t.Fatal("the model got no request")
		}
		raw, _ := json.Marshal(reqs[len(reqs)-1])
		return string(raw)
	}
	m := gateTUI(t, c, gateAgent(t, c, "main", "fake-1", "fake"), ".")

	m = clearTurn(t, c, m, "the word is PERIWINKLE")
	old := m.sessionID
	if old == "" || !strings.Contains(wire(), "PERIWINKLE") {
		t.Fatalf("first turn: session %q", old)
	}
	if err := c.SetSessionModel(context.Background(), old, "fake-2", "fake"); err != nil {
		t.Fatal(err)
	}
	m = flowStep(t, m, m.execCommand("/clear"))
	m = flowStep(t, m, m.execCommand("/clear"))
	list, err := c.ListSessions(context.Background(), nil)
	if err != nil || len(list) != 1 {
		t.Fatalf("/clear alone made a session: %d, %v", len(list), err)
	}
	m = clearTurn(t, c, m, "which word was it?")
	if got := wire(); strings.Contains(got, "PERIWINKLE") || !strings.Contains(got, "which word was it?") {
		t.Fatalf("the model still got the old conversation:\n%s", got)
	}
	if m.sessionID == old || m.sessionID == "" {
		t.Fatalf("session %q after /clear, before %q", m.sessionID, old)
	}
	if s, err := c.GetSession(context.Background(), m.sessionID); err != nil || s.Model != "fake-2" {
		t.Fatalf("the model of the conversation was lost: %+v %v", s, err)
	}

	m = flowStep(t, m, m.resumeCommand(old))
	if m.sessionID != old {
		t.Fatalf("resume went to %q", m.sessionID)
	}
	clearTurn(t, c, m, "and now?")
	if !strings.Contains(wire(), "PERIWINKLE") {
		t.Fatal("the resumed conversation lost what was said")
	}
}

func clearModel(t *testing.T) (model, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(raw))
		mu.Unlock()
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client, o.AgentID = client.New(srv.URL), "agt_main"
	m := newModel(o)
	m.width, m.height = 100, 40
	m.sessionID, m.rootTasks = "ses_old", []string{"tsk_old"}
	return m, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(calls) }
}

// What belongs to the old conversation is left there and named in the reply;
// late news of it does not reach the new one.
func TestClearLeavesTheRestBehind(t *testing.T) {
	t.Parallel()
	m, calls := clearModel(t)
	m.shells = []client.Shell{{ID: "sh_1", Command: "make", State: "running", Background: true}}
	m.subagents = []subagentEntry{{TaskID: "tsk_a", State: core.TaskRunning}}
	m.goal = &goalState{cond: "tests pass"}
	m.goalSynced, m.goalSyncedSID = "x", "ses_old"
	m.sessCost, m.sessTokens, m.sessTurns, m.ctxUsed, m.agentWake = 1.5, 900, 3, 700, true
	m.history = append(m.history, "old talk")
	conv := m.conv

	cmd := m.execCommand("/clear")
	sync := m.syncGoals()
	m = flowStep(t, m, tea.Batch(cmd, sync))

	h := stripANSI(strings.Join(m.history, ""))
	for _, want := range []string{"/resume ses_old", "1 background command", "1 agent", "Goal removed: tests pass"} {
		if !strings.Contains(strings.Join(strings.Fields(h), " "), want) {
			t.Errorf("the reply lacks %q:\n%s", want, h)
		}
	}
	if strings.Contains(h, "old talk") || m.sessionID != "" || m.goal != nil || m.agentWake || len(m.subagents) > 0 || len(m.shells) > 0 {
		t.Errorf("something of the old conversation stayed: %q goal %v\n%s", m.sessionID, m.goal, h)
	}
	if m.sessCost != 0 || m.sessTokens != 0 || m.sessTurns != 0 || m.ctxUsed != 0 {
		t.Error("the totals did not start at zero")
	}
	if !slices.ContainsFunc(calls(), func(s string) bool { return strings.HasPrefix(s, "DELETE /v1/sessions/ses_old/goal") }) {
		t.Errorf("the stored goal stays: %v", calls())
	}

	m = update(t, m,
		shellsMsg{session: "ses_old", shells: []client.Shell{{ID: "sh_1", State: "running", Background: true}}},
		subagentsLoadedMsg{conv: conv, entries: []subagentEntry{{TaskID: "tsk_a", State: core.TaskRunning}}})
	if len(m.shells) > 0 || len(m.subagents) > 0 {
		t.Error("late news of the old conversation reached the new one")
	}
}

func TestClearName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, args, title string
		auto              bool
		renames, pending  string
	}{
		{name: "names the old one", args: "release prep", title: "mine", renames: "release prep"},
		{name: "keeps a given name", title: "mine", pending: "mine"},
		{name: "drops one made from the prompt", title: "fix the bug", auto: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, calls := clearModel(t)
			m.opts.SessionTitle, m.titleAuto = tc.title, tc.auto
			m = flowStep(t, m, m.execCommandArgs("/clear", tc.args))
			if m.pendingTitle != tc.pending || m.opts.SessionTitle != tc.pending {
				t.Errorf("new conversation named %q, %q", m.pendingTitle, m.opts.SessionTitle)
			}
			renamed := slices.ContainsFunc(calls(), func(s string) bool {
				return strings.HasPrefix(s, "PATCH /v1/sessions/ses_old ") && strings.Contains(s, tc.renames)
			})
			if renamed != (tc.renames != "") {
				t.Errorf("calls %v", calls())
			}
		})
	}
}

// During a turn /clear waits, and so does what is queued behind it.
func TestClearWaitsForTheTurn(t *testing.T) {
	t.Parallel()
	m, _ := clearModel(t)
	m.running, m.taskID = true, "tsk_live"
	m.queued = []string{"for this turn", "/clear", "for the new one"}
	take := m.takeSteerable()
	if len(take) != 1 || take[0].text != "for this turn" || !slices.Equal(m.queued, []string{"/clear", "for the new one"}) {
		t.Fatalf("the turn takes %v, queue %v", take, m.queued)
	}
	if m.postToTurn("for the new one") != nil {
		t.Fatal("a message behind /clear was given to the running turn")
	}
	if m.execCommand("/clear"); m.sessionID != "ses_old" {
		t.Fatal("/clear left a running turn")
	}
}

func TestClearWithNothingSaid(t *testing.T) {
	t.Parallel()
	m, calls := clearModel(t)
	m.sessionID, m.rootTasks = "", nil
	m = flowStep(t, m, m.execCommand("/clear"))
	if h := stripANSI(strings.Join(m.history, "")); !strings.Contains(h, "Nothing was said yet") || len(calls()) != 0 {
		t.Fatalf("calls %v\n%s", calls(), h)
	}
}

func TestClearAliasesAndRedraw(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"/clear x", "/new x", "/reset x"} {
		if name, args, ok := parseSlashLine(in); !ok || name != "/clear" || args != "x" {
			t.Errorf("%q: %q %q %v", in, name, args, ok)
		}
	}
	if got := filterCommands(slashCommands, "/res"); !slices.ContainsFunc(got, func(c slashCommand) bool { return c.Name == "/clear" }) {
		t.Errorf("the menu does not find /reset: %v", got)
	}
	m, _ := clearModel(t)
	m.history = append(m.history, "still here")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if m = next.(model); cmd == nil || m.sessionID != "ses_old" || !slices.Contains(m.history, "still here") {
		t.Fatal("ctrl+l must only draw the screen again")
	}
}
