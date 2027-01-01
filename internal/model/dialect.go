package model

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
)

// dialect is where a service's Chat Completions differ from OpenAI's, as its
// public documentation says; docs/providers.md has the pages and the days.
type dialect struct {
	// maxTokens: the output limit is called max_tokens. A server that does
	// not know max_completion_tokens ignores it, and with it the limit.
	maxTokens bool
	// noName: a tool result has no name. Groq refuses one, OpenRouter writes
	// it in front of the text.
	noName bool
	// shortIDs: a call's id has nine letters and digits, and no other passes.
	shortIDs bool
	// noGaps: a message with calls must have a reasoning_content, though an
	// empty one, when thinking cannot be turned off.
	noGaps bool
	// replay is how the model's reasoning goes back, when the settings do not
	// say.
	replay ReplayStyle
}

var dialects = []struct {
	host, name string // the service's address, and the provider's name for a gateway to it
	dialect
}{
	{"api.openai.com", "openai", dialect{noName: true}},
	{"api.groq.com", "groq", dialect{noName: true}},
	{"openrouter.ai", "openrouter", dialect{noName: true, replay: ReplayDetails}},
	{"api.mistral.ai", "mistral", dialect{maxTokens: true, shortIDs: true, replay: ReplayParts}},
	{"api.deepseek.com", "deepseek", dialect{maxTokens: true}},
	{"api.moonshot.ai", "moonshot", dialect{noGaps: true, replay: ReplayContent}},
	{"api.together.ai", "together", dialect{maxTokens: true, replay: ReplayContent}},
	{"api.together.xyz", "", dialect{maxTokens: true, replay: ReplayContent}},
	{"api.fireworks.ai", "fireworks", dialect{replay: ReplayContent}},
	{"api.cerebras.ai", "cerebras", dialect{replay: ReplayReasoning}},
	{"", "lmstudio", dialect{maxTokens: true}},
}

func (c ProviderConfig) dialect() dialect {
	host := ""
	if u, err := url.Parse(c.BaseURL); err == nil {
		host = strings.ToLower(u.Hostname())
	}
	for _, d := range dialects {
		if host != "" && (host == d.host || d.host != "" && strings.HasSuffix(host, "."+d.host)) || c.Name != "" && c.Name == d.name {
			return d.dialect
		}
	}
	return dialect{}
}

// modelsURL is where the provider lists its models. OpenCode has one list
// beside its three APIs.
func (c ProviderConfig) modelsURL() string {
	if root, ok := strings.CutSuffix(strings.TrimRight(c.BaseURL, "/"), "opencode.ai/inference/openai/v1"); ok {
		return root + "opencode.ai/inference/v1/models"
	}
	return c.openaiURL("models")
}

// noToolUse reads whether a model takes no tools from its entry in a model
// list: OpenRouter's supported_parameters or Mistral's
// capabilities.function_calling. A list that has neither says nothing.
func noToolUse(parameters, capabilities json.RawMessage) bool {
	var names []string
	if json.Unmarshal(parameters, &names) == nil && len(names) > 0 {
		return !slices.Contains(names, "tools")
	}
	var c struct {
		Calls *bool `json:"function_calling"`
	}
	return json.Unmarshal(capabilities, &c) == nil && c.Calls != nil && !*c.Calls
}

