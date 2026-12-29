package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// ProtocolVersion is the MCP revision the client requests in the handshake;
// the server may answer with an earlier one it supports. The next one has no
// handshake (modern.go).
const ProtocolVersion = "2025-11-25"

// maxMessage bounds one JSON-RPC message read from a server.
const maxMessage = 32 << 20

// maxList bounds all pages of one list, such as of the tools.
const maxList = 64 << 20

// Tool is one tool a server offers.
type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	InputSchema map[string]any  `json:"inputSchema,omitempty"`
	Meta        json.RawMessage `json:"_meta,omitempty"`
	Hints       Hints           `json:"annotations,omitzero"`
}

// Content is one item of a tool result.
type Content struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	MimeType string          `json:"mimeType,omitempty"`
	Data     string          `json:"data,omitempty"`
	Resource json.RawMessage `json:"resource,omitempty"`
	URI      string          `json:"uri,omitempty"`
	Name     string          `json:"name,omitempty"`
}

// CallResult is a tools/call result.
type CallResult struct {
	Content           []Content       `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError,omitempty"`
}

// Text renders the result for the model: text items verbatim, other items
// summarised, structured content when there is no text. Its length is the
// caller's to limit (CapOutput).
func (r CallResult) Text() string {
	var parts []string
	for _, c := range r.Content {
		switch c.Type {
		case "text":
			parts = append(parts, c.Text)
		case "image", "audio":
			parts = append(parts, fmt.Sprintf("[%s %s, %d base64 bytes]", c.Type, c.MimeType, len(c.Data)))
		case "resource":
			var res struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			}
			_ = json.Unmarshal(c.Resource, &res)
			if res.Text != "" {
				parts = append(parts, res.Text)
			} else {
				parts = append(parts, "[resource "+res.URI+"]")
			}
		case "resource_link":
			parts = append(parts, "[resource link "+c.URI+" "+c.Name+"]")
		}
	}
	out := strings.Join(parts, "\n")
	if len(parts) == 0 && len(r.StructuredContent) > 0 {
		out = string(r.StructuredContent)
	}
	return out
}

// OutputLimit is MAX_MCP_OUTPUT_TOKENS (Claude Code's variable, default
// 25000 tokens) in characters, about four a token.
func OutputLimit() int {
	if n, ok := envvar.Int("MAX_MCP_OUTPUT_TOKENS"); ok && n > 0 {
		return n * 4
	}
	return 100_000
}

// CapOutput cuts s at OutputLimit.
func CapOutput(s string) string {
	if limit := OutputLimit(); len(s) > limit {
		return s[:limit] + fmt.Sprintf("\n[output truncated: over %d tokens (MAX_MCP_OUTPUT_TOKENS)]", limit/4)
	}
	return s
}

// rpcError is a JSON-RPC error object.
type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("MCP error %d: %s", e.Code, e.Message) }

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// transport carries JSON-RPC messages to one server.
type transport interface {
	// roundTrip sends a request and returns its response.
	roundTrip(ctx context.Context, id int64, method string, params any) (json.RawMessage, error)
	notify(ctx context.Context, method string, params any) error
	close() error
	// stderr is recent diagnostic output (stdio only).
	stderr() string
}

// receiver takes what a server sends of its own accord (Client.inbound).
type receiver func(ctx context.Context, m *message, send func(*message)) bool

// Client is a connection to one initialised MCP server.
type Client struct {
	t      transport
	given  atomic.Pointer[given]
	nextID atomic.Int64
	tokens atomic.Int64 // of the calls that are followed
	calls  atomic.Int64 // under way
	// ServerName and ServerVersion come from the initialize result.
	ServerName    string
	ServerVersion string
	// Protocol is the MCP revision spoken with it.
	Protocol string
	// Instructions is the server's optional usage hint.
	Instructions string
	// has is what the server says it offers: "tools", "resources", …
	has map[string]json.RawMessage

	version    string // of this program
	bare       bool   // ServerConfig.BareElicitationCapability
	modern     atomic.Bool
	stop       context.CancelFunc // of subscribe
	subscribed atomic.Bool
	questions  chan struct{}       // holds one while a modern server asks
	mirrored   map[string][]mirror // by tool, guarded by mu

	changed  atomic.Bool // a list, since it was read
	busy     atomic.Bool // with a question
	mu       sync.Mutex
	asking   map[*context.Context]bool // calls whose person can be asked
	followed map[string]func()         // calls whose progress counts, by their token
	leftOut  []string                  // tools of the last list, each with the reason
	links    map[string]chan struct{}  // being opened, closed when finished
	roots    []string
	// listeners get the messages of a channel (channel.go).
	listeners map[string]func(ChannelMessage)
}

