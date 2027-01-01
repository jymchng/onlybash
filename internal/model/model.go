// Package model defines the model-provider abstraction used by the Freehand
// runtime. Providers are interchangeable; the runtime prescribes no workflow.
package model

import (
	"context"
	"errors"
)

// Role values for chat messages.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Message is one entry in the model conversation.
type Message struct {
	Role string `json:"role"`
	// Content is the assistant text (may be empty when tool calls exist).
	Content string `json:"content,omitempty"`
	// ToolCalls requested by the assistant.
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	// ToolCallID links a tool result back to the call.
	ToolCallID string `json:"tool_call_id,omitempty"`
	Name       string `json:"name,omitempty"`
	// Reminder is runtime context sent with this message only on the wire
	// (a <system-reminder> block: the permission mode, task list and
	// remaining budget, PRD-044). Providers add it after the message's own
	// content — a separate text block where the API allows one — so a tool
	// result keeps its exact content. It is never part of the transcript.
	Reminder string `json:"reminder,omitempty"`
	// Reasoning is what the model thought before this assistant message,
	// for providers that need it back (PRD-055); nil when none was kept.
	Reasoning *Reasoning `json:"reasoning,omitempty"`
	// Images belong to a tool result or a user's prompt (PRD-073).
	Images []Image `json:"images,omitempty"`
}

// ToolCall is a model-requested tool invocation.
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // raw JSON
	// Extra is JSON that the provider wants back with the call, unchanged:
	// the signature of Gemini's thoughts (extra_content).
	Extra string `json:"extra,omitempty"`
}

// ToolSchema describes a tool available to the model.
type ToolSchema struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
	// Strict is what goes to the Anthropic API instead, which refuses the
	// whole request for one schema that it does not take; nil if this does.
	Strict *StrictTool `json:"-"`
	// OpenAI is the same for the OpenAI protocol.
	OpenAI *StrictTool `json:"-"`
}

