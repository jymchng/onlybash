package client

import (
	"fmt"
	"io"
)

// AnswerLimit is the most that is taken of one answer: its bytes, its JSON
// objects, and its values in all. An empty object is three bytes and becomes
// hundreds here, so that bytes alone bound no memory.
type AnswerLimit struct {
	Bytes           int64
	Objects, Values int
}

var (
	// FollowedHost is for what a daemon reads by itself from a host. A turn
	// of 5,000 events is a tenth of it.
	FollowedHost = AnswerLimit{Bytes: 32 << 20, Objects: 50_000, Values: 1_000_000}
	// shownHost is for a conversation of a host in a terminal here.
	shownHost = AnswerLimit{Bytes: 256 << 20, Objects: 500_000, Values: 5_000_000}
)

// TooLargeError is an answer over the limit. Asked again it is as large.
type TooLargeError struct{ why string }

func (e *TooLargeError) Error() string {
	return "the host's answer is too large (" + e.why + "); the rest was not read"
}

// WithAnswerLimit bounds each answer that is not an event stream. The server
// on this computer needs none.
func WithAnswerLimit(l AnswerLimit) Option { return func(c *Client) { c.limit = l } }

// answer is the body of an answer within the client's limit.
func (c *Client) answer(body io.Reader) io.Reader {
	l := c.limit
	if l.Bytes == 0 && c.RemoteHost() != "" {
		l = shownHost
	}
	if l.Bytes == 0 {
		return body
	}
	return &boundedAnswer{r: body, max: l, left: l}
}

type boundedAnswer struct {
	r         io.Reader
	max, left AnswerLimit
	text, esc bool // within a string, after a backslash
	err       error
}

func (b *boundedAnswer) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	n, err := b.r.Read(p)
	b.left.Bytes -= int64(n)
	for _, ch := range p[:n] {
		switch {
		case b.esc:
			b.esc = false
		case ch == '\\':
			b.esc = b.text
		case ch == '"':
			b.text = !b.text
		case b.text:
		case ch == '{':
			b.left.Objects--
			b.left.Values--
		case ch == '[', ch == ',':
			b.left.Values--
		}
	}
	switch {
	case b.left.Bytes < 0:
		b.err = &TooLargeError{fmt.Sprintf("over %d MB", b.max.Bytes>>20)}
	case b.left.Objects < 0:
		b.err = &TooLargeError{fmt.Sprintf("over %d objects", b.max.Objects)}
	case b.left.Values < 0:
		b.err = &TooLargeError{fmt.Sprintf("over %d values", b.max.Values)}
	default:
		return n, err
	}
	return 0, b.err
}
