package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// Responses is OpenAI's Responses API with an API key: OpenAI itself and xAI,
// whose newer models take no tools, or think less, by way of Chat
// Completions. Nothing is stored there (store: false), so what the model
// thought comes back encrypted and is sent again with the conversation.
type Responses struct {
	cfg ProviderConfig
}

var _ StreamingProvider = (*Responses)(nil)

// Name identifies the provider.
func (o *Responses) Name() string { return "responses" }

// Complete performs one turn.
func (o *Responses) Complete(ctx context.Context, req Request) (*Response, error) {
	return o.CompleteStream(ctx, req, StreamHandler{})
}

// CompleteStream performs one turn, passing text on as it arrives.
func (o *Responses) CompleteStream(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	if msgs := withoutPDF(req.Messages, pdfNotTakenText); msgs != nil {
		req.Messages = msgs
	}
	return withoutRefusedImages(ctx, o.cfg, req, func(req Request) (*Response, error) {
		return withoutRefusedTemperature(ctx, o.cfg, req, func(req Request) (*Response, error) {
			return withoutRefusedEffort(ctx, o.cfg, req, func(req Request) (*Response, error) { return o.completeStream(ctx, req, h) })
		})
	})
}

type responsesRequest struct {
	Model          string           `json:"model"`
	Instructions   string           `json:"instructions,omitempty"`
	Input          []any            `json:"input"`
	Tools          []responsesTool  `json:"tools,omitempty"`
	MaxTokens      int              `json:"max_output_tokens,omitempty"`
	Temperature    float64          `json:"temperature,omitempty"`
	Reasoning      *responsesEffort `json:"reasoning,omitempty"`
	CacheKey       string           `json:"prompt_cache_key,omitempty"`
	CacheRetention string           `json:"prompt_cache_retention,omitempty"`
	Include        []string         `json:"include,omitempty"`
	Store          bool             `json:"store"`
	Stream         bool             `json:"stream"`
}

type responsesEffort struct {
	Effort string `json:"effort"`
}