// Connect starts or dials a server and performs the initialize handshake.
// dir is the working directory of a stdio server ("" = inherit).
func Connect(ctx context.Context, cfg ServerConfig, dir, clientVersion string) (*Client, error) {
	return ConnectWithToken(ctx, cfg, dir, clientVersion, nil)
}

// TokenSource supplies a bearer access token for an OAuth server, refreshing
// it or returning ErrSignInAgain as needed (see NewTokenSource).
type TokenSource func(ctx context.Context) (string, error)

// ConnectWithToken is Connect, with a token source for an OAuth server. A
// nil source means the server's static headers (if any) are used.
func ConnectWithToken(ctx context.Context, cfg ServerConfig, dir, clientVersion string, token TokenSource) (*Client, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	ask, always := negotiation()
	key := cfg.Hash()
	if _, known := silent.Load(key); known && !always || cfg.Transport() == TypeSSE {
		ask = false
	}
	got := newGiven(cfg)
	token = got.watch(token)
	c, answered, err := connect(ctx, cfg, dir, clientVersion, token, ask)
	var ended endedError
	if errors.As(err, &ended) { // some end at a message they do not know
		c, _, err = connect(ctx, cfg, dir, clientVersion, token, false)
	}
	if err != nil {
		return nil, got.from(err)
	}
	c.given.Store(got)
	if ask && !answered {
		silent.Store(key, true)
	}
	return c, nil
}

// endedError is that of a local server that ended after it was asked for its
// revision.
type endedError struct{ error }

func (e endedError) Unwrap() error { return e.error }

