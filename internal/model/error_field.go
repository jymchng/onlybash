package model

import (
	"encoding/json"
	"errors"
	"strings"
)

// errorField is what a refusal says besides its sentence: the parameter it is
// about, "" when it names none, and its code. says is the sentence, whole.
type errorField struct{ param, code, says string }

// fieldError is an error with its errorField; a Problem has its own.
type fieldError struct {
	error
	about errorField
}

func (e *fieldError) Unwrap() error { return e.error }

// fieldOfBody reads {"error":{"message","param","code"}}, also as the only
// one of a list or inside {"response":…} as a stream's last event has it.
// OpenRouter puts the provider's own error, as text, into metadata.raw.
func fieldOfBody(body []byte) (f errorField) {
	var list []json.RawMessage
	if json.Unmarshal(body, &list) == nil && len(list) == 1 {
		body = list[0]
	}
	type said struct {
		Message any `json:"message"`
		Param   any `json:"param"`
		Code    any `json:"code"`
		Meta    struct {
			Raw any `json:"raw"`
		} `json:"metadata"`
	}
	var e struct {
		said
		Error    json.RawMessage `json:"error"`
		Response struct {
			Error json.RawMessage `json:"error"`
		} `json:"response"`
	}
	if json.Unmarshal(body, &e) != nil {
		return f
	}
	word := func(v any) string {
		s, _ := v.(string)
		if l := strings.ToLower(s); l == "none" || l == "null" {
			return ""
		}
		return s
	}
	for _, raw := range []json.RawMessage{e.Error, e.Response.Error} {
		var in said
		if json.Unmarshal(raw, &in) == nil && (in.Message != nil || in.Param != nil || in.Code != nil) {
			if own := fieldOfBody([]byte(word(in.Meta.Raw))); own != (errorField{}) {
				return own
			}
			return errorField{word(in.Param), word(in.Code), word(in.Message)}
		}
	}
	return errorField{word(e.Param), word(e.Code), word(e.Message)}
}

// fieldOf is the errorField of a refusal; says is never empty.
func fieldOf(err error) (f errorField) {
	var p *Problem
	var e *fieldError
	switch {
	case errors.As(err, &e):
		f = e.about
	case errors.As(err, &p):
		f = p.about
	}
	if f.says == "" {
		f.says = err.Error()
	}
	return f
}
