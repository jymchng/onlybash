package tui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// tasksModel is /tasks opened in a conversation with a loop, a reminder, a
// goal and copies; sent is what it asked the server to change.
func tasksModel(t *testing.T) (m model, sent func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	next := time.Now().Add(time.Minute)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var out any = map[string]any{}
		switch p := r.URL.Path; {
		case r.Method != "GET":
			mu.Lock()
			got = append(got, r.Method+" "+p)
			mu.Unlock()
		case p == "/v1/schedules":
			out = map[string]any{"schedules": []core.Schedule{
				{ID: "sch_loop", Reminder: core.ReminderWake, SessionID: "ses_1", Prompt: "/loop watch CI", At: &next, NextAt: &next, Status: core.ScheduleActive},
				{ID: "sch_day", Reminder: core.ReminderSet, SessionID: "ses_1", Prompt: "push\nthe branch", Daily: "09:00", NextAt: &next, Status: core.ScheduleActive},
				{ID: "sch_other", Reminder: core.ReminderSet, SessionID: "ses_9", Prompt: "not here", Daily: "09:00", NextAt: &next, Status: core.ScheduleActive},
			}}
		case p == "/v1/sessions":
			out = map[string]any{"sessions": []core.Session{
				{ID: "ses_9", Title: "a stranger", Background: true},
				{ID: "ses_c1", Title: "write the docs", CopyOf: "ses_1", Background: true},
				{ID: "ses_c2", Title: "done already", CopyOf: "ses_1", Background: true},
			}}
		case p == "/v1/tasks":
			id, state := r.URL.Query().Get("session_id"), core.TaskRunning
			if id == "ses_c2" {
				state = core.TaskCompleted
			}
			out = map[string]any{"tasks": []core.Task{{ID: "tsk_" + id, SessionID: id, State: state}}}
		case strings.HasPrefix(p, "/v1/sessions/ses_c1"):
			out = core.Session{ID: "ses_c1", CopyOf: "ses_1", Background: true}
		case strings.HasSuffix(p, "/shells"):
			out = map[string]any{"shells": []client.Shell{}}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	m = newModel(plainOpts())
	m.width, m.height = 100, 40
	m.opts.Client, m.sessionID = client.New(srv.URL), "ses_1"
	m.goal = &goalState{cond: "the tests pass", set: time.Now()}
	for _, msg := range drain(t, m.tasksCommand()) {
		m = update(t, m, msg)
	}
	return m, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(got) }
}

func pressBg(t *testing.T, m model, keys ...string) (model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		cmd = m.handleBackgroundKey(bgKey(k))
	}
	return m, cmd
}

func bgKey(k string) tea.KeyMsg {
	switch k {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

// Card #427: reminders, the loop, the goal and the copies have rows; those of
// other conversations do not, and a copy that is through is with what ended.
func TestTasksListsWhatWaits(t *testing.T) {
	m, _ := tasksModel(t)
	shows(t, m, []string{"4 background tasks", "/loop watch CI", "loop · next ", "push the branch",
		"reminder · daily at 09:00 · next ", "the tests pass", "goal · active", "write the docs", "copy · running", "Earlier in this session (1)"},
		"not here", "a stranger", "done already")
	for _, w := range []int{60, 100} {
		for _, l := range strings.Split(stripANSI(m.renderBackgroundSheet(w)), "\n") {
			if n := len([]rune(l)); n > w {
				t.Errorf("%d cells at %d: %q", n, w, l)
			}
		}
	}
}

// x asks first, "No" is marked, and only a yes stops the row that was asked about.
func TestTasksAsksBeforeItStops(t *testing.T) {
	for i, c := range []struct{ title, sent, said string }{
		{"Remove this loop?", "DELETE /v1/schedules/sch_loop", "Removed the loop: /loop watch CI"},
		{"Remove this reminder?", "DELETE /v1/schedules/sch_day", "Removed the reminder: push the branch"},
		{"Clear this goal?", "", "Goal cleared: the tests pass"},
		{"Stop this copy?", "POST /v1/tasks/tsk_ses_c1/cancel", "Stopped the copy (onlybash attach ses_c1 opens it): write the docs"},
	} {
		m, sent := tasksModel(t)
		m.bg.cursor = i
		m, _ = pressBg(t, m, "x")
		shows(t, m, []string{c.title, "❯ No, keep it"})
		for _, no := range []string{"enter", "esc", "n"} {
			var cmd tea.Cmd
			if m, cmd = pressBg(t, m, no); cmd != nil || m.bg == nil || m.bg.other != nil {
				t.Fatalf("%s: %s stopped it", c.title, no)
			}
			m, _ = pressBg(t, m, "x")
		}
		if len(sent()) != 0 || m.goal == nil {
			t.Fatalf("%s: stopped without a yes: %v", c.title, sent())
		}
		m, cmd := pressBg(t, m, "up", "enter")
		for _, msg := range drain(t, cmd) {
			m = update(t, m, msg)
		}
		if h := stripANSI(strings.Join(m.history, "")); !strings.Contains(h, c.said) {
			t.Errorf("%s: said %q", c.title, h)
		}
		if c.sent != "" && !slices.Contains(sent(), c.sent) || c.sent == "" && m.goal != nil {
			t.Errorf("%s: sent %v", c.title, sent())
		}
	}
}

func TestTasksOpensWhatWaits(t *testing.T) {
	m, _ := tasksModel(t)
	m.bg.cursor = 1
	m, _ = pressBg(t, m, "enter")
	shows(t, m, []string{"Reminder", "push the branch", "x to stop"}, "No, keep it")
	m, _ = pressBg(t, m, "left")
	shows(t, m, []string{"4 background tasks"})
	m.bg.cursor = 3
	opened := ""
	m.opts.Opening = func(_ context.Context, _ *client.Client, id string, _ *OwnFlags) (string, error) {
		opened = id
		return "", nil
	}
	m, cmd := pressBg(t, m, "enter")
	if m.bg != nil || m.viewEntry != nil || !m.moving {
		t.Errorf("opened %+v", m.viewEntry)
	}
	if ready, ok := cmd().(openReadyMsg); !ok || opened != "ses_c1" || ready.to.Session != "ses_c1" {
		t.Errorf("went to %q: %+v", opened, ready)
	}
}
