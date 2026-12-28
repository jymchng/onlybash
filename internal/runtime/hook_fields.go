package runtime

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
)

// HookFields are the input fields of hooks that only the server knows.
type HookFields struct {
	// Waiting are the background_tasks and session_crons of the main
	// conversation, for Stop and SubagentStop: what may wake it again.
	Waiting func(context.Context) map[string]any
	// MainTranscript is the main conversation's transcript, in a subagent.
	MainTranscript string
	// Conversation is the id of the main conversation: rules that hooks make
	// for the session hold in all of it.
	Conversation string
}

// toolHook is hookRequest for an event about a tool call. For a tool of an MCP
// server it says which one and where its definition came from, which its
// name does not prove.
func (e *EngineImpl) toolHook(cfg *Config, event, tool, id string, input json.RawMessage) hooks.Request {
	req := e.hookRequest(cfg, event)
	req.Tool, req.ToolCallID, req.Input = tool, id, input
	if !strings.HasPrefix(tool, "mcp__") {
		return req
	}
	for _, t := range cfg.HookTools {
		if t.Schema.Name == tool && t.Source != "" {
			req.More = map[string]any{"mcp_server": map[string]string{"name": t.Server, "source": t.Source}}
			break
		}
	}
	return req
}

func withMore(more map[string]any, name string, v any) map[string]any {
	if more == nil {
		more = map[string]any{}
	}
	more[name] = v
	return more
}

// stopFields are the further fields of Stop and SubagentStop.
func (cfg *Config) stopFields(ctx context.Context, req *hooks.Request) {
	if cfg.HookFields == nil {
		return
	}
	if cfg.HookFields.Waiting != nil {
		req.More = cfg.HookFields.Waiting(ctx)
	}
	if main := cfg.HookFields.MainTranscript; main != "" && req.Event == hooks.SubagentStop {
		req.More = withMore(req.More, "agent_transcript_path", req.TranscriptPath)
		req.TranscriptPath = main
	}
}

// suggestions are the permission_suggestions of a PermissionRequest hook: the
// rule that the question offers to save.
func suggestions(rule string) []map[string]any {
	if rule == "" {
		return nil
	}
	tool, content, ok := strings.Cut(rule, "(")
	r := map[string]string{"toolName": tool}
	if ok {
		r["ruleContent"] = strings.TrimSuffix(content, ")")
	}
	return []map[string]any{{"type": "addRules", "rules": []any{r}, "behavior": "allow", "destination": "localSettings"}}
}

// ruleOfPrompt is rule, or "" where the prompt could not save it.
func ruleOfPrompt(cfg *Config, rule string) string {
	if rule == "" || cfg.RuleStore.File() == "" {
		return ""
	}
	return rule
}

// failureOf is what a hook hears of a call that failed, or "". A command that
// ended with an exit code failed, too, as in Claude Code, unless 1 is an
// answer, as with grep.
func failureOf(call model.ToolCall, out *toolResult) string {
	if out.IsError {
		said, _ := out.Data["error"].(string)
		return cmp.Or(said, "the tool failed")
	}
	code, _ := out.Data["exit_code"].(int)
	var args struct {
		Command string `json:"command"`
	}
	if _ = json.Unmarshal(callInput(call), &args); code == 0 || args.Command == "" || code == 1 && oneIsAnAnswer(args.Command) {
		return ""
	}
	said := []string{fmt.Sprintf("Exit code %d", code)}
	for _, k := range []string{"stdout", "stderr"} {
		if s, _ := out.Data[k].(string); s != "" {
			said = append(said, strings.TrimSuffix(s, "\n"))
		}
	}
	return strings.Join(said, "\n")
}
