package mcp

// The legacy HTTP+SSE transport (MCP 2024-11-05): the client opens a GET
// request whose response is a server-sent event stream; the server's first
// event is "endpoint", naming the URL to POST messages to. Requests go by
// POST to that URL; their responses, and any server notifications, arrive on
// the event stream. Servers that only speak this older transport (several
// still do) keep working; new servers use Streamable HTTP.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

type sseTransport struct {
	baseURL string
	headers map[string]string
	client  *http.Client
	// token, when set, supplies an OAuth bearer token (the static
	// Authorization header is then ignored).
	token func(ctx context.Context) (string, error)

	mu       sync.Mutex
	postURL  string // absolute message endpoint advertised by the server
	pending  map[string]chan message
	err      error
	closed   bool
	ready    chan struct{} // closed once the endpoint is known
	done     chan struct{} // closed when the event stream ends
	cancelFn context.CancelFunc
	inbound  receiver
}

func newSSE(cfg ServerConfig, inbound receiver) (*sseTransport, error) {
	if cfg.URL == "" {
		return nil, errors.New("sse server needs a url")
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &sseTransport{
		baseURL:  cfg.URL,
		headers:  cfg.Headers,
		client:   &http.Client{Transport: netenv.Default()},
		pending:  map[string]chan message{},
		ready:    make(chan struct{}),
		done:     make(chan struct{}),
		cancelFn: cancel,
		inbound:  inbound,
	}
	go t.readLoop(ctx)
	return t, nil
}

// applyHeaders sets the static headers and the OAuth bearer token (which wins
// over a static Authorization header).
func (t *sseTransport) applyHeaders(ctx context.Context, req *http.Request) error {
	for k, v := range t.headers {
		if strings.EqualFold(k, "Authorization") {
			continue
		}
		req.Header.Set(k, v)
	}
	if t.token != nil {
		tok, err := t.token(ctx)
		if err != nil {
			return err
		}
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
			return nil
		}
	}
	if v := t.headers["Authorization"]; v != "" {
		req.Header.Set("Authorization", v)
	}
	return nil
}

// resolveEndpoint turns the advertised endpoint (often relative) into an
// absolute URL against the stream's base.
func (t *sseTransport) resolveEndpoint(endpoint string) (string, error) {
	base, err := url.Parse(t.baseURL)
	if err != nil {
		return "", err
	}
	ref, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}

// readLoop opens the event stream and dispatches messages until it ends.
func (t *sseTransport) readLoop(ctx context.Context) {
	defer close(t.done)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.baseURL, nil)
	if err != nil {
		t.setErr(err)
		return
	}
	req.Header.Set("Accept", "text/event-stream")
	if err := t.applyHeaders(ctx, req); err != nil {
		t.setErr(err)
		return
	}
	resp, err := t.client.Do(req)
	if err != nil {
		if ctx.Err() == nil {
			t.setErr(errs.Errorf("open event stream: %w", err))
		}
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		t.setErr(errs.Errorf("HTTP 401 unauthorized: the server needs credentials (%s)", strings.TrimSpace(string(body))))
		return
	}
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		t.setErr(refused(resp.StatusCode, errs.Errorf("HTTP %d opening the event stream: %s", resp.StatusCode, strings.TrimSpace(string(body)))))
		return
	}
	ct := resp.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "text/event-stream") {
		t.setErr(errs.Errorf("expected text/event-stream, got %q", ct))
		return
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), maxMessage)
	var data strings.Builder
	var event string
	flush := func() bool {
		defer func() { data.Reset(); event = "" }()
		if data.Len() == 0 {
			return true
		}
		payload := data.String()
		if event == "endpoint" {
			posted, err := t.resolveEndpoint(strings.TrimSpace(payload))
			if err != nil {
				t.setErr(errs.Errorf("endpoint: %w", err))
				return false
			}
			t.mu.Lock()
			t.postURL = posted
			t.mu.Unlock()
			close(t.ready)
			return true
		}
		var m message
		if json.Unmarshal([]byte(payload), &m) == nil {
			t.dispatch(m)
		}
		return true
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if !flush() {
				return
			}
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	// Flush any trailing event, then report the stream ending as an error
	// unless we closed on purpose.
	flush()
	t.mu.Lock()
	closed := t.closed
	t.mu.Unlock()
	if !closed {
		if err := sc.Err(); err != nil {
			if ctx.Err() == nil {
				t.setErr(errs.Errorf("event stream: %w", err))
			}
		} else {
			t.setErr(errors.New("the server closed its event stream"))
		}
	}
}

