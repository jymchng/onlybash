package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// apiStub serves the subset of the Agent API used by the CLI tests.
func apiStub(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/agents", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{"agents":[{"id":"agt_1","name":"researcher","model":"m","execution":{"mode":"autonomous"},"created_at":"2026-12-10T10:00:00Z"}]}`))
		case http.MethodPost:
			var in map[string]any
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in["name"] == "" {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"code":"invalid","message":"name required"}}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"agt_new","name":"` + in["name"].(string) + `","version":1,"execution":{"mode":"guided","max_budget":5}}`))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	mux.HandleFunc("/v1/agents/agt_1", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"id":"agt_1","name":"researcher","model":"m","execution":{"mode":"autonomous"}}`))
	})
	mux.HandleFunc("/v1/agents/agt_new/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"task_id":"tsk_1","state":"CREATED"}`))
	})
	mux.HandleFunc("/v1/agents/agt_1/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"task_id":"tsk_1","state":"CREATED"}`))
	})
	mux.HandleFunc("/v1/tasks/tsk_1/events/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"type\":\"task.started\"}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"tool.start\",\"data\":{\"tool\":\"bash\",\"command\":\"rg foo\"}}\n\n"))
		_, _ = w.Write([]byte("data: {\"type\":\"task.completed\",\"data\":{\"tokens\":12400,\"cost_usd\":0.04}}\n\n"))
	})
	mux.HandleFunc("/v1/tasks/tsk_1/result", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"task_id":"tsk_1","state":"COMPLETED","output":"the answer"}`))
	})
	mux.HandleFunc("/v1/tasks/tsk_1", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"task_id":"tsk_1","agent_id":"agt_1","state":"COMPLETED","result":"the answer"}`))
	})
	mux.HandleFunc("/v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"sessions":[{"session_id":"ses_1","agent_id":"agt_1","status":"running"}]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func run(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := runCLI(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestCLIHelpIsUsage(t *testing.T) {
	t.Parallel()
	code, out, _ := run("help")
	if code != exitOK || !strings.Contains(out, "Usage:") || !strings.Contains(out, "config") {
		t.Fatalf("code %d out %q", code, out)
	}
}

func TestCLIVersion(t *testing.T) {
	t.Parallel()
	code, out, _ := run("version")
	if code != exitOK || !strings.Contains(out, "onlybash") {
		t.Fatalf("code %d out %q", code, out)
	}
}

func TestCLIUnknownOption(t *testing.T) {
	t.Parallel()
	code, _, errOut := run("--frobnicate")
	if code != exitUsage || !strings.Contains(errOut, "flag provided but not defined") {
		t.Fatalf("code %d err %q", code, errOut)
	}
}

func TestCLIServerSubcommandLinked(t *testing.T) {
	t.Parallel()
	// `server` must dispatch to the linked server entrypoint rather than
	// reporting "not linked". We point it at an invalid address so it fails
	// fast without binding anything.
	code, _, errOut := run("server", "--addr", "127.0.0.1:-1")
	if strings.Contains(errOut, "not linked") {
		t.Fatalf("server subcommand is not linked: %q", errOut)
	}
	if code == exitOK {
		t.Fatalf("expected a failure starting on an invalid address")
	}
}

func TestAgentListPlain(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("agent", "list", "--server", srv.URL)
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	for _, want := range []string{"ID", "agt_1", "researcher", "autonomous"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
}

func TestAgentListJSON(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("agent", "list", "--server", srv.URL, "--json")
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	var payload struct {
		Agents []struct{ ID string } `json:"agents"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode: %v (%q)", err, out)
	}
	if len(payload.Agents) != 1 || payload.Agents[0].ID != "agt_1" {
		t.Fatalf("unexpected payload %+v", payload)
	}
}

func TestAgentCreateRequiresName(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, _, errOut := run("agent", "create", "--server", srv.URL)
	if code != exitUsage || !strings.Contains(errOut, "--name is required") {
		t.Fatalf("code %d err %q", code, errOut)
	}
}

func TestAgentCreate(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("agent", "create", "--server", srv.URL, "--name", "planner", "--mode", "guided")
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	if !strings.Contains(out, "agt_new") || !strings.Contains(out, "guided") {
		t.Fatalf("out %q", out)
	}
}

func TestAgentCreateRejectsBadMode(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, _, errOut := run("agent", "create", "--server", srv.URL, "--name", "x", "--mode", "chaos")
	if code != exitUsage || !strings.Contains(errOut, "unknown autonomy mode") {
		t.Fatalf("code %d err %q", code, errOut)
	}
}

// agentCreateStub captures the execution config `agent create` sends.
func agentCreateStub(t *testing.T) (string, <-chan core.ExecutionConfig) {
	t.Helper()
	got := make(chan core.ExecutionConfig, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/agents" {
			http.NotFound(w, r)
			return
		}
		var in struct {
			Name      string               `json:"name"`
			Execution core.ExecutionConfig `json:"execution"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Errorf("decode create: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		got <- in.Execution
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "agt_new", "name": in.Name, "version": 1, "execution": in.Execution,
		})
	}))
	t.Cleanup(srv.Close)
	return srv.URL, got
}

