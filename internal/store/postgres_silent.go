package store

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// A database that is gone without a word (its computer or the network stopped) is
// not noticed by lib/pq: when a call's context ends it asks the server to stop the
// statement, and goes on reading an answer that never comes. So neither the limit of
// a try (patientStatement) nor the end of the server got through (card #530). Here
// the line is given up shortly after the context that a call waits with.

const (
	silentGrace   = time.Second // for the answer "cancelled", which keeps the connection usable
	silentConnect = 20 * time.Second
	// silentLeaving is for each call of a server that stops, whatever its context.
	silentLeaving = 3 * time.Second
)

// silentLine is the network connection below one of lib/pq.
type silentLine struct {
	net.Conn
	reading atomic.Bool
	call    atomic.Int64 // counts the calls
}

func (l *silentLine) Read(p []byte) (int, error) {
	l.reading.Store(true)
	defer l.reading.Store(false)
	return l.Conn.Read(p)
}

// during is for the start of a call with ctx. The call before must be over.
func (l *silentLine) during(ctx, leaving context.Context) (stop func()) {
	n := l.call.Add(1)
	cut := func() {
		if l.call.Load() == n && l.reading.Load() {
			_ = l.Conn.SetDeadline(time.Unix(1, 0))
		}
	}
	a := context.AfterFunc(ctx, func() { time.AfterFunc(silentGrace, cut) })
	b := context.AfterFunc(leaving, func() { time.AfterFunc(silentLeaving, cut) })
	return func() { a(); b() }
}

// lineOf receives the line that a connector opens.
type lineOf struct {
	mu   sync.Mutex
	line *silentLine
	over bool
}

type lineOfKey struct{}

func (o *lineOf) set(l *silentLine) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.line = l
	if o.over {
		_ = l.Close()
	}
}

func (o *lineOf) giveUp() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.over = true; o.line != nil {
		_ = o.line.Close()
	}
}

// silentDialer is lib/pq's, with a silentLine for a context that asks for one.
type silentDialer struct{ d net.Dialer }

func (s silentDialer) Dial(network, address string) (net.Conn, error) {
	return s.d.Dial(network, address)
}

func (s silentDialer) DialTimeout(network, address string, timeout time.Duration) (net.Conn, error) {
	ctx, done := context.WithTimeout(context.Background(), timeout)
	defer done()
	return s.DialContext(ctx, network, address)
}

func (s silentDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	c, err := s.d.DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	if o, ok := ctx.Value(lineOfKey{}).(*lineOf); ok {
		l := &silentLine{Conn: c}
		o.set(l)
		return l, nil
	}
	return c, nil
}
