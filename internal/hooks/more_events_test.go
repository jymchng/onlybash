package hooks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// Card #404: the later events have their documented matcher and input.
func TestLaterEvents(t *testing.T) {
	in, _ := json.Marshal(map[string]string{"command": "rm -rf x"})
	common := Request{SessionID: "s", AgentID: "a1", AgentType: "Explore", Effort: "high", ContextWindow: 200000, Scratchpad: "/s/workspace"}
	for _, c := range []struct {
		event, matcher, other string
		req                   Request
		want                  map[string]any
	}{
		{SubagentStart, "Explore|Plan", "Reviewer", Request{Kind: "Explore"}, nil},
		{SubagentStop, "Explore", "Reviewer", Request{Kind: "Explore", LastMessage: "done"}, map[string]any{"last_assistant_message": "done"}},
		{PostCompact, "manual", "auto", Request{Kind: "manual", Summary: "sum"}, map[string]any{"trigger": "manual", "compact_summary": "sum"}},
		{PermissionDenied, "Bash", "WebFetch", Request{Tool: "bash", ToolCallID: "c1", Input: in, Reason: "risky"},
			map[string]any{"tool_name": "Bash", "tool_use_id": "c1", "reason": "risky", "tool_input": map[string]any{"command": "rm -rf x"}}},
		{InstructionsLoaded, "session_start", "include", Request{Kind: "session_start", More: map[string]any{"file_path": "/p/CLAUDE.md", "memory_type": "Project"}},
			map[string]any{"load_reason": "session_start", "file_path": "/p/CLAUDE.md", "memory_type": "Project"}},
		{UserPromptExpansion, "deploy", "review", Request{Kind: "deploy", Prompt: "/deploy now", More: map[string]any{"command_name": "deploy", "expansion_type": "slash_command"}},
			map[string]any{"command_name": "deploy", "expansion_type": "slash_command", "prompt": "/deploy now"}},
	} {
		t.Run(c.event, func(t *testing.T) {
			w := newWorld(t)
			file := filepath.Join(w.home, "in.json")
			r := w.ready(hook(c.event, c.matcher, command("cat > '"+file+"'")))
			about := c.req.Kind
			if c.req.Tool != "" {
				about = c.req.Tool
			}
			if !r.Matches(c.event, about, in) || r.Matches(c.event, c.other, in) {
				t.Error("the matcher does not hold")
			}
			req := common
			req.Event, req.Kind, req.Tool, req.ToolCallID, req.Input = c.event, c.req.Kind, c.req.Tool, c.req.ToolCallID, c.req.Input
			req.Prompt, req.LastMessage, req.Reason, req.Summary, req.More = c.req.Prompt, c.req.LastMessage, c.req.Reason, c.req.Summary, c.req.More
			var l log
			r.Run(context.Background(), req, l.emit)
			data, _ := os.ReadFile(file)
			got := map[string]any{}
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err, l.events)
			}
			want := map[string]any{"hook_event_name": c.event, "agent_id": "a1", "agent_type": "Explore", "scratchpad_dir": "/s/workspace",
				"effort": map[string]any{"level": "high"}, "context_window": map[string]any{"context_window_size": 200000.0}}
			for k, v := range c.want {
				want[k] = v
			}
			for k, v := range want {
				if !reflect.DeepEqual(got[k], v) {
					t.Errorf("%s = %v, want %v", k, got[k], v)
				}
			}
		})
	}
}

// What the events can answer, and that the others cannot stop anything.
func TestLaterEventsAnswers(t *testing.T) {
	out := func(event, fields string) string {
		return `echo '{"hookSpecificOutput":{"hookEventName":"` + event + `",` + fields + `}}'`
	}
	for name, c := range map[string]struct {
		event, cmd string
		want       func(Outcome) bool
	}{
		"subagent context":   {SubagentStart, out(SubagentStart, `"additionalContext":"be brief"`), func(o Outcome) bool { return o.Context[0] == "be brief" }},
		"subagent block":     {SubagentStart, `echo no >&2; exit 2`, func(o Outcome) bool { return o.Decision == None }},
		"subagent decision":  {SubagentStart, `echo '{"decision":"block","reason":"no"}'`, func(o Outcome) bool { return o.Decision == None }},
		"retry":              {PermissionDenied, out(PermissionDenied, `"retry":true`), func(o Outcome) bool { return o.Retry && o.Decision == None }},
		"denied cannot":      {PermissionDenied, `exit 2`, func(o Outcome) bool { return !o.Retry && o.Decision == None }},
		"output":             {PostToolUse, out(PostToolUse, `"updatedToolOutput":{"stdout":"[redacted]"}`), func(o Outcome) bool { return string(o.Output) == `{"stdout":"[redacted]"}` }},
		"expansion blocks":   {UserPromptExpansion, `echo not now >&2; exit 2`, func(o Outcome) bool { return o.Decision == Block && o.Reason == "not now" }},
		"expansion decision": {UserPromptExpansion, `echo '{"decision":"block","reason":"no"}'`, func(o Outcome) bool { return o.Decision == Block && o.Reason == "no" }},
		"expansion text":     {UserPromptExpansion, `echo use the list`, func(o Outcome) bool { return o.Context[0] == "use the list" }},
		"compact":            {PostCompact, `echo x; exit 2`, func(o Outcome) bool { return o.Decision == None && o.Context == nil }},
		"instructions":       {InstructionsLoaded, `echo x; exit 2`, func(o Outcome) bool { return o.Decision == None && o.Context == nil }},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			var l log
			req := bashRequest(c.event, "ls")
			if o := w.ready(hook(c.event, "", command(c.cmd))).Run(context.Background(), req, l.emit); !c.want(o) {
				t.Errorf("%+v %v", o, l.events)
			}
		})
	}
}

// An approval from before these events does not cover them.
func TestOlderApprovalDoesNotCoverLaterEvents(t *testing.T) {
	for _, event := range []string{SubagentStart, PostCompact, PermissionDenied, InstructionsLoaded, UserPromptExpansion} {
		w := newWorld(t)
		doc := `{"PreToolUse":[{"hooks":[{"type":"http","url":"http://127.0.0.1:1/"}]}],"` + event + `":[{"hooks":[{"type":"command","command":"true"}]}]}`
		w.write(".onlybash/settings.json", `{"hooks":`+doc+`}`)
		src := w.source(config.ScopeProject)
		canon, err := canonical(json.RawMessage(doc))
		if err != nil {
			t.Fatal(err)
		}
		src.Hash = contentHash(4, src.File, canon)
		if err := Decide(src, Approved); err != nil {
			t.Fatal(err)
		}
		src = w.source(config.ScopeProject)
		for _, h := range src.Handlers {
			if want := map[bool]string{true: StateUnapproved}[h.Event == event]; src.Status != StatusApproved || h.State != want {
				t.Errorf("%s: %s %q", event, src.Status, h.State)
			}
		}
	}
}
