package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
)

// A server may ask the person something while it works on a call
// (elicitation). Its text is shown as the server's, made safe.

const (
	maxFields  = 12
	maxChoices = 50
	maxAsked   = 2000 // characters of a question
)

// Form is a server's question.
type Form struct {
	Message string
	Fields  []Field
}

// Field is one thing to fill in.
type Field struct {
	Name        string
	Title       string
	Description string
	Type        string // string, number, integer or boolean
	Required    bool
	Choices     []Choice
	Default     string
	min, max    float64 // of a number, or of a text's length
}

// Choice is a value to pick: what is shown and what is sent.
type Choice struct{ Label, value string }

// Asker shows a form. ok is false when the person declines, or nobody can be
// asked; else values are what they gave, by the field's name.
type Asker func(ctx context.Context, f *Form) (values map[string]any, ok bool)

type askerKey struct{}

// WithAsker lets the server of a call made with ctx ask questions.
func WithAsker(ctx context.Context, ask Asker) context.Context {
	return context.WithValue(ctx, askerKey{}, ask)
}

// callWithin is call with a limit whose clock stands still while a question is
// open.
func (b *BoundTool) callWithin(ctx context.Context, args json.RawMessage, limit time.Duration) (*CallResult, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	left, started := limit, time.Now()
	clock := time.AfterFunc(limit, func() { cancel(context.DeadlineExceeded) })
	defer clock.Stop()
	if ask, _ := ctx.Value(askerKey{}).(Asker); ask != nil {
		// One question is open at a time, so only one goroutine is in here.
		ctx = WithAsker(ctx, func(ctx context.Context, f *Form) (map[string]any, bool) {
			if clock.Stop() {
				left -= time.Since(started)
				defer func() {
					started = time.Now()
					clock.Reset(left)
				}()
			}
			return ask(ctx, f)
		})
	}
	res, err := b.call(ctx, args)
	if err != nil && context.Cause(ctx) == context.DeadlineExceeded {
		err = errs.Errorf("no answer within %s (MCP_TOOL_TIMEOUT): %w", limit, context.DeadlineExceeded)
	}
	return res, err
}

// Value is what the person wrote for the field, as the server wants it.
func (f *Field) Value(s string) (any, error) {
	for _, c := range f.Choices {
		if c.Label == s {
			if f.Type == "boolean" {
				return c.value == "true", nil
			}
			return c.value, nil
		}
	}
	size, what := float64(len([]rune(s))), " characters"
	var v any = s
	switch {
	case len(f.Choices) > 0:
		return nil, errs.Errorf("%s must be one of the choices", f.Title)
	case f.Type == "integer" || f.Type == "number":
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) || f.Type == "integer" && n != math.Trunc(n) {
			return nil, errs.Errorf("%s must be a%s", f.Title, map[string]string{"integer": " whole number", "number": " number"}[f.Type])
		}
		size, what, v = n, "", json.Number(s)
		if json.Unmarshal([]byte(s), new(float64)) != nil {
			v = n // written as JSON does not: +5, .5
		}
	}
	if size < f.min {
		return nil, errs.Errorf("%s must be at least %v%s", f.Title, f.min, what)
	}
	if size > f.max {
		return nil, errs.Errorf("%s must be at most %v%s", f.Title, f.max, what)
	}
	return v, nil
}

