package telemetry

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/telemetry/telemetrytest"
)

// events are the variables that turn events on, and more.
func events(url string, more ...string) Lookup {
	return env(append(more, "ONLYBASH_ENABLE_TELEMETRY", "1", "OTEL_LOGS_EXPORTER", "otlp", "OTEL_EXPORTER_OTLP_ENDPOINT", url)...)
}

// everything raises each event once, with a secret wherever a word of a
// person, a model, a tool or an error can be.
func everything(x *Exporter) {
	r := x.Run(About{Session: "ses_1", Prompt: "tsk_1"})
	r.Prompted("SECRET-PROMPT", false)
	r.Prompted("SECRET-PROMPT", true)
	r.Reply(Reply{Model: "m", Effort: "high", USD: 0.25, Usage: model.Usage{InputTokens: 10, OutputTokens: 5, CacheRead: 7, CacheWrite: 3}, Text: "SECRET-ANSWER", Took: 1500 * time.Millisecond})
	r.Reply(Reply{Model: "m", Query: MadeFor(For(context.Background(), "compact"))})
	r.RequestFailed("m", "", "", fmt.Errorf("http://SECRET-HOST: %w: SECRET-ERROR", model.ErrRateLimited), time.Second)
	bash := Call{ID: "c1", Tool: "Bash", Arguments: `{"command":"SECRET-COMMAND now","timeout_seconds":5}`, Mode: "manual"}
	r.Decided(bash, true, "user_temporary")
	r.Finished(bash, Outcome{Failed: true, Error: "SECRET-STDERR", Source: "user_temporary", Size: 12, Took: time.Second})
	mcp := Call{ID: "c2", Server: "SECRET-SERVER", ServerTool: "SECRET-TOOL", Arguments: `{"q":"SECRET-ARGUMENT"}`, Mode: "plan"}
	r.Decided(mcp, false, "user_reject")
	r.Finished(mcp, Outcome{Source: "config"})
	x.Run(About{Session: "ses_1", Subagent: true, Agent: "SECRET-AGENT", ID: "ses_2", Prompt: "tsk_1"}).Reply(Reply{Model: "m"})
	r.ModeChanged("manual", "plan")
	r.ModeChanged("manual", "manual") // no change
	r.Compacted(true, false, time.Second, 1000, 100)
	r.Compacted(false, true, time.Second, 0, 0)
}

