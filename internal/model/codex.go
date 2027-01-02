package model

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Codex is the ChatGPT-subscription provider: the Responses API served at
// chatgpt.com/backend-api/codex, authenticated with a ChatGPT OAuth session
// (`onlybash auth login codex`). Measured requirements (2026-12-06):
// store:false, stream:true, flat function tools, and the headers
// chatgpt-account-id, openai-beta, originator and session_id. A successful
// stream may carry no content-type, so the body decides how it is read.
type Codex struct {
	cfg       ProviderConfig
	sessionID string
}

var _ Provider = (*Codex)(nil)

// CodexBaseURL is the ChatGPT Codex backend.
const CodexBaseURL = "https://chatgpt.com/backend-api/codex"

// NewCodex builds the provider. cfg.TokenSource is required.
func NewCodex(cfg ProviderConfig) (*Codex, error) {
	if cfg.TokenSource == nil {
		return nil, errors.New("chatgpt: not signed in; run `onlybash auth login codex`")
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	id = id[0:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:32]
	return &Codex{cfg: cfg, sessionID: id}, nil
}

// Name identifies the provider.
func (c *Codex) Name() string { return "chatgpt" }

func (c *Codex) base() string { return baseURLOr(c.cfg.BaseURL, CodexBaseURL) }

func (c *Codex) headers(ctx context.Context, r *http.Request) error {
	tok, account, err := c.cfg.TokenSource(ctx)
	if err != nil {
		return errs.Errorf("chatgpt: %w", err)
	}
	calls.SetHeader(r.Header, "Authorization", "Bearer "+tok)
	calls.SetHeader(r.Header, "chatgpt-account-id", account)
	calls.SetHeader(r.Header, "openai-beta", "responses=experimental")
	calls.SetHeader(r.Header, "originator", "codex_cli_rs")
	calls.SetHeader(r.Header, "session_id", c.sessionID)
	setSessionHeaders(r)
	for k, v := range c.cfg.Headers {
		calls.SetHeader(r.Header, k, v)
	}
	return nil
}

type codexItem struct {
	_         [0]func()
	Type      string           `json:"type"`
	Role      string           `json:"role,omitempty"`
	Content   any              `json:"content,omitempty"` // []codexContent, or []codexPart with images
	Name      string           `json:"name,omitempty"`
	Arguments string           `json:"arguments,omitempty"`
	CallID    string           `json:"call_id,omitempty"`
	Output    any              `json:"output,omitempty"` // a string, or []codexPart with images
	Extra     *json.RawMessage `json:"-"`
}

type codexContent struct {
	_    [0]func()
	Type string `json:"type"`
	Text string `json:"text"`
}

// codexPart is one part of a tool result or prompt that has images.
type codexPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

// codexOutput is a tool result's or prompt's text, in a list with its images
// when it has any.
func codexOutput(m Message) any {
	text := withReminder(m.Content, m.Reminder)
	if len(m.Images) == 0 {
		return text
	}
	var parts []codexPart
	if text != "" {
		parts = append(parts, codexPart{Type: "input_text", Text: text})
	}
	for _, img := range m.Images {
		parts = append(parts, codexPart{Type: "input_image", ImageURL: img.dataURL()})
	}
	return parts
}

// Complete performs one turn.
func (c *Codex) Complete(ctx context.Context, req Request) (*Response, error) {
	return c.CompleteStream(ctx, req, StreamHandler{})
}

// CompleteStream performs one Responses API turn, passing each output text
// delta to h.Text as it arrives.
func (c *Codex) CompleteStream(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	if msgs := withoutPDF(req.Messages, pdfNotTakenText); msgs != nil {
		req.Messages = msgs
	}
	return withoutRefusedImages(ctx, c.cfg, req, func(req Request) (*Response, error) {
		return withoutRefusedEffort(ctx, c.cfg, req, func(req Request) (*Response, error) { return c.completeStream(ctx, req, h) })
	})
}

func (c *Codex) completeStream(ctx context.Context, req Request, h StreamHandler) (*Response, error) {
	ctx = countSilences(ctx, req)
	modelName := req.Model
	if modelName == "" {
		modelName = c.cfg.Model
	}
	if modelName == "" {
		return nil, errors.New("chatgpt: no model chosen; pick one with /model")
	}
	body := map[string]any{
		"model":               modelName,
		"instructions":        req.System,
		"input":               codexInput(req.Messages),
		"stream":              true,
		"store":               false,
		"tool_choice":         "auto",
		"parallel_tool_calls": false,
	}
	if e := TakenEffort(WireCodex, c.cfg.Reasoning.Efforts, "", req.Effort); e != "" {
		body["reasoning"] = map[string]any{"effort": e}
	}
	if k := req.Cache.Key; k != "" && !req.Cache.Disabled && c.cfg.PromptCache != CacheOff {
		// As the Codex CLI does: one key per conversation keeps its turns on
		// the same prompt cache.
		body["prompt_cache_key"] = k
		if r := req.Cache.retentionValue(); r != "" {
			body["prompt_cache_retention"] = r
		}
	}
	if len(req.Tools) > 0 {
		tools := make([]map[string]any, 0, len(req.Tools))
		for _, t := range forOpenAI(req.Tools, c.cfg.BaseURL) {
			tools = append(tools, map[string]any{
				"type": "function", "name": t.Name, "description": t.Description,
				"strict": false, "parameters": t.Parameters,
			})
		}
		body["tools"] = tools
	}
	payload, err := json.Marshal(body)
	payload = withExtraBody(payload, req.EffortCap)
	if err != nil {
		return nil, errs.Errorf("chatgpt: encode request: %w", err)
	}
	st := &streamState{h: h}
	return retryTransient(ctx, st, func() (*Response, error) { return c.send(ctx, payload, modelName, st) })
}

// send posts one Responses API request and reads its stream.
func (c *Codex) send(ctx context.Context, payload []byte, modelName string, st *streamState) (*Response, error) {
	resp, gaveUp, err := doWithRetry(ctx, modelName, streamClientOr(c.cfg.HTTPClient), func() (*http.Request, error) {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/responses", bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		calls.SetHeader(httpReq.Header, "Content-Type", "application/json")
		calls.SetHeader(httpReq.Header, "Accept", "text/event-stream")
		if err := c.headers(ctx, httpReq); err != nil {
			return nil, err
		}
		return httpReq, nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		if p := new(Problem); errors.As(connectionProblem(c.cfg, err), &p) {
			return nil, p
		}
		return nil, errs.Errorf("chatgpt: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 600))
		if resp.StatusCode != http.StatusTooManyRequests && isContextOverflow(string(snippet)) {
			return nil, errs.Errorf("%w: %s", ErrContextOverflow, truncateStr(string(snippet), 600))
		}
		err := codexHTTPError(resp.StatusCode, modelName, snippet)
		if resp.StatusCode >= 500 || strings.Contains(err.Error(), "is not available on this ChatGPT plan") {
			err = errs.Errorf("%w (%w)", err, ErrUnavailable)
		} else if resp.StatusCode == http.StatusTooManyRequests {
			err = errs.Errorf("%w (%w)", err, ErrRateLimited)
		}
		return nil, withGaveUp(err, gaveUp)
	}
	quiet := watchStream(ctx, resp, st)
	defer quiet.stop()
	out, err := parseCodexStream(&watchedBody{resp.Body, quiet}, modelName, st)
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, err
}

func codexInput(msgs []Message) []codexItem {
	var in []codexItem
	for _, m := range msgs {
		switch m.Role {
		case RoleSystem:
			continue // sent as instructions
		case RoleTool:
			in = append(in, codexItem{Type: "function_call_output", CallID: m.ToolCallID, Output: codexOutput(m)})
		case RoleAssistant:
			if m.Content != "" {
				in = append(in, codexItem{Type: "message", Role: "assistant",
					Content: []codexContent{{Type: "output_text", Text: m.Content}}})
			}
			for _, tc := range m.ToolCalls {
				in = append(in, codexItem{Type: "function_call", Name: tc.Name, Arguments: objectArguments(tc.Arguments), CallID: tc.ID})
			}
		default:
			item := codexItem{Type: "message", Role: "user", Content: codexOutput(m)}
			if text, ok := item.Content.(string); ok {
				item.Content = []codexContent{{Type: "input_text", Text: text}}
			}
			in = append(in, item)
		}
	}
	return in
}

// parseCodexStream is parseResponses for ChatGPT.
func parseCodexStream(r io.Reader, modelName string, st *streamState) (*Response, error) {
	out, _, err := parseResponses("chatgpt", r, modelName, st)
	return out, err
}

// parseResponses reads the SSE body (or a whole JSON response, if the body
// turns out to be one) of the Responses API into a Response, and the output
// items it is made of. who is named in errors.
func parseResponses(who string, r io.Reader, modelName string, st *streamState) (*Response, []json.RawMessage, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	peek, _ := br.Peek(1)
	if len(peek) == 1 && peek[0] == '{' {
		var whole struct {
			Response json.RawMessage `json:"response"`
		}
		data, err := io.ReadAll(io.LimitReader(br, 32<<20))
		if err != nil {
			return nil, nil, err
		}
		if json.Unmarshal(data, &whole) == nil && len(whole.Response) > 0 {
			data = whole.Response
		}
		out, err := codexFinalFor(who, data, modelName, "", nil)
		return out, outputItems(data), err
	}

	var text strings.Builder
	calls := map[string]*ToolCall{}
	var order []string
	var items []json.RawMessage
	var final json.RawMessage
	done := false
	sse := newSSEReaderFrom(br)
	var ev codexStreamEvent
	for {
		data, err := sse.next(16 << 20)
		if err == io.EOF {
			break
		}
		if err != nil {
			if final != nil {
				break // the answer is whole
			}
			return nil, nil, brokenOff(err)
		}
		if string(data) == "[DONE]" {
			done = true
			continue
		}
		ev = codexStreamEvent{}
		if json.Unmarshal(data, &ev) != nil {
			continue
		}
		switch ev.Type {
		case "response.output_text.delta", "response.refusal.delta":
			text.WriteString(ev.Delta)
			st.text(ev.Delta)
		case "response.output_item.done":
			var item codexOutItem
			if json.Unmarshal(ev.Item, &item) != nil {
				continue
			}
			items = append(items, bytes.Clone(ev.Item))
			if item.Type == "function_call" {
				key := item.CallID
				if _, ok := calls[key]; !ok {
					order = append(order, key)
				}
				calls[key] = &ToolCall{ID: item.CallID, Name: item.Name, Arguments: item.Arguments}
			}
		case "response.completed", "response.incomplete":
			final = ev.Response
		case "response.failed", "error":
			msg := ev.Message
			if len(ev.Error) > 0 && string(ev.Error) != "null" {
				msg = strings.TrimSpace(msg + " " + string(ev.Error))
			}
			if msg == "" {
				msg = string(ev.Response)
			}
			if strings.TrimSpace(msg) == "" || ev.Code != nil && ev.Code != "" {
				msg = string(data)
			}
			if passingError(msg, codexErrorCodes(data)...) {
				return nil, nil, errs.Errorf("%s: %s: %w", who, truncateStr(msg, 400), errDown)
			}
			if about := fieldOfBody(data); text.Len() == 0 && (strings.Contains(strings.ToLower(msg), "image") || about.maybeEffort()) {
				return nil, nil, &fieldError{errs.Errorf("%s: %s: %w", who, truncateStr(msg, 400), ErrInvalidRequest), about}
			}
			if strings.Contains(msg, "usage_limit_reached") || strings.Contains(msg, "rate_limit") {
				return nil, nil, limitedUntil(errs.Errorf("%s: %s (%w)", who, truncateStr(msg, 400), ErrRateLimited), bodyReset(data, time.Now()))
			}
			return nil, nil, errs.Errorf("%s: %s", who, truncateStr(msg, 400))
		}
	}
	var tc []ToolCall
	for _, k := range order {
		tc = append(tc, *calls[k])
	}
	if final == nil && (!done || text.Len() == 0 && len(tc) == 0) {
		return nil, nil, brokenOff(nil) // what came of it is a part, and must not pass for the whole
	}
	out, err := codexFinalFor(who, final, modelName, text.String(), tc)
	if whole := outputItems(final); len(whole) >= len(items) {
		items = whole
	}
	return out, items, err
}

// codexStreamEvent is one SSE event of the Responses stream.
type codexStreamEvent struct {
	Type     string          `json:"type"`
	Delta    string          `json:"delta"`
	Item     json.RawMessage `json:"item"`
	Response json.RawMessage `json:"response"`
	Error    json.RawMessage `json:"error"`
	Message  string          `json:"message"`
	Code     any             `json:"code"` // a word, or a gateway's HTTP status
}

// codexErrorCodes is what an error event says about its kind besides its text.
func codexErrorCodes(data []byte) []any {
	type kind struct {
		Code any `json:"code"`
		Type any `json:"type"`
	}
	var ev struct {
		Code     any     `json:"code"`
		Status   float64 `json:"status"`
		Error    kind    `json:"error"`
		Response struct {
			Error kind `json:"error"`
		} `json:"response"`
	}
	_ = json.Unmarshal(data, &ev) // a field of another type stays empty
	return []any{ev.Status, ev.Code, ev.Error.Code, ev.Error.Type, ev.Response.Error.Code, ev.Response.Error.Type}
}

// outputItems are the output items of a response object.
func outputItems(raw json.RawMessage) []json.RawMessage {
	var r struct {
		Output []json.RawMessage `json:"output"`
	}
	_ = json.Unmarshal(raw, &r)
	return r.Output
}

type codexOutItem struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
	CallID    string `json:"call_id"`
	Content   []struct {
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	} `json:"content"`
}

func codexFinal(raw json.RawMessage, modelName, text string, calls []ToolCall) (*Response, error) {
	return codexFinalFor("chatgpt", raw, modelName, text, calls)
}

// codexFinalFor merges the completed response object (usage, any items the
// deltas missed) with streamed text and tool calls.
func codexFinalFor(who string, raw json.RawMessage, modelName, text string, calls []ToolCall) (*Response, error) {
	var r struct {
		Output []codexOutItem `json:"output"`
		Status string         `json:"status"`
		// Incomplete says why an "incomplete" response ended.
		Incomplete struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
			// input_tokens includes the cached subset, as on the Chat API.
			InputTokensDetails struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"input_tokens_details"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &r)
	}
	if r.Error != nil && r.Error.Message != "" {
		return nil, errs.Errorf("%s: %s", who, truncateStr(r.Error.Message, 600))
	}
	// A call that was cut off may be only here: the stream has no
	// output_item.done for it.
	noText, noCalls := text == "", len(calls) == 0
	refused := false
	var b strings.Builder
	for _, it := range r.Output {
		switch it.Type {
		case "message":
			for _, c := range it.Content {
				refused = refused || c.Refusal != ""
				b.WriteString(c.Text + c.Refusal)
			}
		case "function_call":
			if !noCalls {
				continue
			}
			calls = append(calls, ToolCall{ID: it.CallID, Name: it.Name, Arguments: it.Arguments})
		}
	}
	if noText {
		text = b.String()
	}
	stop := "end_turn"
	switch {
	case r.Status == "incomplete" && len(calls) == 0 && r.Incomplete.Reason == StopFilter:
		stop = StopFilter
	case r.Status == "incomplete" && (len(calls) == 0 || r.Incomplete.Reason == "" || r.Incomplete.Reason == "max_output_tokens"):
		stop = StopMaxTokens
	case len(calls) > 0:
		stop = "tool_use"
	case refused:
		stop = StopRefusal
	}
	return &Response{
		Message: Message{Role: RoleAssistant, Content: text, ToolCalls: calls},
		Usage: NormalizeUsage(Usage{
			InputTokens:  r.Usage.InputTokens,
			OutputTokens: r.Usage.OutputTokens,
			CacheRead:    r.Usage.InputTokensDetails.CachedTokens,
		}, true),
		StopReason: stop,
		Model:      modelName,
	}, nil
}

// codexModels lists the account's models (GET {base}/models). The catalogue
// depends on the ChatGPT plan.
func codexModels(ctx context.Context, cfg ProviderConfig) ([]string, error) {
	if cfg.TokenSource == nil {
		return nil, errors.New("not signed in")
	}
	c := &Codex{cfg: cfg}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/models?client_version=0.177.3", nil)
	if err != nil {
		return nil, err
	}
	if err := c.headers(ctx, req); err != nil {
		return nil, err
	}
	resp, err := clientOr(cfg.HTTPClient).Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errs.Errorf("chatgpt models: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Models []struct {
			Visibility string `json:"visibility"`
			Priority   *int   `json:"priority"`
			Slug       string `json:"slug"`
			ID         string `json:"id"`
		} `json:"models"`
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&body); err != nil {
		return nil, err
	}
	// Lower priorities lead the Codex picker. Retain the response order for
	// ties and for older catalogues that carry no priorities.
	sort.SliceStable(body.Models, func(i, j int) bool {
		a, b := body.Models[i].Priority, body.Models[j].Priority
		return a != nil && (b == nil || *a < *b)
	})
	var ids []string
	seen := make(map[string]bool)
	for _, m := range body.Models {
		id := firstNonEmptyStr(m.Slug, m.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if m.Visibility == "" || m.Visibility == "list" {
			ids = append(ids, id)
		}
	}
	for _, d := range body.Data {
		if d.ID != "" && !seen[d.ID] {
			ids = append(ids, d.ID)
			seen[d.ID] = true
		}
	}
	return ids, nil
}

func firstNonEmptyStr(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

//go:noinline
func truncateStr(s string, n int) string {
	s = withoutData(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// planLacksModel is "The 'gpt-5.1-codex' model is not supported when using Codex
// with a ChatGPT account.", and not "'x' is not supported with this model".
var planLacksModel = lazyregexp.New(`(?i)\bmodel (?:['"\x60]?[\w.:/-]+['"\x60]? )?(?:is )?not supported\b`)

// codexHTTPError turns a failed Codex response into a sentence that names the
// cause. The endpoint answers {"error":{"message","code",...}} or
// {"detail": ...}; a model outside the plan's catalogue is the common case
// (measured: 400 model_not_found / model_not_in_accessible_catalog).
func codexHTTPError(status int, modelName string, body []byte) (err error) {
	var e struct {
		Detail any `json:"detail"`
		Error  *struct {
			Message string `json:"message"`
			Code    string `json:"code"`
			Type    string `json:"type"`
			Param   string `json:"param"`
		} `json:"error"`
	}
	msg, code := strings.TrimSpace(string(body)), ""
	if json.Unmarshal(body, &e) == nil {
		switch {
		case e.Error != nil:
			msg, code = e.Error.Message, e.Error.Code
			if code == "" {
				code = e.Error.Type
			}
		case e.Detail != nil:
			if d, ok := e.Detail.(string); ok {
				msg = d
			} else if b, err := json.Marshal(e.Detail); err == nil {
				msg = string(b)
			}
		}
	}
	failure, details := httpFailure(status, code, msg)
	about := fieldOfBody(body)
	about.says = msg
	defer func() { err = &fieldError{&refusedError{err, failure, details}, about} }()
	lower := strings.ToLower(code + " " + msg)
	switch {
	case status >= 400 && status < 500 && status != http.StatusTooManyRequests && (strings.Contains(lower, "image") || about.maybeEffort()):
		return errs.Errorf("chatgpt: HTTP %d %s: %s: %w", status, code, truncateStr(msg, 600), ErrInvalidRequest)
	case strings.Contains(lower, "model_not_found") || strings.Contains(lower, "not_in_accessible_catalog") ||
		planLacksModel.MatchString(msg):
		failure = "model_not_found"
		return errs.Errorf("chatgpt: model %q is not available on this ChatGPT plan (HTTP %d %s). "+
			"Pick one your account offers with /model: %s", modelName, status, code, truncateStr(msg, 300))
	case status == http.StatusUnauthorized:
		return errs.Errorf("chatgpt: the ChatGPT session was refused (HTTP 401): %s. Run `onlybash auth login codex`", truncateStr(msg, 300))
	}
	if code != "" {
		return errs.Errorf("chatgpt: HTTP %d %s: %s", status, code, truncateStr(msg, 600))
	}
	return errs.Errorf("chatgpt: HTTP %d: %s", status, truncateStr(msg, 600))
}

// errDown is a server's own failure in the middle of its stream: sent again,
// and when that does not help the model is not available.
var errDown = errs.Errorf("%w (%w)", ErrTransient, ErrUnavailable)

// passingError reports whether an error event in a stream is worth another
// try. Its codes (a word, a type or an HTTP status) decide; its text does
// only when they say nothing.
func passingError(msg string, codes ...any) bool {
	named, passing := false, false
	for _, c := range codes {
		if c == nil {
			continue
		}
		s := strings.ToLower(fmt.Sprint(c))
		if n, err := strconv.Atoi(s); err == nil {
			switch {
			case n >= 500 || n == http.StatusRequestTimeout:
				passing = true
			case n >= 400 && n != http.StatusTooManyRequests:
				return false
			}
			continue
		}
		switch s {
		case "", "error", "none", "null", "unknown", "unknown_error":
			continue
		}
		if strings.HasPrefix(s, "invalid_request") {
			return false
		}
		named = true
		for _, hint := range []string{"timeout", "timed_out", "unavailable", "connection", "upstream", "gateway", "servererror", "api_error", "apierror", "stream_error"} {
			passing = passing || strings.Contains(s, hint)
		}
		passing = passing || transientStreamMessage(s)
	}
	return passing || !named && transientStreamMessage(msg)
}

// transientStreamMessage reports whether a stream's error event describes a
// passing upstream failure (a reset connection, a broken upstream stream, a
// server error) rather than a problem with the request.
func transientStreamMessage(msg string) bool {
	m := strings.ToLower(msg)
	for _, hint := range []string{"connection reset", "stream error", "server_error", "internal error", "internal_error", "overloaded", "broken pipe", "unexpected eof", "timed out"} {
		if strings.Contains(m, hint) {
			return true
		}
	}
	return false
}
