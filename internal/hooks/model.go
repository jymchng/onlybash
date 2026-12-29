package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Hooks that call a tool of an MCP server, or ask a model (card P34).
const (
	typeMCP    = "mcp_tool"
	typePrompt = "prompt"
)

// mcpEvent reports whether the event happens inside a run, which has the
// conversation's MCP servers.
func mcpEvent(event string) bool {
	return promptEvent(event) || slices.Contains([]string{SessionStart, StopFailure, SubagentStart, InstructionsLoaded, PreSkillShellCommand, Elicitation, ElicitationResult}, event)
}

// promptEvent reports whether Claude Code documents prompt hooks for the event.
func promptEvent(event string) bool {
	return slices.Contains([]string{PermissionDenied, PermissionRequest, PostToolBatch, PostToolUse, PostToolUseFailure, PreToolUse,
		Stop, SubagentStop, TaskCompleted, TaskCreated, TeammateIdle, UserPromptExpansion, UserPromptSubmit}, event)
}

// within runs call with the hook's time limit.
func within(ctx context.Context, j job, call func(context.Context) (string, error)) (*sandbox.ExecResult, error) {
	limited, cancel := context.WithTimeout(ctx, j.limit)
	defer cancel()
	text, err := call(limited)
	if err != nil && ctx.Err() == nil && errors.Is(limited.Err(), context.DeadlineExceeded) {
		return &sandbox.ExecResult{TimedOut: true}, nil
	}
	if err != nil {
		return nil, err
	}
	return &sandbox.ExecResult{Stdout: text}, nil
}

// callTool runs an mcp_tool hook. A tool decides with one JSON object, as a
// command does. Other text says nothing, and a guard that says nothing failed.
func callTool(ctx context.Context, j job, stdin string, call func(context.Context, string, string, json.RawMessage) (string, bool, error)) (*sandbox.ExecResult, error) {
	h := j.h
	if call == nil {
		return nil, errors.New("no MCP server is at hand")
	}
	return within(ctx, j, func(ctx context.Context) (string, error) {
		text, isError, err := call(ctx, h.Server, h.Tool, fill(h.Input, stdin))
		text = strings.TrimSpace(text)
		switch {
		case err != nil:
			return "", err
		case isError:
			return "", errs.Errorf("the tool failed: %s", shown(text))
		case strings.HasPrefix(text, "{"):
			var fields map[string]json.RawMessage
			if !h.failsClosed() || json.Unmarshal([]byte(text), &fields) != nil || len(fields) == 0 {
				return text, nil
			}
			for _, name := range []string{"decision", "continue", "stopReason", "systemMessage", "suppressOutput", "hookSpecificOutput"} {
				if fields[name] != nil {
					return text, nil
				}
			}
		case text == "" || !h.failsClosed():
			return "", nil
		}
		return "", errors.New("the tool's answer holds no decision")
	})
}

var inputPath = lazyregexp.New(`\$\{([A-Za-z0-9_][A-Za-z0-9_.-]*)\}`)

// fill puts values of the hook's input document in the place of ${path} in the
// texts of input. A path that is not there leaves nothing.
func fill(input json.RawMessage, document string) json.RawMessage {
	args, ok := object(input)
	if !ok {
		return json.RawMessage("{}")
	}
	doc, _ := object(json.RawMessage(document))
	value := func(ref string) string {
		var v any = doc
		for _, key := range strings.Split(ref[2:len(ref)-1], ".") {
			m, _ := v.(map[string]any)
			v = m[key]
		}
		switch v := v.(type) {
		case nil:
			return ""
		case string:
			return v
		}
		return string(encode(v))
	}
	var walk func(any) any
	walk = func(v any) any {
		switch v := v.(type) {
		case string:
			return inputPath.ReplaceAllStringFunc(v, value)
		case []any:
			for i := range v {
				v[i] = walk(v[i])
			}
		case map[string]any:
			for k := range v {
				v[k] = walk(v[k])
			}
		}
		return v
	}
	return encode(walk(args))
}

// ask runs a prompt hook.
func ask(ctx context.Context, j job, stdin string, send func(context.Context, string, string) (string, error)) (*sandbox.ExecResult, error) {
	if send == nil {
		return nil, errors.New("no model is at hand")
	}
	return within(ctx, j, func(ctx context.Context) (string, error) { return send(ctx, j.h.Model, question(j.h.Prompt, stdin)) })
}

// question is the prompt with the hook's input for $ARGUMENTS, or after it. \$
// is a dollar sign.
func question(prompt, input string) string {
	const mark = "$ARGUMENTS"
	var b strings.Builder
	put := false
	for rest := prompt; rest != ""; {
		switch {
		case strings.HasPrefix(rest, `\$`):
			b.WriteByte('$')
			rest = rest[2:]
		case strings.HasPrefix(rest, mark):
			b.WriteString(input)
			rest, put = rest[len(mark):], true
		default:
			b.WriteByte(rest[0])
			rest = rest[1:]
		}
	}
	if !put {
		b.WriteString("\n\n" + input)
	}
	return b.String()
}

// readVerdict reads a model's yes or no and says what it does on the event, as
// Claude Code documents it. Anything but one plain verdict is an error.
func readVerdict(h Handler, text string) (res result, err error) {
	text = strings.TrimSpace(text)
	if t, ok := strings.CutPrefix(text, "```"); ok {
		text = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(t, "json"), "```"))
	}
	var v struct {
		OK         *bool  `json:"ok"`
		Reason     string `json:"reason"`
		Impossible bool   `json:"impossible"`
	}
	dec := json.NewDecoder(strings.NewReader(text))
	if err := dec.Decode(&v); err != nil || v.OK == nil {
		return res, errors.New("the model gave no verdict")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return res, errors.New("the model gave no single verdict")
	}
	if *v.OK || h.Event == PermissionRequest || h.Event == PermissionDenied {
		return res, nil // these two take no no from a model
	}
	if (h.Event == Stop || h.Event == SubagentStop) && v.Impossible && h.Type == typePrompt {
		return res, nil
	}
	res.decision, res.reason = Block, firstOf(strings.TrimSpace(v.Reason), "a "+h.Type+" hook said no and gave no reason")
	if h.Type == typeAgent {
		return res, nil // as with "continueOnBlock": true
	}
	if !h.ContinueOnBlock && (h.Event == PreToolUse || h.Event == PostToolUse || h.Event == TaskCompleted || h.Event == TeammateIdle) {
		res.stop, res.stopWhy = true, res.reason
	}
	return res, nil
}
