package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// MCP 2026-07-28 has no handshake and no session: every request says which
// revision it is and what the client can do, over HTTP also in headers. The
// server asks nothing in the middle of a call; it ends the call with its
// questions and gets it again with the answers. A server is asked first
// whether it speaks that revision; the others get the handshake.
// https://modelcontextprotocol.io/specification/2026-07-28

const (
	modernVersion = "2026-07-28"
	metaPrefix    = "io.modelcontextprotocol/"

	codeHeaders    = -32020 // the headers do not fit the request
	codeCapability = -32021
	codeVersion    = -32022

	// maxRounds bounds how often a server can ask within one call.
	maxRounds = 25
	maxMirror = 32 // arguments of a tool that go into headers
)

// askLimit is how long a server may take to say which revision it speaks
// before it gets the handshake.
var askLimit = 3 * time.Second

// silent holds the servers that did not answer that question, or ended at it,
// by ServerConfig.Hash: they are not asked again while this program runs.
var silent sync.Map

// negotiation reads Claude Code's variables: ask is false for "every server
// gets the handshake", always is true for "also ask those in silent".
func negotiation() (ask, always bool) {
	how := os.Getenv("MCP_PROTOCOL_NEGOTIATION")
	return how != "legacy" && os.Getenv("MCP_SDK_GENERATION") != "v1", how == "auto"
}

// discovered is the result of server/discover.
type discovered struct {
	SupportedVersions []string                   `json:"supportedVersions"`
	Capabilities      map[string]json.RawMessage `json:"capabilities"`
	Instructions      string                     `json:"instructions"`
	Meta              map[string]json.RawMessage `json:"_meta"`
}

type reply struct {
	raw json.RawMessage
	err error
}

// verdict reads the answer to server/discover: d is nil for a server that is
// to get the handshake. An error is for one that speaks nothing we know.
func (r reply) verdict() (d *discovered, err error) {
	d = &discovered{}
	var refusal *rpcError
	switch {
	case r.err == nil:
		if json.Unmarshal(r.raw, d) != nil {
			return nil, nil
		}
	case !errors.As(r.err, &refusal):
		return nil, nil
	case refusal.Code == codeHeaders || refusal.Code == codeCapability:
		return d, nil // only this revision has these errors
	case refusal.Code == codeVersion:
		var data struct{ Supported []string }
		_ = json.Unmarshal(refusal.Data, &data)
		d.SupportedVersions = data.Supported
	}
	older := len(d.SupportedVersions) == 0
	for _, v := range d.SupportedVersions {
		if v == modernVersion {
			return d, nil
		}
		older = older || v < modernVersion
	}
	if older {
		return nil, nil
	}
	return nil, errs.Errorf("this server speaks only MCP %s, which OnlyBash does not know yet", oneLine(strings.Join(d.SupportedVersions, ", ")))
}

// away reports a failure to reach the server at all, for which the handshake
// need not be tried.
func away(err error) bool {
	var p passingError
	if errors.As(err, &p) {
		return p.status != http.StatusInternalServerError && p.status != http.StatusNotImplemented // the answer of some to what they do not know
	}
	return passing(err) || errors.Is(err, ErrSignInAgain)
}

// afterAll is for a server that did not want the handshake: late is its answer
// to server/discover, which may be there by now, and said that it named the new
// revision. nil: it does not speak that.
func (c *Client) afterAll(ctx context.Context, late chan reply, said bool) *discovered {
	select {
	case r := <-late:
		if d, _ := r.verdict(); d != nil {
			return d
		}
	default:
	}
	if on, _ := negotiation(); !on || !said {
		return nil
	}
	if h, _ := c.t.(*httpTransport); h != nil {
		h.speak(modernVersion, c.setHeaders)
	}
	r := <-c.ask(ctx)
	d, _ := r.verdict()
	return d
}

