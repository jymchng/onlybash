package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// S065-12: with session_wake the TUI submits no wake and follows the
// server's; without it, it wakes as before.
func TestBackgroundWakeFollowsServer(t *testing.T) {
	for _, capable := range []bool{true, false} {
		var submitted atomic.Int32
		wake := &core.Task{ID: "tsk_wake", SessionID: "ses_1", State: core.TaskRunning, Input: core.WakeShellInput,
			Metadata: map[string]string{core.MetaWake: core.WakeShell}, CreatedAt: time.Now()}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/v1/runtime/info":
				caps := []string{"sessions"}
				if capable {
					caps = append(caps, "session_wake")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"capabilities": caps})
			case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/tasks"):
				submitted.Add(1)
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"task_id":"tsk_own"}`))
			case r.URL.Path == "/v1/tasks":
				_ = json.NewEncoder(w).Encode(map[string]any{"tasks": []*core.Task{wake}})
			default:
				http.NotFound(w, r)
			}
		}))
		m := newModel(Options{Client: client.New(srv.URL), AgentID: "agt_1", SessionID: "ses_1"})
		m.sessionID = "ses_1"
		for _, msg := range drain(t, m.checkServerWakes()) {
			next, _ := m.Update(msg)
			m = next.(model)
		}
		if m.serverWakes != capable {
			t.Fatalf("serverWakes = %v", m.serverWakes)
		}
		code := 0
		ended := shellsMsg{shells: []client.Shell{{ID: "sh_1", Command: "make", State: "completed", Background: true, ExitCode: &code, WakeHeld: capable}}}
		drain(t, m.applyShells(ended))
		all := strings.Join(m.history, "")
		if !strings.Contains(all, "completed (exit code 0)") || strings.Contains(all, "with your next message") != capable {
			t.Fatalf("row: %q", all)
		}
		if capable {
			if submitted.Load() != 0 || m.running {
				t.Fatal("the TUI submitted a wake although the server does")
			}
			m.agentWake = true
			for _, msg := range drain(t, m.wakeForAgents()) {
				if in, ok := msg.(inboxMsg); ok {
					m.applyInbox(in.task)
				}
			}
			if submitted.Load() != 0 || m.taskID != "tsk_wake" || !m.running {
				t.Fatalf("the server's wake is not followed: task %q", m.taskID)
			}
			if strings.Contains(strings.Join(m.history, ""), core.WakeShellInput) {
				t.Fatal("the wake's input is shown as a prompt")
			}
		} else if submitted.Load() != 1 || !m.running {
			t.Fatalf("an older server needs the TUI's wake: %d submitted", submitted.Load())
		}
		srv.Close()
	}
}

func TestCallInTheBackground(t *testing.T) {
	m := newModel(Options{AgentID: "agt_1", SessionID: "ses_1"})
	m.sessionID = "ses_1"
	call := client.Shell{ID: "sh_1", Command: `mcp__web__shot {"url":"a"}`, Description: "web - shot", MCP: true, State: "running", Background: true}
	m.applyShells(shellsMsg{shells: []client.Shell{call}})
	if got := shellsLabel(len(m.backgroundShells()), 0, m.runningRuns(), m.runningCalls(), 0); got != "1 MCP call" {
		t.Errorf("the footer says %q", got)
	}
	m.bg = &bgSheet{detail: "sh_1"}
	if got := m.renderBackgroundSheet(80); !strings.Contains(got, "web - shot") || !strings.Contains(got, "MCP call") {
		t.Errorf("%q", got)
	}
	code := 1
	call.State, call.ExitCode = "failed", &code
	m.applyShells(shellsMsg{shells: []client.Shell{call}})
	if got := strings.Join(m.history, ""); !strings.Contains(got, `MCP call "web - shot" failed`) || strings.Contains(got, "exit code") {
		t.Errorf("%q", got)
	}
}
