package mcp

// The WebSocket transport, as Claude Code has it: each message is one text
// frame (RFC 6455). wsConn makes lines of them, so that the rest is that of a
// stdio server.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// wsGUID is RFC 6455's, for the server's proof that it speaks the protocol.
const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

const (
	wsMore  = 0
	wsText  = 1
	wsData  = 2
	wsClose = 8
	wsPing  = 9
	wsPong  = 10
)

// wsAddress is a ws:// or wss:// address as net/http takes it.
func wsAddress(u string) (string, bool) {
	scheme, rest, _ := strings.Cut(u, "://")
	switch strings.ToLower(scheme) {
	case "ws":
		return "http://" + rest, rest != ""
	case "wss":
		return "https://" + rest, rest != ""
	}
	return "", false
}

func dialWS(ctx context.Context, cfg ServerConfig, inbound receiver) (*stdioTransport, error) {
	address, ok := wsAddress(cfg.URL)
	if !ok {
		return nil, errors.New("the url of a ws server starts with ws:// or wss://")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	var nonce [16]byte
	_, _ = rand.Read(nonce[:])
	key := base64.StdEncoding.EncodeToString(nonce[:])
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Sec-WebSocket-Version", "13")
	req.Header.Set("Sec-WebSocket-Key", key)
	req.Header.Set("Sec-WebSocket-Protocol", "mcp")
	resp, err := (&http.Client{Transport: netenv.Default()}).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		resp.Body.Close()
		return nil, refused(resp.StatusCode, errs.Errorf("HTTP %d instead of a WebSocket: %s", resp.StatusCode, oneLine(string(b))))
	}
	sum := sha1.Sum([]byte(key + wsGUID))
	conn, ok := resp.Body.(io.ReadWriteCloser)
	if !ok || resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		resp.Body.Close()
		return nil, errors.New("the server does not answer as a WebSocket")
	}
	c := &wsConn{conn: conn, r: bufio.NewReader(conn)}
	t := &stdioTransport{stdin: c, pending: map[string]chan message{}, done: make(chan struct{}), errBuf: &tailBuffer{max: 4096}, inbound: inbound}
	go t.readLoop(c)
	return t, nil
}

// wsConn is a client's end of a WebSocket: reading gives each message as a
// line, and a line written is a message.
type wsConn struct {
	conn io.ReadWriteCloser
	r    *bufio.Reader
	line []byte     // what is left of a message
	mu   sync.Mutex // one frame at a time
}

func (c *wsConn) Read(p []byte) (int, error) {
	if len(c.line) == 0 {
		msg, err := c.message()
		if err != nil {
			return 0, err
		}
		for i, b := range msg {
			if b == '\n' || b == '\r' {
				msg[i] = ' ' // in JSON only between values
			}
		}
		c.line = append(msg, '\n')
	}
	n := copy(p, c.line)
	c.line = c.line[n:]
	return n, nil
}

// message is the next whole message.
func (c *wsConn) message() ([]byte, error) {
	var msg bytes.Buffer
	begun := false
	for {
		var h [8]byte
		if _, err := io.ReadFull(c.r, h[:2]); err != nil {
			return nil, errors.New("the connection ended")
		}
		last, op, size := h[0]&0x80 != 0, h[0]&0x0f, uint64(h[1]&0x7f)
		if h[0]&0x70 != 0 || h[1]&0x80 != 0 {
			return nil, errors.New("the server sent a WebSocket frame that is not valid")
		}
		var err error
		switch size {
		case 126:
			_, err = io.ReadFull(c.r, h[:2])
			size = uint64(binary.BigEndian.Uint16(h[:2]))
		case 127:
			_, err = io.ReadFull(c.r, h[:])
			size = binary.BigEndian.Uint64(h[:])
		}
		control := op >= wsClose
		switch {
		case err != nil:
			return nil, errors.New("the connection ended")
		case control && (size > 125 || !last), op == wsMore && !begun, (op == wsText || op == wsData) && begun, op > wsData && op < wsClose, op > wsPong:
			return nil, errors.New("the server sent a WebSocket frame that is not valid")
		case size > maxMessage || uint64(msg.Len())+size > maxMessage:
			return nil, errs.Errorf("the server sent a message of over %d MB", maxMessage>>20)
		}
		if control {
			body := make([]byte, size)
			if _, err := io.ReadFull(c.r, body); err != nil {
				return nil, errors.New("the connection ended")
			}
			switch op {
			case wsPing:
				_ = c.frame(wsPong, body) // a server that is gone can have sent more before
			case wsClose:
				if len(body) > 2 {
					return nil, errs.Errorf("the server closed the connection: %s", oneLine(string(body[2:])))
				}
				return nil, errors.New("the server closed the connection")
			}
			continue
		}
		begun = true
		if _, err := io.CopyN(&msg, c.r, int64(size)); err != nil {
			return nil, errors.New("the connection ended")
		}
		if last {
			return msg.Bytes(), nil
		}
	}
}

func (c *wsConn) Write(p []byte) (int, error) {
	if err := c.frame(wsText, bytes.TrimSuffix(p, []byte("\n"))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// frame sends one whole frame, masked as a client has to.
func (c *wsConn) frame(op byte, body []byte) error {
	out := make([]byte, 2, 14+len(body))
	out[0] = 0x80 | op
	switch n := len(body); {
	case n < 126:
		out[1] = byte(n)
	case n < 1<<16:
		out[1], out = 126, binary.BigEndian.AppendUint16(out, uint16(n))
	default:
		out[1], out = 127, binary.BigEndian.AppendUint64(out, uint64(n))
	}
	out[1] |= 0x80
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	out = append(out, mask[:]...)
	for i, b := range body {
		out = append(out, b^mask[i%4])
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.conn.Write(out)
	return err
}

// Close says so to a server that listens, and ends the connection.
func (c *wsConn) Close() error {
	said := make(chan struct{})
	go func() {
		_ = c.frame(wsClose, []byte{3, 232}) // 1000, a normal end
		close(said)
	}()
	select {
	case <-said:
	case <-time.After(time.Second):
	}
	return c.conn.Close()
}

// ended is closed when the one connection to a remote server is over: a
// WebSocket, or the event stream of SSE. It is nil for the others: Streamable
// HTTP has none that must stay, and a program is not started again unasked.
func (c *Client) ended() <-chan struct{} {
	switch t := c.t.(type) {
	case *stdioTransport:
		if t.cmd == nil {
			return t.done
		}
	case *sseTransport:
		return t.done
	}
	return nil
}

// gone reports such a connection that ended while nobody used it.
func (c *Client) gone() bool {
	select {
	case <-c.ended():
		return true
	default:
		return false
	}
}
