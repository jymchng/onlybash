package mcp

import (
	"context"
	"errors"
	"time"

	"github.com/jymchng/onlybash/internal/envvar"
)

// StateStarting is a server that a run or a list did not wait for any longer.
// It goes on starting, and has the time that every server has.
const StateStarting = "starting"

var errOver = errors.New("the connection was closed")

// Patience is how long a person's prompt waits: MCP_CONNECT_TIMEOUT_MS, which
// Claude Code has too, or 5 s. A run that nobody waits for has all the time
// that a server may take.
func (m *Manager) Patience(someoneWaits bool) time.Duration {
	if !someoneWaits {
		return m.timeout() + time.Second
	}
	if ms, ok := envvar.Int("MCP_CONNECT_TIMEOUT_MS"); ok {
		return time.Duration(ms) * time.Millisecond
	}
	return 5 * time.Second
}

// Soon is Tools for a run: a server that is not there after wait, counted from
// when it began to start, holds nothing up. Its state is StateStarting, and one
// that was once so late is not waited for again until it has been there. arrived
// reports whether one of them has connected or failed since; it is nil when
// none is late. A lost server that is tried again in the background is late too.
func (m *Manager) Soon(ctx context.Context, entries []Entry, dir string, wait time.Duration) (_ []BoundTool, _ []Status, arrived func() bool) {
	late, waits := map[int]chan struct{}{}, map[int]time.Time{} // until when
	keys := map[int]string{}
	for i, e := range entries {
		cfg, _ := e.Config.Expanded(m.lookup)
		key := e.key(cfg, dir)
		if e.Blocked != "" || e.Config.Disabled || e.NeedsApproval || e.Agent != "" {
			continue
		}
		keys[i] = key
		if m.settled(key) {
			continue
		}
		if !m.wasLate(key) {
			waits[i] = m.began(key).Add(wait)
		}
		done := make(chan struct{})
		late[i] = done
		go func() {
			defer close(done)
			// The run's end does not stop it: the next one has the server.
			m.refresh(context.WithoutCancel(ctx), &e, dir, key)
		}()
	}
	for i, until := range waits {
		timer := time.NewTimer(time.Until(until))
		select {
		case <-late[i]:
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
		select {
		case <-late[i]:
			delete(late, i)
		default:
			if ctx.Err() == nil {
				cfg, _ := entries[i].Config.Expanded(m.lookup)
				m.setLate(entries[i].key(cfg, dir), true)
			}
		}
	}
	for i, key := range keys {
		if done := m.returning(key); done != nil && late[i] == nil {
			late[i] = done
		}
	}
	if len(late) > 0 {
		arrived = func() bool {
			for _, done := range late {
				select {
				case <-done:
					return true
				default:
				}
			}
			return false
		}
	}
	tools, statuses := m.tools(ctx, entries, dir, func(i int) bool { return late[i] != nil })
	return tools, statuses, arrived
}

// refresh connects to a server, or reads the lists again that it changed.
func (m *Manager) refresh(ctx context.Context, e *Entry, dir, key string) {
	c, _, err := m.connect(ctx, *e, dir)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if m.reread(ctx, e, c) == nil {
		m.setLate(key, false)
	}
}

// lock is c.mu.Lock until ctx ends: whoever has it may be connecting for as
// long as a server may take.
func (c *conn) lock(ctx context.Context) error {
	for !c.mu.TryLock() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Millisecond):
		}
	}
	return nil
}

// starts notes what may take long, with c.mu held: Soon counts from now, and
// close ends it.
func (c *conn) starts(stop context.CancelFunc) {
	now := time.Now()
	c.stop.Store(&stop)
	c.began.Store(&now)
}

// began is when the server began to start: now, if it has not yet.
func (m *Manager) began(key string) time.Time {
	m.mu.Lock()
	c := m.conns[key]
	m.mu.Unlock()
	if c != nil && !c.mu.TryLock() {
		if at := c.began.Load(); at != nil {
			return *at
		}
	} else if c != nil {
		c.mu.Unlock()
	}
	return time.Now()
}

// settled reports whether connect would answer at once.
func (m *Manager) settled(key string) bool {
	m.mu.Lock()
	c := m.conns[key]
	m.mu.Unlock()
	if c == nil || !c.mu.TryLock() {
		return false
	}
	defer c.mu.Unlock()
	return c.client != nil && !c.client.gone() && !c.client.changed.Load() || c.client == nil && c.err != nil && time.Since(c.failedAt) < retryAfter
}

func (m *Manager) wasLate(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.late[key]
}

func (m *Manager) setLate(key string, late bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if late && m.late == nil {
		m.late = map[string]bool{}
	}
	if late {
		m.late[key] = true
	} else {
		delete(m.late, key)
	}
}
