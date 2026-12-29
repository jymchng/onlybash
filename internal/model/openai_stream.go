package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"
)

// openAIChunk is one chat-completions stream chunk.
type openAIChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Content          chatContent     `json:"content"`
			Refusal          string          `json:"refusal"`
			ReasoningContent json.RawMessage `json:"reasoning_content"`
			Reasoning        json.RawMessage `json:"reasoning"`
			ReasoningDetails json.RawMessage `json:"reasoning_details"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
				Extra json.RawMessage `json:"extra_content"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string       `json:"finish_reason"`
		Error        *openAIError `json:"error"`
	} `json:"choices"`
	Usage *openAIUsage `json:"usage"`
	Error *openAIError `json:"error"`
}

// readOpenAIStream folds a chat-completions SSE stream into the response the
// non-streaming endpoint returns, passing content deltas to st as they
// arrive. Tool-call arguments are assembled per index, never streamed.
func readOpenAIStream(ctx context.Context, resp *http.Response, st *streamState) (whole *openAIResponse, err error) {
	quiet := watchStream(ctx, resp, st)
	defer quiet.stop()

	type call struct {
		index    int
		id, name string
		args     strings.Builder
		extra    json.RawMessage
	}
	var (
		text   chatContent
		no     strings.Builder   // a refusal
		reason strings.Builder   // this attempt's; a restarted stream has its own
		calls  = map[int]*call{} // the last with each number
		all    []*call
		finish string
		done   bool
		out    = &openAIResponse{}
	)
	defer func() { lostUsage(ctx, err, out.Usage.usage()) }()
	sse := newSSEReader(resp.Body)
	sse.touch = quiet.alive
	var ch openAIChunk
	for {
		data, err := sse.next(16 << 20)
		if err == io.EOF {
			break
		}
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
			if finish != "" {
				break // the answer is whole: only its end marker is missing
			}
			return nil, brokenOff(err)
		}
		quiet.data()
		if string(data) == "[DONE]" {
			done = true
			break
		}
		ch = openAIChunk{}
		if json.Unmarshal(data, &ch) != nil {
			continue
		}
		if ch.Error != nil {
			return nil, ch.Error.inAnswer(st.sentTo())
		}
		if ch.Model != "" {
			out.Model = ch.Model
		}
		if u := ch.Usage; u != nil {
			out.Usage = *u
			out.Usage.hour = st != nil && st.hour
		}
		for _, c := range ch.Choices {
			if c.Index != 0 {
				continue
			}
			if c.Error != nil {
				return nil, c.Error.inAnswer(st.sentTo())
			}
			if broke(c.FinishReason) {
				return nil, brokenOff(nil)
			}
			if len(c.Delta.Content) > 0 {
				text.add(c.Delta.Content)
				st.text(c.Delta.Content.of(false))
			}
			if c.Delta.Refusal != "" {
				no.WriteString(c.Delta.Refusal)
				st.text(c.Delta.Refusal)
			}
			if st.keepReasoning {
				reason.WriteString(firstText(c.Delta.ReasoningContent, c.Delta.Reasoning))
				out.details.add(c.Delta.ReasoningDetails)
			}
			for _, tc := range c.Delta.ToolCalls {
				cl := calls[tc.Index]
				if cl == nil || tc.ID != "" && cl.id != "" && tc.ID != cl.id && tc.Function.Name != "" { // Gemini gives calls at once one number
					cl = &call{index: tc.Index}
					calls[tc.Index] = cl
					all = append(all, cl)
				}
				if len(tc.Extra) > 0 {
					cl.extra = tc.Extra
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
				quiet.finished()
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !done && finish == "" {
		return nil, brokenOff(nil)
	}
	out.reasoning = reason.String()
	out.Choices = make([]openAIChoice, 1)
	choice := &out.Choices[0]
	choice.Message.Role = RoleAssistant
	choice.Message.Content, choice.Message.Refusal = text, no.String()
	choice.FinishReason = finish
	sort.SliceStable(all, func(i, j int) bool { return all[i].index < all[j].index })
	for _, cl := range all {
		var tc openAIToolCall
		tc.ID, tc.Type, tc.Extra = cl.id, "function", cl.extra
		tc.Function.Name, tc.Function.Arguments = cl.name, cl.args.String()
		choice.Message.ToolCalls = append(choice.Message.ToolCalls, tc)
	}
	return out, nil
}

// sentTo is where the request went.
func (s *streamState) sentTo() (ProviderConfig, string) {
	if s == nil || s.cfg == nil {
		return ProviderConfig{Name: "openai"}, ""
	}
	return *s.cfg, s.model
}
