package tui

// The empty, loading and failed states of the panels (docs/tui.md).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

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
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body); <-r.Context().Done() }))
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
		{m, &client.APIError{Status: 404, Code: "not_found", Message: "session ses_9: not found"}, []string{"There is no conversation ses_9 any more. /resume lists the others."}},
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
	shows(t, m, []string{"Could not read every plugin setting. The file", "settings.json cannot be read:", "ctrl+r to try again"}, "No plugins.", "0 plugins")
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

// settleModel runs a command and what follows from it, until nothing answers
// any more. A timer is left alone, but not what the model says it waits for:
// on a loaded machine git alone may take a second.
func settleModel(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	type answer struct {
		msg   tea.Msg
		depth int
	}
	answers, open := make(chan answer, 1000), 0
	var run func(cmd tea.Cmd, depth int)
	run = func(cmd tea.Cmd, depth int) {
		if cmd != nil && depth < 6 {
			open++
			go func() { answers <- answer{cmd(), depth} }()
		}
	}
	run(cmd, 0)
	quiet, limit := 300*time.Millisecond, time.Now().Add(40*time.Second)
	for open > 0 {
		select {
		case a := <-answers:
			open--
			if b, ok := a.msg.(tea.BatchMsg); ok {
				for _, c := range b {
					run(c, a.depth)
				}
			} else if a.msg != nil {
				mm, c := m.Update(a.msg)
				m = mm.(model)
				run(c, a.depth+1)
			}
		case <-time.After(quiet):
			if m.waiting == nil && !strings.Contains(m.View(), "Loading…") || time.Now().After(limit) {
				return m
			}
		}
	}
	return m
}

// rawError is what no person should read: request lines, statuses, chains.
var rawError = regexp.MustCompile(`dial tcp|(Get|Post|Put|Patch|Delete) "?http|\(status \d|request req_|context (deadline|canceled)|decode [A-Z]+ /|Client\.Timeout|unmarshal`)

// Every command, run against each way to fail: what it leaves on screen has
// no raw error, and nothing claims to be loading. A new command is covered
// by being in slashCommands.
func TestEveryCommandFailsInWords(t *testing.T) {
	home := t.TempDir()
	for k, v := range map[string]string{"ONLYBASH_HOME": home, "HOME": home, "ONLYBASH_MANAGED_SETTINGS": filepath.Join(home, "none.json")} {
		t.Setenv(k, v)
	}
	t.Chdir(t.TempDir())
	answer := func(status int, body string) *client.Client {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		}))
		t.Cleanup(srv.Close)
		return client.New(srv.URL)
	}
	hang := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body); <-r.Context().Done() }))
	defer hang.Close()
	dead, _ := deadClient(t)
	lines := []string{"/resume 1", "/resume ses_9", "/rewind 1", "/rewind undo", "/rename new", "/branch b", "/goal ship", "/goal clear", "/goal-max ship", "/goal-max goals",
		"/btw why", "/compact short", "/autocompact 300k", "/theme light", "/statusline echo hi", "/permissions allow Bash(ls)", "/plugin enable x", "/mcp approve x", "/schedule add --every 2h check"}
	for _, c := range slashCommands {
		// /doctor runs this program again, which is the test here.
		if !slices.Contains([]string{"/doctor", "/exit", "/quit"}, c.Name) {
			lines = append(lines, c.Name)
		}
	}
	defer SetTheme(themeName())
	for _, how := range []struct {
		name, file string
		c          *client.Client
	}{
		{"down", "", dead},
		{"slow", "", client.New(hang.URL, client.WithHTTPClient(&http.Client{Timeout: 40 * time.Millisecond}))},
		{"failed", "", answer(500, `{"error":{"code":"internal","message":"disk full","request_id":"req_1"}}`)},
		{"garbled", "", answer(200, "<html>")},
		{"settings", "{broken", dead},
	} {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(firstNonEmptyStr(how.file, "{}")), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, line := range lines {
			o := plainOpts()
			o.Client, o.Workspace = how.c, home
			o.RestartDaemon = func(context.Context) error { return errors.New("the daemon did not start") }
			m := newModel(o)
			m.width, m.height, m.sessionID, m.history = 100, 60, "ses_1", nil
			name, args, _ := strings.Cut(line, " ")
			m = settleModel(t, m, m.execCommandArgs(name, args))
			v := strings.Join(strings.Fields(stripANSI(m.View())), " ")
			if bad := rawError.FindString(v); bad != "" {
				t.Errorf("%s, %s: shows %q\n%s", how.name, line, bad, m.View())
			}
			if m.waiting != nil || strings.Contains(v, "Loading…") {
				t.Errorf("%s, %s: still waits\n%s", how.name, line, m.View())
			}
		}
	}
}

