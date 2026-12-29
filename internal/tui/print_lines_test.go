package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

var updateLines = flag.Bool("update-lines", false, "rewrite testdata/print_lines")

var lineID = regexp.MustCompile(`"uuid":"[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"`)

// sameUUID makes the lines of two runs comparable.
func sameUUID(lines string) string { return lineID.ReplaceAllString(lines, `"uuid":"UUID"`) }

// Every line a script reads from -p --output-format stream-json (card #402).
// The events are those the daemon records, through JSON as over the wire.
func TestPrintLinesGolden(t *testing.T) {
	about := map[string]any{
		"tools": []string{"bash", "web_fetch"}, "slash_commands": []string{"code-review"}, "agents": []string{"Explore"},
		"mcp_servers":       []any{map[string]any{"name": "docs", "status": "connected"}, map[string]any{"name": "mail", "status": "needs-auth"}},
		"mcp_server_errors": []any{map[string]any{"name": "old", "type": "invalid_config", "message": "stdio server needs a command"}},
		"plugins":           []any{map[string]any{"name": "demo", "path": "/plugins/demo"}},
		"plugin_errors":     []any{map[string]any{"plugin": "inline[0]", "type": "path-not-found", "message": "no such folder", "path": "/nowhere"}},
	}
	begin := []core.Event{{Type: "task.accepted"}, {Type: "task.started", Data: map[string]any{"mode": "autonomous", "about": about}}}
	row := func(model string, in, out, unpriced int, usd any) map[string]any {
		return map[string]any{"name": model, "input_tokens": in, "output_tokens": out, "cache_read_tokens": 40, "cache_write_tokens": 5, "cost_usd": usd, "unpriced_tokens": unpriced}
	}
	call := func(id, args string) core.Event {
		return core.Event{Type: "tool.start", Data: map[string]any{"tool_call_id": id, "tool": "bash", "arguments": args}}
	}
	window := func(r map[string]any) map[string]any {
		r["context_window"], r["max_output_tokens"] = 200000, 32000
		return r
	}
	used := func(extra map[string]any) map[string]any {
		data := map[string]any{"turn": 2, "elapsed_ms": 900, "api_ms": 700, "input_tokens": 100, "output_tokens": 20, "cache_read_tokens": 40, "cache_write_tokens": 5, "cost_usd": 0.5}
		for k, v := range extra {
			data[k] = v
		}
		return data
	}
	for _, c := range []struct {
		name   string
		opts   Options
		events []core.Event
	}{
		{"summarised", Options{}, append(begin,
			core.Event{Type: "context.compacting", Data: map[string]any{"trigger": "overflow", "context_tokens": 9000}},
			core.Event{Type: "context.compacted", Data: map[string]any{"trigger": "overflow", "tokens_before": 9000, "tokens_after": 700}},
			core.Event{Type: "context.compacted", Data: map[string]any{"trigger": "manual", "tokens_before": 700, "tokens_after": 500}},
			core.Event{Type: "task.completed", Data: used(map[string]any{"output": "Compacted the conversation: about 700 tokens are now 500."})})},
		{"answered, with a refusal, one by a hook, and a retry", Options{}, append(begin,
			core.Event{Type: "model.retry", Data: map[string]any{"attempt": 1, "max_attempts": 11, "delay_ms": 8000, "status": 429, "reason": "rate_limit_error: slow down"}},
			core.Event{Type: "model.retry", Data: map[string]any{"attempt": 2, "max_attempts": 11, "delay_ms": 500, "status": 0, "reason": "connection refused"}},
			core.Event{Type: "model.retry", Data: map[string]any{"attempt": 1, "max_attempts": 2, "delay_ms": 500, "status": 0, "reason": "The provider sent nothing for 5m", "waited_ms": 300000}},
			call("c1", `{"command":"rm x"}`),
			core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c1", "is_error": true, "summary": "needs permission", "refused": "This action needs permission."}},
			call("c2", `{"command":"rm y"}`),
			core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c2", "is_error": true, "summary": "refused", "refused": "A PreToolUse hook refused this call.", "refused_by_hook": true}},
			core.Event{Type: "model.delta", Data: map[string]any{"text": "Not done.", "turn": 2}},
			core.Event{Type: "task.completed", Data: used(map[string]any{"output": "Not done.", "stop_reason": "end_turn",
				"ttft_ms": 300, "earlier_results": []string{"A subagent looks."},
				"model_usage": []any{row("big-1", 100, 20, 0, 0.5), window(row("big-1", 1, 1, 0, 0.25)), row("small-1", 7, 3, 0, 0.01)}})})},
		{"no price known", Options{}, append(begin,
			core.Event{Type: "task.completed", Data: used(map[string]any{"output": "Hi", "stop_reason": "max_tokens", "model_usage": []any{row("free-1", 100, 20, 165, nil), row("big-1", 1, 1, 0, 0.5)}})})},
		{"prompts go to an MCP tool: no permission_denied line", Options{PermissionPromptTool: "mcp__p__ask"}, append(begin,
			call("c1", `{"command":"rm x"}`),
			core.Event{Type: "tool.end", Data: map[string]any{"tool_call_id": "c1", "is_error": true, "summary": "no", "refused": "The person said no."}},
			core.Event{Type: "task.completed", Data: used(map[string]any{"output": "Hi", "stop_reason": "end_turn"})})},
		{"max turns", Options{}, append(begin,
			core.Event{Type: "task.failed", Data: used(map[string]any{"error": "max turns reached: 2/2", "reason": "max_turns", "stop_reason": "tool_use"})})},
		{"the answer broke off", Options{}, append(begin,
			core.Event{Type: "model.delta", Data: map[string]any{"text": "The first half", "turn": 2}},
			core.Event{Type: "task.failed", Data: used(map[string]any{"error": "The provider's answer broke off.", "reason": "api_error", "status": 529, "partial_output": "The first half"})})},
		{"budget, with empty lists stored as null", Options{}, append([]core.Event{{Type: "task.started", Data: map[string]any{"about": map[string]any{"tools": []string{"bash"}, "agents": nil, "slash_commands": nil}}}},
			core.Event{Type: "task.failed", Data: used(map[string]any{"error": "budget exceeded: cost $0.5000/$0.1000", "reason": "budget_exhausted", "stop_reason": "tool_use"})})},
		{"stopped while a command ran", Options{}, append(begin, call("c1", `{"command":"sleep 9"}`),
			core.Event{Type: "task.cancelled", Data: used(map[string]any{"reason": "cancelled", "stop_reason": "tool_use"})})},
		{"failed before it began", Options{}, []core.Event{{Type: "task.accepted"}, {Type: "task.failed", Data: map[string]any{"error": "no such folder"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var evs []*core.Event
			for i := range c.events {
				ev := c.events[i]
				ev.SessionID = "ses_1"
				raw, err := json.Marshal(ev)
				if err != nil {
					t.Fatal(err)
				}
				wired := &core.Event{}
				if err := json.Unmarshal(raw, wired); err != nil {
					t.Fatal(err)
				}
				evs = append(evs, wired)
			}
			var buf bytes.Buffer
			c.opts.Out, c.opts.OutputFormat, c.opts.Model, c.opts.Workspace, c.opts.Permission = &buf, "stream-json", "big-1", "/work", core.PermManual
			_ = printJSON(context.Background(), &c.opts, "tsk_1", fakeStream(evs...))
			got := buf.String()
			seen := map[string]bool{}
			for _, line := range strings.Split(strings.TrimSpace(got), "\n") {
				id := lineID.FindString(line)
				if id == "" || seen[id] {
					t.Errorf("no uuid of its own: %s", line)
				}
				seen[id] = true
			}
			got = sameUUID(got)
			if len(evs) == 2 { // no event says how long it took
				got = regexp.MustCompile(`"duration_ms":\d+`).ReplaceAllString(got, `"duration_ms":0`)
			}
			golden := filepath.Join("testdata", "print_lines", strings.Map(func(r rune) rune {
				if r >= 'a' && r <= 'z' {
					return r
				}
				return '_'
			}, strings.ToLower(c.name))+".golden")
			if *updateLines {
				_ = os.MkdirAll(filepath.Dir(golden), 0o755)
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
