package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// OpenAI is a Provider backed by the OpenAI chat-completions API. It works
// against any OpenAI-compatible base URL.
type OpenAI struct {
	cfg ProviderConfig
}

// Compile-time assertion that OpenAI satisfies Provider.
var _ Provider = (*OpenAI)(nil)

// NewOpenAI builds a chat-completions provider. BaseURL defaults to
// https://api.openai.com; APIKey is optional so that local compatible servers
// can run without authentication.
func NewOpenAI(cfg ProviderConfig) (*OpenAI, error) {
	// No built-in model: see NewAnthropic.
	if cfg.Reasoning.Replay == "" {
		cfg.Reasoning.Replay = cfg.dialect().replay
	}
	return &OpenAI{cfg: cfg}, nil
}

// Name identifies the provider.
func (o *OpenAI) Name() string { return "openai" }

type openAIRequest struct {
	Model       string          `json:"model"`
	Messages    []openAIMessage `json:"messages"`
	Tools       []openAITool    `json:"tools,omitempty"`
	MaxTokens   int             `json:"max_completion_tokens,omitempty"`
	OldMax      int             `json:"max_tokens,omitempty"` // in its place: withoutRefusedMax
	Temperature float64         `json:"temperature,omitempty"`
	Stop        []string        `json:"stop,omitempty"`
	// ReasoningEffort is for reasoning models.
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
	// PromptCacheKey routes requests of one conversation to the same cache
	// (OpenAI, Azure).
	PromptCacheKey string `json:"prompt_cache_key,omitempty"`
	// PromptCacheRetention asks for extended cache lifetime ("24h") where the
	// provider supports it (OpenAI and compatible servers).
	PromptCacheRetention string `json:"prompt_cache_retention,omitempty"`
	// Stream asks for server-sent chunks (only when a StreamHandler wants
	// text as it arrives); StreamOptions asks for usage in the last chunk.
	Stream        bool                 `json:"stream,omitempty"`
	StreamOptions *openAIStreamOptions `json:"stream_options,omitempty"`
	// reasoningOff counts the assistant messages whose missing reasoning
	// turns thinking off for this request (Response.ReasoningOff).
	reasoningOff int
	// noThinking does so because the request asked for it.
	noThinking bool
	// hour says that the breakpoints ask for a cache of an hour.
	hour bool
}

type openAIStreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type openAIMessage struct {
	Role string `json:"role"`
	// Content is a string, or []openAIPart when a cache breakpoint is set
	// or it holds images.
	Content    any              `json:"content,omitempty"`
	ToolCalls  []openAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
	Name       string           `json:"name,omitempty"`
	// ReasoningContent goes back only to providers that ask for it; empty
	// but present when the model returned none.
	ReasoningContent *string         `json:"reasoning_content,omitempty"`
	Reasoning        string          `json:"reasoning,omitempty"`
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
}

// openAIPart is a text or image content part; gateways that front Anthropic or Gemini
// (OpenRouter and similar) read cache_control on it.
type openAIPart struct {
	_            [0]func()
	Type         string        `json:"type"`
	Text         string        `json:"text,omitempty"`
	ImageURL     *openAIImage  `json:"image_url,omitempty"`
	CacheControl *cacheControl `json:"cache_control,omitempty"`
}

type openAIImage struct {
	URL string `json:"url"`
}

// openAIImages is the message that carries the images of a round's tool
// results: a tool message takes text only.
func openAIImages(images []Image) openAIMessage {
	return openAIMessage{Role: RoleUser, Content: openAIParts("The images of the tool results above, in order:", images)}
}

func openAIParts(text string, images []Image) []openAIPart {
	parts := []openAIPart{{Type: "text", Text: text}}
	for _, img := range images {
		parts = append(parts, openAIPart{Type: "image_url", ImageURL: &openAIImage{URL: img.dataURL()}})
	}
	return parts
}

type openAIToolCall struct {
	_        [0]func()
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
	Extra json.RawMessage `json:"extra_content,omitempty"`
}

