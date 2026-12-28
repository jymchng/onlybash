package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net"
	"net/url"
	"slices"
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
	// Link is what the person is to open instead; Finish the wait for the
	// server to say that they are done there.
	Link   *Link
	Finish bool
	// SignIn is the address of the server when it is not the server that asks,
	// but OnlyBash: whether to sign in to it. Asked is set once it was shown.
	SignIn string
	Asked  bool
	// ID and Schema are the server's own, for the hooks. Hooked says that one of
	// them answered, and Cancel that the server is to hear cancel, not decline.
	ID             string
	Schema         json.RawMessage
	Hooked, Cancel bool
}

// Link is an address that a server wants the person to open.
type Link struct {
	URL  string
	Host string
	// Punycode says that the name of the host is written in other letters
	// than it is shown with, so that it can look like another one.
	Punycode bool
}

// maxLink bounds an address: all of it is shown.
const maxLink = 2000

// CheckLink reads an address that a server wants to be opened.
func CheckLink(address string) (*Link, error) {
	if len(address) > maxLink {
		return nil, errs.Errorf("the link is over %d characters", maxLink)
	}
	for i := range len(address) {
		if address[i] <= ' ' || address[i] > '~' {
			return nil, errs.Errorf("the link has characters that an address cannot have")
		}
	}
	u, err := url.Parse(address)
	if err != nil {
		return nil, errs.Errorf("the link cannot be read")
	}
	host := strings.ToLower(u.Hostname())
	ip := net.ParseIP(host)
	local := host == "localhost" || strings.HasSuffix(host, ".localhost") || ip != nil && ip.IsLoopback()
	switch {
	case host == "" || u.Scheme != "https" && !(u.Scheme == "http" && local):
		return nil, errs.Errorf("the link must start with https:// (http:// only on this computer)")
	case u.User != nil:
		return nil, errs.Errorf("the link has a user name before the host")
	}
	return &Link{URL: address, Host: u.Host, Punycode: strings.Contains("."+host, ".xn--")}, nil
}

// Field is one thing to fill in.
type Field struct {
	Name        string
	Title       string
	Description string
	Type        string // string, number, integer, boolean or array
	Required    bool
	Choices     []Choice
	Default     string
	Defaults    []string // labels, of an array: the choices to start with
	min, max    float64  // of a number, of a text's length or of the choices
}

// NoChoice is the answer of an array that takes none of its choices.
const NoChoice = "None of them"

// Empty reports whether an array can have none of its choices.
func (f *Field) Empty() bool { return f.Type == "array" && f.min <= 0 }

