package model

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Anthropic is a Provider backed by the Anthropic Messages API.
type Anthropic struct {
	cfg ProviderConfig
}

// Compile-time assertion that Anthropic satisfies Provider.
var _ Provider = (*Anthropic)(nil)

// NewAnthropic builds an Anthropic Messages provider. APIKey is required
// unless KeyOptional is set, and BaseURL defaults to https://api.anthropic.com.
func NewAnthropic(cfg ProviderConfig) (*Anthropic, error) {
	if strings.TrimSpace(cfg.APIKey) == "" && !cfg.KeyOptional {
		return nil, fmt.Errorf("anthropic: api key is required")
	}
	// No built-in model: it comes from settings, /model or the provider's
	// own /models list (OnlyBash never hardcodes model details).
	return &Anthropic{cfg: cfg}, nil
}

// Name identifies the provider.
func (a *Anthropic) Name() string { return "anthropic" }

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	System      []anthropicSystem  `json:"system,omitempty"`
	Messages    []anthropicMessage `json:"messages"`
	Tools       []anthropicTool    `json:"tools,omitempty"`
	Temperature float64            `json:"temperature,omitempty"`
	StopSeqs    []string           `json:"stop_sequences,omitempty"`
	Stream      bool               `json:"stream,omitempty"`
	// OutputConfig carries effort (output_config.effort).
	OutputConfig map[string]any `json:"output_config,omitempty"`
}

// anthropicSystem is one system prompt block. Marking the final block with
// cache_control creates a prompt-cache breakpoint covering the system prompt.
type anthropicSystem struct {
	Type         string        `json:"type"`
	Text         string        `json:"text"`
	CacheControl *cacheControl `json:"cache_control,omitempty"`
}

// cacheControl requests ephemeral prompt caching for the preceding content.
type cacheControl struct {
	Type string `json:"type"`
	TTL  string `json:"ttl,omitempty"`
}

// maxCacheBreakpoints is the Messages API's limit per request.
const maxCacheBreakpoints = 4

type anthropicMessage struct {
	Role    string          `json:"role"`
	Content []anthropicPart `json:"content"`
}

// anthropicPart is one content block. Only the fields relevant to its type are
// populated.
type anthropicPart struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	// Content is a tool result: a string, or []anthropicPart with images.
	Content any             `json:"content,omitempty"`
	Source  *anthropicImage `json:"source,omitempty"`
	IsError bool            `json:"is_error,omitempty"`
	// CacheControl marks a conversation cache breakpoint on this block.
	CacheControl *cacheControl `json:"cache_control,omitempty"`
	// native is the block as a reply held it, sent back unchanged (see
	// MarshalJSON).
	native json.RawMessage
}

// anthropicImage is the source of an image block.
type anthropicImage struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

// toolResultContent is a tool result's text, in a list with its images when
// it has any.
func toolResultContent(m Message) any {
	if len(m.Images) == 0 {
		if m.Content == "" {
			return nil
		}
		return m.Content
	}
	var parts []anthropicPart
	if strings.TrimSpace(m.Content) != "" {
		parts = append(parts, anthropicPart{Type: "text", Text: m.Content})
	}
	return append(parts, imageParts(m)...)
}

func imageParts(m Message) (parts []anthropicPart) {
	for _, img := range m.Images {
		parts = append(parts, anthropicPart{Type: "image", Source: &anthropicImage{Type: "base64", MediaType: img.MediaType, Data: img.Data}})
	}
	return parts
}

type anthropicTool struct {
	Name         string         `json:"name"`
	Description  string         `json:"description,omitempty"`
	InputSchema  map[string]any `json:"input_schema"`
	CacheControl *cacheControl  `json:"cache_control,omitempty"`
}

type anthropicResponse struct {
	ID      string          `json:"id"`
	Model   string          `json:"model"`
	Role    string          `json:"role"`
	Content []anthropicPart `json:"content"`
	Usage   struct {
		InputTokens        int64 `json:"input_tokens"`
		OutputTokens       int64 `json:"output_tokens"`
		CacheReadTokens    int64 `json:"cache_read_input_tokens"`
		CacheCreationToken int64 `json:"cache_creation_input_tokens"`
	} `json:"usage"`
	StopReason string `json:"stop_reason"`
	// blocks is Content as received, kept only when reasoning is.
	blocks []json.RawMessage
}

// Complete performs one Messages API turn.
func (a *Anthropic) Complete(ctx context.Context, req Request) (*Response, error) {
	return a.CompleteStream(ctx, req, StreamHandler{})
}

// CompleteStream performs one Messages API turn, passing each text_delta to
// h.Text as it arrives.
func (a *Anthropic) CompleteStream(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	return withoutRefusedImages(a.cfg, req, func(req Request) (*Response, error) {
		return withoutRefusedTemperature(a.cfg, req, func(req Request) (*Response, error) { return a.completeStream(ctx, req, h) })
	})
}

