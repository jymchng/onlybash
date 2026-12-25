package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServer is a server over Streamable HTTP. answer gives the result of a
// request; it may write the reply itself and return "".
type fakeServer struct {
	*httptest.Server
	say     chan string // messages for the open stream; "" closes it
	replies chan string // what the client answers
	mu      sync.Mutex
	init    string // params of initialize
	opened  int    // streams
	after   []string
}

func newFakeServer(t *testing.T, answer func(w http.ResponseWriter, method string, id json.RawMessage) string) *fakeServer {
	t.Helper()
	s := &fakeServer{say: make(chan string, 8), replies: make(chan string, 8)}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			s.mu.Lock()
			s.opened++
			s.after = append(s.after, r.Header.Get("Last-Event-ID"))
			s.mu.Unlock()
			if r.Header.Get("Last-Event-ID") == "call" {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, `data: {"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"resumed"}]}}`+"\n\n")
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			w.(http.Flusher).Flush()
			for {
				select {
				case m := <-s.say:
					if m == "" {
						return
					}
					fmt.Fprintf(w, "data: %s\n\n", m)
					w.(http.Flusher).Flush()
				case <-r.Context().Done():
					return
				}
			}
		}
		var req struct {
			ID, Result, Params json.RawMessage
			Method             string
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch {
		case len(req.Result) > 0:
			s.replies <- string(req.Result)
			fallthrough
		case len(req.ID) == 0:
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{}`
		switch req.Method {
		case "initialize":
			s.mu.Lock()
			s.init = string(req.Params)
			s.mu.Unlock()
			result = `{"protocolVersion":"2025-06-18"}`
		case "tools/list":
			result = `{"tools":[{"name":"t"}]}`
		}
		if answer != nil {
			if own := answer(w, req.Method, req.ID); own != "" {
				result = own
			} else if req.Method == "tools/call" {
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":%s}`, req.ID, result)
	}))
	t.Cleanup(s.CloseClientConnections)
	return s
}

func (s *fakeServer) tools(t *testing.T, ctx context.Context) (*Manager, []Entry, []BoundTool, []Status) {
	t.Helper()
	m := &Manager{}
	t.Cleanup(func() { _ = m.Close() })
	entry := []Entry{{Name: "s", Config: ServerConfig{URL: s.URL}}}
	tools, st := m.Tools(ctx, entry, "")
	if len(tools) != 1 {
		t.Fatalf("%+v", st)
	}
	return m, entry, tools, st
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never: " + what)
}

func quickWaits(t *testing.T) {
	a, b := streamWait, firstWait
	streamWait, firstWait = 5*time.Millisecond, time.Millisecond
	t.Cleanup(func() { streamWait, firstWait = a, b })
}

// Card P30: the stream for list_changed is held open, and opened again.
func TestListChangedStream(t *testing.T) {
	quickWaits(t)
	s := newFakeServer(t, nil)
	root := t.TempDir()
	m, entry, _, st := s.tools(t, WithRoots(context.Background(), []string{root, "/more here"}))
	if !strings.Contains(s.init, `"protocolVersion":"2025-11-25"`) || !strings.Contains(s.init, `"url":{}`) || !strings.Contains(s.init, `"roots"`) {
		t.Errorf("initialize: %s", s.init)
	}
	live := st[0].Live
	s.say <- `{"jsonrpc":"2.0","method":"notifications/tools/list_changed"}`
	eventually(t, "the change is seen", live.Changed)
	m.Tools(context.Background(), entry, "")

	// Roots: the folders of the run, and what changed is told.
	s.say <- `{"jsonrpc":"2.0","id":7,"method":"roots/list"}`
	var got struct{ Roots []struct{ URI, Name string } }
	_ = json.Unmarshal([]byte(<-s.replies), &got)
	if len(got.Roots) != 2 || !strings.HasPrefix(got.Roots[0].URI, "file:///") || got.Roots[0].Name != filepath.Base(root) || got.Roots[1].URI != "file:///more%20here" {
		t.Errorf("roots: %+v", got)
	}

	s.say <- ""
	eventually(t, "a second stream", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.opened > 1 })
	eventually(t, "what was missed is read again", live.Changed)
}

