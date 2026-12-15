package tui

// The /model gate: an end-to-end check that /model really switches the model
// a conversation's next turn runs on, that it can switch this session only or
// save the default for new sessions, and that it targets the conversation on
// screen (including a session opened from the agents hub, not the launch
// agent). scripts/model-gate.sh runs exactly the TestModelGate* tests and
// fails when any of them is missing or fails.
//
// It uses a real OnlyBash server (config.Load from a throwaway ONLYBASH_HOME),
// a stub OpenAI-compatible endpoint that records every model it is asked for,
// and drives the TUI's own key handling.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/server"
)

// gateStub is an OpenAI-compatible endpoint offering two models; it records
// the model of every completion request and answers with it.
type gateStub struct {
	srv    *httptest.Server
	mu     sync.Mutex
	models []string
}

func newGateStub(t *testing.T) *gateStub {
	t.Helper()
	g := &gateStub{}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data":   []map[string]any{{"id": "alpha"}, {"id": "beta"}},
		})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		g.mu.Lock()
		g.models = append(g.models, in.Model)
		g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "chatcmpl-gate", "object": "chat.completion", "created": 1, "model": in.Model,
			"choices": []map[string]any{{
				"index":         0,
				"message":       map[string]any{"role": "assistant", "content": "gate says " + in.Model},
				"finish_reason": "stop",
			}},
			"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": 2, "total_tokens": 7},
		})
	})
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

// seen returns the models requested since the last call to reset.
func (g *gateStub) seen() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := append([]string(nil), g.models...)
	return out
}

func (g *gateStub) reset() {
	g.mu.Lock()
	g.models = nil
	g.mu.Unlock()
}

// newGateStack starts a stub model endpoint and a real OnlyBash server whose
// ONLYBASH_HOME is a temp directory with provider "stub" (alpha/beta) as the
// user default. It returns the stub and a client for the server.
func newGateStack(t *testing.T) (*gateStub, *client.Client, string) {
	t.Helper()
	stub := newGateStub(t)
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	settings := fmt.Sprintf(`{
  "provider": "stub",
  "model": "alpha",
  "providers": {
    "stub": {"title": "Gate stub", "api": "openai", "auth": "none", "baseUrl": "%s/v1", "discoverModels": true}
  }
}`, stub.srv.URL)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	srv, err := server.New(context.Background(), cfg, server.Options{Version: "gate-test"})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
	})
	return stub, client.New(ts.URL), ts.URL
}

// gateAgent creates an agent on the server with model/provider.
func gateAgent(t *testing.T, c *client.Client, name, model, provider string) *core.Agent {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	exec := core.DefaultExecutionConfig()
	exec.Mode = core.ModeAutonomous
	ag, err := c.CreateAgent(ctx, client.AgentCreate{
		Name: name, Model: model, Provider: provider, Runtime: core.RuntimeFreehand,
		Execution: exec, Sandbox: core.SandboxConfig{Executor: "local"},
	})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	return ag
}

// gateTUI builds a TUI model against the real server, attached to agent ag.
func gateTUI(t *testing.T, c *client.Client, ag *core.Agent, ws string) model {
	t.Helper()
	o := plainOpts()
	o.Client, o.AgentID, o.Model, o.Provider = c, ag.ID, ag.Model, ag.Provider
	o.Workspace, o.Version, o.Out = ws, "gate-test", &bytes.Buffer{}
	m := newModel(o)
	m.width, m.height = 120, 40
	return m
}

// gateStep executes one command and folds its message back into the model.
// It refuses long-lived commands (ticks, streams) so a gate cannot hang.
func gateStep(t *testing.T, m model, cmd tea.Cmd) model {
	t.Helper()
	if cmd == nil {
		return m
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("gate: command did not return within 15s")
	}
	switch v := msg.(type) {
	case tea.BatchMsg:
		for _, c := range v {
			m = gateStep(t, m, c)
		}
		return m
	case agentPollMsg:
		return m
	}
	mm, next := m.update(msg)
	m = mm.(model)
	if next != nil {
		m = gateStep(t, m, next)
	}
	return m
}

// gateOpenModel types /model and Enter, loading the catalog.
func gateOpenModel(t *testing.T, m model) model {
	t.Helper()
	m.input.SetValue("/model")
	mm, cmd := m.update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if cmd == nil {
		t.Fatal("gate: /model produced no command")
	}
	m = gateStep(t, m, cmd)
	if m.picker == nil || m.picker.loading {
		t.Fatalf("gate: /model picker did not open (picker=%+v)", m.picker)
	}
	if m.picker.err != nil {
		t.Fatalf("gate: catalog failed: %v", m.picker.err)
	}
	return m
}