// callID is a tool call's id as the service takes it: another's becomes nine
// letters and digits, the same ones each time.
func (d dialect) callID(id string) string {
	if !d.shortIDs || id == "" {
		return id
	}
	ok := len(id) == 9
	for _, r := range id {
		ok = ok && (r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}
	if ok {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	return fmt.Sprintf("%x", sum[:5])[:9]
}

// chatContent is a message's or a delta's content: a string, or a list of
// parts, of which some may be thinking (Mistral).
type chatContent []chatPiece

type chatPiece struct {
	text      []byte
	thinking  bool
	signature string
	closed    bool
}

// add appends more, joining what belongs together.
func (t *chatContent) add(more chatContent) {
	for _, p := range more {
		if n := len(*t); n > 0 && (*t)[n-1].thinking == p.thinking && (*t)[n-1].signature == "" {
			last := &(*t)[n-1]
			last.text = append(last.text, p.text...)
			last.signature, last.closed = p.signature, p.closed || last.closed
			continue
		}
		*t = append(*t, p)
	}
}

// of is all its text, or all its thinking.
func (t chatContent) of(thinking bool) string {
	var out []byte
	for _, p := range t {
		if p.thinking == thinking {
			out = append(out, p.text...)
		}
	}
	return string(out)
}

func (t *chatContent) UnmarshalJSON(b []byte) error {
	*t = nil
	if len(b) == 0 || b[0] != '[' {
		var s string
		if json.Unmarshal(b, &s) == nil && s != "" { // anything else is no text
			*t = chatContent{{text: []byte(s)}}
		}
		return nil
	}
	var parts []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Thinking  json.RawMessage `json:"thinking"`
		Signature string          `json:"signature"`
		Closed    bool            `json:"closed"`
	}
	if json.Unmarshal(b, &parts) != nil {
		return nil
	}
	for _, p := range parts {
		switch p.Type {
		case "text", "output_text":
			t.add(chatContent{{text: []byte(p.Text)}})
		case "thinking":
			var in chatContent
			if json.Unmarshal(p.Thinking, &in) == nil {
				t.add(chatContent{{text: []byte(in.of(false)), thinking: true, signature: p.Signature, closed: p.Closed}})
			}
		}
	}
	return nil
}

// native is the parts as they go back to Mistral, nil when none is thinking.
func (t chatContent) native() json.RawMessage {
	type part struct {
		Type      string       `json:"type"`
		Text      string       `json:"text,omitempty"`
		Thinking  []openAIPart `json:"thinking,omitempty"`
		Signature string       `json:"signature,omitempty"`
		Closed    bool         `json:"closed,omitempty"`
	}
	if t.of(true) == "" {
		return nil
	}
	parts := make([]part, 0, len(t))
	for _, p := range t {
		switch {
		case len(p.text) == 0:
		case p.thinking:
			parts = append(parts, part{Type: "thinking", Thinking: []openAIPart{{Type: "text", Text: string(p.text)}}, Signature: p.signature, Closed: p.closed})
		default:
			parts = append(parts, part{Type: "text", Text: string(p.text)})
		}
	}
	raw, _ := json.Marshal(parts)
	return raw
}

// details are OpenRouter's reasoning_details. A stream sends them in pieces,
// and they must go back as the pieces make them, in their order.
type details []detail

type detail struct {
	fields map[string]json.RawMessage
	field  string // the one that comes in pieces: text or summary
	text   []byte
}

func (d *details) add(raw json.RawMessage) {
	var more []map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &more) != nil {
		return
	}
	for _, m := range more {
		next := detail{fields: m}
		for _, field := range []string{"text", "summary"} {
			var s string
			if json.Unmarshal(m[field], &s) == nil && s != "" {
				next.field, next.text = field, []byte(s)
			}
		}
		if n := len(*d); n == 0 || !(*d)[n-1].join(next) {
			*d = append(*d, next)
		}
	}
}

// join adds the piece to d when both are of one text.
func (d *detail) join(piece detail) bool {
	if string(d.fields["type"]) != string(piece.fields["type"]) || string(d.fields["index"]) != string(piece.fields["index"]) ||
		d.field == "" || piece.field != "" && piece.field != d.field || filled(d.fields["signature"]) || filled(piece.fields["data"]) {
		return false
	}
	d.text = append(d.text, piece.text...)
	for k, v := range piece.fields {
		if filled(v) {
			d.fields[k] = v
		}
	}
	return true
}

func filled(v json.RawMessage) bool { return len(v) > 0 && string(v) != "null" && string(v) != `""` }

func (d details) native() json.RawMessage {
	if len(d) == 0 {
		return nil
	}
	out := make([]map[string]json.RawMessage, len(d))
	for i, x := range d {
		if out[i] = x.fields; x.field != "" {
			out[i][x.field], _ = json.Marshal(string(x.text))
		}
	}
	raw, _ := json.Marshal(out)
	return raw
}

// firstText is the first of the values that is a text. A server that puts
// something else there has sent no reasoning.
func firstText(raw ...json.RawMessage) string {
	for _, r := range raw {
		var s string
		if json.Unmarshal(r, &s) == nil && s != "" {
			return s
		}
	}
	return ""
}

