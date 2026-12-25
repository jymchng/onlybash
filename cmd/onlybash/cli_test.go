package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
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
	if code != exitUsage || !strings.Contains(errOut, "onlybash: unknown option --frobnicate (`onlybash --help` lists the options)\n") || strings.Count(errOut, "\n") != 1 || strings.Contains(errOut, "usage") {
		t.Fatalf("code %d err %q", code, errOut)
	}
}

func TestCLIOptionProblems(t *testing.T) {
	t.Parallel()
	for want, args := range map[string][]string{
		`onlybash: invalid value "/no/such" for --add-dir: /no/such is not a folder`:                       {"-p", "--add-dir", "/no/such", "hi"},
		"onlybash: a value is missing after --model (`onlybash --help` lists the options)":                 {"-p", "--model"},
		"onlybash: unknown option --frob (`onlybash --help` lists the options)":                            {"agent", "list", "--frob"},
		"onlybash: unknown option --agnts; did you mean --agents? (`onlybash --help` lists the options)":   {"--agnts", "{}"},
		"onlybash: unknown option --verbos; did you mean --verbose? (`onlybash --help` lists the options)": {"-p", "-verbos", "hi"},
		"onlybash: unknown option --limt; did you mean --limit? (`onlybash --help` lists the options)":     {"agent", "list", "--limt=3"},
	} {
		if code, _, errOut := run(args...); code != exitUsage || errOut != want+"\n" {
			t.Errorf("%v: %d %q", args, code, errOut)
		}
	}
	if code, _, errOut := run("agent", "list", "-h"); code != exitOK || !strings.Contains(errOut, "usage: onlybash agent list") || !strings.Contains(errOut, "-limit") {
		t.Errorf("-h: %d %q", code, errOut)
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
	var cancelled, paused, ended, looped int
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
		case "GET /v1/schedules": // of the four only the first is this session's next turn of a loop
			_, _ = io.WriteString(w, `{"schedules":[{"id":"sch_loop","session_id":"ses_target","reminder":"wake"},{"id":"sch_set","session_id":"ses_target","reminder":"set"},{"id":"sch_other","session_id":"ses_other","reminder":"wake"},{"id":"sch_own","session_id":"ses_target"}]}`)
		case "DELETE /v1/schedules/sch_loop":
			looped++
			w.WriteHeader(http.StatusNoContent)
		case "POST /v1/sessions/ses_target/hooks": // its SessionEnd hooks
			ended++
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if code, _, errOut := run("--server", srv.URL, "stop", "ses_target"); code != 0 || cancelled != 1 || paused != 1 || ended != 1 || looped != 1 {
		t.Fatalf("exit %d, cancellations %d, pauses %d, ends %d, loops %d: %s", code, cancelled, paused, ended, looped, errOut)
	}
	if code, _, errOut := run("kill", "missing", "--server", srv.URL); code != exitError || !strings.Contains(errOut, "no session matching") || cancelled != 1 || paused != 1 {
		t.Fatalf("missing session: %d %s", code, errOut)
	}
	if code, _, _ := run("kill"); code != exitUsage {
		t.Fatalf("kill without ID: %d", code)
	}
}

// autoAgentAPI is a stateful /v1/agents for the ephemeral-agent tests: it
// stores agents, filters like the server (repeated label, auto, name, limit)
// and counts creations.
type autoAgentAPI struct {
	mu      sync.Mutex
	agents  map[string]*core.Agent
	next    int
	creates int
	base    time.Time
}

func newAutoAgentAPI(t *testing.T) (*autoAgentAPI, *httptest.Server) {
	t.Helper()
	a := &autoAgentAPI{agents: map[string]*core.Agent{}, base: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/agents", a.handleAgents)
	mux.HandleFunc("/v1/agents/", a.handleAgent)
	for _, path := range []string{"/v1/sessions", "/v1/tasks"} {
		p := path
		mux.HandleFunc(p, func(w http.ResponseWriter, r *http.Request) {
			kind := strings.TrimPrefix(p, "/v1/")
			_, _ = w.Write([]byte(`{"` + kind + `":[]}`))
		})
	}
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return a, srv
}

func (a *autoAgentAPI) add(ag *core.Agent) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.agents[ag.ID] = ag
}

func (a *autoAgentAPI) snapshot() []*core.Agent {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]*core.Agent, 0, len(a.agents))
	for _, ag := range a.agents {
		out = append(out, ag)
	}
	return out
}

func (a *autoAgentAPI) created() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.creates
}