func TestEventsArrive(t *testing.T) {
	for _, protocol := range []string{"http/protobuf", "http/json"} {
		t.Run(protocol, func(t *testing.T) {
			c := telemetrytest.New(t)
			x, _ := start(t, events(c.URL, "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL", protocol, "OTEL_EXPORTER_OTLP_LOGS_HEADERS", "X-Key=k"))
			everything(x)
			x.Close()
			if r := c.Requests(); len(r) != 1 || r[0].Path != "/v1/logs" || r[0].Header.Get("X-Key") != "k" {
				t.Fatalf("%d requests", len(r))
			}
			want := []map[string]any{
				{"event.name": "user_prompt", "prompt_length": 13, "prompt": redacted, "prompt_text": redacted, "delivery.mode": nil},
				{"event.name": "user_prompt", "delivery.mode": "mid_turn"},
				{"event.name": "api_request", "model": "m", "cost_usd": 0.25, "cost_usd_micros": 250000, "duration_ms": 1500, "input_tokens": 10, "output_tokens": 5,
					"cache_read_tokens": 7, "cache_creation_tokens": 3, "speed": "normal", "effort": "high", "query_source": "repl_main_thread"},
				{"event.name": "assistant_response", "response": redacted, "response_length": 13, "model": "m", "query_source": "repl_main_thread"},
				{"event.name": "api_request", "query_source": "compact", "effort": nil},
				{"event.name": "api_error", "error": "rate limited", "duration_ms": 1000, "model": "m"},
				{"event.name": "tool_decision", "tool_name": "Bash", "tool_use_id": "c1", "decision": "accept", "source": "user_temporary", "tool_source": "builtin", "permission_mode": "default", "tool_parameters": nil},
				{"event.name": "tool_result", "tool_name": "Bash", "success": "false", "error_type": "ShellError", "error": nil, "decision_type": "accept", "decision_source": "user_temporary",
					"duration_ms": 1000, "tool_input_size_bytes": 52, "tool_result_size_bytes": 12, "tool_input": nil},
				{"event.name": "tool_decision", "tool_name": "mcp_tool", "tool_source": "mcp", "decision": "reject", "source": "user_reject", "permission_mode": "plan"},
				{"event.name": "tool_result", "tool_name": "mcp_tool", "success": "true", "error_type": nil},
				{"event.name": "api_request", "query_source": "custom", "agent.name": "custom", "agent_id": "ses_2"},
				{"event.name": "permission_mode_changed", "from_mode": "default", "to_mode": "plan"},
				{"event.name": "compaction", "trigger": "auto", "success": "true", "pre_tokens": 1000, "post_tokens": 100, "duration_ms": 1000},
				{"event.name": "compaction", "trigger": "manual", "success": "false"},
			}
			got := c.Events()
			if len(got) != len(want) {
				t.Fatalf("%d events, want %d", len(got), len(want))
			}
			uuid := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
			for i, w := range want {
				a := got[i].Attrs
				w["event.sequence"], w["session.id"], w["user.id"] = i, "ses_1", "u1"
				for k, v := range w {
					if have, ok := a[k]; ok != (v != nil) || ok && fmt.Sprint(have) != fmt.Sprint(v) {
						t.Errorf("event %d: %s is %v, want %v", i, k, have, v)
					}
				}
				if id := fmt.Sprint(a["prompt.id"]); !uuid.MatchString(id) || id != got[0].Attrs["prompt.id"] {
					t.Errorf("event %d: prompt.id %s", i, id)
				}
				if _, err := time.Parse(time.RFC3339, fmt.Sprint(a["event.timestamp"])); err != nil {
					t.Error(err)
				}
			}
			if s := c.Text(); strings.Contains(s, "SECRET") {
				t.Errorf("a text nobody asked for: %q", s)
			}
		})
	}
}

// Each variable lets out what it is documented for, and nothing else.
func TestTextsGoOutWhenAsked(t *testing.T) {
	all := []string{"PROMPT", "ANSWER", "COMMAND", "STDERR", "SERVER", "TOOL", "ARGUMENT", "AGENT", "ERROR", "HOST"}
	details := "COMMAND STDERR SERVER TOOL ARGUMENT AGENT"
	for _, c := range []struct {
		vars  []string
		shown string
		says  string
	}{
		{[]string{"OTEL_LOG_USER_PROMPTS", "1"}, "PROMPT ANSWER", "prompts, answers"},
		{[]string{"OTEL_LOG_USER_PROMPTS", "1", "OTEL_LOG_ASSISTANT_RESPONSES", "0"}, "PROMPT", "prompts"},
		{[]string{"OTEL_LOG_ASSISTANT_RESPONSES", "1"}, "ANSWER", "answers"},
		{[]string{"OTEL_LOG_TOOL_DETAILS", "1"}, details, "commands and tool arguments"},
		{[]string{"OTEL_LOG_USER_PROMPTS", "0", "OTEL_LOG_TOOL_DETAILS", "false"}, "", ""},
	} {
		col := telemetrytest.New(t)
		x, _ := start(t, events(col.URL, c.vars...))
		if s := x.cfg.Summary(); c.says != "" && !strings.Contains(s, "(with the text of "+c.says+")") || c.says == "" && strings.Contains(s, "text") {
			t.Errorf("%v: %s", c.vars, s)
		}
		everything(x)
		x.Close()
		text := col.Text()
		for _, w := range all {
			if got := strings.Contains(text, "SECRET-"+w); got != strings.Contains(" "+c.shown+" ", " "+w+" ") {
				t.Errorf("%v: %s goes out: %v", c.vars, w, got)
			}
		}
	}
}

// Metrics alone send no events, and events no metrics.
func TestSignalsAreApart(t *testing.T) {
	for path, get := range map[string]func(string, ...string) Lookup{"/v1/metrics": on, "/v1/logs": events} {
		c := telemetrytest.New(t)
		x, _ := start(t, get(c.URL))
		everything(x)
		x.Close()
		for _, r := range c.Requests() {
			if r.Path != path {
				t.Errorf("%s got something too", r.Path)
			}
		}
		if len(c.Requests()) != 1 {
			t.Errorf("%s: %d requests", path, len(c.Requests()))
		}
	}
}

