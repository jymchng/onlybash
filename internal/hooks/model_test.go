package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
)

func typed(event, fields string) string {
	return `{"hooks":{"` + event + `":[{"hooks":[{` + fields + `}]}]}}`
}

// S-P34-1: the tool gets the hook's input, with values of the event, and its
// JSON decides as a command's does.
func TestMCPToolHook(t *testing.T) {
	const scan = `"type":"mcp_tool","server":"plugin:p:db","tool":"scan","input":{"file":"${tool_input.file_path}","all":["${tool_name}: ${missing.x}"],"in":"${tool_input}","n":3}`
	req := Request{Event: PreToolUse, Tool: "write", Input: json.RawMessage(`{"path":"/a b.go"}`)}
	for name, c := range map[string]struct {
		more, text string
		failed     bool
		err        error
		want       Decision
		reason     string
		outcome    string
	}{
		"denies":                {text: `{"hookSpecificOutput":{"permissionDecision":"deny","permissionDecisionReason":"a secret"}}`, want: Block, reason: "a secret", outcome: "block"},
		"text":                  {text: "all is well", outcome: "ok"},
		"empty":                 {outcome: "ok"},
		"tool failed":           {text: "no disk", failed: true, outcome: "error"},
		"tool failed, a guard":  {more: `,"onFailure":"block"`, text: "no disk", failed: true, want: Block, reason: "no disk", outcome: "error"},
		"not connected":         {err: errors.New("the MCP server plugin:p:db is not connected"), outcome: "error"},
		"not connected, guard":  {more: `,"onFailure":"block"`, err: errors.New("the MCP server is not connected"), want: Block, reason: "not connected", outcome: "error"},
		"text, a guard":         {more: `,"onFailure":"block"`, text: "all is well", want: Block, reason: "no decision", outcome: "error"},
		"only a reason, guard":  {more: `,"onFailure":"block"`, text: `{"reason":"x"}`, want: Block, reason: "no decision", outcome: "error"},
		"empty object, a guard": {more: `,"onFailure":"block"`, text: `{}`, outcome: "ok"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			r := w.ready(typed(PreToolUse, scan+c.more))
			var got string
			req := req
			req.CallTool = func(_ context.Context, server, tool string, args json.RawMessage) (string, bool, error) {
				got = server + " " + tool + " " + string(args)
				return c.text, c.failed, c.err
			}
			var l log
			out := r.Run(context.Background(), req, l.emit)
			if want := `plugin:p:db scan {"all":["Write: "],"file":"/a b.go","in":"{\"file_path\":\"/a b.go\"}","n":3}`; got != want {
				t.Errorf("called with %s", got)
			}
			if out.Decision != c.want || !strings.Contains(out.Reason, c.reason) || l.outcome() != c.outcome {
				t.Errorf("%+v, %s", out, l.outcome())
			}
		})
	}
}

