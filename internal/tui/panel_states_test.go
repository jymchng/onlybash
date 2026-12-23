package tui

// The empty, loading and failed states of the panels (docs/tui.md).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
)

// deadClient talks to a port nothing listens on; downErr is what it returns.
func deadClient(t *testing.T) (*client.Client, error) {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	c := client.New(srv.URL)
	srv.Close()
	_, err := c.ListHooks(context.Background(), "/p")
	if err == nil || !strings.Contains(err.Error(), "dial tcp") {
		t.Fatalf("want a dial error, got %v", err)
	}
	return c, err
}

func stateModel(t *testing.T) (model, error) {
	t.Helper()
	c, err := deadClient(t)
	o := plainOpts()
	o.Client = c
	m := newModel(o)
	m.width, m.height = 100, 40
	return m, err
}

// shows checks the screen (its rows joined, so wrapping does not matter):
// what must be there, what must not, and never a Go error chain.
func shows(t *testing.T, m model, want []string, not ...string) {
	t.Helper()
	v := strings.Join(strings.Fields(stripANSI(m.View())), " ")
	for _, w := range want {
		if !strings.Contains(v, w) {
			t.Fatalf("missing %q:\n%s", w, m.View())
		}
	}
	for _, n := range append(not, "dial tcp", `Get "http`, `Post "http`, "(status ", "context deadline") {
		if strings.Contains(v, n) {
			t.Fatalf("shows %q:\n%s", n, m.View())
		}
	}
}

const downText = "The OnlyBash daemon is not answering ("

func TestErrText(t *testing.T) {
	m, down := stateModel(t)
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer slow.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, late := client.New(slow.URL).ListHooks(ctx, "/p")
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "<html>") }))
	defer bad.Close()
	_, garbled := client.New(bad.URL).ListHooks(context.Background(), "/p")
	old := httptest.NewServer(http.NotFoundHandler())
	defer old.Close()
	_, missing := client.New(old.URL).ListHooks(context.Background(), "/p")

	hub, server := m, m
	hub.overlay = &overlayState{}
	server.opts.RemoteServer = true
	for _, c := range []struct {
		m    model
		err  error
		want []string
	}{
		{m, down, []string{downText, "/restart-daemon starts it again."}},
		{hub, down, []string{downText, "onlybash restart starts it again."}},
		{server, down, []string{"The OnlyBash server at http://127.0.0.1:", "Check that it runs."}},
		{m, late, []string{"The OnlyBash daemon took too long to answer. Try again: /x"}},
		{m, garbled, []string{"sent an answer this version cannot read"}},
		{m, missing, []string{"is too old for this. /restart-daemon"}},
		{m, &client.APIError{Status: 409, Code: "conflict", Message: "the session is busy"}, []string{"the session is busy"}},
		{m, &client.APIError{Status: 500, Code: "internal", Message: "disk full"}, []string{"The OnlyBash daemon failed: disk full. Try again: /x"}},
		{server, &client.APIError{Status: 401, Code: "unauthorized", Message: "no"}, []string{"refused the token", "--token"}},
		{m, fmt.Errorf("no prompt 9: /rewind lists them"), []string{"no prompt 9: /rewind lists them"}},
	} {
		got := c.m.errText(c.err, "/x")
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%v\n→ %q misses %q", c.err, got, w)
			}
		}
		if strings.Contains(got, "/v1/") || strings.Contains(got, "status") || strings.Contains(got, "dial tcp") {
			t.Errorf("raw error: %q", got)
		}
	}
}

func TestHubLoadingAndFailed(t *testing.T) {
	m, down := stateModel(t)
	m.overlay = &overlayState{}
	shows(t, m, []string{"Loading sessions…"}, "Finished sessions wait here")
	m = update(t, m, agentHubLoadedMsg{err: down})
	shows(t, m, []string{downText, "onlybash restart starts it again."}, "Loading", "Finished sessions wait here")
	m = update(t, m, agentHubLoadedMsg{})
	shows(t, m, []string{"Finished sessions wait here"}, "Loading", downText)
}

