package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// How long a server may take. A call to a tool has two limits: for all of it,
// and for the time without a sign of life, which is an answer or a progress
// message. Every other request has one.

const (
	minTimeout  = 1000 // milliseconds; an entry with less is a mistake
	remoteQuiet = 5 * time.Minute
	localQuiet  = 30 * time.Minute
	quietKey    = "ONLYBASH_MCP_TOOL_IDLE_TIMEOUT"
	longest     = 1000 * time.Hour // of a call; more is no limit
)

// requestLimit is for a request that is no call and not part of the start.
var requestLimit = 60 * time.Second

// ownTimeout is the entry's limit for a call, 0 without one that counts.
func (c *ServerConfig) ownTimeout() time.Duration {
	ms, ok := c.Timeout.(float64)
	if !ok || !(ms >= minTimeout) {
		return 0
	}
	return time.Duration(min(ms, float64(longest/time.Millisecond))) * time.Millisecond
}

// TimeoutNote says that the "timeout" of an entry does not count, "" if it
// does or there is none.
func (c ServerConfig) TimeoutNote() string {
	if c.Timeout == nil || c.ownTimeout() > 0 {
		return ""
	}
	return fmt.Sprintf("its \"timeout\" is ignored: it must be a number of milliseconds, at least %d", minTimeout)
}

func milliseconds(name string) (time.Duration, bool) {
	n, err := strconv.ParseInt(os.Getenv(name), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return time.Duration(min(n, int64(math.MaxInt64/time.Millisecond))) * time.Millisecond, true
}

// spoken is a time without the parts that are zero: 5m, not 5m0s.
func spoken(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// limits are those of one call, 0 for none, and what sets each.
type limits struct {
	server          string
	whole, quiet    time.Duration
	wholeBy, longer string
}

func (b *BoundTool) limits() limits {
	l := limits{server: b.Server, longer: quietKey + ", in ms"}
	config := b.config
	if config == nil {
		config = &ServerConfig{Command: "-"}
	}
	own := config.ownTimeout()
	if own > 0 {
		l.whole, l.wholeBy = own, `the "timeout" of its entry`
	} else if d, ok := milliseconds("MCP_TOOL_TIMEOUT"); ok && d > 0 {
		l.whole, l.wholeBy = d, "MCP_TOOL_TIMEOUT"
	}
	l.quiet = remoteQuiet
	if config.Transport() == TypeStdio {
		l.quiet = localQuiet
	}
	if d, ok := milliseconds(quietKey); ok {
		if l.quiet = d; d > 0 {
			l.quiet = max(d, time.Second)
		}
	}
	if l.quiet > 0 {
		l.quiet = max(l.quiet, own)
	}
	if l.whole > 0 && l.quiet >= l.whole {
		l.quiet = 0 // the other comes first
	}
	return l
}

// clock ends a call at its limits. It stands still while a question to the
// person is open.
type clock struct {
	mu           sync.Mutex
	left         time.Duration // of the whole, when it last began to run
	since        time.Time
	limits       limits
	whole, quiet *time.Timer // nil without that limit
	still        bool
}

var errQuiet = errors.New("no sign of life")

func startClock(l limits, end context.CancelCauseFunc) *clock {
	c := &clock{left: l.whole, since: time.Now(), limits: l}
	if l.whole > 0 {
		c.whole = time.AfterFunc(l.whole, func() { end(context.DeadlineExceeded) })
	}
	if l.quiet > 0 {
		c.quiet = time.AfterFunc(l.quiet, func() { end(errQuiet) })
	}
	return c
}

func (c *clock) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.whole != nil {
		c.whole.Stop()
		c.left -= time.Since(c.since)
	}
	if c.quiet != nil {
		c.quiet.Stop()
	}
	c.still = true
}

func (c *clock) goOn() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.still, c.since = false, time.Now()
	if c.whole != nil {
		c.whole.Reset(max(c.left, 0))
	}
	if c.quiet != nil {
		c.quiet.Reset(c.limits.quiet)
	}
}

// alive is a sign of life of the server.
func (c *clock) alive() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.quiet != nil && !c.still {
		c.quiet.Reset(c.limits.quiet)
	}
}

type aliveKey struct{}

// Call invokes the tool, within its limits. The time a person takes to answer
// the server's questions does not count.
func (b BoundTool) Call(ctx context.Context, args json.RawMessage) (*CallResult, error) {
	l := b.limits()
	if l.whole == 0 && l.quiet == 0 {
		return b.call(ctx, args)
	}
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	c := startClock(l, end)
	defer c.stop()
	ctx = context.WithValue(ctx, aliveKey{}, c.alive)
	if ask, _ := ctx.Value(askerKey{}).(Asker); ask != nil {
		// One question is open at a time, so only one goroutine is in here.
		ctx = WithAsker(ctx, func(ctx context.Context, f *Form) (map[string]any, bool) {
			c.stop()
			defer c.goOn()
			return ask(ctx, f)
		})
	}
	res, err := b.call(ctx, args)
	if err != nil {
		switch context.Cause(ctx) {
		case context.DeadlineExceeded:
			err = shownError{context.DeadlineExceeded, fmt.Sprintf("the MCP server %s did not finish within %s (%s)", inQuotes(l.server), spoken(l.whole), l.wholeBy)}
		case errQuiet:
			err = shownError{context.DeadlineExceeded, fmt.Sprintf("the MCP server %s sent nothing for %s, neither an answer nor progress, so the call was ended (%s)", inQuotes(l.server), spoken(l.quiet), l.longer)}
		}
	}
	return res, err
}

// follow has the progress of a call reported, if somebody waits for a sign of
// life: params get a token, which the server's messages then name.
func (c *Client) follow(ctx context.Context, params map[string]any) (done func()) {
	alive, _ := ctx.Value(aliveKey{}).(func())
	if alive == nil {
		return func() {}
	}
	token := "call-" + strconv.FormatInt(c.nextID.Add(1), 10)
	params["_meta"] = map[string]any{"progressToken": token}
	c.mu.Lock()
	if c.followed == nil {
		c.followed = map[string]func(){}
	}
	c.followed[token] = alive
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.followed, token)
		c.mu.Unlock()
	}
}

// progress takes a server's message that it still works on a call.
func (c *Client) progress(params any) {
	p, _ := params.(map[string]any)
	token, _ := p["progressToken"].(string)
	c.mu.Lock()
	alive := c.followed[token]
	c.mu.Unlock()
	if alive != nil {
		alive()
	}
}

// requestLimit is how long a server may take for a request that is no call.
func (m *Manager) requestLimit(c *ServerConfig) time.Duration {
	if m.Timeout > 0 {
		return m.Timeout
	}
	return max(requestLimit, m.timeout(), c.ownTimeout())
}

// lateError is that of a request that was given up after limit.
func lateError(method string, limit time.Duration) error {
	text := fmt.Sprintf("the server did not answer %s within %s (raise MCP_TIMEOUT, or \"timeout\" in its entry, in ms)", method, spoken(limit))
	return reasonedError{shownError{context.DeadlineExceeded, text}, "it did not answer in time"}
}

// withinLimit does a request of the kind method with a limit of its own.
func withinLimit(ctx context.Context, method string, limit time.Duration, do func(context.Context) error) error {
	own, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	err := do(own)
	if err != nil && own.Err() == context.DeadlineExceeded && ctx.Err() == nil {
		return lateError(method, limit)
	}
	return err
}
