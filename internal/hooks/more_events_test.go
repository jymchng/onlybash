package hooks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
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

// Card P20: the events around a turn, a task list and a change of model.
func TestTurnEvents(t *testing.T) {
	out := func(event, fields string) string {
		return `echo '{"hookSpecificOutput":{"hookEventName":"` + event + `",` + fields + `}}'`
	}
	is := func(d Decision, reason string) func(Outcome) bool {
		return func(o Outcome) bool { return o.Decision == d && o.Reason == reason }
	}
	text := func(want string) func(Outcome) bool {
		return func(o Outcome) bool { return o.Decision == None && len(o.Context) == 1 && o.Context[0] == want }
	}
	for name, c := range map[string]struct {
		event, matcher, kind, cmd string
		runs                      bool
		want                      func(Outcome) bool
	}{
		"batch context":  {PostToolBatch, "", "", out(PostToolBatch, `"additionalContext":"run the tests"`), true, text("run the tests")},
		"batch exit 2":   {PostToolBatch, "", "", `echo enough >&2; exit 2`, true, is(Block, "enough")},
		"batch continue": {PostToolBatch, "", "", `echo '{"continue":false,"stopReason":"halt"}'`, true, is(Block, "halt")},
		"task exit 2":    {TaskCreated, "", "", `echo no ticket >&2; exit 2`, true, is(Block, "no ticket")},
		"task continue": {TaskCompleted, "", "", `echo '{"continue":false,"stopReason":"later"}'`, true,
			func(o Outcome) bool { return o.Decision == None && o.Stop && o.StopReason == "later" }},
		"created continue": {TaskCreated, "", "", `echo '{"continue":false}'`, true, func(o Outcome) bool { return o.Decision == None && !o.Stop }},
		"task decision":    {TaskCompleted, "", "", `echo '{"decision":"block","reason":"tests fail"}'`, true, is(Block, "tests fail")},
		"interrupt":        {Interrupt, "user", "user", `echo x; exit 2`, true, is(None, "")},
		"interrupt other":  {Interrupt, "system", "user", `true`, false, is(None, "")},
		"switch deny":      {PreModelSwitch, "claude-opus-5", "claude-opus-5", out(PreModelSwitch, `"permissionDecision":"deny","permissionDecisionReason":"retired"`), true, is(Block, "retired")},
		"switch ask":       {PreModelSwitch, ".*opus.*", "claude-opus-5", out(PreModelSwitch, `"permissionDecision":"ask","permissionDecisionReason":"sure?"`), true, is(Ask, "sure?")},
		"switch exit 2":    {PreModelSwitch, "", "claude-opus-5", `echo no >&2; exit 2`, true, is(Block, "no")},
		"switch exit 1":    {PreModelSwitch, "", "claude-opus-5", `exit 1`, true, is(None, "")},
		"another model":    {PreModelSwitch, "claude-opus-5", "claude-sonnet-5", `exit 2`, false, is(None, "")},
		"an unknown model": {PreModelSwitch, "claude-opus-5", "", `echo no >&2; exit 2`, true, is(Block, "no")},
		"after, text":      {PostModelSwitch, "", "claude-opus-5", `echo delegate`, true, text("delegate")},
		"after, exit 2":    {PostModelSwitch, "", "claude-opus-5", `echo no >&2; exit 2`, true, is(None, "")},
		"after, decision":  {PostModelSwitch, "", "claude-opus-5", `echo '{"decision":"block","reason":"no"}'`, true, is(None, "")},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			r := w.ready(hook(c.event, c.matcher, command(c.cmd)))
			if got := r.Matches(c.event, c.kind, nil); got != c.runs {
				t.Fatalf("runs: %v", got)
			}
			var l log
			if o := r.Run(context.Background(), Request{Event: c.event, Kind: c.kind, Reason: "stop"}, l.emit); !c.want(o) {
				t.Errorf("%+v %v", o, l.events)
			}
		})
	}
}

