package server

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/telemetry/telemetrytest"
)

// telemetryServer is a server whose model writes a file, runs a command and
// has a subagent look, each with a word in it that must not leave the machine.
func telemetryServer(t *testing.T, vars map[string]string) (*Server, func()) {
	t.Helper()
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	for _, k := range []string{"ONLYBASH_ENABLE_TELEMETRY", "OTEL_METRICS_EXPORTER", "OTEL_LOGS_EXPORTER", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT", "OTEL_EXPORTER_OTLP_HEADERS",
		"OTEL_LOG_USER_PROMPTS", "OTEL_LOG_ASSISTANT_RESPONSES", "OTEL_LOG_TOOL_DETAILS"} {
		t.Setenv(k, vars[k])
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	usage := model.Usage{InputTokens: 100, OutputTokens: 10}
	fake := model.NewFake([]model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"printf 'SECRETTEXT\\nb\\n' > SECRETNAME.go; rm old"}`}}, Usage: usage},
		{ToolCalls: []model.ToolCall{{ID: "c2", Name: "bash", Arguments: `{"command":"echo SECRETCOMMAND"}`}}, Usage: usage},
		{ToolCalls: []model.ToolCall{{ID: "c3", Name: "task", Arguments: `{"agent_id":"agt_test","input":"SECRETTASK"}`}}, Usage: usage},
		{Text: "SECRETANSWER", Usage: usage},
		{Text: "SECRETANSWER", Usage: usage},
		{Text: `{"met":false,"reason":"no"}`, Usage: usage},
	})
	cfg.Provider, cfg.Model, cfg.Executor, cfg.DataDir = "fake", "fake-1", "local", t.TempDir()
	cfg.MachineID, cfg.Transport, cfg.LeaseTTL = "machine-test", "memory", 30*time.Second
	srv, err := New(context.Background(), cfg, Options{Version: "test", Provider: fake})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, func() {
		t.Helper()
		_, task := seedAgentAndTask(t, srv, "SECRETPROMPT")
		project := t.TempDir() + "/SECRETFOLDER"
		if err := os.Mkdir(project, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(project+"/old", []byte("1\n2\n3\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("git", "-C", project, "init", "-q").CombinedOutput(); err != nil {
			t.Skipf("no git: %s", out)
		}
		task.Metadata = map[string]string{ProjectDirKey: project}
		if err := srv.Store.UpdateTask(context.Background(), task, task.Version); err != nil {
			t.Fatal(err)
		}
		if err := srv.executor.Run(context.Background(), task.ID); err != nil {
			t.Fatal(err)
		}
		waitTask(t, srv, onlyChild(t, srv.Store, task.ID))
		done := waitTask(t, srv, task.ID)
		if _, err := srv.executor.CheckGoal(context.Background(), done.SessionID, "SECRETGOAL"); err != nil {
			t.Fatal(err)
		}
	}
}

// A whole turn, as the collector sees it: the numbers, and none of the words.
func TestTelemetryOfATurn(t *testing.T) {
	c := telemetrytest.New(t)
	srv, run := telemetryServer(t, map[string]string{"ONLYBASH_ENABLE_TELEMETRY": "1", "OTEL_METRICS_EXPORTER": "otlp", "OTEL_EXPORTER_OTLP_ENDPOINT": c.URL,
		"OTEL_EXPORTER_OTLP_HEADERS": "Authorization=Bearer SECRETKEY"})
	run()
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	const tokens = "claude_code.token.usage"
	for _, w := range []struct {
		want   float64
		metric string
		with   []string
	}{
		{1, "claude_code.session.count", []string{"start_type", "fresh"}},
		{400, tokens, []string{"type", "input", "query_source", "main", "model", "fake-1"}},
		{100, tokens, []string{"type", "input", "query_source", "subagent"}},
		{100, tokens, []string{"type", "input", "query_source", "auxiliary"}},
		{60, tokens, []string{"type", "output"}},
		{2, "claude_code.lines_of_code.count", []string{"type", "added"}},
		{3, "claude_code.lines_of_code.count", []string{"type", "removed", "model", "fake-1"}},
	} {
		if got := c.Sum(w.metric, w.with...); got != w.want {
			t.Errorf("%s %v: %v, want %v", w.metric, w.with, got, w.want)
		}
	}
	if c.Sum("claude_code.active_time.total", "type", "cli") <= 0 {
		t.Error("no active time")
	}
	sessions := map[any]bool{}
	for _, p := range c.Points() {
		sessions[p.Attrs["session.id"]] = true
	}
	if len(sessions) != 1 {
		t.Errorf("a subagent has a session of its own: %v", sessions)
	}
	if s := c.Text(); strings.Contains(s, "SECRET") {
		t.Errorf("it says more than numbers: %q", s)
	}
	if e := srv.Exports(); e != "metrics to "+c.URL {
		t.Errorf("exports %q", e)
	}
}

// Without the variable that turns it on nothing is sent, whatever the others
// say, and no id is made.
func TestNoTelemetryUnlessAsked(t *testing.T) {
	c := telemetrytest.New(t)
	srv, run := telemetryServer(t, map[string]string{"OTEL_METRICS_EXPORTER": "otlp", "OTEL_EXPORTER_OTLP_ENDPOINT": c.URL})
	run()
	_ = srv.Close()
	if len(c.Requests()) > 0 || srv.telemetry != nil || fileExists(config.Home()+"/telemetry-id") {
		t.Errorf("%d requests", len(c.Requests()))
	}
}

// A collector that never answers costs a turn nothing.
func TestTurnDoesNotWaitForCollector(t *testing.T) {
	free := make(chan struct{})
	defer close(free)
	c := telemetrytest.New(t)
	c.Answer(func(http.ResponseWriter, *http.Request) bool { <-free; return false })
	t.Setenv("OTEL_METRIC_EXPORT_INTERVAL", "10")
	t.Setenv("ONLYBASH_OTEL_SHUTDOWN_TIMEOUT_MS", "200")
	srv, run := telemetryServer(t, map[string]string{"ONLYBASH_ENABLE_TELEMETRY": "1", "OTEL_METRICS_EXPORTER": "otlp", "OTEL_EXPORTER_OTLP_ENDPOINT": c.URL})
	run() // it would fail after its own time limit
	_ = srv.Close()
}

// The events of a whole turn. Without the documented variables they hold no
// word of the person's, the model's or the tools'; with them they do.
func TestEventsOfATurn(t *testing.T) {
	for _, c := range []struct {
		name  string
		vars  []string
		shown []string
	}{
		{"numbers only", nil, nil},
		{"prompts and answers", []string{"OTEL_LOG_USER_PROMPTS"}, []string{"SECRETPROMPT", "SECRETANSWER"}},
		{"tool details", []string{"OTEL_LOG_TOOL_DETAILS"}, []string{"SECRETNAME", "SECRETTEXT", "SECRETCOMMAND", "SECRETTASK"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			col := telemetrytest.New(t)
			vars := map[string]string{"ONLYBASH_ENABLE_TELEMETRY": "1", "OTEL_LOGS_EXPORTER": "otlp", "OTEL_EXPORTER_OTLP_ENDPOINT": col.URL, "OTEL_EXPORTER_OTLP_HEADERS": "X-Key=SECRETKEY"}
			for _, v := range c.vars {
				vars[v] = "1"
			}
			srv, run := telemetryServer(t, vars)
			run()
			_ = srv.Close()
			count, prompts := map[string]int{}, map[any]bool{}
			for _, e := range col.Events() {
				count[e.Name]++
				if e.Attrs["query_source"] != "auxiliary" {
					prompts[e.Attrs["prompt.id"]] = true
				}
				if e.Name == "tool_decision" && (e.Attrs["decision"] != "accept" || e.Attrs["source"] != "config" || e.Attrs["tool_source"] != "builtin") {
					t.Errorf("%v", e.Attrs)
				}
			}
			if len(prompts) != 1 || prompts[nil] { // the subagent's too
				t.Errorf("prompt.id %v", prompts)
			}
			// Four of the conversation, one of the subagent, one for the goal and two of auto mode's check.
			want := map[string]int{"user_prompt": 1, "api_request": 8, "assistant_response": 2, "tool_decision": 3, "tool_result": 3}
			if !maps.Equal(count, want) {
				t.Errorf("events %v, want %v", count, want)
			}
			text := col.Text()
			for _, w := range []string{"SECRETPROMPT", "SECRETANSWER", "SECRETNAME", "SECRETTEXT", "SECRETCOMMAND", "SECRETTASK", "SECRETFOLDER", "SECRETGOAL", "SECRETKEY"} {
				if strings.Contains(text, w) != slices.Contains(c.shown, w) {
					t.Errorf("%s is there: %v", w, strings.Contains(text, w))
				}
			}
		})
	}
}

// A mode that changes is an event; the first mode of a conversation is none.
func TestModeChangeIsAnEvent(t *testing.T) {
	col := telemetrytest.New(t)
	srv, run := telemetryServer(t, map[string]string{"ONLYBASH_ENABLE_TELEMETRY": "1", "OTEL_LOGS_EXPORTER": "otlp", "OTEL_EXPORTER_OTLP_ENDPOINT": col.URL})
	run()
	task, err := srv.Store.GetTask(context.Background(), "tsk_test")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []core.PermissionMode{core.PermManual, core.PermPlan, core.PermPlan, core.PermAcceptEdits} {
		if err := srv.modes.Set(task.SessionID, m); err != nil {
			t.Fatal(err)
		}
	}
	_ = srv.Close()
	var got []string
	for _, e := range col.Events() {
		if e.Name == "permission_mode_changed" {
			got = append(got, fmt.Sprint(e.Attrs["from_mode"], ">", e.Attrs["to_mode"]))
		}
	}
	if !slices.Equal(got, []string{"default>plan", "plan>acceptEdits"}) {
		t.Errorf("%q", got)
	}
}