// ask sends server/discover. The answer can come when nobody waits any more.
func (c *Client) ask(ctx context.Context) chan reply {
	out := make(chan reply, 1)
	id := c.nextID.Add(1)
	go func() {
		raw, err := c.t.roundTrip(ctx, id, "server/discover", c.withMeta(nil))
		out <- reply{raw, err}
	}()
	return out
}

// capabilities is what the client can do for a server.
func (c *Client) capabilities() map[string]any {
	asks := map[string]any{"form": map[string]any{}, "url": map[string]any{}}
	if c.bare {
		clear(asks)
	}
	return map[string]any{"elicitation": asks, "roots": map[string]any{}}
}

func (c *Client) info() map[string]any {
	return map[string]any{"name": "onlybash", "version": c.version}
}

// withMeta is params with what every request carries.
func (c *Client) withMeta(params map[string]any) map[string]any {
	out := map[string]any{"_meta": map[string]any{
		metaPrefix + "protocolVersion":    modernVersion,
		metaPrefix + "clientInfo":         c.info(),
		metaPrefix + "clientCapabilities": c.capabilities(),
	}}
	meta, _ := params["_meta"].(map[string]any)
	maps.Copy(out["_meta"].(map[string]any), meta)
	for k, v := range params {
		if k != "_meta" {
			out[k] = v
		}
	}
	return out
}

// begin takes a server of this revision into use.
func (c *Client) begin(d *discovered) {
	var info struct{ Name, Version string }
	_ = json.Unmarshal(d.Meta[metaPrefix+"serverInfo"], &info)
	c.ServerName, c.ServerVersion, c.Protocol = info.Name, info.Version, modernVersion
	c.Instructions, c.has = d.Instructions, d.Capabilities
	c.modern.Store(true)
	if h, _ := c.t.(*httpTransport); h != nil {
		h.speak(modernVersion, c.setHeaders)
	}
	wants := map[string]any{}
	for _, kind := range []string{"tools", "prompts", "resources"} {
		var can struct{ ListChanged bool }
		if json.Unmarshal(d.Capabilities[kind], &can) == nil && can.ListChanged {
			wants[kind+"ListChanged"] = true
		}
	}
	if len(wants) > 0 {
		ctx, cancel := context.WithCancel(context.Background())
		c.stop = cancel
		go c.subscribe(ctx, map[string]any{"notifications": wants}, streamWait)
	}
}

// subscribe keeps a request open on which the server says that a list
// changed (Client.inbound takes it), until the server refuses it or ctx ends.
func (c *Client) subscribe(ctx context.Context, params map[string]any, first time.Duration) {
	for wait := first; ; wait = min(2*wait, maxStreamWait) {
		opened := time.Now()
		_, err := c.t.roundTrip(ctx, c.nextID.Add(1), "subscriptions/listen", c.withMeta(params))
		var refusal *rpcError
		var no refusedError
		if errors.As(err, &refusal) || errors.As(err, &no) {
			return
		}
		if s, _ := c.t.(*stdioTransport); s != nil && s.ended() {
			return
		}
		if time.Since(opened) > time.Minute {
			wait = first
		}
		if !pause(ctx, wait) {
			return
		}
	}
}

// faultError is an answer of the server that cannot be used. The connection is
// as good as before.
type faultError struct{ error }

func (e faultError) Unwrap() error { return e.error }

func fault(format string, args ...any) error { return faultError{errs.Errorf(format, args...)} }