func (a *Anthropic) completeStream(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	body := a.buildRequest(req)
	if body.Model == "" {
		return nil, errNoModel(a.cfg.Name)
	}
	// Stream so large max_tokens are accepted and long replies are not cut
	// off by a request timeout; the events are folded into one response.
	body.Stream = true
	payload, err := json.Marshal(body)
	payload = withExtraBody(payload)
	if err != nil {
		return nil, fmt.Errorf("anthropic: encode request: %w", err)
	}
	url := a.cfg.anthropicURL("messages")
	st := &streamState{h: h, keepReasoning: a.cfg.Reasoning.Replay == ReplayThinking}
	return retryTransient(ctx, st, func() (*Response, error) { return a.send(ctx, body.Model, url, payload, st) })
}

// send posts one Messages API request, retrying connection failures and
// retryable statuses, and reads its response.
func (a *Anthropic) send(ctx context.Context, modelName, url string, payload []byte, st *streamState) (*Response, error) {
	client := streamClientOr(a.cfg.HTTPClient)
	resp, gaveUp, err := doWithRetry(ctx, client, func() (*http.Request, error) {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("anthropic: build request: %w", err)
		}
		httpReq.Header.Set("Content-Type", "application/json")
		a.cfg.setAuth(httpReq, "x-api-key", false)
		httpReq.Header.Set("anthropic-version", "2023-06-01")
		return httpReq, nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, fmt.Errorf("anthropic: request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		out, err := readAnthropicStream(ctx, resp.Body, st)
		if err != nil {
			return nil, err
		}
		return a.response(out, modelName), nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("anthropic: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, withGaveUp(anthropicError(resp.StatusCode, raw), gaveUp)
	}

	var out anthropicResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("anthropic: decode response: %w", err)
	}
	if st.keepReasoning {
		var body struct {
			Content []json.RawMessage `json:"content"`
		}
		if json.Unmarshal(raw, &body) == nil {
			out.blocks = body.Content
		}
	}
	return a.response(&out, modelName), nil
}

// response converts a reply from modelName and attaches its reasoning.
func (a *Anthropic) response(in *anthropicResponse, modelName string) *Response {
	out := fromAnthropicResponse(in)
	if len(in.blocks) > 0 && !(in.StopReason == "max_tokens" && unsigned(in.blocks)) {
		out.Message.Reasoning = nativeReasoning(in.blocks, out.Message, a.cfg.Name, modelName)
	}
	return out
}

func (a *Anthropic) buildRequest(req Request) anthropicRequest {
	modelName := req.Model
	if modelName == "" {
		modelName = a.cfg.Model
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 8192
	}
	out := anthropicRequest{
		Model:       modelName,
		MaxTokens:   maxTokens,
		Temperature: req.Temperature,
		StopSeqs:    req.Stop,
	}
	if req.Effort != "" {
		out.OutputConfig = map[string]any{"effort": req.Effort}
	}
	// Breakpoints follow Claude Code: the system prompt and the tool block
	// are stable for a conversation, and the newest messages move the
	// breakpoint forward each turn so the whole history before them is read
	// from cache. cc is nil when caching is off.
	cc := a.cacheControl(req.Cache)
	if req.System != "" {
		out.System = []anthropicSystem{{
			Type:         "text",
			Text:         req.System,
			CacheControl: cc,
		}}
	}
	for _, t := range req.Tools {
		schema := t.Parameters
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out.Tools = append(out.Tools, anthropicTool{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: schema,
		})
	}
	// Tool definitions are also stable per agent; a breakpoint on the last one
	// caches the whole tool block alongside the system prompt.
	if n := len(out.Tools); n > 0 {
		out.Tools[n-1].CacheControl = cc
	}
	for _, m := range req.Messages {
		role := m.Role
		switch role {
		case RoleSystem:
			// System messages fold into the top-level system prompt.
			if len(out.System) == 0 {
				out.System = []anthropicSystem{{
					Type:         "text",
					Text:         m.Content,
					CacheControl: cc,
				}}
			}
			continue
		case RoleTool:
			role = RoleUser
		case RoleAssistant:
			role = RoleAssistant
		default:
			role = RoleUser
		}
		var parts []anthropicPart
		if strings.TrimSpace(m.Content) != "" {
			parts = append(parts, anthropicPart{Type: "text", Text: m.Content})
		}
		parts = append(parts, imageParts(m)...)
		for _, tc := range m.ToolCalls {
			parts = append(parts, anthropicPart{Type: "tool_use", ID: tc.ID, Name: tc.Name, Input: toolInput(tc.Arguments)})
		}
		if m.Role == RoleAssistant && a.cfg.Reasoning.Replay == ReplayThinking {
			if kept := nativeParts(m, a.cfg.Name, modelName); kept != nil {
				parts = kept
			}
		}
		if m.Role == RoleTool {
			parts = []anthropicPart{{
				Type:      "tool_result",
				ToolUseID: m.ToolCallID,
				Content:   toolResultContent(m),
			}}
		}
		if m.Reminder != "" && role == RoleUser {
			parts = append(parts, anthropicPart{Type: "text", Text: m.Reminder})
		}
		if len(parts) == 0 {
			// A turn can end without text, for one that waits for background
			// work. The API refuses blank text blocks, and joins the user
			// messages around the one left out.
			continue
		}
		out.Messages = append(out.Messages, anthropicMessage{Role: role, Content: parts})
	}
	if cc != nil {
		markMessageBreakpoints(&out, cc)
	}
	return out
}

// toolInput is a call's arguments as a tool_use input: {} when they are not
// a JSON object.
func toolInput(args string) json.RawMessage { return json.RawMessage(objectArguments(args)) }

// cacheControl is the breakpoint marker for this request, or nil when
// caching is off.
func (a *Anthropic) cacheControl(pc PromptCache) *cacheControl {
	if pc.Disabled || a.cfg.PromptCache == CacheOff {
		return nil
	}
	return &cacheControl{Type: "ephemeral", TTL: pc.ttlValue()}
}

// markMessageBreakpoints puts the breakpoints left after the system prompt
// and tools on the last blocks of the newest messages: the latest one caches
// the whole conversation for the next turn, the one before it is read back
// from the previous turn's cache.
func markMessageBreakpoints(out *anthropicRequest, cc *cacheControl) {
	used := 0
	if len(out.System) > 0 && out.System[len(out.System)-1].CacheControl != nil {
		used++
	}
	if n := len(out.Tools); n > 0 && out.Tools[n-1].CacheControl != nil {
		used++
	}
	left := min(2, maxCacheBreakpoints-used)
	for i := len(out.Messages) - 1; i >= 0 && left > 0; i-- {
		parts := out.Messages[i].Content
		n := len(parts) - 1
		for n >= 0 && parts[n].isThinking() {
			n-- // the API refuses cache_control on thinking blocks
		}
		if n < 0 {
			continue
		}
		last := &parts[n]
		if last.Type == "text" && last.Text == "" {
			continue // empty text blocks cannot carry cache_control
		}
		last.CacheControl = cc
		left--
	}
}

func fromAnthropicResponse(in *anthropicResponse) *Response {
	msg := Message{Role: RoleAssistant}
	stop := in.StopReason
	if stop == "model_context_window_exceeded" {
		stop = StopMaxTokens // the reply was cut off just the same
	}
	for i, part := range in.Content {
		switch part.Type {
		case "text":
			if msg.Content != "" {
				msg.Content += "\n"
			}
			msg.Content += part.Text
		case "tool_use":
			args := "{}"
			if len(part.Input) > 0 {
				args = string(part.Input)
			}
			if stop == StopMaxTokens && i == len(in.Content)-1 && args == "{}" {
				// Cut off before the first argument arrived: {} is the
				// block's placeholder, not what the model wrote.
				args = ""
			}
			msg.ToolCalls = append(msg.ToolCalls, ToolCall{ID: part.ID, Name: part.Name, Arguments: args})
		}
	}
	return &Response{
		Message: msg,
		Usage: Usage{
			InputTokens:  in.Usage.InputTokens,
			OutputTokens: in.Usage.OutputTokens,
			CacheRead:    in.Usage.CacheReadTokens,
			CacheWrite:   in.Usage.CacheCreationToken,
		},
		StopReason: stop,
		Model:      in.Model,
	}
}

func anthropicError(status int, body []byte) error {
	msg := strings.TrimSpace(string(body))
	if status == http.StatusTooManyRequests {
		return fmt.Errorf("anthropic: status %d: %w", status, ErrRateLimited)
	}
	if status == http.StatusBadRequest && isContextOverflow(msg) {
		return fmt.Errorf("anthropic: status %d: %s: %w", status, truncateForError(msg), ErrContextOverflow)
	}
	if status >= 400 && status < 500 {
		return fmt.Errorf("anthropic: status %d: %s: %w", status, truncateForError(msg), ErrInvalidRequest)
	}
	return fmt.Errorf("anthropic: status %d: %s", status, truncateForError(msg))
}

// sleepBackoff waits for d milliseconds or until ctx is done.
func sleepBackoff(ctx context.Context, d int) {
	t := time.NewTimer(time.Duration(d) * time.Millisecond)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// truncateForError bounds a provider's error body, which can be arbitrarily
// large. The bound is generous so the transcript can show the whole reason:
// the TUI folds it to a few rows and ctrl+o expands it.
func truncateForError(s string) string {
	const max = 8192
	s = withoutData(s)
	if len(s) > max {
		return s[:max] + "..."
	}
	return s
}