// giveBack sets m's reasoning in msg as the provider wants it, if m has any
// from there. What only its own model can read goes to no other.
func (o *OpenAI) giveBack(msg *openAIMessage, m Message, model string) {
	switch style := o.cfg.Reasoning.Replay; style {
	case ReplayContent, ReplayReasoning:
		text, ok := contentReasoning(m, o.cfg.Name)
		switch {
		case !ok && !(o.cfg.dialect().noGaps && len(m.ToolCalls) > 0):
		case style == ReplayContent:
			msg.ReasoningContent = &text
		case text != "":
			msg.Reasoning = text
		}
	case ReplayDetails, ReplayParts:
		r := m.Reasoning
		if r == nil || len(r.Native) == 0 || r.Provider != o.cfg.Name || r.Model != model {
			return
		}
		var was chatContent
		switch {
		case style == ReplayDetails:
			msg.ReasoningDetails = r.Native
		case json.Unmarshal(r.Native, &was) == nil && was.of(false) == m.Content:
			msg.Content = r.Native
		}
	}
}

// openAIError is an answer's error: an object, whose code is a word or a
// number, or only a text.
type openAIError struct {
	message, kind, param string
	code                 any
}

func (e *openAIError) UnmarshalJSON(b []byte) error {
	var in struct {
		Message string `json:"message"`
		Type    any    `json:"type"`
		Code    any    `json:"code"`
		Param   any    `json:"param"`
	}
	if json.Unmarshal(b, &e.message) == nil {
		return nil
	}
	if json.Unmarshal(b, &in) != nil {
		e.message = string(b)
		return nil
	}
	e.message, e.code = in.Message, in.Code
	e.kind, _ = in.Type.(string)
	e.param, _ = in.Param.(string)
	if e.message == "" {
		e.message = firstNonEmpty(e.kind, string(b))
	}
	return nil
}

// status is the HTTP status that the error names itself, 0 for none.
func (e *openAIError) status() int {
	n := 0
	switch c := e.code.(type) {
	case float64:
		n = int(c)
	case string:
		n, _ = strconv.Atoi(c)
	}
	if n < 400 || n > 599 {
		return 0
	}
	return n
}

// inAnswer is an error that came with HTTP 200: in place of the answer, or in
// the middle of its stream.
func (e *openAIError) inAnswer(cfg ProviderConfig, model string) error {
	status := e.status()
	switch {
	case status == http.StatusTooManyRequests || strings.HasPrefix(e.kind, "rate_limit") || e.code == "rate_limit_exceeded":
		return errs.Errorf("%s: %s: %w (%w)", cfg.displayName(), truncateStr(e.message, 400), ErrTransient, ErrRateLimited)
	case passingError(e.message, e.code, e.kind):
		return errs.Errorf("%s: %s: %w", cfg.displayName(), truncateStr(e.message, 400), errDown)
	case status != 0:
		raw, _ := json.Marshal(map[string]any{"error": map[string]any{"message": e.message, "type": e.kind, "code": e.code, "param": e.param}})
		return statusProblem(cfg, model, cfg.openaiURL("chat/completions"), status, raw)
	}
	code, _ := e.code.(string)
	return &fieldError{errs.Errorf("%s: %s: %w", cfg.displayName(), truncateStr(e.message, 400), ErrInvalidRequest), errorField{e.param, code, e.message}}
}

// broke reports a finish reason that says that the server failed in the
// middle: Mistral's and OpenRouter's "error", DeepSeek's two.
func broke(finish string) bool {
	return finish == "error" || finish == "insufficient_system_resource" || finish == "aborted"
}

// resetAt is how long until a time in seconds or milliseconds since 1970
// (OpenRouter's X-RateLimit-Reset); 0 for anything else.
func resetAt(v string, now time.Time) time.Duration {
	n, err := strconv.ParseInt(v, 10, 64)
	switch {
	case err != nil || n < 1e9:
		return 0
	case n < 1e12:
		return time.Unix(n, 0).Sub(now)
	}
	return time.UnixMilli(n).Sub(now)
}

// refusesTools is what a refusal says when the model or its server takes no
// tools, "" for another one.
func refusesTools(lower string) string {
	switch {
	case strings.Contains(lower, "tool-call-parser"):
		return "was started without tool calls"
	case strings.Contains(lower, "does not support tools"), strings.Contains(lower, "support tool use"):
		return "takes no tools with this model"
	}
	return ""
}