// forOpenAI are the tools as the OpenAI protocol takes them. A server on this
// computer gets those that OpenAI refuses too: it decides for itself.
func forOpenAI(tools []ToolSchema, baseURL string) []ToolSchema {
	out := make([]ToolSchema, 0, len(tools))
	for _, t := range tools {
		if s := t.OpenAI; s != nil && !s.Refused {
			t.Description, t.Parameters = s.Description, s.Parameters
		} else if s != nil && !OnThisComputer(baseURL) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// LeavesOut reports whether p would send its model a request without t, since
// its API takes no schema of it.
func LeavesOut(p Provider, t *ToolSchema) bool {
	switch p := p.(type) {
	case *Anthropic:
		return t.Strict != nil && t.Strict.Refused
	case *OpenAI:
		return t.OpenAI != nil && t.OpenAI.Refused && !OnThisComputer(p.cfg.BaseURL)
	case *Codex:
		return t.OpenAI != nil && t.OpenAI.Refused && !OnThisComputer(p.cfg.BaseURL)
	}
	return false
}

// StrictTool is a tool for an API that checks the schemas.
type StrictTool struct {
	Description string
	Parameters  map[string]any
	// Refused leaves the tool out: no schema of it would be taken.
	Refused bool
}

// Usage reports token accounting for one completion.
type Usage struct {
	InputTokens  int64 `json:"input_tokens"`
	OutputTokens int64 `json:"output_tokens"`
	CacheRead    int64 `json:"cache_read_tokens,omitempty"`
	// CacheWrite counts prompt tokens written to the cache this request
	// (Anthropic's cache_creation_input_tokens); they bill at a premium.
	CacheWrite int64 `json:"cache_write_tokens,omitempty"`
	// CacheWriteHour are those of CacheWrite that are kept for an hour, which
	// costs more than the usual five minutes.
	CacheWriteHour int64 `json:"cache_write_hour_tokens,omitempty"`
	// WebSearches are the searches the API made for Request.Search.
	WebSearches int64 `json:"web_searches,omitempty"`
}

// webSearchUSD is what Anthropic's API takes for a search, next to the tokens.
const webSearchUSD = 10.0 / 1000

// Total returns the billable token count.
func (u Usage) Total() int64 { return u.InputTokens + u.OutputTokens }

// Request is a completion request.
type Request struct {
	Model       string
	System      string
	Messages    []Message
	Tools       []ToolSchema
	MaxTokens   int
	Temperature float64
	// Stop is an optional list of stop sequences.
	Stop []string
	// Cache controls prompt caching for this request (see PromptCache).
	Cache PromptCache
	// Effort is the reasoning effort: one of EffortLevels or a word of the provider's; ""
	// leaves the provider's default. A model with fewer levels gets the
	// nearest below (TakenEffort).
	Effort string
	// EffortCap is the highest level that may go out (maxEffortLevel), "" for
	// no limit. Effort is within it already; it is for what ONLYBASH_EXTRA_BODY
	// adds.
	EffortCap string
	// Search offers the provider's own web search. Only Anthropic's API is
	// asked for it.
	Search *Search
	// Judge marks a request of auto mode's judge, for Fake.
	Judge bool
	// NoThinking asks for a reply without thinking, where the model and the
	// settings (reasoning.off) allow it.
	NoThinking bool
	// ThinkingSummary asks for a summary of the thinking, where a model that
	// always thinks leaves its text out. It changes nothing else.
	ThinkingSummary bool
	// HasFallback says that another model takes over when this one is not
	// available: a silent provider is then not asked again.
	HasFallback bool
	// oldMax sends MaxTokens by its older name (withoutRefusedMax).
	oldMax bool
}

// Search limits a provider's web search. Allowed and Blocked are domains; the
// API takes one of the two.
type Search struct {
	MaxUses          int
	Allowed, Blocked []string
}

// Page is a hit of a provider's web search.
type Page struct{ Title, URL, Age string }

// Response is a completion response.
type Response struct {
	Message    Message `json:"message"`
	Usage      Usage   `json:"usage"`
	StopReason string  `json:"stop_reason"`
	Model      string  `json:"model"`
	// Found are the pages of a request with Search; SearchError is why a
	// search of it failed.
	Found       []Page `json:"-"`
	SearchError string `json:"-"`
	// ReasoningOff is how many assistant messages had no reasoning to send
	// back when that made the provider turn thinking off for this request
	// (PRD-055); 0 when it did not.
	ReasoningOff int `json:"reasoning_off,omitempty"`
	// EffortRefused is set when the provider does not take the effort the
	// request asked for, so that it went without one (card #321).
	EffortRefused *EffortRefusal `json:"-"`
}

// EffortRefusal is an effort a provider does not take for a model.
type EffortRefusal struct {
	Provider, Model, Effort string
	// Used is the level the request was taken with, "" for none.
	Used string
	// Level says that the provider refused this level and not the field, and
	// Takes which ones it named.
	Level bool
	Takes []string
}

// Provider is implemented by model backends (Anthropic, OpenAI-compatible,
// scripted fake).
type Provider interface {
	// Name identifies the provider.
	Name() string
	// Complete performs one model turn.
	Complete(ctx context.Context, req Request) (*Response, error)
}

// StreamHandler receives a streamed model call as it arrives. Text gets each
// chunk of assistant text (never tool-call JSON) in order; Restart is called
// when a broken stream is sent again after some text was already passed to
// Text, so the receiver drops that text. Both run on the provider's
// goroutine and must not block; either may be nil.
type StreamHandler struct {
	Text    func(delta string)
	Restart func()
}

// StreamingProvider is a Provider that can pass text on as the model
// produces it. CompleteStream returns the same Response Complete would;
// Complete stays the fallback for providers without streaming.
type StreamingProvider interface {
	Provider
	CompleteStream(ctx context.Context, req Request, h StreamHandler) (*Response, error)
}

// streamState tracks one streamed call across retries.
type streamState struct {
	h       StreamHandler
	emitted bool
	// last says that the request is not sent again when its stream breaks.
	last bool
	// keepReasoning asks the stream readers to rebuild the reasoning.
	keepReasoning bool
	// cfg and model are what the request went to, for errors in the stream.
	cfg   *ProviderConfig
	model string
	// hour says that the request asked for a cache of an hour.
	hour bool
}

// text passes a delta on and remembers that something was shown.
func (s *streamState) text(delta string) {
	if s == nil || s.h.Text == nil || delta == "" {
		return
	}
	s.emitted = true
	s.h.Text(delta)
}

// restart tells the receiver to drop what an attempt that failed already
// passed on, before the request is sent again.
func (s *streamState) restart() {
	if s == nil || !s.emitted {
		return
	}
	s.emitted = false
	if s.h.Restart != nil {
		s.h.Restart()
	}
}

// Common model errors.
var (
	ErrContextOverflow = errors.New("context window exceeded")
	ErrRateLimited     = errors.New("rate limited")
	ErrInvalidRequest  = errors.New("invalid request")
	// ErrUnavailable marks a model that cannot answer now, whatever it is
	// asked: its server fails or is overloaded, or it does not exist. A
	// fallback model may. A rate limit is ErrRateLimited, and a lost
	// connection is not marked: it holds for the other models as well.
	ErrUnavailable = errors.New("the model is not available")
	// ErrTransient marks a failure of the response stream itself (the
	// connection reset mid-stream, an upstream api_error or overloaded
	// event, a stream that ended early): the whole request is retried.
	ErrTransient = errors.New("transient stream failure")
)

// CacheWriteRate returns the effective cache-write rate.
func (p Pricing) CacheWriteRate() float64 {
	if p.CacheWritePerMTok > 0 {
		return p.CacheWritePerMTok
	}
	return p.InputPerMTok * 1.25
}

// CacheWriteHourRate is the rate for tokens kept for an hour: Anthropic takes
// twice the input rate. A higher cacheWrite is one that a person set for them.
func (p Pricing) CacheWriteHourRate() float64 {
	return max(2*p.InputPerMTok, p.CacheWriteRate())
}

// CacheReadRate returns the effective cached-input rate.
func (p Pricing) CacheReadRate() float64 {
	if p.CacheReadPerMTok > 0 {
		return p.CacheReadPerMTok
	}
	return p.InputPerMTok
}

func contains(s, sub string) bool {
	if len(sub) == 0 || len(s) < len(sub) {
		return false
	}
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// UsageCost converts token usage to USD using pricing.
// UsageCost prices a completion. InputTokens is expected to already exclude
// cached tokens (see NormalizeUsage); use it when a provider reports totals.
func UsageCost(u Usage, p Pricing) float64 {
	return float64(u.InputTokens)/1e6*p.InputPerMTok +
		float64(u.CacheRead)/1e6*p.CacheReadRate() +
		float64(u.CacheWrite-u.CacheWriteHour)/1e6*p.CacheWriteRate() +
		float64(u.CacheWriteHour)/1e6*p.CacheWriteHourRate() +
		float64(u.OutputTokens)/1e6*p.OutputPerMTok +
		float64(u.WebSearches)*webSearchUSD
}

// NormalizeUsage makes provider usage comparable: when a provider reports the
// cached count inside the prompt total (OpenAI style), the uncached input is
// reduced so cached tokens are billed once, at the cache rate. Gateways to
// Anthropic count the tokens written to the cache in that total as well.
func NormalizeUsage(u Usage, promptTotalIncludesCache bool) Usage {
	if !promptTotalIncludesCache {
		return u
	}
	if u.CacheRead > 0 && u.CacheRead <= u.InputTokens {
		u.InputTokens -= u.CacheRead
	}
	if u.CacheWrite > 0 && u.CacheWrite <= u.InputTokens {
		u.InputTokens -= u.CacheWrite
	}
	return u
}

// withReminder joins a message's content and its wire-only reminder for APIs
// whose message content is a single string.
func withReminder(content, reminder string) string {
	switch {
	case reminder == "":
		return content
	case content == "":
		return reminder
	}
	return content + "\n\n" + reminder
}
