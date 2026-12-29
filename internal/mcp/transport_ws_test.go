package mcp

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// wsServer answers as handle does, over WebSocket. It ends the connection
// after a call of the tool "fail".
func wsServer(t *testing.T, dials *atomic.Int32, pongs *atomic.Int32) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Sec-WebSocket-Protocol") != "mcp" || r.Header.Get("Sec-WebSocket-Version") != "13" {
			http.Error(w, "not a client", http.StatusBadRequest)
			return
		}
		dials.Add(1)
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Protocol: mcp\r\nSec-WebSocket-Accept: "+
			base64.StdEncoding.EncodeToString(sum[:])+"\r\n\r\n")
		for {
			op, body, err := readClientFrame(t, buf.Reader)
			if err != nil || op == 8 {
				return
			}
			if op == 10 {
				if string(body) == "are you there" {
					pongs.Add(1)
				}
				continue
			}
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(body, &req) != nil || len(req.ID) == 0 {
				continue
			}
			res, rerr := handle(req.Method, req.Params)
			// Over several lines and in two frames, with a ping between them.
			b, _ := json.MarshalIndent(message{JSONRPC: "2.0", ID: req.ID, Result: mustJSON(res), Error: rerr}, "", "  ")
			sendFrame(conn, 1, b[:10])
			sendFrame(conn, 0x80|9, []byte("are you there"))
			sendFrame(conn, 0x80, b[10:])
			if strings.Contains(string(req.Params), `"fail"`) {
				sendFrame(conn, 0x80|8, append([]byte{3, 233}, "going away"...))
				// Closed with the client's pong unread, the connection is reset,
				// which can throw away what was just sent.
				_, _ = io.Copy(io.Discard, buf.Reader)
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func readClientFrame(t *testing.T, r *bufio.Reader) (op byte, body []byte, err error) {
	var h [2]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	if h[1]&0x80 == 0 {
		t.Error("a client's frame has to be masked")
	}
	n := uint64(h[1] & 0x7f)
	switch n {
	case 126:
		var s uint16
		_ = binary.Read(r, binary.BigEndian, &s)
		n = uint64(s)
	case 127:
		_ = binary.Read(r, binary.BigEndian, &n)
	}
	var mask [4]byte
	if _, err := io.ReadFull(r, mask[:]); err != nil {
		return 0, nil, err
	}
	body = make([]byte, n)
	_, err = io.ReadFull(r, body)
	for i := range body {
		body[i] ^= mask[i%4]
	}
	return h[0] & 0x0f, body, err
}

func sendFrame(c net.Conn, first byte, body []byte) {
	out := []byte{first}
	switch n := len(body); {
	case n < 126:
		out = append(out, byte(n))
	case n < 1<<16:
		out = binary.BigEndian.AppendUint16(append(out, 126), uint16(n))
	default:
		out = binary.BigEndian.AppendUint64(append(out, 127), uint64(n))
	}
	_, _ = c.Write(append(out, body...))
}

func TestWebSocketServer(t *testing.T) {
	t.Parallel()
	var dials, pongs atomic.Int32
	entry := Entry{Name: "sock", Scope: ScopeUser, Config: ServerConfig{Type: "ws", URL: wsServer(t, &dials, &pongs), Headers: map[string]string{"Authorization": "Bearer ${T}"}}}
	token := "tok"
	m := &Manager{Timeout: 10 * time.Second, Lookup: func(string) (string, bool) { return token, true }}
	defer m.Close()
	tools, st := m.Tools(context.Background(), []Entry{entry}, "")
	if st[0].State != StateConnected || st[0].Transport != "ws" || len(tools) != 2 {
		t.Fatalf("%+v", st)
	}
	for _, size := range []int{5, 1000, 100_000} { // the three ways to write a length
		text := strings.Repeat("a", size)
		res, err := tools[0].Call(context.Background(), mustJSON(map[string]string{"text": text}))
		if err != nil || len(res.Content) != 1 || res.Content[0].Text != "echo: "+text {
			t.Fatalf("%d bytes: %v", size, err)
		}
	}
	m.mu.Lock()
	var client *Client
	for _, c := range m.conns {
		client = c.current()
	}
	m.mu.Unlock()
	// The server ends the connection after this one; the next call dials again,
	// since it never left.
	if res, err := tools[1].Call(context.Background(), nil); err != nil || !res.IsError {
		t.Fatalf("%+v %v", res, err)
	}
	<-client.t.(*stdioTransport).done
	if _, err := client.CallTool(context.Background(), "echo", nil); err == nil || !strings.Contains(err.Error(), "going away") {
		t.Fatalf("a call on the ended connection: %v", err)
	}
	if _, err := tools[0].Call(context.Background(), mustJSON(map[string]string{"text": "b"})); err != nil {
		t.Fatalf("over a new connection: %v", err)
	}
	if _, st = m.Tools(context.Background(), []Entry{entry}, ""); st[0].State != StateConnected || dials.Load() != 2 {
		t.Fatalf("%+v after %d connections", st, dials.Load())
	}
	if pongs.Load() == 0 {
		t.Error("no ping was answered")
	}

	token = "other"
	if _, st = m.Tools(context.Background(), []Entry{entry}, ""); st[0].State != StateFailed || !strings.Contains(st[0].Error, "HTTP 401") {
		t.Fatalf("%+v", st)
	}
}

func TestWebSocketRefusals(t *testing.T) {
	t.Parallel()
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") }))
	defer plain.Close()
	for _, c := range []struct {
		cfg  ServerConfig
		want string
	}{
		{ServerConfig{Type: "ws"}, "needs a url"},
		{ServerConfig{Type: "ws", URL: "wss://x", Auth: "oauth"}, "cannot sign in"},
		{ServerConfig{Type: "ws", URL: plain.URL}, "starts with ws://"},
		{ServerConfig{Type: "ws", URL: "ws" + strings.TrimPrefix(plain.URL, "http")}, "HTTP 200 instead of a WebSocket"},
	} {
		if _, err := Connect(context.Background(), c.cfg, "", "test"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.cfg, err, c.want)
		}
	}
	// Frames that no server sends, and a length that is a lie.
	for name, frame := range map[string][]byte{
		"masked": {0x81, 0x80, 0, 0, 0, 0}, "reserved": {0xc1, 0}, "long ping": {0x89, 126, 0, 200}, "goes on from nothing": {0x80, 0},
		"huge": {0x81, 127, 0x7f, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, "cut": {0x81, 100, 'x'},
	} {
		c := &wsConn{r: bufio.NewReader(strings.NewReader(string(frame)))}
		if _, err := c.message(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	p := &Policy{Deny: []Rule{{URL: "wss://*.example.com"}}}
	if p.Blocks(&Entry{Config: ServerConfig{Type: "ws", URL: "wss://a.example.com/x"}}, nil2) == "" {
		t.Error("a denied address may be used")
	}
}

func nil2(string) (string, bool) { return "", false }
