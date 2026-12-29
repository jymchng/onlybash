package hooks

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
)

// Card #515: an agent hook's no is that of a prompt hook with continueOnBlock,
// and the subagent that it starts has no agent hook and no Stop hook itself.
func TestAgentHook(t *testing.T) {
	const no = `{"ok":false,"reason":"tests are missing"}`
	for _, c := range []struct {
		event, says string
		want        Decision
		outcome     string
	}{
		{Stop, `{"ok":true}`, None, "ok"}, {Stop, no, Block, "block"}, {PreToolUse, no, Block, "block"}, {PostToolUse, no, Block, "block"},
		{TaskCompleted, no, Block, "block"}, {PermissionDenied, no, None, "ok"}, {PreToolUse, "Go ahead.", None, "bad_output"},
		{Stop, `{"ok":false,"reason":"tests are missing","impossible":true}`, Block, "block"},
	} {
		w := newWorld(t)
		file := typed(c.event, `"type":"agent","model":"haiku","prompt":"Look at $ARGUMENTS","continueOnBlock":false`)
		r := w.ready(file)
		var got string
		var l log
		out := r.Run(context.Background(), Request{Event: c.event, Tool: "bash", Input: json.RawMessage(`{"command":"ls"}`),
			Agent: func(_ context.Context, m, p string) (string, error) { got = m + " " + p; return c.says, nil }}, l.emit)
		if !strings.HasPrefix(got, `haiku Look at {`) || !strings.Contains(got, `"hook_event_name":"`+c.event+`"`) {
			t.Errorf("%s: started with %s", c.event, got)
		}
		if out.Decision != c.want || out.Stop || c.want == Block && !strings.Contains(out.Reason, "tests are missing") || l.outcome() != c.outcome {
			t.Errorf("%s %s: %+v, %s", c.event, c.says, out, l.outcome())
		}
		if text := strings.Join(Describe(w.source(config.ScopeProject)), "\n"); !strings.Contains(text, "starts a subagent on haiku, at your cost") || !strings.Contains(text, "what your allow rules allow") {
			t.Errorf("who approves reads\n%s", text)
		}
		r.set.ForHookAgent()
		if r.Matches(c.event, "bash", json.RawMessage(`{"command":"ls"}`)) {
			t.Errorf("%s: it would start itself", c.event)
		}
	}
	if d := (Handler{Event: UserPromptSubmit, Type: typeAgent}).timeout(); d != time.Minute {
		t.Errorf("default %s", d)
	}
	w := newWorld(t)
	r := w.ready(typed(PreToolUse, `"type":"command","command":"exit 2"`))
	r.set.ForHookAgent()
	if !r.Matches(PreToolUse, "bash", json.RawMessage(`{"command":"ls"}`)) {
		t.Error("a guard of tool calls is one for the hook's subagent too")
	}
	var l log
	if out := w.ready(typed(Stop, `"type":"agent","prompt":"x"`)).Run(context.Background(), Request{Event: Stop}, l.emit); out.Decision != None || l.outcome() != "error" {
		t.Errorf("without a subagent at hand: %+v %s", out, l.outcome())
	}
}