type openAITool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description,omitempty"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type openAIChoice struct {
	Message struct {
		Role      string           `json:"role"`
		Content   chatContent      `json:"content"`
		Refusal   string           `json:"refusal"`
		ToolCalls []openAIToolCall `json:"tool_calls"`
		// ReasoningContent stays raw: a server that puts something else
		// than a string there must not break a reply nobody keeps it for.
		ReasoningContent json.RawMessage `json:"reasoning_content"`
		Reasoning        json.RawMessage `json:"reasoning"`
		ReasoningDetails json.RawMessage `json:"reasoning_details"`
	} `json:"message"`
	FinishReason string       `json:"finish_reason"`
	Error        *openAIError `json:"error"`
}

type openAIResponse struct {
	Model   string         `json:"model"`
	Choices []openAIChoice `json:"choices"`
	Usage   openAIUsage    `json:"usage"`
	Error   *openAIError   `json:"error"`
	// reasoning is the reply's reasoning as text, details its
	// reasoning_details.
	reasoning string
	details   details
}

// openAIUsage is the usage object of chat-completions responses and stream
// chunks. Every OpenAI-compatible server reports cache accounting in one of
// these shapes; both the streamed and whole-body paths decode the same type
// so cache reports never depend on whether the answer streamed.
type openAIUsage struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	CacheReadTokens  int64 `json:"cache_read_input_tokens"`
	// OpenAI-compatible servers report cached prompt tokens here.
	PromptTokensDetails struct {
		CachedTokens     int64 `json:"cached_tokens"`
		CacheWriteTokens int64 `json:"cache_write_tokens"` // OpenRouter's
		// LiteLLM's name for Anthropic's cache_creation.
		Creation *cacheLives `json:"cache_creation_token_details"`
	} `json:"prompt_tokens_details"`
	// Responses-style details, also seen on some chat-completions proxies.
	InputTokensDetails struct {
		CachedTokens int64 `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	// Some gateways (including the local proxy) use this key instead.
	CacheReadInputTokens int64 `json:"cache_read_input_tokens_detail"`
	// DeepSeek and compatible servers split the prompt into cache hits
	// and misses; hit tokens are the cached part of prompt_tokens.
	PromptCacheHitTokens  int64 `json:"prompt_cache_hit_tokens"`
	PromptCacheMissTokens int64 `json:"prompt_cache_miss_tokens"`
	PromptTokensCached    int64 `json:"prompt_tokens_cached"`
	CachedTokens          int64 `json:"cached_tokens"` // Moonshot's, Together's
	// Gateways fronting Anthropic report cache writes under these names.
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
	CacheWriteInputTokens    int64 `json:"cache_write_input_tokens"`
	cacheCreation
	hour bool // the request asked for a cache of an hour
}

// usage converts a provider usage object to the normalized runtime form.
func (u openAIUsage) usage() Usage {
	// OpenAI-compatible APIs report prompt_tokens as the total including
	// cached tokens; normalize so cached tokens are not billed twice.
	out := NormalizeUsage(Usage{
		InputTokens:  u.PromptTokens,
		OutputTokens: u.CompletionTokens,
		CacheRead: cachedTokens(
			u.PromptTokensDetails.CachedTokens,
			u.InputTokensDetails.CachedTokens,
			u.CacheReadTokens,
			u.CacheReadInputTokens,
			u.PromptCacheHitTokens,
			u.PromptTokensCached,
			u.CachedTokens,
		),
		CacheWrite: cachedTokens(
			u.CacheCreationInputTokens,
			u.CacheWriteInputTokens,
			u.PromptTokensDetails.CacheWriteTokens,
		),
	}, true)
	if u.Creation == nil {
		u.Creation = u.PromptTokensDetails.Creation
	}
	out.CacheWriteHour = u.hourOf(out.CacheWrite, u.hour)
	return out
}

// cachedTokens picks the first non-zero cached-token count; providers disagree
// on which field carries it.
func cachedTokens(candidates ...int64) int64 {
	for _, n := range candidates {
		if n > 0 {
			return n
		}
	}
	return 0
}

// Complete performs one chat-completions turn.
func (o *OpenAI) Complete(ctx context.Context, req Request) (*Response, error) {
	return o.CompleteStream(ctx, req, StreamHandler{})
}

// CompleteStream performs one chat-completions turn. With h.Text set it asks
// for a streamed response and passes content deltas on as they arrive; a
// gateway that answers with one JSON body, or refuses the stream request
// with 400, is read the whole-body way, so streaming is never required.
func (o *OpenAI) CompleteStream(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	if msgs := withoutPDF(req.Messages, pdfNotTakenText); msgs != nil {
		req.Messages = msgs
	}
	return withoutRefusedImages(ctx, o.cfg, req, func(req Request) (*Response, error) {
		return withoutRefusedTemperature(ctx, o.cfg, req, func(req Request) (*Response, error) {
			return withoutRefusedEffort(ctx, o.cfg, req, func(req Request) (*Response, error) {
				return withoutRefusedMax(ctx, o.cfg, req, func(req Request) (*Response, error) { return o.orOther(ctx, req, h) })
			})
		})
	})
}

func (o *OpenAI) completeStream(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	ctx = countSilences(ctx, req)
	body := o.buildRequest(req)
	if body.Model == "" {
		return nil, errNoModel(o.cfg.Name)
	}
	url := o.cfg.openaiURL("chat/completions")
	encode := func(b openAIRequest) ([]byte, error) {
		payload, err := json.Marshal(b)
		if err != nil {
			return nil, errs.Errorf("openai: encode request: %w", err)
		}
		if b.reasoningOff > 0 || b.noThinking {
			if payload, err = mergeBody(payload, o.cfg.Reasoning.Off); err != nil {
				return nil, errs.Errorf("openai: turn reasoning off: %w", err)
			}
		}
		return withExtraBody(payload, req.EffortCap), nil
	}
	if h.Text != nil {
		streamed := body
		streamed.Stream = true
		streamed.StreamOptions = &openAIStreamOptions{IncludeUsage: true}
		payload, err := encode(streamed)
		if err != nil {
			return nil, err
		}
		st := &streamState{h: h, keepReasoning: o.replays(), cfg: &o.cfg, model: body.Model, hour: body.hour}
		resp, err := retryTransient(ctx, st, func() (*Response, error) { return o.send(ctx, req, body, url, payload, st) })
		if !errors.Is(err, errStreamRefused) {
			return resp, err
		}
	}
	payload, err := encode(body)
	if err != nil {
		return nil, err
	}
	return o.send(ctx, req, body, url, payload, nil)
}

// errStreamRefused is a streamed request the server rejected with 400; it is
// sent again without streaming.
var errStreamRefused = errors.New("openai: stream request refused")

// send posts one chat-completions request, retrying connection failures and
// retryable statuses, and reads the response: SSE chunks when the server
// streams, otherwise one JSON body.
func (o *OpenAI) send(ctx context.Context, req Request, body openAIRequest, url string, payload []byte, st *streamState) (*Response, error) {
	client := clientOr(o.cfg.HTTPClient)
	if st != nil {
		client = streamClientOr(o.cfg.HTTPClient)
	}
	reqCtx, stop := context.WithCancel(ctx)
	defer stop()
	if o.cfg.Cloud != nil {
		resp, err := cloudAnswer(reqCtx, o.cfg, client, body.Model, payload)
		if err != nil {
			return nil, err
		}
		return o.read(ctx, body, url, resp, nil, st, stop)
	}
	resp, gaveUp, err := doWithRetry(ctx, body.Model, client, func() (*http.Request, error) {
		httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(payload))
		if err != nil {
			return nil, errs.Errorf("openai: build request: %w", err)
		}
		calls.SetHeader(httpReq.Header, "Content-Type", "application/json")
		o.cfg.setAuth(httpReq, "Authorization", true)
		if key := req.Cache.Key; key != "" && !req.Cache.Disabled && o.cfg.PromptCache != CacheOff && (strings.Contains(url, "api.x.ai") || strings.Contains(url, "api.grok.com")) {
			// xAI routes a conversation to its cache by this header.
			calls.SetHeader(httpReq.Header, "x-grok-conv-id", key)
		}
		return httpReq, nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, connectionProblem(o.cfg, err)
	}
	return o.read(ctx, body, url, resp, gaveUp, st, stop)
}

// read reads what send got.
func (o *OpenAI) read(ctx context.Context, body openAIRequest, url string, resp *http.Response, gaveUp error, st *streamState, stop func()) (*Response, error) {
	defer resp.Body.Close()

	if st != nil && resp.StatusCode == http.StatusOK && strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		out, err := readOpenAIStream(ctx, resp, st)
		if err != nil {
			return nil, err
		}
		readToEnd(resp.Body, stop)
		return o.response(out, body), nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, errs.Errorf("openai: read response: %w", err)
	}
	if st != nil && resp.StatusCode == http.StatusBadRequest && !isContextOverflow(string(raw)) && namesAPI(string(raw)) == "" && !(body.ReasoningEffort != "" && fieldOf(statusProblem(o.cfg, body.Model, url, resp.StatusCode, raw)).refusesEffort(body.ReasoningEffort)) && !refusesMax(string(raw), body.maxName()) {
		return nil, errStreamRefused
	}
	if resp.StatusCode != http.StatusOK {
		return nil, withGaveUp(statusProblem(o.cfg, body.Model, url, resp.StatusCode, raw), gaveUp)
	}

	var out openAIResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, notAPIProblem(o.cfg, url, raw, err)
	}
	out.Usage.hour = body.hour
	if len(out.Choices) > 0 && out.Error == nil {
		out.Error = out.Choices[0].Error
	}
	if out.Error != nil {
		return nil, out.Error.inAnswer(o.cfg, body.Model)
	}
	if len(out.Choices) == 0 {
		return nil, errs.Errorf("openai: the provider sent an answer with nothing in it. Send it again, or pick another model with /model: %w", ErrInvalidRequest)
	}
	if broke(out.Choices[0].FinishReason) {
		return nil, brokenOff(nil)
	}
	if st != nil {
		// A gateway that ignored "stream": the whole answer arrives at once.
		st.text(out.Choices[0].Message.Content.of(false) + out.Choices[0].Message.Refusal)
	}
	if o.replays() {
		m := &out.Choices[0].Message
		out.reasoning = firstText(m.ReasoningContent, m.Reasoning)
		out.details.add(m.ReasoningDetails)
	}
	return o.response(&out, body), nil
}

// replays reports whether the model's reasoning is kept and sent back.
func (o *OpenAI) replays() bool { return o.cfg.Reasoning.Replay.Wire() == WireOpenAI }

// response converts a reply to body and attaches its reasoning. A reply
// made with thinking turned off has none, which is not the same as a model
// that thought nothing.
func (o *OpenAI) response(in *openAIResponse, body openAIRequest) *Response {
	out := fromOpenAIResponse(in)
	out.ReasoningOff = body.reasoningOff
	if o.replays() && body.reasoningOff == 0 {
		r := &Reasoning{Text: in.reasoning, Provider: o.cfg.Name, Model: body.Model}
		switch o.cfg.Reasoning.Replay {
		case ReplayDetails:
			r.Native = in.details.native()
		case ReplayParts:
			r.Native = in.Choices[0].Message.Content.native()
		}
		if len(r.Native) > 0 {
			r.Text = ""
		}
		if len(r.Native) > 0 || r.Text != "" || o.cfg.Reasoning.Replay == ReplayContent {
			out.Message.Reasoning = r
		}
	}
	return out
}

// maxName is the name that the output limit is sent with, "" without one.
func (b *openAIRequest) maxName() string {
	switch {
	case b.MaxTokens > 0:
		return newMax
	case b.OldMax > 0:
		return oldMax
	}
	return ""
}

func (o *OpenAI) buildRequest(req Request) openAIRequest {
	modelName := req.Model
	if modelName == "" {
		modelName = o.cfg.Model
	}
	out := openAIRequest{
		Model:           modelName,
		Temperature:     req.Temperature,
		Stop:            req.Stop,
		ReasoningEffort: o.cfg.Reasoning.effort(req.Effort),
	}
	d := o.cfg.dialect()
	if req.MaxTokens > 0 {
		if out.MaxTokens = req.MaxTokens; req.oldMax {
			out.MaxTokens, out.OldMax = 0, req.MaxTokens
		}
	}
	if req.System != "" {
		out.Messages = append(out.Messages, openAIMessage{Role: RoleSystem, Content: req.System})
	}
	for _, t := range forOpenAI(req.Tools, o.cfg.BaseURL) {
		var tool openAITool
		tool.Type = "function"
		tool.Function.Name = t.Name
		tool.Function.Description = t.Description
		tool.Function.Parameters = t.Parameters
		out.Tools = append(out.Tools, tool)
	}
	if req.NoThinking && len(o.cfg.Reasoning.Off) > 0 {
		out.noThinking, out.ReasoningEffort = true, ""
	}
	replay := o.replays()
	if replay && len(req.Tools) > 0 && len(o.cfg.Reasoning.Off) > 0 {
		// The API refuses a request with tools when an earlier reply lacks
		// its reasoning, so one gap means none is sent and thinking is
		// turned off. Without a way to turn it off, what there is is sent.
		missing := 0
		for _, m := range req.Messages {
			if _, ok := contentReasoning(m, o.cfg.Name); m.Role == RoleAssistant && !ok {
				missing++
			}
		}
		replay = missing == 0
		if missing > 0 {
			out.reasoningOff, out.ReasoningEffort = missing, ""
		}
	}
	var images []Image
	for i, m := range req.Messages {
		msg := openAIMessage{
			Role:       m.Role,
			ToolCallID: d.callID(m.ToolCallID),
			Name:       m.Name,
		}
		if d.noName {
			msg.Name = ""
		}
		if text := withReminder(m.Content, m.Reminder); text != "" || m.Role == RoleTool {
			msg.Content = text
		}
		if msg.Role == "" {
			msg.Role = RoleUser
		}
		for _, tc := range m.ToolCalls {
			var call openAIToolCall
			call.ID = d.callID(tc.ID)
			call.Type = "function"
			call.Function.Name = tc.Name
			call.Function.Arguments = objectArguments(tc.Arguments)
			call.Extra = o.extraContent(tc, len(msg.ToolCalls) == 0)
			msg.ToolCalls = append(msg.ToolCalls, call)
		}
		if replay && m.Role == RoleAssistant {
			o.giveBack(&msg, m, modelName)
		}
		if m.Role == RoleTool {
			images = append(images, m.Images...)
		} else if len(m.Images) > 0 {
			msg.Content = openAIParts(withReminder(m.Content, m.Reminder), m.Images)
		}
		out.Messages = append(out.Messages, msg)
		if len(images) > 0 && (i+1 == len(req.Messages) || req.Messages[i+1].Role != RoleTool) {
			// After the last result: the results must follow their calls.
			out.Messages = append(out.Messages, openAIImages(images))
			images = nil
		}
	}
	if !req.Cache.Disabled {
		switch openAICacheStyle(o.cfg.PromptCache, o.cfg.BaseURL) {
		case CacheKey:
			if key := strings.TrimSpace(req.Cache.Key); key != "" {
				out.PromptCacheKey = key
				out.PromptCacheRetention = req.Cache.retentionValue()
			}
		case CacheControl:
			markOpenAIBreakpoints(out.Messages, &cacheControl{Type: "ephemeral", TTL: req.Cache.ttlValue()})
			out.hour = req.Cache.ttlValue() != ""
		}
	}
	return out
}

func fromOpenAIResponse(in *openAIResponse) *Response {
	choice := in.Choices[0]
	msg := Message{Role: RoleAssistant, Content: choice.Message.Content.of(false) + choice.Message.Refusal}
	for _, tc := range choice.Message.ToolCalls {
		msg.ToolCalls = append(msg.ToolCalls, ToolCall{
			Extra:     keptExtra(tc.Extra),
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: tc.Function.Arguments,
		})
	}
	stop := choice.FinishReason
	switch {
	case stop == "length", stop == "model_length", stop == StopMaxTokens:
		stop = StopMaxTokens
	case len(msg.ToolCalls) > 0:
		stop = "tool_use"
	case choice.Message.Refusal != "":
		stop = StopRefusal
	case stop == "stop", stop == "eos":
		stop = "end_turn"
	}
	return &Response{
		Message:    msg,
		Usage:      in.Usage.usage(),
		StopReason: stop,
		Model:      in.Model,
	}
}

// markOpenAIBreakpoints sets cache_control on the system prompt and the two
// newest messages with text, as on the Anthropic API: the gateway forwards
// them to providers that need explicit breakpoints.
func markOpenAIBreakpoints(msgs []openAIMessage, cc *cacheControl) {
	mark := func(m *openAIMessage) bool {
		text, ok := m.Content.(string)
		if !ok || text == "" {
			return false
		}
		m.Content = []openAIPart{{Type: "text", Text: text, CacheControl: cc}}
		return true
	}
	if len(msgs) > 0 && msgs[0].Role == RoleSystem {
		mark(&msgs[0])
	}
	left := 2
	for i := len(msgs) - 1; i > 0 && left > 0; i-- {
		if msgs[i].Role != RoleSystem && mark(&msgs[i]) {
			left--
		}
	}
}
