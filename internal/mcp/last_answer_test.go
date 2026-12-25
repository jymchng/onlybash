package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

// endsAfterAnswer is a server that answers a request and is gone at once.
type endsAfterAnswer struct{ t *stdioTransport }

func (s endsAfterAnswer) Write(p []byte) (int, error) {
	var req message
	_ = json.Unmarshal(p, &req)
	s.t.dispatch(message{ID: req.ID, Result: json.RawMessage(`"the answer"`)})
	s.t.mu.Lock()
	s.t.err = errors.New("the connection ended")
	close(s.t.done)
	s.t.mu.Unlock()
	return len(p), nil
}

func (endsAfterAnswer) Close() error { return nil }

// An answer counts also when the server ended right after it, before the
// caller looked. Which of the two a select takes is chance, hence the rounds.
func TestTheLastAnswerIsNotLost(t *testing.T) {
	for range 100 {
		tr := &stdioTransport{pending: map[string]chan message{}, done: make(chan struct{}), errBuf: &tailBuffer{max: 10},
			inbound: func(context.Context, *message, func(*message)) bool { return false }}
		tr.stdin = endsAfterAnswer{tr}
		if res, err := tr.roundTrip(t.Context(), 1, "tools/call", nil); err != nil || string(res) != `"the answer"` {
			t.Fatalf("%s %v", res, err)
		}
	}
}

// noLongerListens is a server that sent all it had and reads nothing more.
type noLongerListens struct{ io.Reader }

func (noLongerListens) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }
func (noLongerListens) Close() error              { return nil }

// A ping that cannot be answered does not take away what is behind it.
func TestAMessageBehindAPing(t *testing.T) {
	conn := noLongerListens{strings.NewReader("\x01\x03{\"a" + "\x89\x00" + "\x80\x04\":1}")}
	c := &wsConn{conn: conn, r: bufio.NewReader(conn)}
	if msg, err := c.message(); err != nil || string(msg) != `{"a":1}` {
		t.Fatalf("%q %v", msg, err)
	}
}
