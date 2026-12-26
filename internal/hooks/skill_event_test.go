package hooks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func skillRequest(cmd string) Request {
	in, _ := json.Marshal(map[string]string{"command": cmd})
	return Request{Event: PreSkillShellCommand, Tool: "bash", ToolCallID: "x1", Input: in, PermissionMode: "manual",
		More: map[string]any{"command_name": "pr", "command_source": "plugin", "invoked_by": "user"}}
}

// Card #436: what each answer to PreSkillShellCommand does.
func TestSkillCommandAnswers(t *testing.T) {
	const specific = `{"hookSpecificOutput":{"hookEventName":"PreToolUse",`
	for name, c := range map[string]struct {
		run, more string
		want      Decision
		reason    string // of a refusal, a stop or a failure
		stop      bool
	}{
		"nothing":            {run: "true"},
		"exit 2":             {run: "echo no >&2; exit 2", want: Block, reason: "no"},
		"deny":               {run: `echo '` + specific + `"permissionDecision":"deny","permissionDecisionReason":"no"}}'`, want: Block, reason: "no"},
		"its own name":       {run: `echo '{"hookSpecificOutput":{"hookEventName":"PreSkillShellCommand","permissionDecision":"deny","permissionDecisionReason":"no"}}'`, want: Block, reason: "no"},
		"another event":      {run: `echo '{"hookSpecificOutput":{"hookEventName":"Stop"}}'`, reason: "JSON that cannot be used"},
		"block":              {run: `echo '{"decision":"block","reason":"no"}'`, want: Block, reason: "no"},
		"ask":                {run: `echo '` + specific + `"permissionDecision":"ask"}}'`, want: Block, reason: "can only refuse"},
		"defer":              {run: `echo '` + specific + `"permissionDecision":"defer"}}'`, want: Block, reason: "can only refuse"},
		"another command":    {run: `echo '` + specific + `"permissionDecision":"allow","updatedInput":{"command":"ls"}}}'`, want: Block, reason: "can only refuse"},
		"continue false":     {run: `echo '{"continue":false,"stopReason":"enough"}'`, stop: true, reason: "enough"},
		"a failure":          {run: "exit 1", reason: "exited with code 1"},
		"a failure, guarded": {run: "exit 1", more: `,"onFailure":"block"`, want: Block, reason: "set to block on failure"},
		"too slow, guarded":  {run: "sleep 20", more: `,"onFailure":"block","timeout":0.2`, want: Block, reason: "longer than"},
		"too slow":           {run: "sleep 20", more: `,"timeout":0.2`, reason: "longer than"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			var l log
			r := w.ready(hook(PreSkillShellCommand, "Bash|PowerShell", command(c.run)+c.more))
			out := r.Run(context.Background(), skillRequest("make"), l.emit)
			if got := out.Reason + out.StopReason + out.Failed; out.Decision != c.want || out.Stop != c.stop || !strings.Contains(got, c.reason) || c.reason == "" && got != "" {
				t.Errorf("%+v", out)
			}
			if out.Input != nil {
				t.Errorf("the command was changed: %s", out.Input)
			}
		})
	}
}

func TestSkillCommandHookInput(t *testing.T) {
	w := newWorld(t)
	file := filepath.Join(w.home, "in.json")
	var l log
	r := w.ready(hook(PreSkillShellCommand, "Bash", command("cat > '"+file+"'")+`,"if":"Bash(git *)"`))
	r.match = func(rule, _ string, input json.RawMessage) bool { return strings.Contains(string(input), "git") }
	if r.Matches(PreSkillShellCommand, "bash", skillRequest("ls").Input) || r.Matches(PreToolUse, "bash", skillRequest("git log").Input) {
		t.Error("it is for another command or event")
	}
	r.Run(context.Background(), skillRequest("git log"), l.emit)
	var in map[string]any
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{"hook_event_name": PreSkillShellCommand, "tool_name": "Bash", "tool_use_id": "x1", "permission_mode": "default", "command_name": "pr", "command_source": "plugin", "invoked_by": "user"} {
		if in[key] != want {
			t.Errorf("%s: %v, want %v", key, in[key], want)
		}
	}
	if !strings.Contains(string(raw), `"tool_input":{"command":"git log"}`) {
		t.Errorf("%s", raw)
	}
}

// A hook that cannot run here is a guard all the same, and an approval from
// before the event does not cover it.
func TestSkillCommandHookThatCannotRun(t *testing.T) {
	for _, kind := range []string{"prompt", "agent"} {
		w := newWorld(t)
		var l log
		r := w.ready(`{"hooks":{"PreSkillShellCommand":[{"matcher":"Bash","hooks":[{"type":"` + kind + `","prompt":"Is it safe?"}]}]}}`)
		if out := r.Run(context.Background(), skillRequest("ls"), l.emit); out.Decision != Block || !strings.Contains(out.Reason, "takes no") {
			t.Errorf("%s: %+v", kind, out)
		}
	}
	w := newWorld(t)
	w.write(".onlybash/settings.json", hook(PreSkillShellCommand, "", command("exit 2")))
	w.approve(config.ScopeProject)
	store, err := readStore()
	if err != nil {
		t.Fatal(err)
	}
	file, err := config.ReadHookSettings(filepath.Join(w.project, ".onlybash", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	canon, err := canonical(file.Hooks)
	if err != nil {
		t.Fatal(err)
	}
	store.Approvals[0].Hash = contentHash(1, w.source(config.ScopeProject).File, canon)
	if err := changeStore(func(s *approvals) { *s = store }); err != nil {
		t.Fatal(err)
	}
	src := w.source(config.ScopeProject)
	if src.Status != StatusApproved || src.PendingHooks() != 1 || !strings.Contains(src.Handlers[0].Problem, PreSkillShellCommand) {
		t.Errorf("%s %+v", src.Status, src.Handlers)
	}
}