// ctrl+r asks again in the open panel; esc closes it.
func TestPanelsTryAgain(t *testing.T) {
	ctrlR := tea.KeyMsg{Type: tea.KeyCtrlR}
	for _, c := range []struct {
		name, loading, empty string
		failed, ok           tea.Msg
	}{
		{"/model", "Loading models", "No provider or model matches", modelCatalogMsg{}, modelCatalogMsg{catalog: &client.ModelCatalog{}}},
		{"/skills", "Loading…", "No skills. Add .claude/commands", skillsLoadedMsg{show: true}, skillsLoadedMsg{show: true, list: &client.SkillList{}}},
		{"/skills", "Loading…", "plugins only", skillsLoadedMsg{show: true}, skillsLoadedMsg{show: true, list: &client.SkillList{Locked: true}}},
		{"/mcp", "Checking servers…", "No MCP servers. Add one", mcpLoadedMsg{show: true, panel: true}, mcpLoadedMsg{show: true, panel: true, list: &client.MCPList{}}},
		{"/hooks", "Loading…", "No hooks.", hooksLoadedMsg{}, hooksLoadedMsg{list: &client.HookList{}}},
	} {
		m, down := stateModel(t)
		m.width = 44
		switch f := c.failed.(type) {
		case modelCatalogMsg:
			f.err = down
			c.failed = f
		case skillsLoadedMsg:
			f.err = down
			c.failed = f
		case mcpLoadedMsg:
			f.err = down
			c.failed = f
		case hooksLoadedMsg:
			f.err = down
			c.failed = f
		}
		m.execCommand(c.name)
		shows(t, m, []string{c.loading, "esc to close"}, c.empty, "ctrl+r")
		m = update(t, m, c.failed)
		shows(t, m, []string{downText, "/restart-daemon starts it again.", "ctrl+r to try again · esc to close"}, c.loading, c.empty)
		for _, l := range strings.Split(stripANSI(m.View()), "\n") {
			if strings.HasPrefix(l, "  ") && lipgloss.Width(l) > m.width {
				t.Errorf("%s: %q is wider than %d", c.name, l, m.width)
			}
		}
		mm, cmd := m.Update(ctrlR)
		if m = mm.(model); cmd == nil {
			t.Fatalf("%s: ctrl+r asked nothing", c.name)
		}
		shows(t, m, []string{c.loading}, downText, "ctrl+r")
		m = update(t, m, c.ok)
		shows(t, m, []string{c.empty}, downText, "ctrl+r to try")
		m = update(t, m, ctrlR) // nothing failed: not a retry
		m = pressKeys(t, m, kEsc)
		shows(t, m, nil, c.empty)
		// An answer after esc does not open it again.
		m = update(t, m, c.failed, c.ok)
		shows(t, m, nil, c.empty)
	}
}

func TestModelNotSwitched(t *testing.T) {
	m, down := stateModel(t)
	m.execCommand("/model")
	m = update(t, m, modelCatalogMsg{catalog: &client.ModelCatalog{Providers: []client.ProviderModels{{Name: "p", Title: "P", Configured: true, Models: []string{"one"}}}}})
	m = update(t, m, modelSetMsg{err: down})
	shows(t, m, []string{"Could not switch. " + downText, "enter to apply", "❯ one"})
}