func TestLongTextsAreCut(t *testing.T) {
	c := telemetrytest.New(t)
	x, _ := start(t, events(c.URL, "OTEL_LOG_USER_PROMPTS", "1", "OTEL_LOG_TOOL_DETAILS", "1", "ONLYBASH_OTEL_CONTENT_MAX_LENGTH", "5"))
	r := x.Run(About{})
	r.Prompted("ab😀cd", false) // the smiley is two units
	x.Close()
	if a := c.Events()[0].Attrs; a["prompt"] != "ab😀c" || fmt.Sprint(a["prompt_length"]) != "6" {
		t.Errorf("%v", a)
	}
	long := strings.Repeat("x", 3000)
	args := `{"a":"` + long + `"`
	for i := range 20 {
		args += fmt.Sprintf(`,"b%02d":"%s"`, i, long)
	}
	if s := shortened(args + "}"); len(s) > 4600 || !strings.Contains(s, "xxx…") {
		t.Errorf("%d: %.80s", len(s), s)
	}
	if s := shortened(`{"a":"half`); s != "" {
		t.Errorf("%q", s)
	}
}

// Events wait for a collector that is away, but not without end; what was left
// out is said.
func TestEventsWaitForTheCollector(t *testing.T) {
	c := telemetrytest.New(t)
	var mu sync.Mutex
	tries, away := 0, true
	c.Answer(func(w http.ResponseWriter, _ *http.Request) bool {
		mu.Lock()
		defer mu.Unlock()
		if tries++; away {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		return !away
	})
	x, log := start(t, events(c.URL, "OTEL_LOGS_EXPORT_INTERVAL", "10"))
	r := x.Run(About{})
	for range queueEvents + 100 {
		r.ModeChanged("manual", "plan")
	}
	eventually(t, "nobody tried", func() bool { mu.Lock(); defer mu.Unlock(); return tries > 1 })
	// A batch that is on its way does not count against the limit. The collector
	// comes back only after the last try has failed and the limit has been
	// applied to all of them, or fewer than 100 are left out.
	eventually(t, "the oldest were not left out", func() bool {
		x.mu.Lock()
		defer x.mu.Unlock()
		return x.dropped == 100
	})
	mu.Lock()
	away = false
	mu.Unlock()
	eventually(t, "the last did not come", func() bool {
		got := c.Events()
		return len(got) > 0 && fmt.Sprint(got[len(got)-1].Attrs["event.sequence"]) == fmt.Sprint(queueEvents+99)
	})
	x.Close()
	got := c.Events()
	if len(got) != queueEvents || fmt.Sprint(got[0].Attrs["event.sequence"]) != "100" {
		t.Errorf("%d events from %v", len(got), got[0].Attrs["event.sequence"])
	}
	for i := 1; i < len(got); i++ {
		if number(got[i]) != number(got[i-1])+1 {
			t.Fatalf("%v after %v", number(got[i]), number(got[i-1]))
		}
	}
	if !strings.Contains(log.String(), "events=100") {
		t.Errorf("not said: %s", log)
	}
}

func number(e telemetrytest.Event) (n int) {
	_, _ = fmt.Sscan(fmt.Sprint(e.Attrs["event.sequence"]), &n)
	return n
}

// An error's kind is told, never its text.
func TestErrorsWithoutText(t *testing.T) {
	c := telemetrytest.New(t)
	x, _ := start(t, events(c.URL, "OTEL_LOG_USER_PROMPTS", "1", "OTEL_LOG_TOOL_DETAILS", "1"))
	r := x.Run(About{})
	r.RequestFailed("m", "", "", errors.New("Post https://me:KEY@host/: KEY"), 0)
	r.RequestFailed("m", "", "", nil, 0)
	x.Close()
	if e := c.Events(); len(e) != 1 || e[0].Attrs["error"] != "the request failed" {
		t.Errorf("%v", e)
	}
}