// several is what the person chose of an array: labels in their order, with
// ", " between them, which is in none of them.
func (f *Field) several(s string) (any, error) {
	chosen := []string{}
	if s != NoChoice {
		for _, label := range strings.Split(s, ", ") {
			i := slices.IndexFunc(f.Choices, func(c Choice) bool { return c.Label == label })
			if i < 0 {
				return nil, errs.Errorf("%s must be some of the choices", f.Title)
			}
			chosen = append(chosen, f.Choices[i].value)
		}
	}
	if n := float64(len(chosen)); n < f.min {
		return nil, errs.Errorf("%s needs at least %v choices", f.Title, f.min)
	} else if n > f.max {
		return nil, errs.Errorf("%s takes at most %v choices", f.Title, f.max)
	}
	return chosen, nil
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
	if f.Type == "array" {
		return f.several(s)
	}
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
		URL             string
		ElicitationID   string
		RequestedSchema json.RawMessage
	}
	var schema struct {
		Properties json.RawMessage
		Required   []string
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Mode != "" && p.Mode != "form" && p.Mode != "url" {
		return nil, errs.Errorf("mode %q is not supported", p.Mode)
	}
	f := &Form{Message: lines(p.Message), ID: p.ElicitationID, Schema: p.RequestedSchema}
	if len([]rune(f.Message)) > maxAsked {
		return nil, errs.Errorf("the message is over %d characters", maxAsked)
	}
	if p.Mode == "url" {
		var err error
		f.Link, err = CheckLink(p.URL)
		return f, err
	}
	if !missing(f.Schema) {
		if err := json.Unmarshal(f.Schema, &schema); err != nil {
			return nil, err
		}
	}
	names, err := keysInOrder(schema.Properties)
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
		MinItems, MaxItems       *float64
		Items                    struct {
			Type         string
			Enum         []string
			AnyOf, OneOf []struct{ Const, Title string }
		}
		Default              any
		Minimum, Maximum     *float64
		MinLength, MaxLength *float64
	}
	if len(names) > 0 {
		if err := json.Unmarshal(schema.Properties, &props); err != nil {
			return nil, err
		}
	}
	for _, name := range names {
		in := props[name]
		out := Field{Name: name, Title: oneLine(in.Title), Description: oneLine(in.Description), Type: in.Type, min: math.Inf(-1), max: math.Inf(1)}
		if out.Title == "" {
			out.Title = oneLine(name)
		}
		for _, r := range schema.Required {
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
		case "array":
			low, high = in.MinItems, in.MaxItems
			for _, v := range in.Items.Enum {
				out.Choices = append(out.Choices, Choice{oneLine(v), v})
			}
			for _, o := range append(in.Items.AnyOf, in.Items.OneOf...) {
				out.Choices = append(out.Choices, Choice{oneLine(o.Title), o.Const})
			}
			if len(out.Choices) == 0 {
				return nil, errs.Errorf("a list without choices is not supported")
			}
			for i := range out.Choices {
				out.Choices[i].Label = strings.ReplaceAll(out.Choices[i].Label, ", ", "; ")
			}
			if list, _ := in.Default.([]any); list != nil {
				for _, c := range out.Choices {
					if slices.Contains(list, any(c.value)) {
						out.Defaults = append(out.Defaults, c.Label)
					}
				}
			}
			in.Default = nil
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

type conversationKey struct{}

// InConversation says whose call one made with ctx is. A server's question
// that could be from any of several calls is shown when all are of the same
// conversation.
func InConversation(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, conversationKey{}, id)
}

// sideBySide reports whether several calls may ask now, all of one
// conversation.
func (c *Client) sideBySide() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	first := ""
	for call := range c.asking {
		id, _ := (*call).Value(conversationKey{}).(string)
		if id == "" || first != "" && id != first {
			return false
		}
		first = id
	}
	return len(c.asking) > 1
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
	if m.Method == "roots/list" {
		return map[string]any{"roots": c.rootList()}, nil
	}
	if m.Method != "elicitation/create" {
		return nil, &rpcError{Code: -32601, Message: "method not supported by client: " + m.Method}
	}
	for !c.busy.CompareAndSwap(false, true) {
		if !c.sideBySide() {
			return nil, &rpcError{Code: -32600, Message: "another question is open"}
		}
		time.Sleep(50 * time.Millisecond) // the person answers one after the other
	}
	defer c.busy.Store(false)
	raw, _ := json.Marshal(m.Params)
	form, err := parseForm(raw)
	if err != nil {
		return nil, &rpcError{Code: -32602, Message: err.Error()}
	}
	ask, _ := ctx.Value(askerKey{}).(Asker)
	if ask == nil {
		together := c.sideBySide()
		c.mu.Lock()
		if len(c.asking) == 1 || together {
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
			result["action"] = "accept"
			if form.Link == nil {
				result["content"] = values
			}
		} else if form.Cancel || ctx.Err() != nil {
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
	case len(m.ID) > 0 && c.modern.Load(): // it may not ask here, and takes no answer
	case m.Method == "notifications/subscriptions/acknowledged":
		if c.subscribed.Swap(true) {
			c.changed.Store(true) // what it said meanwhile is lost
		}
	case len(m.ID) > 0:
		go func() { send(c.answer(ctx, m)) }() // the call goes on meanwhile
	case strings.HasSuffix(m.Method, "/list_changed"):
		c.changed.Store(true)
	case m.Method == "notifications/elicitation/complete":
		raw, _ := json.Marshal(m.Params)
		var p struct{ ElicitationID string }
		_ = json.Unmarshal(raw, &p)
		c.mu.Lock()
		if done := c.links[p.ElicitationID]; done != nil {
			delete(c.links, p.ElicitationID)
			close(done)
		}
		c.mu.Unlock()
	}
	return true
}