// S-P34-2: a prompt hook's yes changes nothing; its no does what Claude Code
// documents for the event.
func TestPromptHook(t *testing.T) {
	const no = `{"ok": false, "reason": "tests are missing"}`
	for _, c := range []struct {
		name, event, more, says string
		want                    Decision
		stop                    bool
		outcome                 string
	}{
		{"yes", Stop, "", `{"ok":true}`, None, false, "ok"},
		{"no", Stop, "", no, Block, false, "block"},
		{"no, in a fence", SubagentStop, "", "```json\n" + no + "\n```", Block, false, "block"},
		{"never possible", Stop, "", `{"ok":false,"reason":"x","impossible":true}`, None, false, "ok"},
		{"before a tool", PreToolUse, "", no, Block, true, "block"},
		{"before a tool, go on", PreToolUse, `,"continueOnBlock":true`, no, Block, false, "block"},
		{"after a tool", PostToolUse, "", no, Block, true, "block"},
		{"after a failure", PostToolUseFailure, "", no, Block, false, "block"},
		{"a prompt", UserPromptSubmit, "", no, Block, false, "block"},
		{"a task", TaskCompleted, "", no, Block, true, "block"},
		{"a permission", PermissionRequest, "", no, None, false, "ok"},
		{"a denial", PermissionDenied, "", no, None, false, "ok"},
		{"prose", PreToolUse, "", "Sure, go ahead.", None, false, "bad_output"},
		{"two verdicts", PreToolUse, "", no + `{"ok":true}`, None, false, "bad_output"},
		{"no verdict", PreToolUse, "", `{"reason":"x"}`, None, false, "bad_output"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			r := w.ready(typed(c.event, `"type":"prompt","model":"haiku","prompt":"Costs \\$1? $ARGUMENTS Well?"`+c.more))
			var model, asked string
			var l log
			out := r.Run(context.Background(), Request{Event: c.event, Tool: "bash", Input: json.RawMessage(`{"command":"ls"}`),
				Ask: func(_ context.Context, m, p string) (string, error) { model, asked = m, p; return c.says, nil }}, l.emit)
			if model != "haiku" || !strings.HasPrefix(asked, `Costs $1? {`) || !strings.HasSuffix(asked, `} Well?`) || !strings.Contains(asked, `"hook_event_name":"`+c.event+`"`) {
				t.Errorf("asked %s: %s", model, asked)
			}
			if out.Decision != c.want || out.Stop != c.stop || c.want == Block && !strings.Contains(out.Reason, "tests are missing") || l.outcome() != c.outcome {
				t.Errorf("%+v, %s", out, l.outcome())
			}
		})
	}
	if q := question("Rule.", `{"a":1}`); q != "Rule.\n\n"+`{"a":1}` {
		t.Errorf("without a place for the input: %q", q)
	}
}

// Neither kind waits longer than its limit, and the turn goes on.
func TestSlowModelHookTimesOut(t *testing.T) {
	w := newWorld(t)
	r := w.ready(typed(Stop, `"type":"prompt","prompt":"x","timeout":0.05`))
	var l log
	out := r.Run(context.Background(), Request{Event: Stop, Ask: func(ctx context.Context, _, _ string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}}, l.emit)
	if out.Decision != None || l.outcome() != "timeout" {
		t.Errorf("%+v, %s", out, l.outcome())
	}
	if d := (Handler{Event: Stop, Type: typePrompt}).timeout(); d != 30*time.Second {
		t.Errorf("default %s", d)
	}
}

// S-P34-3: a background command that ends with exit code 2 is told, any other
// is not.
func TestAsyncRewake(t *testing.T) {
	for cmd, want := range map[string]string{
		"echo out; echo broken >&2; exit 2": "broken",
		"echo only out; exit 2":             "only out",
		"echo fine":                         "",
		"echo wrong >&2; exit 1":            "",
	} {
		w := newWorld(t)
		r := w.ready(hook(PostToolUse, "Write", command(cmd)+`,"asyncRewake":true`))
		var told []string
		r.Rewake = func(event, text string) { told = append(told, event+" "+text) }
		var l log
		if out := r.Run(context.Background(), Request{Event: PostToolUse, Tool: "write", Input: json.RawMessage(`{}`)}, l.emit); out.Decision != None {
			t.Errorf("%s: %+v", cmd, out)
		}
		r.Async.Wait()
		if l.outcome() != "async" || (want == "") != (len(told) == 0) || want != "" && (!strings.Contains(told[0], "\n"+want) || strings.Contains(told[0], "\nout")) {
			t.Errorf("%s: %q, %s", cmd, told, l.outcome())
		}
	}
}

// S-P34-4: who approves reads the server, the tool, its input and the prompt.
func TestDescribeModelHooks(t *testing.T) {
	w := newWorld(t)
	w.write(".onlybash/settings.json", `{"hooks":{"Stop":[{"hooks":[
		{"type":"mcp_tool","server":"db","tool":"scan","input":{"path":"${cwd}"}},
		{"type":"prompt","prompt":"All tests pass?","model":"haiku"},
		{"type":"command","command":"true","asyncRewake":true}]}]}}`)
	text := strings.Join(Describe(w.source(config.ScopeProject)), "\n")
	for _, want := range []string{"scan of the server db", `{"path":"${cwd}"}`, "asks haiku, at your cost", "All tests pass?", "exit code 2 the agent is told"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
}