// request is a request to a server of this revision. When it wants something
// first, the person is asked and the request goes out again with the answer.
func (c *Client) request(ctx context.Context, method string, params map[string]any) (json.RawMessage, error) {
	send := params
	wait := 250 * time.Millisecond
	for round := 0; ; round++ {
		raw, err := c.t.roundTrip(ctx, c.nextID.Add(1), method, c.withMeta(send))
		if err != nil {
			return nil, err
		}
		if alive, _ := ctx.Value(aliveKey{}).(func()); alive != nil {
			alive()
		}
		var res struct {
			ResultType                  string
			InputRequests, RequestState json.RawMessage
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return nil, fault("%s: decode result: %w", method, err)
		}
		switch res.ResultType {
		case "", "complete":
			return raw, nil
		case "input_required":
		default:
			return nil, fault("%s: the server gave a result of the unknown type %q", method, oneLine(res.ResultType))
		}
		switch {
		case method != "tools/call" && method != "resources/read" && method != "prompts/get":
			return nil, fault("%s: the server asks something, which it may not here", method)
		case missing(res.InputRequests) && missing(res.RequestState):
			return nil, fault("%s: the server wants something and does not say what", method)
		case round == maxRounds:
			return nil, fault("%s: the server goes on asking after %d times", method, maxRounds)
		}
		send = maps.Clone(params)
		if !missing(res.RequestState) {
			send["requestState"] = res.RequestState
		}
		if missing(res.InputRequests) { // it is not ready yet
			if !pause(ctx, wait) {
				return nil, ctx.Err()
			}
			wait = min(2*wait, 5*time.Second)
			continue
		}
		if send["inputResponses"], err = c.answers(ctx, res.InputRequests); err != nil {
			return nil, fault("%s: %w", method, err)
		}
	}
}

func missing(raw json.RawMessage) bool { return len(raw) == 0 || string(raw) == "null" }

// answers gives a server what it asks for before it goes on with a call,
// whose ctx it is.
func (c *Client) answers(ctx context.Context, raw json.RawMessage) (map[string]any, error) {
	names, err := keysInOrder(raw)
	if err != nil {
		return nil, errors.New("the server's questions cannot be read")
	}
	var requests map[string]message
	if err := json.Unmarshal(raw, &requests); err != nil {
		return nil, errors.New("the server's questions cannot be read")
	}
	// One question of a server is open at a time.
	select {
	case c.questions <- struct{}{}:
		defer func() { <-c.questions }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	out := map[string]any{}
	for _, name := range names {
		m := requests[name]
		if m.Method != "elicitation/create" && m.Method != "roots/list" {
			return nil, errs.Errorf("the server asks for %q, which OnlyBash does not have", oneLine(m.Method))
		}
		result, refusal := c.result(ctx, &m)
		if refusal != nil {
			return nil, errs.Errorf("the server's question cannot be shown: %s", refusal.Message)
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		out[name] = result
	}
	return out, nil
}

// ---- headers over HTTP ----

// mirror is an argument of a tool that the server wants in a header.
type mirror struct {
	header string
	path   []string
}

// mirrors finds the "x-mcp-header" marks of a tool's schema. With a wrong one
// the tool must not be used.
func mirrors(schema map[string]any) ([]mirror, error) {
	var out []mirror
	seen := map[string]bool{}
	var walk func(schema map[string]any, path []string) error
	walk = func(schema map[string]any, path []string) error {
		for key, v := range schema {
			switch key {
			case "x-mcp-header":
				name, _ := v.(string)
				kind, _ := schema["type"].(string)
				lower := strings.ToLower(name)
				switch {
				case len(path) == 0:
					return errors.New("it is not at a parameter")
				case !headerToken(name):
					return errors.New("its name cannot be one of a header")
				case kind != "string" && kind != "integer" && kind != "boolean":
					return errors.New("its parameter is no string, integer or boolean")
				case seen[lower]:
					return errors.New("two have the same name")
				case len(out) == maxMirror:
					return errs.Errorf("there are more than %d", maxMirror)
				}
				seen[lower] = true
				out = append(out, mirror{"Mcp-Param-" + name, path})
			case "properties":
				props, _ := v.(map[string]any)
				for name, p := range props {
					if p, ok := p.(map[string]any); ok {
						if err := walk(p, append(path[:len(path):len(path)], name)); err != nil {
							return err
						}
					}
				}
			default:
				if marked(key, v) {
					return errors.New("it is at a place where its value cannot be told")
				}
			}
		}
		return nil
	}
	if err := walk(schema, nil); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].header < out[j].header })
	return out, nil
}