func TestMemoryPanelFailed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	settings := filepath.Join(home, "settings.json")
	if err := os.WriteFile(settings, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, _ := stateModel(t)
	m.width, m.opts.Workspace = 400, home // a long temporary path stays on one row
	m.execCommand("/memory")
	shows(t, m, []string{"The file " + settings + " cannot be read:", "onlybash config check shows where.", "ctrl+r to try again"})
	if err := os.WriteFile(settings, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlR})
	shows(t, m, []string{"enter open"}, "cannot be read", "ctrl+r")
	t.Setenv("VISUAL", "no-such-editor-here")
	m = pressKeys(t, m, kEnter)
	shows(t, m, []string{"the editor no-such-editor-here was not found: set EDITOR"}, "executable file")
}

// A command whose answer comes under it says what it waits for, not at once;
// esc leaves it and its late answer is dropped.
func TestWaitingForACommand(t *testing.T) {
	m, down := stateModel(t)
	m.sessionID = "ses_1"
	m.execCommand("/resume")
	shows(t, m, nil, "Reading the conversations…")
	w := m.waiting
	m = update(t, m, waitShowMsg{w})
	shows(t, m, []string{"Reading the conversations… esc to cancel"})
	m = pressKeys(t, m, kEsc)
	shows(t, m, []string{"/resume", "Cancelled."}, "Reading the")
	m = update(t, m, waitedMsg{w, resumeListMsg{command: "/resume", err: down}})
	shows(t, m, nil, downText)

	m.execCommandArgs("/continue", "2")
	w = m.waiting
	m = update(t, m, waitShowMsg{w}, waitedMsg{w, resumedMsg{command: "/resume 2", err: down}})
	shows(t, m, []string{"/resume 2", downText, "/restart-daemon"}, "Reading the")

	// What changes something cannot be left: its outcome must be read.
	m.execCommand("/branch")
	w = m.waiting
	m = update(t, m, waitShowMsg{w})
	m = pressKeys(t, m, kEsc)
	shows(t, m, []string{"Copying the conversation…"}, "Copying the conversation… esc")
	m = update(t, m, waitedMsg{w, branchedMsg{err: down}})
	shows(t, m, []string{"Could not branch. " + downText}, "Copying")
}

func TestAgentViewFailed(t *testing.T) {
	m, down := stateModel(t)
	m.viewAgent(subagentEntry{TaskID: "tsk_1", SessionID: "ses_2", AgentID: "agt_2", State: core.TaskCompleted})
	shows(t, m, []string{"Loading transcript…"})
	m = update(t, m, agentViewMsg{key: "tsk_1", err: down})
	shows(t, m, []string{"Could not read this conversation. " + downText, "It is read again until it works · esc to leave"}, "Loading transcript…")
	// What failed in the view is said in the view.
	m = update(t, m, agentActionMsg{key: "tsk_1", what: "send", err: down})
	shows(t, m, []string{"Your message was not sent. " + downText})
	m = update(t, m, agentViewMsg{key: "tsk_1", entries: []map[string]any{{"role": "user", "content": "find the bug"}}})
	shows(t, m, []string{"find the bug"}, "Could not read this conversation")
}

func TestHubActionFailed(t *testing.T) {
	m, down := stateModel(t)
	m.overlay = &overlayState{loaded: true}
	m = update(t, m, agentActionMsg{key: "ses_2", what: "rename", err: down})
	shows(t, m, []string{"The new name is not saved. " + downText, "onlybash restart starts it again."})
	m = pressKeys(t, m, kEsc)
	shows(t, m, nil, "The new name is not saved.")
}

func TestFileErrText(t *testing.T) {
	m, _ := stateModel(t)
	syntax := json.Unmarshal([]byte("{x"), &struct{}{})
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("settings /h/settings.json: %w", syntax), "The file /h/settings.json cannot be read: " + syntax.Error() + ". Correct it. onlybash config check shows where. Try again: /x"},
		{fmt.Errorf("/h/keybindings.json: %w", syntax), "The file /h/keybindings.json cannot be read: " + syntax.Error() + ". Correct it. Try again: /x"},
		{fmt.Errorf("settings: %w", &fs.PathError{Op: "open", Path: "/h/settings.json", Err: fs.ErrPermission}), "Could not use /h/settings.json (permission denied). Check who may read and write it. Try again: /x"},
	} {
		if got := m.errText(c.err, "/x"); got != c.want {
			t.Errorf("%v\n got %q\nwant %q", c.err, got, c.want)
		}
	}
}