func TestBackgroundPageFailed(t *testing.T) {
	m, down := stateModel(t)
	m.sessionID = "ses_1"
	m.shells = []client.Shell{{ID: "sh_1", Command: "make", State: "running", Background: true, StartedAt: time.Now()}}
	m.openBackground()
	shows(t, m, []string{"make", "Loading…"}, "No output yet")
	m = update(t, m, shellDetailMsg{id: "sh_1", err: down})
	shows(t, m, []string{downText, "/restart-daemon"}, "Loading…", "No output yet")
	m = update(t, m, shellDetailMsg{id: "sh_1", shell: &m.shells[0]})
	shows(t, m, []string{"No output yet"}, downText)
	// A shell the list no longer has: not an endless "Loading…".
	m.shells, m.bg.output = nil, nil
	m = update(t, m, shellDetailMsg{id: "sh_1", err: &client.APIError{Status: 404, Code: "not_found", Message: "shell not found"}})
	shows(t, m, []string{"shell not found", "← to go back · esc to close"}, "Loading…")
}

func TestBackgroundListFailedAndEmpty(t *testing.T) {
	m, down := stateModel(t)
	m.shells = []client.Shell{{ID: "sh_1", Command: "make", State: "running", Background: true}, {ID: "sh_2", Command: "ls", State: "running", Background: true}}
	m.openBackground()
	m.shellPollArmed = false
	m = update(t, m, shellsMsg{err: down})
	shows(t, m, []string{"2 shells", downText})
	if !m.shellPollArmed {
		t.Fatal("one failed poll ended the watch over running commands")
	}
	m = update(t, m, shellsMsg{killErr: &client.APIError{Status: 500, Code: "internal", Message: "no such process group"}})
	shows(t, m, []string{"Nothing is running.", "Could not stop the command. The OnlyBash daemon failed: no such process group"}, downText)
}

func TestMCPPanelFailed(t *testing.T) {
	m, down := stateModel(t)
	m.openMCPSheet()
	m = update(t, m, mcpLoadedMsg{show: true, err: down})
	shows(t, m, []string{downText, "/restart-daemon"}, "No MCP servers.", "Checking")
	m = update(t, m, mcpLoadedMsg{show: true, list: &client.MCPList{}})
	shows(t, m, []string{"No MCP servers. Add one"}, downText)

	why := "start search-mcp: " + strings.Repeat("a long reason ", 12) + "THE END"
	m = update(t, m, mcpLoadedMsg{show: true, list: &client.MCPList{Servers: []mcp.Status{
		{Name: "search", Scope: mcp.ScopeUser, State: mcp.StateFailed, Transport: "stdio", Target: "search-mcp", Error: why}}}})
	shows(t, m, []string{"✘ search failed · enter shows why"})
	m = pressKeys(t, m, kEnter)
	shows(t, m, []string{"THE END", "then Reconnect."})
	m = pressKeys(t, m, kEnter) // Reconnect
	shows(t, m, []string{"Connecting again…"})
}

func TestMCPSignInFailureStays(t *testing.T) {
	m, down := stateModel(t)
	m.openMCPSheet()
	m = update(t, m, mcpLoadedMsg{show: true, list: &client.MCPList{Servers: []mcp.Status{
		{Name: "docs", Scope: mcp.ScopeUser, State: mcp.StateFailed, Transport: "http", OAuth: true}}}})
	m = pressKeys(t, m, kEnter)
	m.mcpPanel.loading, m.mcpPanel.busy = true, "Waiting for you to sign in in the browser…"
	shows(t, m, []string{"Waiting for you to sign in"})
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("wait: %w", context.DeadlineExceeded), "nobody finished it in the browser within 5 minutes"},
		{down, "its server is not answering ("},
		{errors.New("access_denied"), "access_denied"},
	} {
		mm, cmd := m.Update(mcpAuthMsg{name: "docs", signIn: true, err: c.err})
		if cmd != nil {
			t.Fatal("reloading wipes the reason")
		}
		shows(t, mm.(model), []string{"Could not sign in to docs: " + c.want, "Choose Sign in to try again."}, "Waiting", "The OnlyBash daemon")
	}
}

