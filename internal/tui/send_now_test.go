package tui

// Send now (ctrl+x ctrl+s), after Claude Code 2.1.281+: it delivers queued
// prompts to the running turn at its next tool boundary instead of cancelling
// the turn. Prompts go to the session inbox (POST …/messages) and the
// foreground shell the turn waits on is moved to the background
// (POST /v1/tasks/{id}/background); nothing is cancelled.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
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

type sendNowLog struct {
	mu          sync.Mutex
	posts       []string // text of each POST …/messages, in order
	backgrounds []string // task id of each POST …/background
	cancels     []string // task id of each POST …/cancel
	refuse      bool
}

func (l *sendNowLog) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/sessions/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/messages") {
			raw, _ := io.ReadAll(r.Body)
			var body struct{ Text string }
			_ = json.Unmarshal(raw, &body)
			l.mu.Lock()
			l.posts = append(l.posts, body.Text)
			refuse := l.refuse
			l.mu.Unlock()
			if refuse {
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":{"code":"conflict","message":"no turn"}}`))
				return
			}
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"queued"}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/v1/tasks/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(strings.TrimSuffix(r.URL.Path, "/background"), "/v1/tasks/")
		switch {
		case strings.HasSuffix(r.URL.Path, "/background"):
			l.mu.Lock()
			l.backgrounds = append(l.backgrounds, id)
			l.mu.Unlock()
			_, _ = w.Write([]byte(`{"backgrounded":1}`))
		case strings.HasSuffix(r.URL.Path, "/cancel"):
			l.mu.Lock()
			l.cancels = append(l.cancels, id)
			l.mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	})
	return mux
}

func newSendNowModel(t *testing.T, l *sendNowLog) model {
	t.Helper()
	srv := httptest.NewServer(l.handler())
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	m.startTurn()
	m.taskID, m.sessionID = "tsk_live", "ses_live"
	return m
}

// TestSendNowSteersWithoutCancelling: ctrl+x ctrl+s posts every queued
// prompt to the running turn and backgrounds the foreground shell; CancelTask
// is never called, the turn stays running, and the prompts join the
// conversation when the turn reads them.
func TestSendNowSteersWithoutCancelling(t *testing.T) {
	t.Parallel()
	var l sendNowLog
	m := newSendNowModel(t, &l)
	m.fgShell = "call_1"
	m.queued = []string{"use bun", "and update the lockfile"}
	m.input.SetValue("")
	next, _ := m.Update(keyMsg("ctrl+x"))
	m = next.(model)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(model)
	if cmd == nil {
		t.Fatal("send now produced no command")
	}
	m = run(t, m, cmd)
	l.mu.Lock()
	posts, bgs, cancels := append([]string(nil), l.posts...), append([]string(nil), l.backgrounds...), append([]string(nil), l.cancels...)
	l.mu.Unlock()
	if len(cancels) != 0 {
		t.Fatalf("send now cancelled the task: %v", cancels)
	}
	if len(posts) != 2 || posts[0] != "use bun" || posts[1] != "and update the lockfile" {
		t.Fatalf("posts %v", posts)
	}
	if len(bgs) != 1 || bgs[0] != "tsk_live" {
		t.Fatalf("backgrounds %v", bgs)
	}
	if !m.running {
		t.Fatal("send now must leave the turn running")
	}
	if len(m.queued) != 0 || len(m.posted) != 2 {
		t.Fatalf("queue %q posted %v", m.queued, m.posted)
	}
	if m.fgShell != "" {
		t.Fatal("the foreground shell should be moved to the background")
	}
	if strings.Contains(strings.Join(m.history, ""), "■ Interrupted") {
		t.Fatal("send now drew a cancellation")
	}
	// The turn reads the messages at its tool boundary.
	ids := []any{m.posted[0].id, m.posted[1].id}
	texts := []any{"use bun", "and update the lockfile"}
	next, _ = m.Update(eventMsg{ev: &core.Event{TaskID: "tsk_live", SessionID: "ses_live", Type: "user.message",
		Data: map[string]any{"ids": ids, "texts": texts}}})
	m = next.(model)
	if len(m.posted) != 0 {
		t.Fatalf("posted not cleared: %v", m.posted)
	}
	body := stripANSI(strings.Join(m.history, ""))
	if !strings.Contains(body, "use bun") || !strings.Contains(body, "and update the lockfile") {
		t.Fatalf("messages missing from conversation:\n%s", body)
	}
}