// The same through the line cache of an agent's replay, folded and expanded.
func TestAgentViewErrorInLines(t *testing.T) {
	m, down := stateModel(t)
	m.viewAgent(subagentEntry{TaskID: "tsk_1", SessionID: "ses_2", AgentID: "agt_2", State: core.TaskCompleted})
	m = update(t, m, agentViewMsg{key: "tsk_1", tasks: []replayTask{{ID: "tsk_1", Input: "go", State: core.TaskCompleted}}})
	lines := func() string {
		t.Helper()
		if _, ok := m.agentViewLines(); !ok {
			t.Fatal("not drawn from the line cache")
		}
		return strings.Join(strings.Fields(stripANSI(strings.Join(m.displayLines(), " "))), " ")
	}
	if v := lines(); !strings.Contains(v, "❯ go") {
		t.Fatal(v)
	}
	m = update(t, m, agentActionMsg{key: "tsk_1", what: "send", err: down})
	if v := lines(); !strings.Contains(v, "❯ go ✗ Your message was not sent. "+downText) || strings.Contains(v, "err:") {
		t.Fatalf("%q", v)
	}
	m = update(t, m, agentActionMsg{key: "tsk_1", what: "send", err: errors.New(strings.Repeat("a long reason ", 100) + "THE END")})
	if v := lines(); strings.Contains(v, "THE END") || !strings.Contains(v, "ctrl+o to expand") {
		t.Fatalf("not folded: %q", v)
	}
	m.expandedErrs[m.errNext] = true
	if v := lines(); !strings.Contains(v, "THE END") {
		t.Fatalf("not expanded: %q", v)
	}
}

// /resume waits for the list, opens the picker, and waits again for the
// chosen conversation: esc leaves each.
func TestResumeWaitsAndPicks(t *testing.T) {
	m, down := stateModel(t)
	list := resumeListMsg{command: "/resume", dir: "/p", rows: []resumeRow{{id: "ses_2", title: "Gateway fix", when: time.Now()}}}
	m.execCommand("/resume")
	w := m.waiting
	m = update(t, m, waitShowMsg{w})
	m = pressKeys(t, m, kEsc)
	m = update(t, m, waitedMsg{w, list})
	shows(t, m, []string{"Cancelled."}, "Resume conversation")

	m.execCommand("/resume")
	m = update(t, m, waitedMsg{m.waiting, list})
	shows(t, m, []string{"Resume conversation", "Gateway fix"}, "Reading the")
	p := m.resumePanel
	p.SetQuery("zebra")
	m = update(t, m, resumeSearchMsg{picker: p, run: p.run, ended: true, err: down})
	shows(t, m, []string{"The search failed. " + downText, "/restart-daemon starts it again."})
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlR}); cmd == nil || p.state != resumeSearching {
		t.Fatal("ctrl+r does not search again")
	}
	p.SetQuery("")
	m = pressKeys(t, m, kEnter)
	if m.resumePanel != nil || m.waiting == nil {
		t.Fatal("the chosen conversation is not waited for")
	}
	m = update(t, m, waitShowMsg{m.waiting})
	shows(t, m, []string{"Reading the conversations… esc to cancel"})
	m = pressKeys(t, m, kEsc)
	shows(t, m, []string{"/resume ses_2", "Cancelled."}, "Reading the")
}

// In a shell the picker does not point at slash commands.
func TestResumePickerInAShell(t *testing.T) {
	_, down := stateModel(t)
	server := NewResumePicker(client.New("http://127.0.0.1:1"), "/p", nil, nil, io.Discard)
	own := NewResumePicker(client.New("http://127.0.0.1:1", client.WithReconnect(func(context.Context) (string, error) { return "", nil })), "/p", nil, nil, io.Discard)
	for p, want := range map[*ResumePicker]string{server: "The OnlyBash server at http://127.0.0.1:1 is not answering", own: "In a shell, onlybash restart starts it again."} {
		if got := p.errText(down, ""); !strings.Contains(got, want) || strings.Contains(got, "/restart-daemon") {
			t.Errorf("%q misses %q", got, want)
		}
	}
}
