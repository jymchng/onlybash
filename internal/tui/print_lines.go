package tui

import (
	"crypto/rand"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/runtime"
)

// The lines of -p --output-format json and stream-json that report on the
// run, with the field names of Claude Code's Agent SDK.

// lineUUID is a random (version 4) UUID.
func lineUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// messageLine is one block of a message: by the assistant, or as the user what
// a tool answered.
func messageLine(sessionID, role, model string, block map[string]any) map[string]any {
	message := map[string]any{"role": role, "content": []any{block}}
	if role == "assistant" {
		message["type"], message["model"] = "message", model
	}
	return map[string]any{"type": role, "session_id": sessionID, "parent_tool_use_id": nil, "message": message}
}

// denial is a refused call in the result's permission_denials.
type denial struct {
	Tool  string `json:"tool_name"`
	ID    string `json:"tool_use_id"`
	Input any    `json:"tool_input"`
}

// resultLine is the last line of a turn. data is that of its last event; nil
// for a turn that never began, which used and cost nothing.
func resultLine(subtype, text, sessionID string, data map[string]any) map[string]any {
	num := func(m map[string]any, k string) int64 { f, _ := m[k].(float64); return int64(f) }
	stop, _ := data["stop_reason"].(string)
	line := map[string]any{
		"type": "result", "subtype": subtype, "is_error": subtype != "success", "uuid": lineUUID(),
		"session_id": sessionID, "result": text, "num_turns": 0,
		"duration_ms": num(data, "elapsed_ms"), "duration_api_ms": num(data, "api_ms"),
		"stop_reason": nil, "terminal_reason": "turn_setup_failed",
		"usage": map[string]any{
			"input_tokens":                num(data, "input_tokens"),
			"output_tokens":               num(data, "output_tokens"),
			"cache_creation_input_tokens": num(data, "cache_write_tokens"),
			"cache_read_input_tokens":     num(data, "cache_read_tokens"),
		},
		"permission_denials": []denial{},
	}
	if stop != "" {
		line["stop_reason"] = stop
	}
	if call := data["deferred_tool_use"]; call != nil {
		line["deferred_tool_use"] = call
	}
	usage, total, priced := map[string]map[string]any{}, 0.0, true
	rows, ok := data["model_usage"].([]any)
	for _, row := range rows {
		r, _ := row.(map[string]any)
		name, _ := r["name"].(string)
		u := usage[name]
		if u == nil { // else a second day's row of the same model
			u = map[string]any{"inputTokens": int64(0), "outputTokens": int64(0), "cacheReadInputTokens": int64(0),
				"cacheCreationInputTokens": int64(0), "webSearchRequests": int64(0), "costUSD": nil}
			usage[name] = u
		}
		for to, from := range map[string]string{"inputTokens": "input_tokens", "outputTokens": "output_tokens",
			"cacheReadInputTokens": "cache_read_tokens", "cacheCreationInputTokens": "cache_write_tokens", "webSearchRequests": "web_searches"} {
			u[to] = u[to].(int64) + num(r, from)
		}
		if n := num(r, "context_window"); n > 0 {
			u["contextWindow"] = n
		}
		if n := num(r, "max_output_tokens"); n > 0 {
			u["maxOutputTokens"] = n
		}
		if usd, known := r["cost_usd"].(float64); known {
			had, _ := u["costUSD"].(float64)
			u["costUSD"] = had + usd
			total += usd
		}
		if n, _ := r["unpriced_tokens"].(float64); n > 0 {
			priced = false
		}
	}
	if !ok { // the turn failed before its first request
		total, _ = data["cost_usd"].(float64)
	}
	line["modelUsage"], line["total_cost_usd"] = usage, total
	if !priced {
		// A sum that leaves something out would look like the whole.
		line["total_cost_usd"] = nil
	}
	return line
}

// retryLine reports that a model request waits to be sent again.
func retryLine(data map[string]any) map[string]any {
	num := func(k string) int { f, _ := data[k].(float64); return int(f) }
	why, _ := data["reason"].(string)
	status, kind := num("status"), "unknown"
	switch {
	case status == 429:
		kind = "rate_limit"
	case status == 529, strings.Contains(strings.ToLower(why), "overloaded"):
		kind = "overloaded"
	case status == 401, status == 403:
		kind = "authentication_failed"
	case status >= 500:
		kind = "server_error"
	}
	line := map[string]any{"subtype": "api_retry", "attempt": num("attempt"),
		"max_retries": max(0, num("max_attempts")-1), "retry_delay_ms": num("delay_ms"), "error_status": nil, "error": kind}
	if waited := num("waited_ms"); waited > 0 {
		line["no_response"] = map[string]any{"waited_ms": waited, "retry_wait_ms": waited}
	}
	if status > 0 {
		line["error_status"] = status
	}
	return line
}

// compactLine is Claude Code's line for a conversation that was summarised.
// Its trigger knows two words: a request that was too long is "auto".
func compactLine(data map[string]any) map[string]any {
	trigger := "auto"
	if data["trigger"] == string(runtime.CompactManual) {
		trigger = "manual"
	}
	return map[string]any{"subtype": "compact_boundary", "compact_metadata": map[string]any{
		"trigger": trigger, "pre_tokens": data["tokens_before"], "post_tokens": data["tokens_after"]}}
}

// initLine is the first line of a stream-json run; about is what its turn has.
func initLine(o *Options, sessionID string, about map[string]any) map[string]any {
	line := map[string]any{"type": "system", "subtype": "init", "session_id": sessionID,
		"cwd": o.Workspace, "model": o.Model, "permissionMode": string(o.Permission),
		"output_style": "default", "onlybash_version": o.Version, "uuid": lineUUID()}
	maps.Copy(line, about)
	if about != nil && !o.DisableSlashCommands {
		line["slash_commands"] = withPrintCommands(about["slash_commands"])
	}
	if o.lineOut().host != nil { // what the program can send besides messages
		able := []string{"interrupt"}
		if o.HostAnswers {
			able = append(able, "can_use_tool")
		}
		line["capabilities"] = able
	}
	for _, k := range []string{"tools", "mcp_servers", "slash_commands", "agents", "skills", "plugins"} {
		if line[k] == nil { // none, or the turn failed before it had any
			line[k] = []any{}
		}
	}
	return line
}

// withPrintCommands adds OnlyBash's own commands that do something with -p to
// the names of skills and commands, which go first.
func withPrintCommands(list any) []any {
	names, _ := list.([]any)
	for _, name := range append(slices.Clone(printCommands), daemonCommands...) {
		if name = name[1:]; !slices.Contains(names, any(name)) {
			names = append(names, name)
		}
	}
	return names
}