// gatePick types a filter, optionally tabs to the session-only scope, and
// presses Enter to apply.
func gatePick(t *testing.T, m model, filter string, sessionOnly bool) model {
	t.Helper()
	if filter != "" {
		mm, _ := m.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(filter)})
		m = mm.(model)
	}
	if sessionOnly {
		mm, _ := m.update(tea.KeyMsg{Type: tea.KeyTab})
		m = mm.(model)
		if m.picker == nil || !m.picker.sessionOnly {
			t.Fatal("gate: tab did not switch the picker to this session only")
		}
	}
	mm, cmd := m.update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if cmd == nil {
		t.Fatalf("gate: enter did not switch (picker=%+v)", m.picker)
	}
	m = gateStep(t, m, cmd)
	if m.picker != nil {
		t.Fatalf("gate: picker still open after switch: %+v", m.picker)
	}
	return m
}

// gateSay types a prompt into the conversation on screen and submits it,
// returning the task id it started.
func gateSay(t *testing.T, m model, text string) (model, string) {
	t.Helper()
	m.input.SetValue(text)
	mm, cmd := m.update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if cmd == nil {
		t.Fatal("gate: sending a prompt produced no command")
	}
	msg := cmd()
	switch v := msg.(type) {
	case turnStartedMsg:
		return m, v.taskID
	case agentActionMsg:
		if v.err != nil {
			t.Fatalf("gate: send failed: %v", v.err)
		}
		if v.resumed == "" {
			t.Fatal("gate: send returned no task id")
		}
		return m, v.resumed
	default:
		t.Fatalf("gate: sending a prompt returned %T", msg)
	}
	return m, ""
}

