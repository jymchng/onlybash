package mcp

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"time"
)

// Streams of a server over Streamable HTTP that the client asks for: the one
// for what the server says of its own accord, and the rest of a reply whose
// connection ended before the answer.

var (
	streamWait    = time.Second // before the first new try; doubles
	maxStreamWait = 5 * time.Minute
	resumeTries   = 5
)

// cursor is the place in an event stream.
type cursor struct {
	id    string        // of the last event
	retry time.Duration // what the server wants to be waited
}

// passingError is a failure that can be over in a moment.
type passingError struct {
	error
	status int // of HTTP
}

func (e passingError) Unwrap() error { return e.error }

func passing(err error) bool {
	var p passingError
	var u *url.Error
	return errors.As(err, &p) || errors.As(err, &u) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

func pause(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// get opens a stream, after the event last when that is not "".
func (t *httpTransport) get(ctx context.Context, last string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if last != "" {
		req.Header.Set("Last-Event-ID", last)
	}
	resp, err := t.send(ctx, req, nil)
	if err != nil {
		return nil, err
	}
	if ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); ct != "text/event-stream" {
		resp.Body.Close()
		return nil, errors.New("the server offers no event stream")
	}
	return resp.Body, nil
}

// listen holds a stream open for what the server says of its own accord, such
// as that its tools changed, until the server has none or ctx ends.
func (t *httpTransport) listen(ctx context.Context) {
	wait := t.wait
	var at cursor
	for first := true; ; first = false {
		body, err := t.get(ctx, at.id)
		if err != nil && !passing(err) {
			return
		}
		if err == nil {
			if !first && at.id == "" {
				t.missed() // what it said meanwhile is lost
			}
			opened := time.Now()
			_, _ = readSSEResponse(body, "", &at, func(m *message) bool { return t.take(context.Background(), m) || true })
			body.Close()
			if time.Since(opened) > time.Minute {
				wait = t.wait
			}
		}
		if !pause(ctx, max(wait, at.retry)) {
			return
		}
		wait = min(2*wait, maxStreamWait)
	}
}

// resume reads on in a reply after the event at, until the answer is there.
func (t *httpTransport) resume(ctx context.Context, key string, at *cursor, take func(*message) bool, cause error) (message, error) {
	wait := t.wait
	for try := 0; try < resumeTries && at.id != ""; try++ {
		if !pause(ctx, max(at.retry, min(wait, time.Duration(try)*wait))) {
			return message{}, ctx.Err()
		}
		before := at.id
		body, err := t.get(ctx, at.id)
		if err != nil {
			if !passing(err) {
				break
			}
			continue
		}
		m, err := readSSEResponse(body, key, at, take)
		body.Close()
		if err == nil {
			return m, nil
		}
		if at.id != before {
			try = -1 // it goes on
		}
	}
	return message{}, cause
}