func (a *autoAgentAPI) handleAgents(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch r.Method {
	case http.MethodGet:
		q := r.URL.Query()
		var labels []string
		for _, l := range q["label"] {
			k, v, ok := strings.Cut(l, "=")
			if ok {
				labels = append(labels, k+"\x00"+v)
			}
		}
		var out []*core.Agent
		for _, ag := range a.agents {
			match := true
			for _, l := range labels {
				k, v, _ := strings.Cut(l, "\x00")
				if ag.Labels[k] != v {
					match = false
				}
			}
			if !match || (q.Get("name") != "" && ag.Name != q.Get("name")) {
				continue
			}
			if q.Get("auto") == "false" && ag.Labels["auto"] == "true" {
				continue
			}
			out = append(out, ag)
		}
		sort.Slice(out, func(i, j int) bool {
			if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
				return out[i].CreatedAt.Before(out[j].CreatedAt)
			}
			return out[i].ID < out[j].ID
		})
		if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && len(out) > n {
			out = out[:n]
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"agents": out})
	case http.MethodPost:
		var in struct {
			Name     string            `json:"name"`
			Model    string            `json:"model"`
			Provider string            `json:"provider"`
			Runtime  string            `json:"runtime"`
			Labels   map[string]string `json:"labels"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		a.next++
		a.creates++
		ag := &core.Agent{
			ID: fmt.Sprintf("agt_auto_%03d", a.next), Name: in.Name, Model: in.Model,
			Provider: in.Provider, Runtime: in.Runtime, Labels: in.Labels,
			CreatedAt: a.base.Add(time.Duration(a.next) * time.Millisecond), Version: 1,
		}
		a.agents[ag.ID] = ag
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(ag)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (a *autoAgentAPI) handleAgent(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/v1/agents/")
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Method == http.MethodDelete {
		if _, ok := a.agents[id]; !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"agent not found"}}`))
			return
		}
		delete(a.agents, id)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	ag, ok := a.agents[id]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"agent not found"}}`))
		return
	}
	_ = json.NewEncoder(w).Encode(ag)
}

// TestEnsureAgentReusesOne is S35-1: launches with the same provider/model
// share one auto CLI agent (100 sequential launches create one, not 100).
func TestEnsureAgentReusesOne(t *testing.T) {
	t.Parallel()
	reg, srv := newAutoAgentAPI(t)
	c := client.New(srv.URL)
	ctx := context.Background()
	first, err := ensureAgent(ctx, c, "", "model-1", "prov-1", "autonomous")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 99; i++ {
		id, err := ensureAgent(ctx, c, "", "model-1", "prov-1", "autonomous")
		if err != nil {
			t.Fatalf("launch %d: %v", i+2, err)
		}
		if id != first {
			t.Fatalf("launch %d used agent %s, want %s", i+2, id, first)
		}
	}
	if n := reg.created(); n != 1 {
		t.Fatalf("created %d agents over 100 launches, want 1", n)
	}
	agents := reg.snapshot()
	if len(agents) != 1 || agents[0].Labels["auto"] != "true" || agents[0].Labels["auto_kind"] != "cli" {
		t.Fatalf("agents = %+v, want one labelled auto CLI agent", agents)
	}

	// A different model is a different configuration: it gets its own agent.
	other, err := ensureAgent(ctx, c, "", "model-2", "prov-1", "autonomous")
	if err != nil {
		t.Fatal(err)
	}
	if other == first {
		t.Fatalf("model-2 reused model-1's agent %s", first)
	}
	if n := reg.created(); n != 2 {
		t.Fatalf("created %d agents after a second model, want 2", n)
	}
}

// TestEnsureAgentConcurrent is S35-2: 20 concurrent launches all return a
// usable id, never an error, and leave exactly one auto CLI agent.
func TestEnsureAgentConcurrent(t *testing.T) {
	t.Parallel()
	reg, srv := newAutoAgentAPI(t)
	c := client.New(srv.URL)
	ctx := context.Background()
	const runs = 20
	ids := make([]string, runs)
	errs := make([]error, runs)
	var wg sync.WaitGroup
	for i := 0; i < runs; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ids[i], errs[i] = ensureAgent(ctx, c, "", "model-1", "prov-1", "autonomous")
		}(i)
	}
	wg.Wait()
	for i := range ids {
		if errs[i] != nil {
			t.Fatalf("run %d: %v", i, errs[i])
		}
		if _, err := c.GetAgent(ctx, ids[i]); err != nil {
			t.Fatalf("run %d returned unusable id %s: %v", i, ids[i], err)
		}
	}
	var auto []*core.Agent
	for _, ag := range reg.snapshot() {
		if ag.Labels["auto"] == "true" && ag.Labels["auto_kind"] == "cli" {
			auto = append(auto, ag)
		}
	}
	if len(auto) != 1 {
		t.Fatalf("auto CLI agents = %d, want exactly 1", len(auto))
	}
}

// TestAgentListHidesAutoByDefault is S35-5: agent list hides auto-created
// agents, and --all (also with --json) restores them.
func TestAgentListHidesAutoByDefault(t *testing.T) {
	t.Parallel()
	reg, srv := newAutoAgentAPI(t)
	reg.add(&core.Agent{ID: "agt_user", Name: "person", Model: "m", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
	reg.add(&core.Agent{ID: "agt_auto", Name: "onlybash-cli", Model: "m", Labels: map[string]string{"auto": "true", "auto_kind": "cli"},
		CreatedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)})

	code, out, errOut := run("agent", "list", "--server", srv.URL)
	if code != exitOK {
		t.Fatalf("code %d err %q", code, errOut)
	}
	if strings.Contains(out, "agt_auto") || !strings.Contains(out, "agt_user") {
		t.Fatalf("default list = %q, want only the hand-made agent", out)
	}

	code, out, _ = run("agent", "list", "--server", srv.URL, "--all")
	if code != exitOK || !strings.Contains(out, "agt_auto") || !strings.Contains(out, "agt_user") {
		t.Fatalf("--all list = %q, want both agents", out)
	}

	code, out, _ = run("agent", "list", "--server", srv.URL, "--json")
	if code != exitOK || strings.Contains(out, "agt_auto") || !strings.Contains(out, "agt_user") {
		t.Fatalf("default JSON = %q, want only the hand-made agent", out)
	}
	code, out, _ = run("agent", "list", "--server", srv.URL, "--json", "--all")
	if code != exitOK || !strings.Contains(out, "agt_auto") {
		t.Fatalf("--all JSON = %q, want the auto agent too", out)
	}
}