// gateWait waits for a task to finish and returns its result.
func gateWait(t *testing.T, c *client.Client, taskID string) *client.TaskResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	deadline := time.Now().Add(20 * time.Second)
	for {
		task, err := c.GetTask(ctx, taskID)
		if err != nil {
			t.Fatalf("gate: get task: %v", err)
		}
		if task.State.Terminal() {
			if task.State != core.TaskCompleted {
				t.Fatalf("gate: task %s ended %s: %s", taskID, task.State, task.Error)
			}
			res, err := c.Result(ctx, taskID)
			if err != nil {
				t.Fatalf("gate: task result: %v", err)
			}
			return res
		}
		if time.Now().After(deadline) {
			t.Fatalf("gate: task %s stuck in %s", taskID, task.State)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func gateSession(t *testing.T, c *client.Client, id string) *core.Session {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := c.GetSession(ctx, id)
	if err != nil {
		t.Fatalf("gate: get session %s: %v", id, err)
	}
	return s
}

func gateSettings(t *testing.T) *config.Settings {
	t.Helper()
	st, err := config.LoadSettings()
	if err != nil {
		t.Fatalf("gate: load settings: %v", err)
	}
	return st
}

// TestModelGateSessionOnlyAppliesToCurrentSession: choosing a model with "this
// session only" makes the next turn run on that model, without changing the
// default for new sessions.
func TestModelGateSessionOnlyAppliesToCurrentSession(t *testing.T) {
	stub, c, url := newGateStack(t)
	ws := t.TempDir()
	ag := gateAgent(t, c, "onlybash-cli", "alpha", "stub")
	m := gateTUI(t, c, ag, ws)
	if !strings.Contains(m.opts.Client.BaseURL(), strings.TrimPrefix(url, "http://")) {
		t.Fatalf("client url %s != %s", m.opts.Client.BaseURL(), url)
	}
	m, task := gateSay(t, m, "hello")
	gateWait(t, c, task)
	if seen := stub.seen(); len(seen) != 1 || seen[0] != "alpha" {
		t.Fatalf("first turn models = %v, want [alpha]", seen)
	}
	// Learn the session id the turn created (what events would tell the TUI).
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tk, err := c.GetTask(ctx, task)
	if err != nil || tk.SessionID == "" {
		t.Fatalf("task session = %q, %v", tk.SessionID, err)
	}
	m.sessionID = tk.SessionID
	m.running = false

	stub.reset()
	m = gateOpenModel(t, m)
	if m.picker.currentModel != "alpha" || m.picker.currentProvider != "stub" {
		t.Fatalf("picker current = %s/%s, want stub/alpha", m.picker.currentProvider, m.picker.currentModel)
	}
	m = gatePick(t, m, "beta", true)
	if got := gateSession(t, c, m.sessionID); got.Model != "beta" || got.Provider != "stub" {
		t.Fatalf("session model = %s/%s, want stub/beta", got.Provider, got.Model)
	}
	if st := gateSettings(t); st.Model != "alpha" || st.Provider != "stub" {
		t.Fatalf("session-only switch changed the default: %s/%s", st.Provider, st.Model)
	}
	if !strings.Contains(m.toast, "Set model to beta (stub)") || !strings.Contains(m.toast, "this session only") {
		t.Fatalf("toast = %q", m.toast)
	}
	if strings.Contains(strings.Join(m.history, ""), "Set model to beta") {
		t.Fatal("the model switch was written into the transcript instead of a notification")
	}
	// The next turn runs on beta at the model endpoint.
	m, task = gateSay(t, m, "again")
	res := gateWait(t, c, task)
	if seen := stub.seen(); len(seen) != 1 || seen[0] != "beta" {
		t.Fatalf("next turn models = %v, want [beta]", seen)
	}
	if !strings.Contains(res.Output, "gate says beta") {
		t.Fatalf("reply = %q", res.Output)
	}
}

// TestModelGateDefaultSavesForNewSessions: Enter saves the pick as the default
// for new sessions, applies it here, and a conversation started afterwards
// from those defaults runs on it while the old session keeps its own choice.
func TestModelGateDefaultSavesForNewSessions(t *testing.T) {
	stub, c, _ := newGateStack(t)
	ws := t.TempDir()
	ag := gateAgent(t, c, "onlybash-cli", "alpha", "stub")
	m := gateTUI(t, c, ag, ws)
	m, task := gateSay(t, m, "hello")
	gateWait(t, c, task)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tk, _ := c.GetTask(ctx, task)
	m.sessionID, m.running = tk.SessionID, false

	stub.reset()
	m = gateOpenModel(t, m)
	m = gatePick(t, m, "beta", false)
	if st := gateSettings(t); st.Model != "beta" || st.Provider != "stub" {
		t.Fatalf("default after Enter = %s/%s, want stub/beta", st.Provider, st.Model)
	}
	if !strings.Contains(m.toast, "Set model to beta (stub)") || !strings.Contains(m.toast, "default for new sessions") {
		t.Fatalf("toast = %q", m.toast)
	}
	if got := gateSession(t, c, m.sessionID); got.Model != "beta" {
		t.Fatalf("current session model = %q, want beta", got.Model)
	}
	m, task = gateSay(t, m, "here")
	gateWait(t, c, task)
	if seen := stub.seen(); len(seen) != 1 || seen[0] != "beta" {
		t.Fatalf("current session models = %v, want [beta]", seen)
	}
	// A fresh launch reads the saved default and starts a new conversation on it.
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	if cfg.Model != "beta" || cfg.Provider != "stub" {
		t.Fatalf("fresh config default = %s/%s, want stub/beta", cfg.Provider, cfg.Model)
	}
	newAg := gateAgent(t, c, "onlybash-cli", cfg.Model, cfg.Provider)
	m2 := gateTUI(t, c, newAg, ws)
	stub.reset()
	m2, task = gateSay(t, m2, "fresh")
	res := gateWait(t, c, task)
	if seen := stub.seen(); len(seen) != 1 || seen[0] != "beta" {
		t.Fatalf("new session models = %v, want [beta]", seen)
	}
	if !strings.Contains(res.Output, "gate says beta") {
		t.Fatalf("new session reply = %q", res.Output)
	}
}

// TestModelGateViewedSessionIsRetargeted: with another session open from the
// agents hub, /model switches that session (not the launch agent/main
// conversation) and persists for reattach; the picker shows the viewed
// session's current model, not main's.
func TestModelGateViewedSessionIsRetargeted(t *testing.T) {
	stub, c, _ := newGateStack(t)
	ws := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	mainAg := gateAgent(t, c, "onlybash-cli", "alpha", "stub")
	otherAg := gateAgent(t, c, "onlybash-cli", "alpha", "stub")
	other, err := c.CreateProjectSession(ctx, otherAg.ID, ws)
	if err != nil {
		t.Fatalf("create other session: %v", err)
	}
	if err := c.RenameSession(ctx, other.ID, "other work"); err != nil {
		t.Fatalf("rename: %v", err)
	}

	m := gateTUI(t, c, mainAg, ws)
	m, task := gateSay(t, m, "main hello")
	gateWait(t, c, task)
	tk, _ := c.GetTask(ctx, task)
	m.sessionID, m.running = tk.SessionID, false

	// Open the other session from the hub, as the operator would.
	m = gateStep(t, m, m.openAgentHub())
	if m.overlay == nil {
		t.Fatal("gate: hub did not open")
	}
	found := -1
	for i, hs := range m.overlay.sessions {
		if hs.SessionID == other.ID {
			found = i
		}
	}
	if found < 0 {
		t.Fatalf("gate: other session missing from hub: %+v", m.overlay.sessions)
	}
	flat := m.overlay.flat()
	m.overlay.sel = 0
	for pos, idx := range flat {
		if idx == found {
			m.overlay.sel = pos
		}
	}
	mm, _ := m.update(tea.KeyMsg{Type: tea.KeyEnter})
	m = mm.(model)
	if m.viewKey == "" || m.viewedEntry() == nil || m.viewedEntry().SessionID != other.ID {
		t.Fatalf("gate: hub enter did not open the session (viewKey=%q entry=%+v)", m.viewKey, m.viewedEntry())
	}

	// Open /model while viewing it: the current model is the viewed
	// session's, and the switch targets that session.
	m = gateOpenModel(t, m)
	if m.picker.targetSession != other.ID {
		t.Fatalf("picker target = %q, want viewed session %q", m.picker.targetSession, other.ID)
	}
	m = gatePick(t, m, "beta", true)
	if got := gateSession(t, c, other.ID); got.Model != "beta" || got.Provider != "stub" {
		t.Fatalf("viewed session model = %s/%s, want stub/beta", got.Provider, got.Model)
	}
	if ag, err := c.GetAgent(ctx, mainAg.ID); err != nil || ag.Model != "alpha" {
		t.Fatalf("launch agent model = %+v, %v; want alpha (untouched by a session-only switch)", ag, err)
	}
	if got := gateSession(t, c, m.sessionID); got.Model != "alpha" {
		t.Fatalf("main session model = %q, want alpha", got.Model)
	}

	// Reopening /model on the viewed session shows beta as current.
	m = gateOpenModel(t, m)
	if m.picker.currentModel != "beta" || m.picker.currentProvider != "stub" {
		t.Fatalf("picker current after switch = %s/%s, want stub/beta", m.picker.currentProvider, m.picker.currentModel)
	}
	rows := m.selectableRows()
	if m.picker.sel >= len(rows) || rows[m.picker.sel].model != "beta" {
		t.Fatalf("cursor not on beta: sel=%d rows=%+v", m.picker.sel, rows)
	}
	mm, _ = m.update(tea.KeyMsg{Type: tea.KeyEsc})
	m = mm.(model)
	if m.picker != nil {
		t.Fatal("gate: esc did not close the picker")
	}

	// A prompt to the viewed session now runs on beta.
	stub.reset()
	m, task = gateSay(t, m, "other hello")
	res := gateWait(t, c, task)
	if seen := stub.seen(); len(seen) != 1 || seen[0] != "beta" {
		t.Fatalf("viewed session turn models = %v, want [beta]", seen)
	}
	if !strings.Contains(res.Output, "gate says beta") {
		t.Fatalf("viewed session reply = %q", res.Output)
	}
	// ...and main still runs on alpha.
	stub.reset()
	m.viewKey, m.viewEntry, m.view = "", nil, nil
	m, task = gateSay(t, m, "main again")
	gateWait(t, c, task)
	if seen := stub.seen(); len(seen) != 1 || seen[0] != "alpha" {
		t.Fatalf("main session turn models = %v, want [alpha]", seen)
	}
}

// TestModelGateSessionChoiceSurvivesReattach: the session-only choice is on
// the session, so a new terminal (onlybash -c / attach) shows it and runs on
// it.
func TestModelGateSessionChoiceSurvivesReattach(t *testing.T) {
	stub, c, _ := newGateStack(t)
	ws := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	ag := gateAgent(t, c, "onlybash-cli", "alpha", "stub")
	m := gateTUI(t, c, ag, ws)
	m, task := gateSay(t, m, "hello")
	gateWait(t, c, task)
	tk, _ := c.GetTask(ctx, task)
	m.sessionID, m.running = tk.SessionID, false
	m = gateOpenModel(t, m)
	m = gatePick(t, m, "beta", true)

	// A second terminal attached to the same session, built the way the CLI
	// builds it: model/provider from the session, then the TUI.
	sess := gateSession(t, c, m.sessionID)
	if sess.Model != "beta" {
		t.Fatalf("stored session model = %q, want beta", sess.Model)
	}
	m2 := gateTUI(t, c, ag, ws)
	m2.sessionID, m2.opts.Model, m2.provider = sess.ID, sess.Model, sess.Provider
	m2 = gateOpenModel(t, m2)
	if m2.picker.targetSession != sess.ID || m2.picker.currentModel != "beta" {
		t.Fatalf("reattached picker target=%q current=%q, want %q/beta", m2.picker.targetSession, m2.picker.currentModel, sess.ID)
	}
	mm, _ := m2.update(tea.KeyMsg{Type: tea.KeyEsc})
	m2 = mm.(model)
	stub.reset()
	m2, task = gateSay(t, m2, "after reattach")
	res := gateWait(t, c, task)
	if seen := stub.seen(); len(seen) != 1 || seen[0] != "beta" {
		t.Fatalf("reattached turn models = %v, want [beta]", seen)
	}
	if !strings.Contains(res.Output, "gate says beta") {
		t.Fatalf("reattached reply = %q", res.Output)
	}
}
