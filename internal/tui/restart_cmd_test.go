package tui

import (
	"os"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/mcp"
)

func TestRestartCommand(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	cwd, _ := os.Getwd()
	updated := false
	start := func() model {
		m := newModel(plainOpts())
		m.width, m.height, m.sessionID = 100, 30, "ses_1"
		m.opts.Client = client.New("http://127.0.0.1:1")
		m.opts.NewProgram = func() bool { return updated }
		m.opts.AllowedTools = []string{"Bash(ls)"}
		return m
	}
	last := func(m *model) string {
		return strings.Join(strings.Fields(stripANSI(m.history[len(m.history)-1])), " ")
	}

	m := start()
	m.queued = []string{"what waits"}
	if cmd := m.runCommand("/restart", ""); cmd == nil || m.moved == nil || !m.moved.Restart || m.moved.Dir != cwd || m.moved.SessionID != "ses_1" || len(m.moved.AllowedTools) != 1 {
		t.Fatalf("%+v", m.moved)
	}
	o := plainOpts()
	o.CameFrom = m.moved
	o.CameFrom.from = &m
	next := newModel(o)
	if !strings.Contains(last(&next), "Started again") || len(next.queued) != 1 {
		t.Errorf("%s %q", last(&next), next.queued)
	}
	o.CameFrom.Problem = "no such file"
	if next = newModel(o); !strings.Contains(last(&next), "did not start: no such file") {
		t.Error(last(&next))
	}

	// Another process would not have what waits here.
	updated = true
	for _, with := range []func(*model){func(m *model) { m.queued = []string{"x"} }, func(m *model) { m.stashedDraft = []string{"x"} }} {
		m = start()
		if with(&m); m.runCommand("/restart", "") != nil || m.moved != nil || !strings.Contains(last(&m), "Not restarted") {
			t.Errorf("%+v %s", m.moved, last(&m))
		}
	}
	if m = start(); m.runCommand("/restart", "") == nil {
		t.Error("an update keeps it from starting again")
	}
	m = start()
	if m.opts.RemoteServer = true; m.runCommand("/restart", "") != nil || !strings.Contains(last(&m), "another server") {
		t.Error(last(&m))
	}
	// It waits for the turn, and what is typed after it is not for that turn.
	m = start()
	if immediateCommand("/restart") || !m.changesPlace("/restart") || !m.changesPlace("/update") {
		t.Error("/restart does not wait for the turn")
	}
}

func TestNotifications(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	last := func(m *model) string { return stripANSI(m.history[len(m.history)-1]) }
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	if m.runCommand("/notifications", ""); !strings.Contains(last(&m), "No notifications") {
		t.Error(last(&m))
	}
	// Alt+T says something for four seconds, twice the same.
	m = pressAll(t, m, "alt+t", "alt+t", "ctrl+t")
	m.opts.Warning = "settings.json: one\n\nand two"
	m.mcpStatus = []mcp.Status{{Name: "good", State: mcp.StateConnected}, {Name: "wiki", State: mcp.StateFailed, OAuth: true},
		{Name: "gone", State: mcp.StateFailed, Error: "exit 1"}, {Name: "new", State: mcp.StateNeedsApproval}}
	m.opts.NewProgram = func() bool { return true }
	m.runCommand("/notifications", "")
	got := last(&m)
	at := -1
	for _, want := range []string{"/restart goes on", "settings.json: one", "and two", "wiki needs you to sign in", "gone failed: exit 1", "new waits for your approval", "Thinking can't be turned off"} {
		i := strings.Index(got, want)
		if i <= at {
			t.Errorf("%q is missing or out of order in\n%s", want, got)
		}
		at = i
	}
	if strings.Contains(got, "good") || strings.Count(got, "Thinking") != 1 {
		t.Errorf("\n%s", got)
	}

	// An update that came during a turn is said once, when the turn is over.
	m = newModel(plainOpts())
	m.opts.NewProgram = func() bool { return true }
	was := m
	was.running = true
	m.keepNotice(&was)
	if m.notice() != updatedNote {
		t.Errorf("said %q", m.notice())
	}
	m.toast = ""
	if m.keepNotice(&was); m.toast != "" {
		t.Error("said again")
	}
}