// A server may close the connection of a reply and give the rest when asked.
func TestReplyIsResumed(t *testing.T) {
	quickWaits(t)
	s := newFakeServer(t, func(w http.ResponseWriter, method string, _ json.RawMessage) string {
		if method != "tools/call" {
			return ""
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "id: call\nretry: 1\ndata: \n\n")
		return ""
	})
	_, _, tools, _ := s.tools(t, context.Background())
	res, err := tools[0].Call(context.Background(), nil)
	if err != nil || res.Text() != "resumed" {
		t.Fatal(res, err)
	}
}

// A server that has only the revision without a handshake says which it has.
func TestTooNewServer(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"error":{"code":-32022,"message":"Unsupported protocol version","data":{"supported":["2026-07-28"]}}}`)
	}))
	defer ts.Close()
	_, err := Connect(t.Context(), ServerConfig{URL: ts.URL, BareElicitationCapability: true}, "", "")
	if err == nil || !strings.Contains(err.Error(), "speaks only MCP 2026-07-28") {
		t.Error(err)
	}
}

// A first connection that fails for a passing reason is tried again.
func TestFirstConnectionIsTriedAgain(t *testing.T) {
	quickWaits(t)
	for status, want := range map[int]int{http.StatusServiceUnavailable: 4, http.StatusNotFound: 1} {
		tries := 0
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tries++
			w.WriteHeader(status)
		}))
		m := &Manager{}
		if _, st := m.Tools(t.Context(), []Entry{{Name: "s", Config: ServerConfig{URL: ts.URL}}}, ""); st[0].State != StateFailed || tries != want {
			t.Errorf("%d: %d tries, %s", status, tries, st[0].State)
		}
		ts.Close()
	}
}

// A call that needs a link: nothing is opened without a yes, and the call goes
// on when the server says that it is finished.
func TestLinkNeeded(t *testing.T) {
	quickWaits(t)
	calls := 0
	s := newFakeServer(t, func(w http.ResponseWriter, method string, id json.RawMessage) string {
		if method != "tools/call" {
			return ""
		}
		if calls++; calls == 3 {
			return `{"content":[{"type":"text","text":"signed in"}]}`
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"error":{"code":-32042,"message":"Sign in first","data":{"elicitations":[
			{"mode":"url","elicitationId":"e1","url":"https://example.com/connect?x=1","message":"Sign in."}]}}}`, id)
		return ""
	})
	_, _, tools, _ := s.tools(t, context.Background())
	var asked []string
	say := func(yes bool) Asker {
		return func(ctx context.Context, f *Form) (map[string]any, bool) {
			if f.Link != nil {
				asked = append(asked, f.Link.URL+" "+f.Link.Host)
				return nil, yes
			}
			asked = append(asked, "wait")
			s.say <- `{"jsonrpc":"2.0","method":"notifications/elicitation/complete","params":{"elicitationId":"other"}}`
			s.say <- `{"jsonrpc":"2.0","method":"notifications/elicitation/complete","params":{"elicitationId":"e1"}}`
			<-ctx.Done()
			return nil, context.Cause(ctx) == ErrFinished
		}
	}
	if _, err := tools[0].Call(WithAsker(t.Context(), say(false)), nil); err == nil || !strings.Contains(err.Error(), "Sign in first") {
		t.Error("declined:", err)
	}
	res, err := tools[0].Call(WithAsker(t.Context(), say(true)), nil)
	if err != nil || res.Text() != "signed in" || calls != 3 {
		t.Error(res, err, calls)
	}
	link := "https://example.com/connect?x=1 example.com"
	if want := []string{link, link, "wait"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %q", asked)
	}
}

func TestCheckLink(t *testing.T) {
	for in, ok := range map[string]bool{
		"https://example.com/a?b=c#d": true, "http://localhost:8080/x": true, "http://127.0.0.1/x": true, "http://[::1]:9/": true,
		"http://example.com/": false, "http://localhost.example.com/": false, "file:///etc/passwd": false, "javascript:alert(1)": false,
		"https://bank.example@evil.example/": false, "https:///x": false, "": false, "https://exаmple.com/": false,
		"https://example.com/a b": false, "https://example.com/\x1b[2J": false, "https://example.com/" + strings.Repeat("a", maxLink): false,
	} {
		if _, err := CheckLink(in); (err == nil) != ok {
			t.Errorf("%.60q: %v", in, err)
		}
	}
	if l, err := CheckLink("https://pay.xn--exmple-4nf.com/"); err != nil || !l.Punycode {
		t.Error(l, err)
	}
}
