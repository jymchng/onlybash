package model

import (
	"encoding/json"
	"net/url"
	"strings"
)

// Gemini signs its thoughts, and refuses a tool's result (HTTP 400) when the
// call before it lacks the signature that came with it. In the Chat
// Completions API that is a call's extra_content.

// maxExtra is more than any signature takes.
const maxExtra = 1 << 20

// keptExtra is what a call's extra_content is kept as, "" for none.
func keptExtra(raw json.RawMessage) string {
	if len(raw) > maxExtra || len(raw) == 0 || raw[0] != '{' {
		return ""
	}
	return string(raw)
}

// unsignedCall is what Google's documentation says to send for a call that
// another model made, or a person's own.
const unsignedCall = `{"google":{"thought_signature":"skip_thought_signature_validator"}}`

// extraContent is what goes back with a call, nil for nothing. Only Gemini
// gets it: another provider may refuse a field that it does not know. The
// first of several calls at once has the signature for all.
func (o *OpenAI) extraContent(tc ToolCall, first bool) json.RawMessage {
	if !o.gemini() {
		return nil
	}
	if keptExtra(json.RawMessage(tc.Extra)) != "" && json.Valid([]byte(tc.Extra)) {
		return json.RawMessage(tc.Extra)
	}
	if first {
		return json.RawMessage(unsignedCall)
	}
	return nil
}

// gemini reports whether Google answers, by itself or at its cloud.
func (o *OpenAI) gemini() bool {
	u, err := url.Parse(o.cfg.BaseURL)
	return err == nil && strings.HasSuffix("."+u.Hostname(), ".googleapis.com") || strings.EqualFold(o.cfg.Name, "gemini")
}
