package model

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// openAIChunk is one chat-completions stream chunk.
type openAIChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens        int64 `json:"prompt_tokens"`
		CompletionTokens    int64 `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

// readOpenAIStream folds a chat-completions SSE stream into the response the
// non-streaming endpoint returns, passing content deltas to st as they
// arrive. Tool-call arguments are assembled per index, never streamed.
func readOpenAIStream(ctx context.Context, body io.ReadCloser, st *streamState) (*openAIResponse, error) {
	idle := time.AfterFunc(streamIdleTimeout, func() { _ = body.Close() })
	defer idle.Stop()

	type call struct {
		id, name string
		args     strings.Builder
	}
	var (
		text   strings.Builder
		calls  = map[int]*call{}
		finish string
		done   bool
		out    = &openAIResponse{}
	)
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		idle.Reset(streamIdleTimeout)
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			done = true
			break
		}
		var ch openAIChunk
		if json.Unmarshal([]byte(data), &ch) != nil {
			continue
		}
		if ch.Error != nil {
			msg := ch.Error.Message
			if transientStreamMessage(msg) || ch.Error.Type == "server_error" {
				return nil, fmt.Errorf("openai: %s: %w", truncateStr(msg, 400), ErrTransient)
			}
			return nil, fmt.Errorf("openai: %s: %w", truncateStr(msg, 400), ErrInvalidRequest)
		}
		if ch.Model != "" {
			out.Model = ch.Model
		}
		if u := ch.Usage; u != nil {
			out.Usage.PromptTokens = u.PromptTokens
			out.Usage.CompletionTokens = u.CompletionTokens
			out.Usage.PromptTokensDetails.CachedTokens = u.PromptTokensDetails.CachedTokens
		}
		for _, c := range ch.Choices {
			if c.Index != 0 {
				continue
			}
			if c.Delta.Content != "" {
				text.WriteString(c.Delta.Content)
				st.text(c.Delta.Content)
			}
			for _, tc := range c.Delta.ToolCalls {
				cl := calls[tc.Index]
				if cl == nil {
					cl = &call{}
					calls[tc.Index] = cl
				}
				if tc.ID != "" {
					cl.id = tc.ID
				}
				if tc.Function.Name != "" {
					cl.name += tc.Function.Name
				}
				cl.args.WriteString(tc.Function.Arguments)
			}
			if c.FinishReason != "" {
				finish = c.FinishReason
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := sc.Err(); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("openai: read stream: %w (%w)", err, ErrTransient)
	}
	if !done && finish == "" {
		return nil, fmt.Errorf("openai: stream ended early (no data for too long or connection closed): %w", ErrTransient)
	}
	out.Choices = make([]struct {
		Message struct {
			Role      string           `json:"role"`
			Content   string           `json:"content"`
			ToolCalls []openAIToolCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	}, 1)
	choice := &out.Choices[0]
	choice.Message.Role = RoleAssistant
	choice.Message.Content = text.String()
	choice.FinishReason = finish
	idx := make([]int, 0, len(calls))
	for i := range calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for _, i := range idx {
		cl := calls[i]
		var tc openAIToolCall
		tc.ID, tc.Type = cl.id, "function"
		tc.Function.Name, tc.Function.Arguments = cl.name, cl.args.String()
		choice.Message.ToolCalls = append(choice.Message.ToolCalls, tc)
	}
	return out, nil
}