func TestHooksPanelFailed(t *testing.T) {
	m, down := stateModel(t)
	m.width = 60 // the reason used to be cut off
	m.openHooksSheet()
	shows(t, m, []string{"Loading…"})
	m = update(t, m, hooksLoadedMsg{err: down})
	shows(t, m, []string{downText, "/restart-daemon starts it again."}, "Loading…", "No hooks.")
}

func TestPluginPanelUnreadable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, _ := stateModel(t)
	m.width = 400 // a long temporary path stays on one row
	m = update(t, m, m.pluginCommand("")())
	shows(t, m, []string{"Could not read every plugin setting:", "settings.json", "then /plugin."}, "No plugins.", "0 plugins")
}

func TestPermissionsUnreadableSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	t.Chdir(t.TempDir())
	m, _ := stateModel(t)
	m.width = 400 // a long temporary path stays on one row
	m.openPermissions()
	shows(t, m, []string{"Add a new rule…"}, "cannot be read")
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"permissions":{"deny":["Bash(rm *)"]},}`), 0o600); err != nil {
		t.Fatal(err)
	}
	m.openPermissions()
	shows(t, m, []string{"are not shown, the file cannot be read:", "onlybash config check"})
	m.permPanel.failed = "Could not delete Bash(ls): read-only file system"
	shows(t, m, []string{"Could not delete Bash(ls): read-only file system"})
}

func TestGoalsTabFailed(t *testing.T) {
	m, down := stateModel(t)
	m.flow = &flowState{run: &core.WorkflowRun{ID: "wfr_1", State: core.WorkflowRunning, Phase: "clarify", Intent: "ship"}, phase: "clarify"}
	m.openInfo("Goals")
	shows(t, m, []string{"Loading the goal list…"})
	m = update(t, m, flowGoalsMsg{runID: "wfr_1", err: down})
	shows(t, m, []string{"Could not read the goal list.", downText}, "Loading the goal list…")
	m = update(t, m, flowGoalsMsg{runID: "wfr_1", list: &client.GoalList{}})
	shows(t, m, []string{"No goals yet"}, downText)
}

// A daemon that does not answer is not "no goal-max", and "add …" must not
// start a second run on that guess.
func TestFindFlowFailed(t *testing.T) {
	m, down := stateModel(t)
	then := "add write the docs"
	mm, cmd := m.Update(flowFoundMsg{then: &then, err: down})
	if cmd != nil {
		t.Fatal("started something")
	}
	shows(t, mm.(model), []string{"/goal-max add write the docs", downText}, "No goal-max on this session")
}

func TestScheduleFailed(t *testing.T) {
	m, down := stateModel(t)
	m = update(t, m, scheduleMsg{command: "/schedule", err: down})
	shows(t, m, []string{downText, "/restart-daemon"})
	m = update(t, m, scheduleMsg{command: "/schedule add", saving: true, err: &client.APIError{Status: 400, Code: "invalid", Message: "the time is past"}})
	shows(t, m, []string{"Not saved. the time is past"})
}

func TestRewindLoadingAndFailed(t *testing.T) {
	m, down := stateModel(t)
	m.sessionID = "ses_1"
	for args, busy := range map[string]string{"": "Reading the prompts…", "2 files": "Comparing the files…", "undo": "Comparing the files…"} {
		m := m
		cmd := m.rewindCommand(args)
		shows(t, m, []string{busy})
		m = update(t, m, cmd())
		shows(t, m, []string{downText}, busy)
	}
	m = update(t, m, rewoundMsg{command: "/rewind", err: down})
	shows(t, m, []string{downText})
	m = update(t, m, rewoundMsg{command: "/rewind"})
	shows(t, m, []string{"No prompts to rewind to. Send one first."})
}