// marked reports whether there is a mark in the value of a schema's key.
func marked(key string, v any) bool {
	names := false // the keys of v are names, not keywords
	switch key {
	case "default", "const", "enum", "examples":
		return false
	case "properties", "$defs", "definitions", "patternProperties", "dependentSchemas":
		names = true
	}
	switch v := v.(type) {
	case []any:
		for _, item := range v {
			if marked("", item) {
				return true
			}
		}
	case map[string]any:
		for k, item := range v {
			if names {
				k = ""
			}
			if k == "x-mcp-header" || marked(k, item) {
				return true
			}
		}
	}
	return false
}

func headerToken(s string) bool {
	for i := range len(s) {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0) {
			return false
		}
	}
	return s != "" && len(s) <= 100
}

// headerValue is s as a header can hold it.
func headerValue(s string) string {
	plain := strings.Trim(s, " \t") == s && !(strings.HasPrefix(s, "=?base64?") && strings.HasSuffix(s, "?="))
	for i := range len(s) {
		plain = plain && (s[i] == '\t' || s[i] >= ' ' && s[i] <= '~')
	}
	if plain {
		return s
	}
	return "=?base64?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
}

// text is the argument in args for the header; ok is false without one.
func (m *mirror) text(args json.RawMessage) (s string, ok bool) {
	for _, name := range m.path {
		var obj map[string]json.RawMessage
		if json.Unmarshal(args, &obj) != nil || obj[name] == nil {
			return "", false
		}
		args = obj[name]
	}
	switch s := string(args); {
	case s == "true" || s == "false":
		return s, true
	case strings.HasPrefix(s, `"`):
		err := json.Unmarshal(args, &s)
		return s, err == nil
	}
	const safe = 1<<53 - 1
	n, err := strconv.ParseFloat(string(args), 64)
	if err != nil || n != math.Trunc(n) || math.Abs(n) > safe {
		return "", false
	}
	return strconv.FormatInt(int64(n), 10), true
}

// setHeaders repeats in the headers what a request says.
func (c *Client) setHeaders(h http.Header, m *message) {
	calls.SetHeader(h, "Mcp-Method", m.Method)
	params, _ := m.Params.(map[string]any)
	key := map[string]string{"tools/call": "name", "prompts/get": "name", "resources/read": "uri"}[m.Method]
	name, ok := params[key].(string)
	if !ok {
		return
	}
	calls.SetHeader(h, "Mcp-Name", headerValue(name))
	if m.Method != "tools/call" {
		return
	}
	args, _ := params["arguments"].(json.RawMessage)
	c.mu.Lock()
	list := c.mirrored[name]
	c.mu.Unlock()
	for i := range list {
		if s, ok := list[i].text(args); ok {
			calls.SetHeader(h, list[i].header, headerValue(s))
		}
	}
}

// usable keeps the marks of the tools for setHeaders and leaves out the tools
// with a wrong one, which only counts over HTTP.
func (c *Client) usable(tools []Tool) (kept []Tool, wrong []string) {
	if _, ok := c.t.(*httpTransport); !ok || !c.modern.Load() {
		return tools, nil
	}
	kept = tools[:0]
	all := map[string][]mirror{}
	for _, t := range tools {
		list, err := mirrors(t.InputSchema)
		if err != nil {
			slog.Warn("an MCP tool is left out: its x-mcp-header is wrong", "server", oneLine(c.ServerName), "tool", oneLine(t.Name), "err", err)
			wrong = append(wrong, toolProblem(&t, "its x-mcp-header is wrong: "+oneLine(err.Error())))
			continue
		}
		if kept = append(kept, t); len(list) > 0 {
			all[t.Name] = list
		}
	}
	c.mu.Lock()
	c.mirrored = all
	c.mu.Unlock()
	return kept, wrong
}
