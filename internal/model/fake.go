package model

import (
	"context"
	"sync"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/errs"
)

// FakeTurn is one scripted completion. Err, when set, makes Complete return the
// error instead of a response.
type FakeTurn struct {
	// Text is the assistant text for the turn.
	Text string
	// ToolCalls are the tool invocations the assistant requests.
	ToolCalls []ToolCall
	// Usage reports the token accounting for the turn.
	Usage Usage
	// Err, when non-nil, is returned from Complete instead of a response.
	Err error
}

// Fake is a deterministic Provider for tests. It returns scripted turns in
// order, records every request it receives, and never touches the network.
type Fake struct {
	mu       sync.Mutex
	script   []FakeTurn
	calls    int
	requests []Request
	sessions []string

	// StreamChunk, when > 0, makes CompleteStream pass each turn's text on
	// in chunks of this many bytes (UTF-8 safe) before returning.
	StreamChunk int
	// AfterStream, when set, runs after the chunks were passed on and
	// before CompleteStream returns (tests observe that text arrived first).
	AfterStream func()
	// Judge answers the requests of auto mode's judge, which use no turn of
	// the script and are not in Requests; nil allows every call.
	Judge func(req Request) (*Response, error)
}

// JudgeAllows is what a stand-in answers when auto mode's judge asks.
func JudgeAllows() (*Response, error) {
	return &Response{Message: Message{Role: RoleAssistant, Content: `{"decision":"allow"}`}}, nil
}

// Compile-time assertion that Fake can stream.
var _ StreamingProvider = (*Fake)(nil)

// CompleteStream returns the next scripted turn, first passing its text to
// h.Text in StreamChunk-sized pieces (the whole text when StreamChunk is 0).
func (f *Fake) CompleteStream(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	resp, err := f.Complete(ctx, req)
	if err != nil || h.Text == nil {
		return resp, err
	}
	text := resp.Message.Content
	size := f.StreamChunk
	if size <= 0 {
		size = len(text)
	}
	for i := 0; i < len(text); {
		end := min(i+size, len(text))
		for end < len(text) && !utf8.RuneStart(text[end]) {
			end++
		}
		h.Text(text[i:end])
		i = end
	}
	if f.AfterStream != nil {
		f.AfterStream()
	}
	return resp, nil
}

// Compile-time assertion that Fake satisfies Provider.
var _ Provider = (*Fake)(nil)

// NewFake returns a provider replaying script. When the script is exhausted,
// Complete returns a terminal empty assistant response so callers terminate.
func NewFake(script []FakeTurn) *Fake {
	return &Fake{script: script}
}

// Name identifies the provider.
func (f *Fake) Name() string { return "fake" }

// Complete returns the next scripted turn.
func (f *Fake) Complete(ctx context.Context, req Request) (*Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.Judge {
		if f.Judge != nil {
			return f.Judge(req)
		}
		return JudgeAllows()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, cloneRequest(req))
	f.sessions = append(f.sessions, SessionIDFrom(ctx))

	call := f.calls
	f.calls++
	if call >= len(f.script) {
		return &Response{
			Message:    Message{Role: RoleAssistant},
			StopReason: "end_turn",
			Model:      req.Model,
		}, nil
	}

	turn := f.script[call]
	if turn.Err != nil {
		return nil, errs.Errorf("fake turn %d: %w", call, turn.Err)
	}
	resp := &Response{
		Message: Message{
			Role:      RoleAssistant,
			Content:   turn.Text,
			ToolCalls: cloneToolCalls(turn.ToolCalls),
		},
		Usage: turn.Usage,
		Model: req.Model,
	}
	if len(turn.ToolCalls) > 0 {
		resp.StopReason = "tool_use"
	} else {
		resp.StopReason = "end_turn"
	}
	return resp, nil
}

// Requests returns a deep copy of every request recorded so far.
func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Request, len(f.requests))
	for i, r := range f.requests {
		out[i] = cloneRequest(r)
	}
	return out
}

// SessionIDs returns the session id each completion's context carried, in
// call order.
func (f *Fake) SessionIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.sessions...)
}

// Calls reports how many completions have been requested.
func (f *Fake) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func cloneRequest(r Request) Request {
	c := r
	c.Messages = make([]Message, len(r.Messages))
	for i, m := range r.Messages {
		c.Messages[i] = cloneMessage(m)
	}
	c.Tools = make([]ToolSchema, len(r.Tools))
	for i, t := range r.Tools {
		c.Tools[i] = ToolSchema{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  cloneParams(t.Parameters),
			Strict:      t.Strict,
			OpenAI:      t.OpenAI,
		}
	}
	c.Stop = append([]string(nil), r.Stop...)
	return c
}

func cloneMessage(m Message) Message {
	c := m
	c.ToolCalls = cloneToolCalls(m.ToolCalls)
	return c
}

func cloneToolCalls(in []ToolCall) []ToolCall {
	if in == nil {
		return nil
	}
	return append([]ToolCall(nil), in...)
}

func cloneParams(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		return cloneParams(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cloneValue(e)
		}
		return out
	case []string:
		return append([]string(nil), x...)
	default:
		return v
	}
}