// TestSendNowKeepsCommandsQueued: slash commands and ! lines still wait for
// the turn to end; only prompts are steered. A refused post returns to its
// place in the queue.
func TestSendNowKeepsCommandsQueued(t *testing.T) {
	t.Parallel()
	var l sendNowLog
	m := newSendNowModel(t, &l)
	m.queued = []string{"/compact", "now", "!echo hi"}
	m.input.SetValue("")
	next, _ := m.Update(keyMsg("ctrl+x"))
	m = next.(model)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(model)
	m = run(t, m, cmd)
	l.mu.Lock()
	cancels := append([]string(nil), l.cancels...)
	posts := append([]string(nil), l.posts...)
	l.mu.Unlock()
	if len(cancels) != 0 {
		t.Fatalf("send now cancelled the task: %v", cancels)
	}
	if len(posts) != 1 || posts[0] != "now" {
		t.Fatalf("only the prompt is steered, got %v", posts)
	}
	if len(m.queued) != 2 || m.queued[0] != "/compact" || m.queued[1] != "!echo hi" {
		t.Fatalf("queued %q", m.queued)
	}
	if got := m.queuedTexts(); len(got) != 3 || got[0] != "/compact" || got[1] != "now" || got[2] != "!echo hi" {
		t.Fatalf("block order %q", got)
	}
	// The turn reads "now": only the command and shell line remain.
	id := m.posted[0].id
	next, _ = m.Update(eventMsg{ev: &core.Event{TaskID: "tsk_live", SessionID: "ses_live", Type: "user.message",
		Data: map[string]any{"ids": []any{id}, "texts": []any{"now"}}}})
	m = next.(model)
	if got := m.queued; len(got) != 2 || got[0] != "/compact" || got[1] != "!echo hi" {
		t.Fatalf("queued after read %q", got)
	}

	// A post refused when the turn has ended goes back into the queue at its
	// original position.
	m.queued = []string{"/compact", "second"}
	l.mu.Lock()
	l.refuse = true
	l.mu.Unlock()
	next, _ = m.Update(keyMsg("ctrl+x"))
	m = next.(model)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(model)
	m = run(t, m, cmd)
	if got := m.queued; len(got) != 2 || got[0] != "/compact" || got[1] != "second" {
		t.Fatalf("refused post back in queue: %q (posted %v)", got, m.posted)
	}
}

// TestSendNowBeforeSessionKnown: a send-now pressed before the task and
// session ids are known waits for them, then steers once they arrive.
func TestSendNowBeforeSessionKnown(t *testing.T) {
	t.Parallel()
	var l sendNowLog
	srv := httptest.NewServer(l.handler())
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	m.startTurn()
	m.taskID = ""
	m.sessionID = ""
	m.queued = []string{"use bun"}
	next, _ := m.Update(keyMsg("ctrl+x"))
	m = next.(model)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(model)
	if cmd != nil || !m.steerPending {
		t.Fatalf("pending steer not armed: cmd=%v pending=%v", cmd != nil, m.steerPending)
	}
	next, _ = m.Update(turnStartedMsg{taskID: "tsk_live"})
	m = next.(model)
	l.mu.Lock()
	posts := append([]string(nil), l.posts...)
	l.mu.Unlock()
	if len(posts) != 0 {
		t.Fatalf("posted before the session was known: %v", posts)
	}
	next, cmd = m.Update(sessionLearnedMsg{taskID: "tsk_live", sessionID: "ses_live"})
	m = next.(model)
	if cmd == nil {
		t.Fatal("session learned but the pending steer did not run")
	}
	m = run(t, m, cmd)
	l.mu.Lock()
	posts = append([]string(nil), l.posts...)
	cancels := append([]string(nil), l.cancels...)
	l.mu.Unlock()
	if len(posts) != 1 || posts[0] != "use bun" || len(cancels) != 0 {
		t.Fatalf("posts %v cancels %v", posts, cancels)
	}
	if m.steerPending {
		t.Fatal("pending steer did not clear")
	}
}

