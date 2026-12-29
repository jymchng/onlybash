package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
)

// streamIdleTimeout ends a stream that has sent nothing for this long. A
// whole-request timeout would cut off long replies that are still arriving.
// API_TIMEOUT_MS sets it too.
var streamIdleTimeout = func() time.Duration {
	if d, ok := envvar.Millis("API_TIMEOUT_MS"); ok && d > 0 {
		return requestTimeout()
	}
	return 5 * time.Minute
}()

// answerTimeout is how long a request on an open connection waits for its
// answer to begin.
var answerTimeout = requestTimeout()

// streamHTTPClient has no overall timeout: it bounds the wait for response
// headers, and readers bound the gaps between events.
var streamHTTPClient = &http.Client{Transport: modelTransport}

// streamClientOr returns c, or the streaming default.
func streamClientOr(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return streamHTTPClient
}

// anthropicStreamEvent is the union of the Messages API's SSE payloads.
type anthropicStreamEvent struct {
	Type         string             `json:"type"`
	Index        int                `json:"index"`
	Message      *anthropicResponse `json:"message"`
	ContentBlock *anthropicPart     `json:"content_block"`
	Delta        struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
		Thinking    string `json:"thinking"`
		Signature   string `json:"signature"`
	} `json:"delta"`
	Usage *struct {
		InputTokens        int64 `json:"input_tokens"`
		OutputTokens       int64 `json:"output_tokens"`
		CacheReadTokens    int64 `json:"cache_read_input_tokens"`
		CacheCreationToken int64 `json:"cache_creation_input_tokens"`
		cacheCreation
		ServerTools struct {
			WebSearches int64 `json:"web_search_requests"`
		} `json:"server_tool_use"`
	} `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// maxStreamBlocks bounds the content blocks a server can make us hold.
const maxStreamBlocks = 10000

// readAnthropicStream folds a Messages API event stream into the response
// the non-streaming endpoint would have returned.
func readAnthropicStream(ctx context.Context, resp *http.Response, st *streamState) (whole *anthropicResponse, err error) {
	quiet := watchStream(ctx, resp, st)
	defer quiet.stop()

	out := &anthropicResponse{hour: st != nil && st.hour}
	defer func() { lostUsage(ctx, err, out.usage()) }()
	var blocks []anthropicPart
	var inputs, texts []*strings.Builder // pointers: a Builder must not move once written
	var kept *blockKeeper                // this attempt's; nil unless reasoning is kept
	if st != nil && st.keepReasoning {
		kept = &blockKeeper{}
	}
	sse := newSSEReader(resp.Body)
	sse.touch = quiet.alive
	var ev anthropicStreamEvent
	done := false
	for {
		data, err := sse.next(16 << 20)
		if err == io.EOF {
			break
		}
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
			if out.StopReason != "" {
				break // the answer is whole: only its end marker is missing
			}
			return nil, brokenOff(err)
		}
		ev = anthropicStreamEvent{}
		if err := json.Unmarshal(data, &ev); err != nil {
			continue
		}
		if ev.Index < 0 || ev.Index >= maxStreamBlocks {
			return nil, errs.Errorf("anthropic: stream has a content block %d: %w", ev.Index, ErrInvalidRequest)
		}
		if ev.Type != "ping" {
			quiet.data()
		}
		switch ev.Type {
		case "message_start":
			if ev.Message != nil {
				out.ID, out.Model, out.Role, out.Usage = ev.Message.ID, ev.Message.Model, ev.Message.Role, ev.Message.Usage
			}
		case "content_block_start":
			for len(blocks) <= ev.Index {
				blocks = append(blocks, anthropicPart{})
				inputs = append(inputs, &strings.Builder{})
				texts = append(texts, &strings.Builder{})
			}
			kept.start(ev.Index, data)
			if ev.ContentBlock != nil {
				blocks[ev.Index] = *ev.ContentBlock
				texts[ev.Index].Reset()
				texts[ev.Index].WriteString(ev.ContentBlock.Text)
			}
		case "content_block_delta":
			if ev.Index >= len(blocks) {
				continue
			}
			kept.delta(ev.Index, ev.Delta.Type, ev.Delta.Thinking, ev.Delta.Signature)
			switch ev.Delta.Type {
			case "text_delta":
				texts[ev.Index].WriteString(ev.Delta.Text)
				st.text(ev.Delta.Text)
			case "input_json_delta":
				inputs[ev.Index].WriteString(ev.Delta.PartialJSON)
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				out.StopReason = ev.Delta.StopReason
				quiet.finished()
			}
			if u := ev.Usage; u != nil {
				out.Usage.OutputTokens = u.OutputTokens
				if n := u.ServerTools.WebSearches; n > 0 {
					out.Usage.ServerTools.WebSearches = n
				}
				if u.InputTokens > 0 {
					out.Usage.InputTokens = u.InputTokens
				}
				if u.CacheReadTokens > 0 {
					out.Usage.CacheReadTokens = u.CacheReadTokens
				}
				if u.CacheCreationToken > 0 {
					out.Usage.CacheCreationToken = u.CacheCreationToken
				}
				if u.Creation != nil {
					out.Usage.Creation = u.Creation
				}
			}
		case "message_stop":
			done = true
		case "error":
			msg := "stream error"
			if ev.Error != nil {
				msg = ev.Error.Type + ": " + ev.Error.Message
				switch ev.Error.Type {
				case "overloaded_error":
					// Retried first; when retries run out it is reported
					// as a rate limit, as before.
					return nil, errs.Errorf("anthropic: %s: %w (%w)", msg, ErrRateLimited, errDown)
				case "rate_limit_error":
					return nil, errs.Errorf("anthropic: %s: %w", msg, ErrRateLimited)
				case "api_error":
					// An upstream failure mid-stream, e.g. "WebSocket stream
					// error: IO error: Connection reset by peer (os error 104)".
					return nil, errs.Errorf("anthropic: %s: %w", msg, errDown)
				}
			}
			return nil, errs.Errorf("anthropic: %s", msg)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !done && out.StopReason == "" {
		return nil, brokenOff(nil)
	}
	for i := range blocks {
		if texts[i].Len() > 0 {
			blocks[i].Text = texts[i].String()
		}
		if blocks[i].Type == "tool_use" {
			if s := inputs[i].String(); s != "" {
				// Kept even when it is not whole JSON: the runtime refuses
				// the call, where {} would run it without its arguments.
				blocks[i].Input = json.RawMessage(s)
			} else if len(blocks[i].Input) == 0 {
				blocks[i].Input = json.RawMessage(`{}`)
			}
		}
	}
	out.Content = blocks
	out.blocks = kept.blocks(blocks)
	return out, nil
}

// blockKeeper rebuilds a streamed reply's content array as the API would
// have returned it whole, unknown fields included. A nil keeper does nothing.
type blockKeeper struct {
	fields []map[string]json.RawMessage
	// thinking and signature collect the deltas of each block.
	thinking, signature []*strings.Builder
	// lost is set by a delta this code cannot rebuild: the array is then
	// not kept, because part of it must never be sent.
	lost bool
}

func (k *blockKeeper) start(i int, event []byte) {
	if k == nil {
		return
	}
	for len(k.fields) <= i {
		k.fields = append(k.fields, nil)
		k.thinking = append(k.thinking, &strings.Builder{})
		k.signature = append(k.signature, &strings.Builder{})
	}
	var ev struct {
		ContentBlock map[string]json.RawMessage `json:"content_block"`
	}
	if json.Unmarshal(event, &ev) != nil || ev.ContentBlock == nil {
		k.lost = true
		return
	}
	k.fields[i] = ev.ContentBlock
	for name, b := range map[string]*strings.Builder{"thinking": k.thinking[i], "signature": k.signature[i]} {
		var s string
		if raw, ok := ev.ContentBlock[name]; ok && json.Unmarshal(raw, &s) != nil {
			k.lost = true
		}
		b.Reset()
		b.WriteString(s)
	}
}

func (k *blockKeeper) delta(i int, kind, thinking, signature string) {
	if k == nil {
		return
	}
	switch kind {
	case "text_delta", "input_json_delta": // read from the folded blocks
	case "thinking_delta":
		k.thinking[i].WriteString(thinking)
	case "signature_delta":
		k.signature[i].WriteString(signature)
	default:
		k.lost = true
	}
}

// blocks is the content array, given the folded blocks for their text and
// input; nil when it could not be rebuilt.
func (k *blockKeeper) blocks(folded []anthropicPart) []json.RawMessage {
	if k == nil || k.lost {
		return nil
	}
	out := make([]json.RawMessage, len(k.fields))
	for i, f := range k.fields {
		if f == nil {
			return nil
		}
		set := func(name string, v any) {
			if raw, err := json.Marshal(v); err == nil {
				f[name] = raw
			}
		}
		switch folded[i].Type {
		case "thinking":
			set("thinking", k.thinking[i].String())
			set("signature", k.signature[i].String())
		case "text":
			set("text", folded[i].Text)
		case "tool_use":
			set("input", folded[i].Input)
		}
		raw, err := json.Marshal(f)
		if err != nil {
			return nil
		}
		out[i] = raw
	}
	return out
}