func TestAgentCreateDefaultsExecutionUnlimited(t *testing.T) {
	t.Parallel()
	url, gotCh := agentCreateStub(t)
	code, out, errOut := run("agent", "create", "--server", url, "--name", "planner")
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	got := <-gotCh
	if got.MaxBudgetUSD != 0 || got.MaxRuntimeSec != 0 || got.MaxTurns != 0 || got.MaxTokens != 0 {
		t.Fatalf("omitted budget flags must leave the run unlimited: %+v", got)
	}
	if got.MaxToolOutput != 64*1024 {
		t.Fatalf("per-tool output cap lost: %+v", got)
	}
	if !strings.Contains(out, "max_budget=unlimited") {
		t.Fatalf("out %q", out)
	}
}

func TestAgentCreateExplicitLimits(t *testing.T) {
	t.Parallel()
	url, gotCh := agentCreateStub(t)
	code, out, errOut := run("agent", "create", "--server", url, "--name", "planner",
		"--max-budget", "2.5", "--max-runtime", "900")
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	got := <-gotCh
	if got.MaxBudgetUSD != 2.5 || got.MaxRuntimeSec != 900 {
		t.Fatalf("explicit limits lost: %+v", got)
	}
	if !strings.Contains(out, "max_budget=$2.50") {
		t.Fatalf("out %q", out)
	}
}

func TestAgentDelete(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("agent", "delete", "--server", srv.URL, "agt_1")
	if code != exitOK || !strings.Contains(out, "deleted agent agt_1") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
}

func TestTaskSubmitUsesAgent(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("task", "submit", "--server", srv.URL, "--agent", "agt_1", "hello", "world")
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	if !strings.Contains(out, "tsk_1") {
		t.Fatalf("out %q", out)
	}
}

func TestTaskSubmitEphemeralAgent(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("task", "submit", "--server", srv.URL, "--model", "m", "do work")
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	if !strings.Contains(out, "tsk_1") {
		t.Fatalf("out %q", out)
	}
}

func TestTaskWatchStreams(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("task", "watch", "--server", srv.URL, "tsk_1")
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	if !strings.Contains(out, "tool.start") && !strings.Contains(out, "⏺ bash") {
		t.Fatalf("stream output missing tool line: %q", out)
	}
	// The final state is rendered in the Claude-Code style summary: a status
	// line, the answer under a bullet, and a cost line.
	for _, want := range []string{"Thought for", "● the answer", "✻ "} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in final summary: %q", want, out)
		}
	}
}

func TestTaskWatchJSON(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("task", "watch", "--server", srv.URL, "--json", "tsk_1")
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	if !strings.Contains(out, `"type":"tool.start"`) && !strings.Contains(out, `"type": "tool.start"`) {
		t.Fatalf("missing JSON event: %q", out)
	}
}

// S28-8: `onlybash run` survives a dropped stream. The first connection is
// hijacked after two events; the client resumes from the last sequence and
// the run still prints the result.
func TestRunSurvivesStreamDrop(t *testing.T) {
	var streams atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/agents/agt_1", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"agt_1","name":"researcher","model":"m","execution":{"mode":"autonomous"}}`)
	})
	mux.HandleFunc("/v1/agents/agt_1/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"task_id":"tsk_drop","state":"CREATED"}`)
	})
	mux.HandleFunc("/v1/tasks/tsk_drop/events/stream", func(w http.ResponseWriter, r *http.Request) {
		n := streams.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		if n == 1 {
			_, _ = io.WriteString(w, "id: 1\ndata: {\"seq\":1,\"type\":\"task.started\"}\n\n")
			_, _ = io.WriteString(w, "id: 2\ndata: {\"seq\":2,\"type\":\"tool.start\",\"data\":{\"tool\":\"bash\",\"command\":\"rg foo\"}}\n\n")
			fl.Flush()
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("server cannot hijack")
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		}
		if got := r.URL.Query().Get("after_seq"); got != "2" {
			t.Errorf("resume after_seq = %q, want 2", got)
		}
		_, _ = io.WriteString(w, "id: 3\ndata: {\"seq\":3,\"type\":\"task.completed\",\"data\":{\"output\":\"done\"}}\n\n")
		fl.Flush()
	})
	mux.HandleFunc("/v1/tasks/tsk_drop/result", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"task_id":"tsk_drop","state":"COMPLETED","output":"the answer"}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	code, out, errOut := run("run", "--server", srv.URL, "--agent", "agt_1", "hello")
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	if !strings.Contains(out, "the answer") {
		t.Fatalf("result missing from %q", out)
	}
	if streams.Load() < 2 {
		t.Fatalf("stream opened %d times, want a reconnect", streams.Load())
	}
}

