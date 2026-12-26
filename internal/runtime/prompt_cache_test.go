package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// PRD-044 S44-1/S44-2: the system prompt is byte-identical on every turn of
// a run that rewrites its todo list and spends budget; the volatile state
// rides on the newest message as a wire-only reminder, each earlier reminder
// is repeated on the same message so the request prefix never changes, and
// the transcript holds no reminder.
func TestSystemPromptStableAcrossTurns(t *testing.T) {
	t.Parallel()
	todos := func(status string) model.ToolCall {
		return call("t"+status, "todo_write", map[string]any{"todos": []map[string]any{
			{"content": "Fix the bug", "status": status, "activeForm": "Fixing the bug"},
		}})
	}
	run := newTestRun(t,
		toolTurn(todos("pending")),
		toolTurn(call("b1", "bash", map[string]any{"command": "true"})),
		toolTurn(todos("in_progress")),
		toolTurn(todos("completed")),
		textTurn("done", model.Usage{InputTokens: 10, OutputTokens: 5}),
	)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	run.script.mu.Lock()
	reqs := append([]model.Request(nil), run.script.requests...)
	run.script.mu.Unlock()
	if len(reqs) != 5 {
		t.Fatalf("requests %d", len(reqs))
	}
	for i, r := range reqs {
		if r.System != reqs[0].System {
			t.Fatalf("system prompt changed at turn %d", i+1)
		}
		if strings.Contains(r.System, "Remaining:") || strings.Contains(r.System, "## Task list") || strings.Contains(r.System, "Permission mode:") {
			t.Fatalf("system prompt carries volatile state:\n%s", r.System)
		}
		last := r.Messages[len(r.Messages)-1]
		if !strings.Contains(last.Reminder, "<system-reminder>") || !strings.Contains(last.Reminder, "Remaining:") {
			t.Fatalf("turn %d: newest message lacks the turn context: %q", i+1, last.Reminder)
		}
		// Every earlier request is a prefix of this one, reminders included.
		if i > 0 {
			prev := reqs[i-1].Messages
			for k := range prev {
				a, _ := json.Marshal(prev[k])
				b, _ := json.Marshal(r.Messages[k])
				if string(a) != string(b) {
					t.Fatalf("turn %d: message %d differs from the previous request:\n%s\n%s", i+1, k, a, b)
				}
			}
		}
	}
	if got := reqs[2].Messages[len(reqs[2].Messages)-1].Reminder; !strings.Contains(got, "[pending] Fix the bug") {
		t.Fatalf("turn 3 reminder lacks the list: %q", got)
	}
	if got := reqs[4].Messages[len(reqs[4].Messages)-1].Reminder; !strings.Contains(got, "[completed] Fix the bug") {
		t.Fatalf("last reminder lacks the updated list: %q", got)
	}
	data, err := os.ReadFile(run.cfg.TranscriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "system-reminder") {
		t.Fatalf("transcript holds the turn context")
	}
}

// A later run of the same session repeats the earlier reminders on the same
// messages (turn-context.json), so its first request still shares the
// previous run's prefix.
func TestTurnContextSurvivesRuns(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("first", model.Usage{InputTokens: 10, OutputTokens: 2}))
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	first := run.script.requests[0].Messages

	next := newTestRun(t, textTurn("second", model.Usage{}))
	next.cfg.Workspace = run.workdir
	next.cfg.Session = run.cfg.Session
	next.cfg.Task.SessionID = run.cfg.Session.ID
	next.cfg.TranscriptPath = run.cfg.TranscriptPath
	if _, err := next.engine.Run(context.Background(), next.cfg); err != nil {
		t.Fatal(err)
	}
	second := next.script.requests[0].Messages
	if len(second) <= len(first) {
		t.Fatalf("second run sent %d messages, first %d", len(second), len(first))
	}
	for k := range first {
		if first[k].Reminder != second[k].Reminder || first[k].Content != second[k].Content {
			t.Fatalf("message %d differs across runs: %+v vs %+v", k, first[k], second[k])
		}
	}
}

// PRD-045: a refused model request is retried and each wait is reported as
// a model.retry event with the provider's reason.
func TestModelRetryEvent(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"type":"rate_limit_error","message":"slow down"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{}}`))
	}))
	defer srv.Close()
	p, err := model.NewOpenAI(model.ProviderConfig{BaseURL: srv.URL, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	run := newTestRun(t)
	run.cfg.Provider = p
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !run.hasEvent("model.retry") {
		t.Fatalf("no model.retry event (got %v)", run.eventTypes())
	}
	for _, ev := range run.events {
		if ev.Type == "model.retry" {
			if ev.Data["status"] != 429 || ev.Data["reason"] != "rate_limit_error: slow down" || ev.Data["attempt"] != 1 {
				t.Fatalf("event %+v", ev.Data)
			}
		}
	}
}

// The last event of a turn that a rate limit stopped says when that ends, if
// the provider did.
func TestLimitEndsIsInTheEvent(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	token := func(context.Context) (string, string, error) { return "token", "account", nil }
	for _, c := range []struct {
		name   string
		wire   model.Wire
		status int
		header string
		body   string
		ends   bool
	}{
		{"Retry-After", model.WireOpenAI, 429, "7200", `{"error":{"message":"slow down"}}`, true},
		{"Retry-After, Anthropic", model.WireAnthropic, 429, "7200", `{"error":{"type":"rate_limit_error","message":"slow down"}}`, true},
		{"plan, in seconds", model.WireCodex, 429, "", `{"error":{"type":"usage_limit_reached","message":"used up","resets_in_seconds":7200}}`, true},
		{"plan, at", model.WireCodex, 429, "", fmt.Sprintf(`{"error":{"type":"usage_limit_reached","message":"used up","resets_at":%d}}`, at.Unix()), true},
		{"plan, in the stream", model.WireCodex, 200, "", fmt.Sprintf(`{"type":"response.failed","response":{"error":{"code":"usage_limit_reached","resets_at":%d}}}`, at.Unix()), true},
		{"plan, no time", model.WireCodex, 429, "", `{"error":{"type":"usage_limit_reached","message":"used up"}}`, false},
		{"plan, over", model.WireCodex, 429, "", `{"error":{"type":"usage_limit_reached","message":"used up","resets_at":1700000000}}`, false},
		{"a server's failure", model.WireOpenAI, 503, "7200", `{"error":{"message":"maintenance"}}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if c.header != "" {
					w.Header().Set("Retry-After", c.header)
				}
				w.WriteHeader(c.status)
				if c.status == http.StatusOK {
					_, _ = w.Write([]byte("data: "))
				}
				_, _ = w.Write([]byte(c.body + "\n\n"))
			}))
			defer srv.Close()
			p, err := model.NewFromConfig(model.ProviderConfig{Name: "p", Wire: c.wire, BaseURL: srv.URL, Model: "m", APIKey: "k", TokenSource: token})
			if err != nil {
				t.Fatal(err)
			}
			run := newTestRun(t)
			run.cfg.Provider = p
			if _, err := run.engine.Run(context.Background(), run.cfg); err == nil {
				t.Fatal("no error")
			}
			for _, ev := range run.events {
				if ev.Type != "task.failed" {
					continue
				}
				text, said := ev.Data["retry_at"].(string)
				got, _ := time.Parse(time.RFC3339, text)
				if said != c.ends || said && got.Sub(at).Abs() > time.Minute {
					t.Errorf("retry_at %q, want it: %v", text, c.ends)
				}
				return
			}
			t.Error("no task.failed")
		})
	}
}