func (t *sseTransport) dispatch(m message) {
	if t.inbound(context.Background(), &m, func(reply *message) {
		if resp, err := t.post(context.Background(), *reply); err == nil {
			resp.Body.Close()
		}
	}) {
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

func (t *sseTransport) setErr(err error) {
	t.mu.Lock()
	if t.err == nil {
		t.err = err
	}
	// Release every waiter so none hangs on a dead stream.
	for k, ch := range t.pending {
		close(ch)
		delete(t.pending, k)
	}
	t.mu.Unlock()
}

// post sends one message to the advertised endpoint.
func (t *sseTransport) post(ctx context.Context, m message) (*http.Response, error) {
	t.mu.Lock()
	postURL, err := t.postURL, t.err
	t.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if postURL == "" {
		return nil, errors.New("the server did not advertise a message endpoint")
	}
	body, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, postURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if err := t.applyHeaders(ctx, req); err != nil {
		return nil, err
	}
	return t.client.Do(req)
}

func (t *sseTransport) roundTrip(ctx context.Context, id int64, method string, params any) (json.RawMessage, error) {
	key := fmt.Sprint(id)
	// Wait for the message endpoint before sending the first request.
	select {
	case <-t.ready:
	case <-t.done:
		t.mu.Lock()
		err := t.err
		t.mu.Unlock()
		if err == nil {
			err = errors.New("the event stream ended before the endpoint was advertised")
		}
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ch := make(chan message, 1)
	t.mu.Lock()
	if t.err != nil {
		err := t.err
		t.mu.Unlock()
		return nil, unsentError{err}
	}
	t.pending[key] = ch
	t.mu.Unlock()

	resp, err := t.post(ctx, message{JSONRPC: "2.0", ID: json.RawMessage(key), Method: method, Params: params})
	if err != nil {
		t.mu.Lock()
		delete(t.pending, key)
		t.mu.Unlock()
		return nil, err
	}
	// The POST's own body is usually an accepted (202) with no content; the
	// response itself arrives on the event stream.
	io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, refused(resp.StatusCode, errs.Errorf("HTTP %d posting %s", resp.StatusCode, method))
	}

	select {
	case m, ok := <-ch:
		if !ok {
			t.mu.Lock()
			err := t.err
			t.mu.Unlock()
			if err == nil {
				err = errors.New("the event stream ended")
			}
			return nil, err
		}
		if m.Error != nil {
			return nil, m.Error
		}
		return m.Result, nil
	case <-t.done:
		t.mu.Lock()
		err := t.err
		t.mu.Unlock()
		if err == nil {
			err = errors.New("the event stream ended")
		}
		return nil, err
	case <-ctx.Done():
		t.mu.Lock()
		delete(t.pending, key)
		t.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (t *sseTransport) notify(ctx context.Context, method string, params any) error {
	t.mu.Lock()
	err := t.err
	t.mu.Unlock()
	if err != nil {
		return err
	}
	resp, err := t.post(ctx, message{JSONRPC: "2.0", Method: method, Params: params})
	if err != nil {
		return err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 2048))
	resp.Body.Close()
	return nil
}

func (t *sseTransport) close() error {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return nil
	}
	t.closed = true
	t.mu.Unlock()
	t.cancelFn()
	select {
	case <-t.done:
	case <-time.After(2 * time.Second):
	}
	return nil
}

func (t *sseTransport) stderr() string { return "" }
