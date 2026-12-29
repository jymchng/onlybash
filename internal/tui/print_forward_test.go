package tui

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Each subagent's messages name the call that started it, and the result stays the last line.
func TestForwardSubagents(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	serve := func(id, input string, evs ...string) {
		mux.HandleFunc("/v1/tasks/"+id, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":%q,"session_id":"ses_%s","input":%q}`, id, id, input)
		})
		mux.HandleFunc("/v1/tasks/"+id+"/events/stream", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			for i, ev := range evs {
				fmt.Fprintf(w, "id: %d\ndata: {\"seq\":%d,%s}\n\n", i+1, i+1, ev)
			}
		})
	}
	serve("tsk_a", "look", `"type":"model.delta","data":{"turn":1,"text":"I "}`, `"type":"model.delta","data":{"turn":1,"text":"look."}`,
		`"type":"tool.start","data":{"tool_call_id":"c9","tool":"bash","arguments":"{\"command\":\"ls\"}"}`, `"type":"tool.end","data":{"tool_call_id":"c9","output":"f"}`,
		`"type":"subagent.started","data":{"child_task_id":"tsk_b","agent_id":"agt_b","tool_call_id":"c10"}`, `"type":"task.completed","data":{}`)
	serve("tsk_b", "deeper", `"type":"tool.start","data":{"tool_call_id":"c11","tool":"bash","arguments":"{\"command\":\"rm x\"}"}`,
		`"type":"tool.end","data":{"tool_call_id":"c11","is_error":true,"refused":"This needs permission."}`,
		`"type":"tool.start","data":{"tool_call_id":"c12","tool":"bash","arguments":"{}"}`,
		`"type":"tool.end","data":{"tool_call_id":"c12","is_error":true,"refused":"A hook refused it.","refused_by_hook":true}`,
		`"type":"task.completed","data":{"output":"Found."}`)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	for _, forward := range []bool{true, false} {
		var buf bytes.Buffer
		opts := Options{Out: &buf, OutputFormat: "stream-json", ForwardSubagents: forward, Client: client.New(srv.URL)}
		started := &core.Event{Type: "subagent.started", Data: map[string]any{"child_task_id": "tsk_a", "tool_call_id": "c1"}}
		if err := printJSON(context.Background(), &opts, "tsk_1", fakeStream(
			&core.Event{Type: "tool.start", SessionID: "ses_1", Data: map[string]any{"tool_call_id": "c1", "tool": "task"}},
			started, started, &core.Event{Type: "task.completed", Data: map[string]any{"output": "Done."}})); err != nil {
			t.Fatal(err)
		}
		lines := jsonLines(t, buf.String())
		if lines[len(lines)-1]["type"] != "result" {
			t.Error("the result is not the last line")
		}
		// What a subagent was refused, at any depth, is in the result, and has
		// a line of its own unless a hook refused it.
		if d := fmt.Sprint(lines[len(lines)-1]["permission_denials"]); d != "[map[tool_input:map[command:rm x] tool_name:bash tool_use_id:c11] map[tool_input:map[] tool_name:bash tool_use_id:c12]]" {
			t.Errorf("denials %s", d)
		}
		var a, b, denied []string
		for _, l := range lines {
			if l["subtype"] == "permission_denied" {
				denied = append(denied, fmt.Sprint(l["agent_id"], l["tool_use_id"], l["message"], l["session_id"]))
			}
			m, _ := l["message"].(map[string]any)
			if m == nil {
				continue
			}
			block := m["content"].([]any)[0].(map[string]any)
			said := fmt.Sprintf("%v %v %v%v%v", l["type"], block["type"], block["text"], block["name"], block["content"])
			switch l["parent_tool_use_id"] {
			case "c1":
				a = append(a, said)
			case "c10":
				b = append(b, said)
			}
		}
		// Without the flag the calls of the agent's own subagents.
		wantA, wantB := []string{"user text look<nil><nil>", "assistant tool_use <nil>bash<nil>", "user tool_result <nil><nil>f"}, []string(nil)
		if forward {
			wantA = []string{"user text look<nil><nil>", "assistant text I look.<nil><nil>", "assistant tool_use <nil>bash<nil>", "user tool_result <nil><nil>f"}
			wantB = []string{"user text deeper<nil><nil>", "assistant tool_use <nil>bash<nil>", "user tool_result <nil><nil>This needs permission.",
				"assistant tool_use <nil>bash<nil>", "user tool_result <nil><nil>A hook refused it.", "assistant text Found.<nil><nil>"}
		}
		if !slices.Equal(denied, []string{"agt_bc11This needs permission.ses_tsk_b"}) {
			t.Errorf("refused %q", denied)
		}
		if !slices.Equal(a, wantA) || !slices.Equal(b, wantB) {
			t.Errorf("forward %v:\n%q\n%q", forward, a, b)
		}
	}
}

func TestHookLine(t *testing.T) {
	t.Parallel()
	ev := func(kind string, data map[string]any) *core.Event {
		data["event"] = "Setup"
		return &core.Event{Type: kind, Data: data}
	}
	if hookLine(ev("hook.finished", map[string]any{"exit_code": 0.0})) != nil {
		t.Error("a hook nobody asked for")
	}
	if l := hookLine(ev("hook.started", map[string]any{"hook_id": "h"})); l["subtype"] != "hook_started" || l["hook_event"] != "Setup" || l["outcome"] != nil {
		t.Errorf("%v", l)
	}
	for want, data := range map[string]map[string]any{
		"success":   {"exit_code": 0.0, "outcome": "ok", "stdout": "a", "stderr": "b"},
		"error":     {"exit_code": 2.0, "outcome": "error"},
		"cancelled": {"outcome": "cancelled"},
	} {
		data["hook_id"] = "h"
		l := hookLine(ev("hook.finished", data))
		if l["subtype"] != "hook_response" || l["outcome"] != want || want == "success" && l["output"] != "ab" || want == "cancelled" && l["exit_code"] != nil {
			t.Errorf("%s: %v", want, l)
		}
	}
}
