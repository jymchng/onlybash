package hooks

import (
	"context"
	"strings"
	"testing"
)

// What a hook printed counts beside its exit code, as in Claude Code: any code
// but 0 and 2 leaves the fields to decide, and 2 blocks whatever they say.
func TestFieldsBesideAnExitCode(t *testing.T) {
	const deny = `echo '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":"no pushes"}}'; `
	const allow = `echo '{"hookSpecificOutput":{"permissionDecision":"allow"}}'; `
	for _, c := range []struct {
		name, event, script, extra string
		decision                   Decision
		reason, outcome            string
	}{
		{"deny, exit 1", PreToolUse, deny + "exit 1", "", Block, "no pushes", "block"},
		{"allow, exit 1", PreToolUse, allow + "exit 1", "", Allow, "", "allow"},
		{"allow, exit 1, closed", PreToolUse, allow + "exit 1", `,"onFailure":"block"`, Block, "code 1", "error"},
		{"no JSON, exit 1", PreToolUse, "echo '{oops'; exit 1", "", None, "", "error"},
		{"text, exit 1", PreToolUse, "echo denied; exit 1", "", None, "", "error"},
		{"deny, exit 2", PreToolUse, deny + "echo other >&2; exit 2", "", Block, "no pushes", "block"},
		{"allow, exit 2", PreToolUse, allow + "echo no >&2; exit 2", "", Block, "no", "block"},
		{"prompt, exit 1", UserPromptSubmit, `echo '{"decision":"block","reason":"a key"}'; exit 1`, "", Block, "a key", "block"},
		{"elicitation, exit 1", Elicitation, `echo '{"hookSpecificOutput":{"action":"accept"}}'; exit 1`, "", None, "", "error"},
		{"no script", Stop, "echo \"python3: can't open file 'x.py': [Errno 2] No such file or directory\" >&2; exit 2", "", None, "", "error"},
		{"no script, but words", Stop, "echo '{\"decision\":\"block\",\"reason\":\"go on\"}'; echo no such file >&2; exit 2", "", Block, "go on", "block"},
		{"no script before a call", PreToolUse, "echo no such file >&2; exit 2", "", Block, "no such file", "block"},
		{"task never fails closed", TaskCompleted, "exit 1", `,"onFailure":"block"`, None, "", "error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			r := w.ready(hook(c.event, "", command(c.script)+c.extra))
			var l log
			out := r.Run(context.Background(), bashRequest(c.event, "ls"), l.emit)
			if out.Decision != c.decision || !strings.Contains(out.Reason, c.reason) || out.Action != "" {
				t.Errorf("outcome %+v, want %q %q", out, c.decision, c.reason)
			}
			if got := l.outcome(); got != c.outcome {
				t.Errorf("hook.finished outcome %q, want %q", got, c.outcome)
			}
		})
	}
}

// "continue": false ends the turn, on every event of a turn.
func TestContinueFalse(t *testing.T) {
	const halt = `echo '{"continue":false,"stopReason":"budget"}'`
	for event, want := range map[string]Decision{
		PreToolUse: Block, PermissionRequest: Block, UserPromptSubmit: Block, UserPromptExpansion: Block,
		PostToolUse: None, PostToolUseFailure: None, Stop: None, SubagentStop: None,
	} {
		w := newWorld(t)
		var l log
		out := w.ready(hook(event, "", command(halt))).Run(context.Background(), bashRequest(event, "ls"), l.emit)
		if !out.Stop || out.StopReason != "budget" || out.Decision != want || want == Block && out.Reason != "budget" {
			t.Errorf("%s: %+v", event, out)
		}
		if last := l.events[len(l.events)-1]; last["ignored_fields"] != nil || event == Stop && last["message"] != "budget" {
			t.Errorf("%s: %v", event, last)
		}
	}
	w := newWorld(t)
	out := w.ready(hook(Stop, "", command(halt+"; echo more >&2; exit 2"))).Run(context.Background(), bashRequest(Stop, ""), new(log).emit)
	if !out.Stop {
		t.Errorf("with exit code 2: %+v", out)
	}
}

func TestStopContext(t *testing.T) {
	w := newWorld(t)
	var l log
	out := w.ready(hook(Stop, "", command(`echo '{"hookSpecificOutput":{"hookEventName":"Stop","additionalContext":"run the tests"}}'`))).
		Run(context.Background(), bashRequest(Stop, ""), l.emit)
	if out.Decision != None || len(out.Context) != 1 || out.Context[0] != "run the tests" || l.events[len(l.events)-1]["message"] != "run the tests" {
		t.Errorf("%+v %v", out, l.events)
	}
}