func TestTaskResult(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("task", "result", "--server", srv.URL, "tsk_1")
	if code != exitOK || !strings.Contains(out, "the answer") {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
}

func TestSessionList(t *testing.T) {
	t.Parallel()
	srv := apiStub(t)
	code, out, errOut := run("session", "list", "--server", srv.URL)
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	if !strings.Contains(out, "ses_1") || !strings.Contains(out, "running") {
		t.Fatalf("out %q", out)
	}
}

func TestTaskSubmitRequiresPrompt(t *testing.T) {
	t.Parallel()
	code, _, errOut := run("task", "submit", "--agent", "agt_1")
	if code != exitUsage || !strings.Contains(errOut, "prompt is required") {
		t.Fatalf("code %d err %q", code, errOut)
	}
}

func TestTruncateRunes(t *testing.T) {
	t.Parallel()
	if got := truncateRunes("abcdef", 3); got != "abc…" {
		t.Fatalf("got %q", got)
	}
	if got := truncateRunes("abc", 10); got != "abc" {
		t.Fatalf("got %q", got)
	}
}

// --help on the daemon commands prints help and does nothing else (it
// used to stop or restart the daemon).
func TestCLIDaemonCommandsHelp(t *testing.T) {
	t.Parallel()
	for _, c := range []string{"status", "restart", "stop", "logs"} {
		code, out, _ := run(c, "--help")
		if code != exitOK || !strings.HasPrefix(out, "usage: onlybash "+c) {
			t.Fatalf("%s --help: code %d out %q", c, code, out)
		}
	}
}

func TestRootPrintUsesPositionalPrompt(t *testing.T) {
	server := apiStub(t)
	for _, args := range [][]string{
		{"--server", server.URL, "hello", "-p", "--agent", "agt_1"},
		{"--print", "--agent=agt_1", "--server", server.URL, "--", "-v"},
		{"--model", "m", "hello", "--server", server.URL, "--agent", "agt_1"},
	} {
		code, out, errOut := run(args...)
		if code != 0 || out != "the answer\n" {
			t.Fatalf("args %v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
}

func TestStopSessionTargetsOnlyItsActiveTask(t *testing.T) {
	var cancelled, paused int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/sessions":
			_, _ = io.WriteString(w, `{"sessions":[{"session_id":"ses_target"}]}`)
		case "GET /v1/tasks":
			if r.URL.Query().Get("session_id") != "ses_target" {
				t.Error("missing session filter")
			}
			_, _ = io.WriteString(w, `{"tasks":[{"session_id":"ses_target","task_id":"tsk_done","state":"COMPLETED"},{"session_id":"ses_other","task_id":"tsk_other","state":"RUNNING"},{"session_id":"ses_target","task_id":"tsk_active","state":"RUNNING"}]}`)
		case "POST /v1/tasks/tsk_active/cancel":
			cancelled++
		case "POST /v1/sessions/ses_target/pause":
			paused++
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if code, _, errOut := run("--server", srv.URL, "stop", "ses_target"); code != 0 || cancelled != 1 || paused != 1 {
		t.Fatalf("exit %d, cancellations %d, pauses %d: %s", code, cancelled, paused, errOut)
	}
	if code, _, errOut := run("kill", "missing", "--server", srv.URL); code != exitError || !strings.Contains(errOut, "no session matching") || cancelled != 1 || paused != 1 {
		t.Fatalf("missing session: %d %s", code, errOut)
	}
	if code, _, _ := run("kill"); code != exitUsage {
		t.Fatalf("kill without ID: %d", code)
	}
}