// connect is ConnectWithToken for a valid cfg. With ask the server is asked
// for its revision first; answered is false when it did not say anything.
func connect(ctx context.Context, cfg ServerConfig, dir, clientVersion string, token TokenSource, ask bool) (_ *Client, answered bool, _ error) {
	c := &Client{asking: map[*context.Context]bool{}, version: clientVersion, bare: cfg.BareElicitationCapability, questions: make(chan struct{}, 1)}
	c.setRoots(ctx)
	var t transport
	var err error
	switch cfg.Transport() {
	case TypeStdio:
		t, err = startStdio(cfg, dir, c.inbound)
	case TypeHTTP:
		h := newHTTP(cfg)
		h.inbound, h.missed, h.wait = c.inbound, func() { c.changed.Store(true) }, streamWait
		if token != nil {
			h.token = token
		}
		t = h
	case TypeWS:
		t, err = dialWS(ctx, cfg, c.inbound)
	case TypeSSE:
		var sse *sseTransport
		sse, err = newSSE(cfg, c.inbound)
		if err == nil && token != nil {
			sse.token = token
		}
		t = sse
	}
	if err != nil {
		return nil, true, err
	}
	c.t = t
	h, _ := t.(*httpTransport)
	stdio, _ := t.(*stdioTransport)
	fail := func(err error) (*Client, bool, error) {
		var refusal *rpcError
		if ask && stdio != nil && ctx.Err() == nil && !errors.As(err, &refusal) {
			answered, err = false, endedError{err}
		}
		_ = t.close()
		if s := t.stderr(); s != "" {
			err = errs.Errorf("%w (stderr: %s)", err, s)
		}
		return nil, answered, errs.Errorf("initialize: %w", err)
	}
	actx, cancel := context.WithCancel(ctx)
	defer cancel() // when the answer is not wanted any more
	var late chan reply
	if ask {
		if h != nil {
			h.speak(modernVersion, c.setHeaders)
		}
		limit := askLimit
		if end, ok := ctx.Deadline(); ok {
			limit = min(limit, time.Until(end)/2)
		}
		late = c.ask(actx)
		timer := time.NewTimer(limit)
		defer timer.Stop()
		select {
		case r := <-late:
			late, answered = nil, true
			if err := ctx.Err(); err != nil {
				return fail(err)
			}
			var refusal *rpcError
			if away(r.err) || stdio != nil && r.err != nil && !errors.As(r.err, &refusal) {
				return fail(r.err)
			}
			d, err := r.verdict()
			if err != nil {
				_ = t.close()
				return nil, true, err
			}
			if d != nil {
				c.begin(d)
				return c, true, nil
			}
		case <-timer.C:
		}
		if h != nil {
			h.speak("", nil)
		}
	}
	var init struct {
		ProtocolVersion string `json:"protocolVersion"`
		ServerInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"serverInfo"`
		Instructions string                     `json:"instructions"`
		Capabilities map[string]json.RawMessage `json:"capabilities"`
	}
	can := c.capabilities()
	can["roots"] = map[string]any{"listChanged": true}
	params := map[string]any{"protocolVersion": ProtocolVersion, "capabilities": can, "clientInfo": c.info()}
	if err := c.call(ctx, "initialize", params, &init); err != nil {
		// One that was only slow to answer, or says now what it speaks.
		var refusal *rpcError
		said := strings.Contains(err.Error(), modernVersion) || errors.As(err, &refusal) && strings.Contains(string(refusal.Data), modernVersion)
		if d := c.afterAll(ctx, late, said); d != nil {
			c.begin(d)
			return c, true, nil
		}
		if said {
			err = errs.Errorf("this server speaks only MCP %s: %w", modernVersion, err)
			if on, _ := negotiation(); !on {
				err = errs.Errorf("%w (MCP_PROTOCOL_NEGOTIATION or MCP_SDK_GENERATION turned that revision off)", err)
			}
		}
		return fail(err)
	}
	if h != nil {
		h.speak(init.ProtocolVersion, nil)
	}
	c.Protocol = init.ProtocolVersion
	c.ServerName, c.ServerVersion, c.Instructions = init.ServerInfo.Name, init.ServerInfo.Version, init.Instructions
	c.has = init.Capabilities
	if err := t.notify(ctx, "notifications/initialized", nil); err != nil {
		_ = t.close()
		return nil, answered, err
	}
	if h != nil {
		ctx, cancel := context.WithCancel(context.Background())
		h.stop = cancel
		go h.listen(ctx)
	}
	return c, answered, nil
}

func (c *Client) call(ctx context.Context, method string, params, out any) error {
	var raw json.RawMessage
	var err error
	if p, _ := params.(map[string]any); c.modern.Load() {
		raw, err = c.request(ctx, method, p)
	} else {
		raw, err = c.t.roundTrip(ctx, c.nextID.Add(1), method, params)
	}
	if err != nil {
		return c.given.Load().from(err)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errs.Errorf("%s: decode result: %w", method, err)
	}
	return nil
}

// ListTools returns every tool, following pagination.
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	var all []Tool
	var leftOut []string
	err := c.listAll(ctx, "tools/list", "tools", func(raw json.RawMessage) (bool, error) {
		if t, problem := readTool(raw); problem != "" {
			leftOut = append(leftOut, problem)
		} else {
			all = append(all, t)
		}
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	kept, wrong := c.usable(all)
	c.mu.Lock()
	c.leftOut = append(leftOut, wrong...)
	c.mu.Unlock()
	return kept, nil
}

// LeftOut names the tools that the last list had and ListTools did not
// return, with the reasons.
func (c *Client) LeftOut() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.leftOut
}

// CallTool invokes a tool.
func (c *Client) CallTool(ctx context.Context, name string, args json.RawMessage) (*CallResult, error) {
	c.calls.Add(1)
	defer c.calls.Add(-1)
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	if ctx.Value(askerKey{}) != nil && !c.modern.Load() {
		c.mu.Lock()
		c.asking[&ctx] = true
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			delete(c.asking, &ctx)
			c.mu.Unlock()
		}()
	}
	var res CallResult
	params := map[string]any{"name": name, "arguments": args}
	defer c.follow(ctx, params)()
	err := c.call(ctx, "tools/call", params, &res)
	var refusal *rpcError
	if errors.As(err, &refusal) && refusal.Code == linkNeeded {
		again, problem := c.openLinks(ctx, refusal)
		if problem != nil {
			return nil, problem
		}
		if again {
			err = c.call(ctx, "tools/call", params, &res)
		}
	} else if refusal != nil && refusal.Code == codeHeaders && c.modern.Load() {
		// The tool wants other headers than when it was read.
		c.changed.Store(true)
		if _, problem := c.ListTools(ctx); problem == nil {
			err = c.call(ctx, "tools/call", params, &res)
		}
	}
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// Close ends the connection (and a stdio server's process).
func (c *Client) Close() error {
	if c.stop != nil {
		c.stop()
	}
	return c.t.close()
}

// Stderr is a stdio server's recent stderr output.
func (c *Client) Stderr() string { return c.t.stderr() }

// ---- stdio ----

type stdioTransport struct {
	cmd     *exec.Cmd // nil for a WebSocket (transport_ws.go)
	over    func()    // cmd has ended
	stdin   io.WriteCloser
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[string]chan message
	done    chan struct{}
	err     error

	errBuf  *tailBuffer
	inbound receiver
}

func startStdio(cfg ServerConfig, dir string, inbound receiver) (*stdioTransport, error) {
	cmd := exec.Command(cfg.Command, cfg.Args...)
	cmd.Dir = dir
	cmd.Env = envvar.ForMCP(os.Environ())
	for k, v := range cfg.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Env = append(cmd.Env, sandbox.InCommand+"=1") // the last one counts
	setProcessGroup(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	t := &stdioTransport{cmd: cmd, stdin: stdin, pending: map[string]chan message{}, done: make(chan struct{}), errBuf: &tailBuffer{max: 4096}, inbound: inbound}
	cmd.Stderr = t.errBuf
	t.over, err = sandbox.Start(cmd)
	if err != nil {
		if err := NoCommand(cfg.Command); err != nil {
			return nil, err
		}
		return nil, errs.Errorf("start %s: %w", cfg.Command, err)
	}
	go t.readLoop(stdout)
	return t, nil
}

func (t *stdioTransport) readLoop(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxMessage)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var m message
		if json.Unmarshal(line, &m) != nil {
			continue // servers sometimes log to stdout; skip non-JSON lines
		}
		t.dispatch(m)
	}
	err := sc.Err()
	if err == nil {
		err = errors.New("server closed its output")
	}
	if t.cmd != nil {
		_ = t.cmd.Wait()
		t.over()
	} else {
		_ = t.stdin.Close()
	}
	t.mu.Lock()
	if s := strings.TrimSpace(t.errBuf.String()); s != "" {
		err = errs.Errorf("%w (stderr: %s)", err, lastLine(s))
	}
	t.err = err
	close(t.done)
	t.mu.Unlock()
}

// dispatch routes a response to its waiter and answers server requests.
func (t *stdioTransport) dispatch(m message) {
	if t.inbound(context.Background(), &m, func(reply *message) { _ = t.write(*reply) }) {
		return
	}
	t.mu.Lock()
	ch := t.pending[string(m.ID)]
	delete(t.pending, string(m.ID))
	t.mu.Unlock()
	if ch != nil {
		ch <- m
	}
}

func (t *stdioTransport) write(m message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	_, err = t.stdin.Write(append(b, '\n'))
	return err
}

func (t *stdioTransport) roundTrip(ctx context.Context, id int64, method string, params any) (json.RawMessage, error) {
	key := fmt.Sprint(id)
	ch := make(chan message, 1)
	t.mu.Lock()
	if t.err != nil {
		err := t.err
		t.mu.Unlock()
		return nil, unsentError{err}
	}
	t.pending[key] = ch
	t.mu.Unlock()
	if err := t.write(message{JSONRPC: "2.0", ID: json.RawMessage(key), Method: method, Params: params}); err != nil {
		return nil, err
	}
	answer := func(m message) (json.RawMessage, error) {
		if m.Error != nil {
			return nil, m.Error
		}
		return m.Result, nil
	}
	select {
	case m := <-ch:
		return answer(m)
	case <-t.done:
		select {
		case m := <-ch: // the last thing the server said
			return answer(m)
		default:
			return nil, t.err
		}
	case <-ctx.Done():
		t.mu.Lock()
		delete(t.pending, key)
		t.mu.Unlock()
		if method != "server/discover" { // the server may have begun a handshake
			_ = t.write(message{JSONRPC: "2.0", Method: "notifications/cancelled", Params: map[string]any{"requestId": id, "reason": "cancelled"}})
		}
		return nil, ctx.Err()
	}
}

func (t *stdioTransport) notify(_ context.Context, method string, params any) error {
	return t.write(message{JSONRPC: "2.0", Method: method, Params: params})
}

func (t *stdioTransport) ended() bool {
	select {
	case <-t.done:
		return true
	default:
		return false
	}
}

func (t *stdioTransport) close() error {
	_ = t.stdin.Close()
	select {
	case <-t.done:
		return nil
	case <-time.After(2 * time.Second):
	}
	if t.cmd != nil {
		killProcessGroup(t.cmd)
		<-t.done
	}
	return nil
}

func (t *stdioTransport) stderr() string { return lastLine(strings.TrimSpace(t.errBuf.String())) }

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.max {
		b.buf = b.buf[len(b.buf)-b.max:]
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

func lastLine(s string) string {
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// ---- Streamable HTTP ----

type httpTransport struct {
	url     string
	headers map[string]string
	client  *http.Client
	// token, when set, supplies a bearer access token for each request
	// (OAuth); it decides the header, so a stale static Authorization is not
	// sent alongside.
	token func(ctx context.Context) (string, error)

	inbound receiver
	missed  func() // the server may have said that a list changed
	stop    context.CancelFunc
	wait    time.Duration // before a stream is opened again

	mu sync.Mutex
	// setHeaders is set while the revision without a session is spoken.
	setHeaders func(http.Header, *message)
	session    string
	protocol   string
}

func newHTTP(cfg ServerConfig) *httpTransport {
	return &httpTransport{url: cfg.URL, headers: cfg.Headers, client: &http.Client{Transport: netenv.Default()}}
}

// authHeader returns the Authorization value to send: the OAuth bearer
// token when present, else the static header ("" means send none).
func (t *httpTransport) authHeader(ctx context.Context) (string, error) {
	if t.token != nil {
		tok, err := t.token(ctx)
		if err != nil {
			return "", err
		}
		if tok != "" {
			return "Bearer " + tok, nil
		}
	}
	return t.headers["Authorization"], nil
}

func (t *httpTransport) applyHeaders(ctx context.Context, req *http.Request) error {
	for k, v := range t.headers {
		if strings.EqualFold(k, "Authorization") {
			continue // decided by authHeader, so OAuth wins over a static token
		}
		req.Header.Set(k, v)
	}
	auth, err := t.authHeader(ctx)
	if err != nil {
		return err
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	return nil
}

// speak sets the revision that the requests name, and what adds the headers
// that the one without a session wants.
func (t *httpTransport) speak(v string, headers func(http.Header, *message)) {
	t.mu.Lock()
	t.protocol, t.setHeaders = v, headers
	t.mu.Unlock()
}

func (t *httpTransport) stateless() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.setHeaders != nil
}

func (t *httpTransport) post(ctx context.Context, m message) (*http.Response, error) {
	body, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	return t.send(ctx, req, &m)
}

// send makes a request; m is what its body says, nil without one.
func (t *httpTransport) send(ctx context.Context, req *http.Request, m *message) (*http.Response, error) {
	if err := t.applyHeaders(ctx, req); err != nil {
		return nil, err
	}
	t.mu.Lock()
	if t.session != "" {
		req.Header.Set("Mcp-Session-Id", t.session)
	}
	if t.protocol != "" {
		req.Header.Set("MCP-Protocol-Version", t.protocol)
	}
	setHeaders := t.setHeaders
	t.mu.Unlock()
	if setHeaders != nil {
		setHeaders(req.Header, m)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	if s := resp.Header.Get("Mcp-Session-Id"); s != "" && setHeaders == nil {
		t.mu.Lock()
		t.session = s
		t.mu.Unlock()
	}
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		resp.Body.Close()
		msg := strings.TrimSpace(string(b))
		var refusal message
		if s := resp.StatusCode; setHeaders != nil && (s == http.StatusBadRequest || s == http.StatusNotFound) && json.Unmarshal(b, &refusal) == nil && refusal.Error != nil {
			return nil, refusal.Error
		}
		switch {
		case resp.StatusCode == http.StatusUnauthorized && t.token != nil:
			err = errs.Errorf("HTTP 401 unauthorized: the OAuth token was refused; sign in again (onlybash mcp login) (%s)", msg)
		case resp.StatusCode == http.StatusUnauthorized:
			err = errs.Errorf("HTTP 401 unauthorized: set the server's credentials in \"headers\" or \"auth\": \"oauth\" (%s)", msg)
		default:
			err = errs.Errorf("HTTP %d: %s", resp.StatusCode, msg)
		}
		return nil, refused(resp.StatusCode, err)
	}
	return resp, nil
}

func (t *httpTransport) roundTrip(ctx context.Context, id int64, method string, params any) (json.RawMessage, error) {
	key := fmt.Sprint(id)
	resp, err := t.post(ctx, message{JSONRPC: "2.0", ID: json.RawMessage(key), Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	var m message
	switch ct {
	case "text/event-stream":
		var at cursor
		take := func(m *message) bool { return t.take(ctx, m) }
		if m, err = readSSEResponse(resp.Body, key, &at, take); err != nil && ctx.Err() == nil && !t.stateless() {
			resp.Body.Close()
			m, err = t.resume(ctx, key, &at, take, err)
		}
	default:
		err = json.NewDecoder(io.LimitReader(resp.Body, maxMessage)).Decode(&m)
	}
	if err != nil {
		return nil, errs.Errorf("%s: %w", method, err)
	}
	if m.Error != nil {
		return nil, m.Error
	}
	return m.Result, nil
}

// take handles what the server sends of its own accord; ctx is that of the call
// it came with.
func (t *httpTransport) take(ctx context.Context, m *message) bool {
	return t.inbound(ctx, m, func(reply *message) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel() // a cancelled question is answered too
		if resp, err := t.post(ctx, *reply); err == nil {
			resp.Body.Close()
		}
	})
}

// readSSEResponse reads server-sent events until the response with id key. at
// is moved to the last event that was read whole.
func readSSEResponse(r io.Reader, key string, at *cursor, inbound func(*message) bool) (message, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), maxMessage)
	var data strings.Builder
	id := at.id
	for sc.Scan() {
		line := sc.Text()
		if v, ok := strings.CutPrefix(line, "id:"); ok {
			id = strings.TrimPrefix(v, " ")
		} else if v, ok := strings.CutPrefix(line, "retry:"); ok {
			if ms, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && ms >= 0 {
				at.retry = min(time.Duration(ms)*time.Millisecond, maxStreamWait)
			}
		}
		if v, ok := strings.CutPrefix(line, "data:"); ok {
			data.WriteString(strings.TrimPrefix(v, " "))
			continue
		}
		if line == "" {
			at.id = id
		}
		if line != "" || data.Len() == 0 {
			continue
		}
		var m message
		err := json.Unmarshal([]byte(data.String()), &m)
		data.Reset()
		if err == nil && !inbound(&m) && string(m.ID) == key {
			return m, nil
		}
	}
	if err := sc.Err(); err != nil {
		return message{}, err
	}
	return message{}, errors.New("event stream ended without a response")
}

func (t *httpTransport) notify(ctx context.Context, method string, params any) error {
	resp, err := t.post(ctx, message{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (t *httpTransport) close() error {
	if t.stop != nil {
		t.stop()
	}
	t.mu.Lock()
	session := t.session
	t.mu.Unlock()
	if session == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, t.url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Mcp-Session-Id", session)
	_ = t.applyHeaders(ctx, req)
	if resp, err := t.client.Do(req); err == nil {
		resp.Body.Close()
	}
	return nil
}

func (t *httpTransport) stderr() string { return "" }
