package mcp

import (
	"context"
	"time"
)

// A lost connection to a remote server is made again in the background, as in
// Claude Code: up to five tries, the first after returnWait, each wait twice
// as long as the one before. A program on this computer is started again by
// the next use only.
const returnTries = 5

var returnWait = time.Second

// comeback is what goes on for one lost connection.
type comeback struct {
	stop context.CancelFunc
	done chan struct{}
}

type oneTryKey struct{}

// comeBack begins it. A subagent's own server ends with the subagent.
func (m *Manager) comeBack(ctx context.Context, e *Entry, dir, key string) {
	if e.Holder != "" || e.Config.Transport() == TypeStdio {
		return
	}
	// The call that found it lost may end long before.
	ctx, stop := context.WithCancel(context.WithValue(context.WithoutCancel(ctx), oneTryKey{}, true))
	b := &comeback{stop, make(chan struct{})}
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
		wait := returnWait
		for range returnTries {
			if !pause(ctx, wait) || m.tryAgain(ctx, e, dir, key) {
				return
			}
			wait *= 2
		}
	}()
}

// tryAgain reports whether the server is there. That a try failed just now is
// no reason not to make this one.
func (m *Manager) tryAgain(ctx context.Context, e *Entry, dir, key string) bool {
	m.mu.Lock()
	c := m.conns[key]
	m.mu.Unlock()
	if c != nil {
		if c.lock(ctx) != nil {
			return true
		}
		c.err = nil
		c.mu.Unlock()
	}
	_, _, err := m.connect(ctx, *e, dir)
	return err == nil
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
	close(b.done)
}

// returning is closed when the tries for a lost server are over; nil when
// there are none, or when it is there already.
func (m *Manager) returning(key string) chan struct{} {
	m.mu.Lock()
	b, c := m.back[key], m.conns[key]
	m.mu.Unlock()
	if b == nil {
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
