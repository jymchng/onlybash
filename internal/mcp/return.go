package mcp

import (
	"context"
	"errors"
	"time"
)

// A lost connection to a remote server is made again in the background, as in
// Claude Code: up to five tries, the first after returnWait, each wait twice
// as long as the one before. Then the server counts as failed. If the last
// failure can pass, the tries go on, longer and longer apart up to
// maxReturnWait, until returnEnd is over. A program on this computer is started
// again by the next use only.
const returnTries = 5

var (
	returnWait    = time.Second
	maxReturnWait = 5 * time.Minute
	returnEnd     = 24 * time.Hour
)

// comeback is what goes on for one lost connection.
type comeback struct {
	stop context.CancelFunc
	done chan struct{} // the five tries are over
}

type oneTryKey struct{}

// comeBack begins it. A subagent's own server ends with the subagent.
func (m *Manager) comeBack(ctx context.Context, e *Entry, dir, key string) {
	if e.Holder != "" || e.Config.Transport() == TypeStdio {
		return
	}
	// The call that found it lost may end long before.
	ctx, stop := context.WithCancel(context.WithValue(context.WithoutCancel(ctx), oneTryKey{}, true))
	b := &comeback{stop: stop, done: make(chan struct{})}
	m.mu.Lock()
	if m.over || m.back[key] != nil {
		m.mu.Unlock()
		stop()
		return
	}
	if m.back == nil {
		m.back = map[string]*comeback{}
	}
	m.back[key] = b
	m.mu.Unlock()
	go func() {
		defer stop()
		defer m.endComeback(key, b)
		wait, end := returnWait, time.Now().Add(returnEnd)
		for n := 1; ; n++ {
			if !pause(ctx, wait) {
				return
			}
			err := m.tryAgain(ctx, e, dir, key)
			if err == nil || n >= returnTries && (!canPass(err) || time.Now().After(end)) {
				return
			}
			if n == returnTries {
				close(b.done)
			}
			wait = min(2*wait, max(returnWait, maxReturnWait))
		}
	}()
}

// canPass reports a failure that a later try may not meet: the server cannot
// be reached, is too slow, or says that it is the server's own fault.
func canPass(err error) bool { return passing(err) || errors.Is(err, errSlowStart) }

// watch notices the end of a connection that nobody uses.
func (m *Manager) watch(ctx context.Context, e *Entry, dir, key string, c *conn, client *Client) {
	over := client.ended()
	if over == nil {
		return
	}
	ctx, of := context.WithoutCancel(ctx), *e
	go func() {
		<-over
		c.mu.Lock()
		ours := c.client == client && !c.closed
		c.mu.Unlock()
		if ours && !m.dropped(key, c) { // else it was closed here, or a call has found it lost
			m.lost(ctx, &of, dir, key, c, errOver)
		}
	}()
}

// retrying reports a server that is tried again after it counts as failed.
func (m *Manager) retrying(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.back[key]
	if b == nil {
		return false
	}
	select {
	case <-b.done:
		return true
	default:
		return false
	}
}

// tryAgain is nil when the server is there. That a try failed just now is
// no reason not to make this one.
func (m *Manager) tryAgain(ctx context.Context, e *Entry, dir, key string) error {
	m.mu.Lock()
	c := m.conns[key]
	m.mu.Unlock()
	if c != nil {
		if c.lock(ctx) != nil {
			return nil
		}
		c.err = nil
		c.mu.Unlock()
	}
	_, _, err := m.connect(ctx, *e, dir)
	return err
}

// stopComeback is for a server that was turned off, or begins afresh.
func (m *Manager) stopComeback(key string) {
	m.mu.Lock()
	b := m.back[key]
	delete(m.back, key)
	m.mu.Unlock()
	if b != nil {
		b.stop()
	}
}

func (m *Manager) endComeback(key string, b *comeback) {
	m.mu.Lock()
	if m.back[key] == b {
		delete(m.back, key)
	}
	m.mu.Unlock()
	select {
	case <-b.done:
	default:
		close(b.done)
	}
}

// returning is closed when the tries for a lost server are over; nil when
// there are none, or when it is there already.
func (m *Manager) returning(key string) chan struct{} {
	m.mu.Lock()
	b, c := m.back[key], m.conns[key]
	m.mu.Unlock()
	if b == nil || m.retrying(key) {
		return nil
	}
	if c != nil && c.mu.TryLock() {
		defer c.mu.Unlock()
		if c.client != nil && !c.client.gone() {
			return nil
		}
	}
	return b.done
}