// Viewing a live agent: send now backgrounds the child's running command
// (as Claude Code's subagent view does) and never cancels it.
func TestSendNowInAgentViewBackgroundsChild(t *testing.T) {
	t.Parallel()
	var l sendNowLog
	srv := httptest.NewServer(l.handler())
	t.Cleanup(srv.Close)
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	m.opts.Client = client.New(srv.URL)
	e := running("kid", "kid", "research")
	e.SessionID = "ses_kid"
	m.subagents = []subagentEntry{e}
	m.viewKey = "kid"
	m.viewEntry = &m.subagents[0]
	m.view = &agentView{replay: newAgentReplay(&m)}
	m.view.replay.m.running = true
	m.view.replay.m.fgShell = "call_child"
	m.view.replay.m.taskID = "tsk_child"
	m.addAgentPending("msg_1", "also check the tests")
	next, _ := m.Update(keyMsg("ctrl+x"))
	m = next.(model)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(model)
	if cmd == nil {
		t.Fatal("send now in the agent view produced no command")
	}
	m = run(t, m, cmd)
	l.mu.Lock()
	bgs, cancels := append([]string(nil), l.backgrounds...), append([]string(nil), l.cancels...)
	l.mu.Unlock()
	if len(cancels) != 0 {
		t.Fatalf("send now cancelled the child: %v", cancels)
	}
	if len(bgs) != 1 || bgs[0] != "tsk_child" {
		t.Fatalf("backgrounds %v", bgs)
	}
	if m.view.replay.m.fgShell != "" {
		t.Fatal("child foreground shell still set")
	}
}

