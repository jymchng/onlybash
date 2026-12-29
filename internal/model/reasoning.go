package model

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// Reasoning is what a model thought before a reply, kept so that it can be
// sent back to the provider that wrote it (PRD-055). A value is immutable:
// messages and transcript entries share the pointer. A nil *Reasoning means
// none was kept; one with neither Text nor Native means the model returned
// none.
type Reasoning struct {
	// Text is the reply's reasoning_content (ReplayContent).
	Text string `json:"text,omitempty"`
	// Native is the reply's whole Anthropic content array (ReplayThinking),
	// its output items of the Responses API, its reasoning_details
	// (ReplayDetails) or its content's parts (ReplayParts).
	Native json.RawMessage `json:"native,omitempty"`
	// Summary is only for the person to read (Request.ThinkingSummary): it is
	// not sent back, and Size leaves it out.
	Summary string `json:"summary,omitempty"`
	// Provider and Model name who wrote it, as configured and as requested.
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// Size is the bytes the reasoning adds to its message. The text and tool
// calls in Native repeat the message, so only thinking blocks count.
func (r *Reasoning) Size() int {
	if r == nil {
		return 0
	}
	n := len(r.Text)
	var blocks []json.RawMessage
	if len(r.Native) == 0 || json.Unmarshal(r.Native, &blocks) != nil {
		return n
	}
	for _, b := range blocks {
		var p struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(b, &p) == nil && (p.Type == "thinking" || p.Type == "redacted_thinking" || strings.HasPrefix(p.Type, "reasoning")) {
			n += len(compactJSON(b))
		}
	}
	return n
}

// ReplayStyle is how a provider wants its reasoning back.
type ReplayStyle string

const (
	// ReplayNone keeps and sends no reasoning.
	ReplayNone ReplayStyle = "none"
	// ReplayContent sends reasoning_content on every assistant message
	// (OpenAI format).
	ReplayContent ReplayStyle = "reasoning_content"
	// ReplayReasoning does so by the name "reasoning" (Cerebras).
	ReplayReasoning ReplayStyle = "reasoning"
	// ReplayDetails sends the reply's reasoning_details (OpenRouter).
	ReplayDetails ReplayStyle = "reasoning_details"
	// ReplayParts sends the reply's content as the list of parts it came as,
	// its thinking among them (Mistral).
	ReplayParts ReplayStyle = "parts"
	// ReplayThinking sends the reply's thinking blocks (Anthropic format).
	ReplayThinking ReplayStyle = "thinking"
)

// ParseReplayStyle reads a provider's "reasoning.replay" setting.
func ParseReplayStyle(s string) (ReplayStyle, error) {
	switch v := ReplayStyle(s); v {
	case "":
		return ReplayNone, nil
	case ReplayNone, ReplayContent, ReplayReasoning, ReplayDetails, ReplayParts, ReplayThinking:
		return v, nil
	}
	return ReplayNone, errs.Errorf("reasoning.replay must be one of %q", []ReplayStyle{ReplayNone, ReplayContent, ReplayReasoning, ReplayDetails, ReplayParts, ReplayThinking})
}

// Wire is the API a style belongs to, or "" when it fits any.
func (s ReplayStyle) Wire() Wire {
	switch s {
	case ReplayContent, ReplayReasoning, ReplayDetails, ReplayParts:
		return WireOpenAI
	case ReplayThinking:
		return WireAnthropic
	}
	return ""
}

// ReasoningConfig is a provider's "reasoning" setting.
type ReasoningConfig struct {
	Replay ReplayStyle
	// Efforts are the levels sent unchanged; others fall to the nearest
	// below that is low, medium, high or listed.
	// Set but empty, no effort is ever sent.
	Efforts []string
	// Off is merged into the body to turn thinking off for one request.
	Off map[string]any
}

// never reports a provider that must not be sent an effort.
func (c ReasoningConfig) never() bool { return c.Efforts != nil && len(c.Efforts) == 0 }

// effort is the level to send for a requested one.
func (c ReasoningConfig) effort(e string) string { return TakenEffort(WireOpenAI, c.Efforts, "", e) }

// contentReasoning is m's reasoning_content for provider, any model of it.
func contentReasoning(m Message, provider string) (string, bool) {
	r := m.Reasoning
	if r == nil || r.Provider != provider || len(r.Native) > 0 {
		return "", false
	}
	return r.Text, true
}

// mergeBody sets the top-level fields of add in an encoded request body.
func mergeBody(payload []byte, add map[string]any) ([]byte, error) {
	var body map[string]json.RawMessage
	if err := json.Unmarshal(payload, &body); err != nil {
		return nil, err
	}
	for k, v := range add {
		raw, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		body[k] = raw
	}
	return json.Marshal(body)
}

// nativeReasoning is the reasoning to keep for an Anthropic reply whose
// content array is blocks, or nil when there is none or the array could not
// be sent back as it is: a thinking block cut off before its signature, or a
// block the API refuses in a request. It is all of the array or nothing.
func nativeReasoning(blocks []json.RawMessage, msg Message, provider, model string) *Reasoning {
	native, err := json.Marshal(blocks)
	if err != nil {
		return nil
	}
	r := &Reasoning{Native: native, Provider: provider, Model: model}
	msg.Reasoning = r
	if nativeParts(msg, provider, model) == nil {
		return nil
	}
	return r
}

// thinkingText is what the thinking blocks say, a blank line between them.
func thinkingText(blocks []json.RawMessage) string {
	var out []string
	for _, b := range blocks {
		var p struct{ Type, Thinking string }
		if json.Unmarshal(b, &p) == nil && p.Type == "thinking" && strings.TrimSpace(p.Thinking) != "" {
			out = append(out, strings.TrimSpace(p.Thinking))
		}
	}
	return strings.Join(out, "\n\n")
}

// unsigned reports whether a thinking block has no signature. Servers other
// than Anthropic's sign nothing and take such a block back; from Anthropic
// it means that the reply was cut off inside the block.
func unsigned(blocks []json.RawMessage) bool {
	for _, b := range blocks {
		var p struct{ Type, Signature string }
		if json.Unmarshal(b, &p) == nil && p.Type == "thinking" && p.Signature == "" {
			return true
		}
	}
	return false
}

// nativeParts is m's kept content array as request blocks, or nil when m
// must be sent without its thinking: written by another provider or model,
// or no longer the text and calls the array holds (the transcript is
// editable).
func nativeParts(m Message, provider, model string) []anthropicPart {
	r := m.Reasoning
	if r == nil || len(r.Native) == 0 || r.Provider != provider || r.Model != model {
		return nil
	}
	var blocks []json.RawMessage
	if json.Unmarshal(r.Native, &blocks) != nil {
		return nil
	}
	parts := make([]anthropicPart, len(blocks))
	thinking := false
	for i, b := range blocks {
		p := &parts[i]
		var redacted struct {
			Data string `json:"data"`
		}
		if json.Unmarshal(b, p) != nil || json.Unmarshal(b, &redacted) != nil || p.CacheControl != nil {
			return nil
		}
		switch {
		case p.Type == "", p.Type == "text" && p.Text == "",
			p.Type == "redacted_thinking" && redacted.Data == "":
			return nil
		}
		thinking = thinking || p.isThinking()
		p.native = b
	}
	if !thinking {
		return nil
	}
	was := fromAnthropicResponse(&anthropicResponse{Content: parts}).Message
	if was.Content != m.Content || len(was.ToolCalls) != len(m.ToolCalls) {
		return nil
	}
	for i, c := range was.ToolCalls {
		if have := m.ToolCalls[i]; c.ID != have.ID || c.Name != have.Name ||
			!bytes.Equal(compactJSON(toolInput(c.Arguments)), compactJSON(toolInput(have.Arguments))) {
			return nil
		}
	}
	return parts
}

// compactJSON is b as encoding/json writes it inside a request.
//
//go:noinline
func compactJSON(b json.RawMessage) []byte {
	out, err := json.Marshal(b)
	if err != nil {
		return b
	}
	return out
}

func (p anthropicPart) isThinking() bool {
	return p.Type == "thinking" || p.Type == "redacted_thinking"
}

// MarshalJSON writes a block kept from a reply as it was received, adding
// only its cache breakpoint.
func (p anthropicPart) MarshalJSON() ([]byte, error) {
	type plain anthropicPart
	if p.native == nil {
		return json.Marshal(plain(p))
	}
	raw := bytes.TrimSpace(p.native)
	if p.CacheControl == nil {
		return raw, nil
	}
	cc, err := json.Marshal(p.CacheControl)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(raw)+len(cc)+20)
	out = append(out, raw[:len(raw)-1]...)
	out = append(out, `,"cache_control":`...)
	out = append(out, cc...)
	return append(out, '}'), nil
}
