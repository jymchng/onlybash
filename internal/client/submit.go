package client

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http/httptrace"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

const (
	// submitAgainFor is how long a request to start a turn is sent again whose
	// answer was lost.
	submitAgainFor = 15 * time.Second
	// unsureFor is how long the same prompt, sent again by the person after
	// that, counts as the same request.
	unsureFor = 10 * time.Minute
)

// SubmitTask submits work to an agent. The request has an Idempotency-Key, of
// the client's own when idempotencyKey is empty. When the connection breaks
// before the answer it is sent again with it, and the server starts one turn.
func (c *Client) SubmitTask(ctx context.Context, agentID string, in TaskSubmit, idempotencyKey string) (*TaskRef, error) {
	key, what := idempotencyKey, [32]byte{}
	if key == "" {
		what = sha256.Sum256([]byte(agentID + "\x00" + in.SessionID + "\x00" + in.Input))
		key = c.loc.keyFor(what)
	}
	var out TaskRef
	arrived, end := false, time.Now().Add(submitAgainFor)
	traced := httptrace.WithClientTrace(context.WithValue(ctx, promptKey{}, true), &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { arrived = true }})
	for wait := 100 * time.Millisecond; ; wait = min(2*wait, 2*time.Second) {
		err := c.doKeyed(traced, "POST", agentPath(agentID)+"/tasks", key, in, &out)
		var refused *APIError
		switch {
		case err == nil:
			return &out, nil
		case errors.As(err, &refused) && refused.Status >= 500:
			// The store may have it all the same.
			if idempotencyKey == "" {
				c.loc.remember(what, key)
			}
			return nil, err
		case refused != nil, !arrived: // it was not carried out
			return nil, err
		}
		if time.Now().Add(wait).Before(end) && sleepContext(ctx, wait) == nil {
			if errors.Is(err, syscall.ECONNREFUSED) {
				_ = c.Reconnect(ctx) // the server went down with the answer
			}
			continue
		}
		if idempotencyKey == "" {
			c.loc.remember(what, key)
		}
		return nil, err
	}
}

// unsureKey is the key of a request whose answer was lost.
type unsureKey struct {
	key string
	at  time.Time
}

// keyFor is the key for a request, once more that of the same one before it
// when nobody knows what became of that.
func (l *baseLoc) keyFor(what [32]byte) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	was, ok := l.unsure[what]
	delete(l.unsure, what)
	if ok && time.Since(was.at) < unsureFor {
		return was.key
	}
	return core.NewID("req_")
}

func (l *baseLoc) remember(what [32]byte, key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.unsure == nil {
		l.unsure = map[[32]byte]unsureKey{}
	}
	l.unsure[what] = unsureKey{key, time.Now()}
}