// A turn waiting on a foreground shell: send now moves the shell to the
// background on the daemon (the inbox has the prompts first), so the tool
// returns "manually backgrounded", the turn goes on, and its next model call
// receives the queued prompt — the turn is neither cancelled nor its shell
// killed. This runs the TUI against a real server with a scripted model.
func TestSendNowToolBoundaryLive(t *testing.T) {
	// A model that first starts a long shell, then answers with what the
	// user sent while it ran.
	var mu sync.Mutex
	var requests []string
	scripted := http.NewServeMux()
	scripted.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list", "data": []map[string]any{{"id": "alpha"}},
		})
	})
	call := 0
	scripted.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Messages []map[string]any `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if last, _ := in.Messages[len(in.Messages)-1]["content"].(string); strings.Contains(last, `"call_to_judge"`) { // auto mode's judge
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "j", "object": "chat.completion", "created": 1, "model": "alpha",
				"choices": []map[string]any{{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": `{"decision":"allow"}`}}}})
			return
		}
		mu.Lock()
		call++
		n := call
		text := ""
		for _, m := range in.Messages {
			if c, _ := m["content"].(string); strings.Contains(c, "The user sent a new message") {
				text = c
			}
		}
		requests = append(requests, text)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "c1", "object": "chat.completion", "created": 1, "model": "alpha",
				"choices": []map[string]any{{
					"index": 0, "finish_reason": "tool_calls",
					"message": map[string]any{
						"role": "assistant", "content": "",
						"tool_calls": []map[string]any{{
							"id": "call_sleep", "type": "function",
							"function": map[string]any{"name": "bash", "arguments": `{"command":"sleep 600","description":"Wait a while"}`},
						}},
					},
				}},
				"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": 2, "total_tokens": 7},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "c2", "object": "chat.completion", "created": 1, "model": "alpha",
			"choices": []map[string]any{{
				"index": 0, "finish_reason": "stop",
				"message": map[string]any{"role": "assistant", "content": "saw: " + text},
			}},
			"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": 2, "total_tokens": 7},
		})
	})
	modelSrv := httptest.NewServer(scripted)
	t.Cleanup(modelSrv.Close)

	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	settings := `{
  "provider": "scripted",
  "model": "alpha",
  "providers": {
    "scripted": {"title": "Scripted", "api": "openai", "auth": "none", "baseUrl": "` + modelSrv.URL + `/v1"}
  }
}`
	if err := os.WriteFile(home+"/settings.json", []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	srv, err := server.New(context.Background(), cfg, server.Options{Version: "sendnow-test"})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
	})
	c := client.New(ts.URL)
	ag := gateAgent(t, c, "main", "alpha", "scripted")
	ws := t.TempDir()
	m := gateTUI(t, c, ag, ws)

	// Start a turn with a long foreground shell.
	m.input.SetValue("start the slow thing")
	next, cmd := m.Update(keyMsg("enter"))
	m = next.(model)
	m = run(t, m, cmd)
	if m.taskID == "" || !m.running {
		t.Fatalf("turn did not start: task=%q running=%v", m.taskID, m.running)
	}
	// Learn the session the way the TUI's learnSession command does.
	if m.sessionID == "" {
		m = run(t, m, m.learnSession(m.taskID))
	}
	// Feed the task's events to the TUI as its stream would, until the
	// foreground bash call is on screen (m.fgShell) and its shell is running.
	var lastSeq int64
	drain := func() {
		evs, err := c.Events(context.Background(), m.taskID, lastSeq)
		if err != nil {
			return
		}
		for _, ev := range evs {
			if ev.Seq > lastSeq {
				lastSeq = ev.Seq
			}
			next, _ := m.Update(eventMsg{ev: ev})
			m = next.(model)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		drain()
		if m.sessionID != "" && m.fgShell != "" {
			if shells, err := c.ListShells(context.Background(), m.sessionID); err == nil && len(shells) == 1 && shells[0].State == "running" && !shells[0].Background {
				break
			}
		}
		if time.Now().After(deadline) {
			task, _ := c.GetTask(context.Background(), m.taskID)
			shells, serr := c.ListShells(context.Background(), m.sessionID)
			t.Fatalf("foreground shell did not start: session=%q fgShell=%q task=%s shells=%v err=%v", m.sessionID, m.fgShell, task.State, shells, serr)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Queue a message while the shell runs, then send it now.
	m.input.SetValue("use bun")
	next, cmd = m.Update(keyMsg("enter"))
	m = next.(model)
	if cmd != nil {
		// The post must land in the inbox before send now backgrounds the
		// shell; the command returns at once, so run it to completion.
		m = run(t, m, cmd)
	}
	next, _ = m.Update(keyMsg("ctrl+x"))
	m = next.(model)
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(model)
	if cmd == nil {
		t.Fatal("send now produced no command")
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, bc := range msg {
			if bc == nil {
				continue
			}
			done := make(chan tea.Msg, 1)
			go func() { done <- bc() }()
			select {
			case got := <-done:
				if got != nil {
					next, _ := m.Update(got)
					m = next.(model)
				}
			case <-time.After(2 * time.Second):
				// A polling tick: leave it.
			}
		}
	default:
		if msg != nil {
			next, _ := m.Update(msg)
			m = next.(model)
		}
	}
	if m.fgShell != "" {
		t.Fatalf("send now left the foreground shell in place: %q", m.fgShell)
	}
	// The turn must complete (not cancel): drain until it is terminal.
	deadline = time.Now().Add(15 * time.Second)
	for {
		drain()
		task, terr := c.GetTask(context.Background(), m.taskID)
		if terr == nil && task.State.Terminal() {
			break
		}
		if time.Now().After(deadline) {
			shells, _ := c.ListShells(context.Background(), m.sessionID)
			t.Fatalf("turn did not finish after send now (state %+v, shells %+v)", task, shells)
		}
		time.Sleep(80 * time.Millisecond)
	}
	task, err := c.GetTask(context.Background(), m.taskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.State != core.TaskCompleted {
		t.Fatalf("turn state %s, want COMPLETED", task.State)
	}
	mu.Lock()
	seen := append([]string(nil), requests...)
	mu.Unlock()
	if len(seen) < 2 || !strings.Contains(seen[1], "use bun") {
		t.Fatalf("model never received the queued prompt: %v", seen)
	}
	// The shell is still running in the background, not killed.
	shells, err := c.ListShells(context.Background(), m.sessionID)
	if err != nil || len(shells) != 1 {
		t.Fatalf("shells %v err %v", shells, err)
	}
	if shells[0].State != "running" || !shells[0].Background {
		t.Fatalf("shell after send now: %+v", shells[0])
	}
	_ = c.KillShell(context.Background(), shells[0].ID)
}