// A PreModelSwitch hook that does not answer in time is a no.
func TestModelSwitchTimeout(t *testing.T) {
	w := newWorld(t)
	var l log
	r := w.ready(hook(PreModelSwitch, "", `"command":"sleep 20","timeout":0.2`))
	if o := r.Run(context.Background(), Request{Event: PreModelSwitch}, l.emit); o.Decision != Block {
		t.Errorf("%+v %v", o, l.events)
	}
}

// An approval from before the events of card P20 does not cover them.
func TestApprovalBeforeTurnEvents(t *testing.T) {
	for _, event := range []string{PostToolBatch, Interrupt, PreModelSwitch, PostModelSwitch, TaskCreated, TaskCompleted} {
		if v := eventVersion(event); v != 6 {
			t.Errorf("%s: %d", event, v)
		}
	}
}

// The hook events about files and worktrees: input, answers, and which folder
// a WorktreeCreate hook may name.
func TestFileEvents(t *testing.T) {
	w := newWorld(t)
	file := filepath.Join(w.home, "in.json")
	r := w.ready(hook(FileChanged, ".envrc|.env", command(`cat > '`+file+`'; echo '{"hookSpecificOutput":{"hookEventName":"FileChanged","watchPaths":["/a","/b"]}}'`)))
	if got := r.WatchList(); len(got) != 2 || filepath.Base(got[0]) != ".envrc" || filepath.Base(got[1]) != ".env" {
		t.Errorf("watched: %v", got)
	}
	var l log
	out := r.Run(context.Background(), Request{Event: FileChanged, Kind: ".env", More: map[string]any{"file_path": "/p/.env", "event": "add"}}, l.emit)
	if out.Watch == nil || len(*out.Watch) != 2 {
		t.Errorf("%+v %v", out, l.events)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), `"event":"add"`) || !strings.Contains(string(data), `"file_path":"/p/.env"`) {
		t.Errorf("%s", data)
	}
	if r.Matches(FileChanged, "other", nil) {
		t.Error("another file's change runs it")
	}
	r = newWorld(t).ready(hook(ConfigChange, "user_settings", command("echo no >&2; exit 2")))
	if out := r.Run(context.Background(), Request{Event: ConfigChange, Kind: "user_settings"}, l.emit); out.Decision != Block {
		t.Errorf("%+v", out)
	}
}

func TestMakeWorktree(t *testing.T) {
	for name, c := range map[string]struct{ cmd, want, err string }{
		"last line":     {`mkdir -p made; echo banner; printf '\033[1m%s\033[0m\n' "$PWD/made"`, "made", ""},
		"relative":      {"mkdir -p sub/made; echo ./sub/../sub/made", "sub/made", ""},
		"nothing said":  {"true", "", "did not print"},
		"exit code":     {"echo no space >&2; exit 1", "", "no space"},
		"exit code two": {"echo not now >&2; exit 2", "", "not now"},
		"no folder":     {`echo "$PWD/none"`, "", "not a folder"},
		"dots":          {`mkdir -p made; echo "$PWD/made/../made"`, "", "may not have"},
		"link":          {`mkdir -p "$HOME/out/x"; ln -sfn "$HOME/out" link; echo "$PWD/link/x"`, "", "is a link"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			r := w.ready(hook(WorktreeCreate, "", command(c.cmd)))
			var l log
			path, ok, err := r.MakeWorktree(context.Background(), Request{}, "agent-1", r.cwd, l.emit)
			if !ok || c.err == "" && (err != nil || path != filepath.Join(r.cwd, c.want)) || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
				t.Errorf("%q %v %v %v", path, ok, err, l.events)
			}
		})
	}
	w := newWorld(t)
	if _, ok, err := w.ready(hook(Stop, "", command("true"))).MakeWorktree(context.Background(), Request{}, "x", "", (&log{}).emit); ok || err != nil {
		t.Error("without a hook git makes it", ok, err)
	}
}