// parseForm reads an elicitation request. A form that cannot be shown whole is
// an error.
func parseForm(raw json.RawMessage) (*Form, error) {
	var p struct {
		Mode            string
		Message         string
		RequestedSchema struct {
			Properties json.RawMessage
			Required   []string
		}
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Mode != "" && p.Mode != "form" {
		return nil, errs.Errorf("mode %q is not supported", p.Mode)
	}
	f := &Form{Message: lines(p.Message)}
	if len([]rune(f.Message)) > maxAsked {
		return nil, errs.Errorf("the message is over %d characters", maxAsked)
	}
	names, err := keysInOrder(p.RequestedSchema.Properties)
	if err != nil {
		return nil, err
	}
	if len(names) > maxFields {
		return nil, errs.Errorf("more than %d fields", maxFields)
	}
	var props map[string]struct {
		Type, Title, Description string
		Enum, EnumNames          []string
		OneOf                    []struct{ Const, Title string }
		Default                  any
		Minimum, Maximum         *float64
		MinLength, MaxLength     *float64
	}
	if len(names) > 0 {
		if err := json.Unmarshal(p.RequestedSchema.Properties, &props); err != nil {
			return nil, err
		}
	}
	for _, name := range names {
		in := props[name]
		out := Field{Name: name, Title: oneLine(in.Title), Description: oneLine(in.Description), Type: in.Type, min: math.Inf(-1), max: math.Inf(1)}
		if out.Title == "" {
			out.Title = oneLine(name)
		}
		for _, r := range p.RequestedSchema.Required {
			out.Required = out.Required || r == name
		}
		low, high := in.MinLength, in.MaxLength
		switch in.Type {
		case "boolean":
			out.Choices = []Choice{{"Yes", "true"}, {"No", "false"}}
		case "number", "integer":
			low, high = in.Minimum, in.Maximum
		case "string":
			for i, v := range in.Enum {
				label := v
				if i < len(in.EnumNames) {
					label = in.EnumNames[i]
				}
				out.Choices = append(out.Choices, Choice{oneLine(label), v})
			}
			for _, o := range in.OneOf {
				out.Choices = append(out.Choices, Choice{oneLine(o.Title), o.Const})
			}
		default:
			return nil, errs.Errorf("a field of type %q is not supported", in.Type)
		}
		if len(out.Choices) > maxChoices {
			return nil, errs.Errorf("more than %d choices", maxChoices)
		}
		if low != nil {
			out.min = *low
		}
		if high != nil {
			out.max = *high
		}
		if in.Default != nil {
			b, _ := json.Marshal(in.Default)
			value := strings.Trim(string(b), `"`)
			if s, ok := in.Default.(string); ok {
				value = s
			}
			if out.Default = oneLine(value); out.Default != value {
				out.Default = "" // it would not be sent as it is shown
			}
			for _, c := range out.Choices {
				if c.value == value {
					out.Default = c.Label
				}
			}
			if _, err := out.Value(out.Default); err != nil {
				out.Default = ""
			}
		}
		f.Fields = append(f.Fields, out)
	}
	return f, nil
}

// lines is a server's text of several lines, made safe to show.
func lines(s string) string {
	out := strings.Split(strings.TrimSpace(s), "\n")
	for i := range out {
		out[i] = termtext.Printable(strings.TrimRight(out[i], "\r"))
	}
	return strings.Join(out, "\n")
}

// keysInOrder are the names in a JSON object, as they are written.
func keysInOrder(raw json.RawMessage) (names []string, err error) {
	if len(raw) == 0 {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errs.Errorf("properties is not an object")
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil || !ok {
			return nil, errs.Errorf("properties is not an object")
		}
		names = append(names, name)
	}
	return names, nil
}

// answer is the reply to a request of the server. ctx is that of the call it
// came with, or has no asker when the transport cannot tell: then the only
// call that may ask is taken, so that no conversation gets another's question.
func (c *Client) answer(ctx context.Context, m *message) *message {
	result, err := c.result(ctx, m)
	reply := &message{JSONRPC: "2.0", ID: m.ID, Error: err}
	if err == nil {
		reply.Result, _ = json.Marshal(result)
	}
	return reply
}

func (c *Client) result(ctx context.Context, m *message) (map[string]any, *rpcError) {
	if m.Method == "ping" {
		return map[string]any{}, nil
	}
	if m.Method != "elicitation/create" {
		return nil, &rpcError{Code: -32601, Message: "method not supported by client: " + m.Method}
	}
	if !c.busy.CompareAndSwap(false, true) {
		return nil, &rpcError{Code: -32600, Message: "another question is open"}
	}
	defer c.busy.Store(false)
	raw, _ := json.Marshal(m.Params)
	form, err := parseForm(raw)
	if err != nil {
		return nil, &rpcError{Code: -32602, Message: err.Error()}
	}
	ask, _ := ctx.Value(askerKey{}).(Asker)
	if ask == nil {
		c.mu.Lock()
		if len(c.asking) == 1 {
			for call := range c.asking {
				ctx = *call
			}
			ask, _ = ctx.Value(askerKey{}).(Asker)
		}
		c.mu.Unlock()
	}
	result := map[string]any{"action": "decline"}
	if ask != nil {
		if values, ok := ask(ctx, form); ok {
			result["action"], result["content"] = "accept", values
		} else if ctx.Err() != nil {
			result["action"] = "cancel"
		}
	}
	return result, nil
}

// inbound handles what a server sends of its own accord: ctx is as for answer,
// send takes the reply. It reports whether m was that.
func (c *Client) inbound(ctx context.Context, m *message, send func(*message)) bool {
	switch {
	case m.Method == "":
		return false
	case len(m.ID) > 0:
		go func() { send(c.answer(ctx, m)) }() // the call goes on meanwhile
	case strings.HasSuffix(m.Method, "/list_changed"):
		c.changed.Store(true)
	}
	return true
}