type responsesTool struct {
	Type        string         `json:"type"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  map[string]any `json:"parameters"`
	Strict      bool           `json:"strict"` // left out, the API rewrites the schema
}

func (o *Responses) buildRequest(req Request) responsesRequest {
	out := responsesRequest{
		Model: firstNonEmpty(req.Model, o.cfg.Model), Instructions: req.System,
		MaxTokens: max(req.MaxTokens, 0), Temperature: req.Temperature, Stream: true,
	}
	if e := o.cfg.Reasoning.effort(req.Effort); e != "" {
		out.Reasoning = &responsesEffort{e}
	}
	if strings.Contains(o.cfg.BaseURL, "api.grok.com") || strings.Contains(o.cfg.BaseURL, "api.x.ai") {
		out.Include = []string{"reasoning.encrypted_content"} // OpenAI sends it unasked
	}
	for _, t := range forOpenAI(req.Tools, o.cfg.BaseURL) {
		out.Tools = append(out.Tools, responsesTool{Type: "function", Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}
	for _, m := range req.Messages {
		if items := keptItems(m, o.cfg.Name, out.Model); items != nil {
			for _, it := range items {
				out.Input = append(out.Input, it)
			}
			continue
		}
		for _, it := range codexInput([]Message{m}) {
			out.Input = append(out.Input, it)
		}
	}
	if key := strings.TrimSpace(req.Cache.Key); key != "" && !req.Cache.Disabled && o.cfg.PromptCache != CacheOff {
		out.CacheKey = key
		if openAICacheStyle(CacheAuto, o.cfg.BaseURL) == CacheKey { // xAI has no such field
			out.CacheRetention = req.Cache.retentionValue()
		}
	}
	return out
}

func (o *Responses) completeStream(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	ctx = countSilences(ctx, req)
	body := o.buildRequest(req)
	if body.Model == "" {
		return nil, errNoModel(o.cfg.Name)
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, errs.Errorf("%s: encode request: %w", o.cfg.displayName(), err)
	}
	payload = withExtraBody(payload, req.EffortCap)
	st := &streamState{h: h}
	return retryTransient(ctx, st, func() (*Response, error) { return o.send(ctx, payload, body.Model, st) })
}

func (o *Responses) send(ctx context.Context, payload []byte, modelName string, st *streamState) (*Response, error) {
	client := streamClientOr(o.cfg.HTTPClient)
	at := o.cfg.openaiURL("responses")
	var resp *http.Response
	var gaveUp, err error
	if o.cfg.Cloud != nil {
		resp, err = cloudAnswer(ctx, o.cfg, client, modelName, payload)
		if err != nil {
			return nil, err
		}
	} else {
		resp, gaveUp, err = doWithRetry(ctx, modelName, client, func() (*http.Request, error) {
			r, err := http.NewRequestWithContext(ctx, http.MethodPost, at, bytes.NewReader(payload))
			if err != nil {
				return nil, errs.Errorf("%s: build request: %w", o.cfg.displayName(), err)
			}
			calls.SetHeader(r.Header, "Content-Type", "application/json")
			o.cfg.setAuth(r, "Authorization", true)
			return r, nil
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			return nil, connectionProblem(o.cfg, err)
		}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, withGaveUp(statusProblem(o.cfg, modelName, at, resp.StatusCode, raw), gaveUp)
	}
	quiet := watchStream(ctx, resp, st)
	defer quiet.stop()
	out, items, err := parseResponses(o.cfg.displayName(), &watchedBody{resp.Body, quiet}, modelName, st)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	out.Message.Reasoning = itemsReasoning(items, out, o.cfg.Name)
	return out, nil
}

// itemsReasoning keeps a whole reply's output items when the model thought:
// the API wants its reasoning items back with the calls that follow them, in
// their order. One without its encrypted content cannot be read there again.
func itemsReasoning(items []json.RawMessage, out *Response, provider string) *Reasoning {
	if out.StopReason != "end_turn" && out.StopReason != "tool_use" {
		return nil
	}
	thought := false
	for _, raw := range items {
		var it struct {
			Type      string `json:"type"`
			Encrypted string `json:"encrypted_content"`
		}
		if json.Unmarshal(raw, &it) != nil {
			return nil
		}
		if it.Type == "reasoning" {
			if thought = true; it.Encrypted == "" {
				return nil
			}
		}
	}
	native, err := json.Marshal(items)
	if err != nil || !thought {
		return nil
	}
	return &Reasoning{Native: native, Provider: provider, Model: out.Model}
}

// keptItems is m as the items it came as, or nil when it must be sent as text
// and calls: from another provider or model, or no longer the same.
func keptItems(m Message, provider, model string) []json.RawMessage {
	r := m.Reasoning
	if m.Role != RoleAssistant || r == nil || len(r.Native) == 0 || r.Provider != provider || r.Model != model {
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(r.Native, &items) != nil {
		return nil
	}
	was, err := codexFinal(json.RawMessage(`{"output":`+string(r.Native)+`}`), model, "", nil)
	if err != nil || was.Message.Content != m.Content || len(was.Message.ToolCalls) != len(m.ToolCalls) {
		return nil
	}
	for i, c := range was.Message.ToolCalls {
		if have := m.ToolCalls[i]; c.ID != have.ID || c.Name != have.Name || objectArguments(c.Arguments) != objectArguments(have.Arguments) {
			return nil
		}
	}
	for i, raw := range items { // a call without arguments may come with none at all
		var it codexOutItem
		if json.Unmarshal(raw, &it) == nil && it.Type == "function_call" && it.Arguments != objectArguments(it.Arguments) {
			if items[i], err = mergeBody(raw, map[string]any{"arguments": objectArguments(it.Arguments)}); err != nil {
				return nil
			}
		}
	}
	return items
}

// otherAPI are the endpoints and models that refused Chat Completions and
// named the API they want instead.
var otherAPI Lessons[Wire]

// namesAPI is the API that a refusal says to use, "" for none: "Function
// tools with reasoning_effort are not supported for … in
// /v1/chat/completions. To use function tools, use /v1/responses …" (OpenAI,
// Azure), or that Claude models answer on /messages (Command Code).
func namesAPI(text string) Wire {
	switch {
	case strings.Contains(text, "/v1/responses"):
		return WireResponses
	case strings.Contains(text, "/messages"):
		return WireAnthropic
	}
	return ""
}

// orOther runs one Chat Completions request, or the same by way of the API
// that the server wants for the model.
func (o *OpenAI) orOther(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	key := visionKey(o.cfg, firstNonEmpty(req.Model, o.cfg.Model))
	if wire, ok := otherAPI.Of(ctx, key); ok {
		return o.by(ctx, wire, req, h)
	}
	resp, err := o.completeStream(ctx, req, h)
	if !errors.Is(err, ErrInvalidRequest) {
		return resp, err
	}
	wire := namesAPI(err.Error())
	if wire == "" || o.cfg.Cloud != nil && !(wire == WireResponses && hasResponses(o.cfg.Cloud)) {
		return resp, err
	}
	resp, again := o.by(ctx, wire, req, h)
	if again != nil {
		var p *Problem
		if errors.As(again, &p) && p.noAPI {
			return nil, err // it has none: its first words say more
		}
		return nil, again
	}
	otherAPI.Learn(ctx, key, wire, &Lesson{Kind: LessonAPI, Provider: o.cfg.displayName(), Model: firstNonEmpty(req.Model, o.cfg.Model), API: wire})
	return resp, nil
}

func (o *OpenAI) by(ctx context.Context, wire Wire, req Request, h StreamHandler) (*Response, error) {
	cfg := o.cfg
	cfg.Wire = wire
	if wire == WireAnthropic {
		cfg.Reasoning = ReasoningConfig{Replay: ReplayThinking, Efforts: cfg.Reasoning.Efforts}
		return (&Anthropic{cfg: cfg}).completeStream(ctx, req, h)
	}
	return (&Responses{cfg: cfg}).completeStream(ctx, req, h)
}

// hasResponses reports whether a cloud's address has the Responses API too.
func hasResponses(c Cloud) bool {
	a, ok := c.(*Azure)
	return ok && a.responsesURL() != ""
}

// SameService reports whether address is the service at known, or a region of
// it: a gateway at another address may not have all of its APIs.
func SameService(known, address string) bool {
	k, err1 := url.Parse(known)
	a, err2 := url.Parse(address)
	return err1 == nil && err2 == nil && (strings.EqualFold(k.Hostname(), a.Hostname()) ||
		strings.HasSuffix(strings.ToLower(a.Hostname()), "."+strings.ToLower(k.Hostname())))
}
