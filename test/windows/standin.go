//go:build e2e

package windows

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// standIn is a model that speaks OpenAI's chat completions. The prompt picks
// the answer: "run: COMMAND" and "background: COMMAND" call bash, anything else
// is said back.
func standIn(rw http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		_, _ = io.WriteString(rw, `{"object":"list","data":[{"id":"standin-1","object":"model"}]}`)
		return
	}
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools  []json.RawMessage `json:"tools"`
		Stream bool              `json:"stream"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
		http.Error(rw, "no messages", http.StatusBadRequest)
		return
	}
	last := req.Messages[len(req.Messages)-1]
	var text string
	if json.Unmarshal(last.Content, &text) != nil {
		var parts []struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(last.Content, &parts)
		for _, part := range parts {
			text += part.Text
		}
	}
	text, _, _ = strings.Cut(text, "<system-reminder>")
	text = strings.TrimSpace(text)

	message, finish := map[string]any{"role": "assistant"}, "stop"
	call := func(tool string, arguments map[string]any) {
		data, _ := json.Marshal(arguments)
		finish = "tool_calls"
		message["tool_calls"] = []any{map[string]any{"index": 0, "id": "call_" + strconv.Itoa(len(req.Messages)), "type": "function",
			"function": map[string]string{"name": tool, "arguments": string(data)}}}
	}
	kind, rest, _ := strings.Cut(text, ": ")
	switch {
	case strings.Contains(text, `"call_to_judge"`): // auto mode's judge
		message["content"] = `{"decision":"allow"}`
	case last.Role == "tool":
		message["content"] = "The tool is done."
	case kind == "run" && len(req.Tools) > 0:
		call("bash", map[string]any{"command": rest})
	case kind == "background" && len(req.Tools) > 0:
		call("bash", map[string]any{"command": rest, "run_in_background": true})
	default:
		message["content"] = "You said: " + text
	}
	usage := map[string]int{"prompt_tokens": 100, "completion_tokens": 20, "total_tokens": 120}
	if !req.Stream {
		_ = json.NewEncoder(rw).Encode(map[string]any{"id": "x", "object": "chat.completion", "model": "standin-1", "usage": usage,
			"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": finish}}})
		return
	}
	rw.Header().Set("Content-Type", "text/event-stream")
	send := func(choice map[string]any) {
		chunk, _ := json.Marshal(map[string]any{"id": "x", "object": "chat.completion.chunk", "model": "standin-1", "usage": usage, "choices": []any{choice}})
		_, _ = fmt.Fprintf(rw, "data: %s\n\n", chunk)
		_ = http.NewResponseController(rw).Flush()
	}
	send(map[string]any{"index": 0, "delta": message})
	send(map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish})
	_, _ = io.WriteString(rw, "data: [DONE]\n\n")
}
