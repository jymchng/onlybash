package server

import (
	"sync"
	"testing"
	"time"
)

// fakeClock moves only when a test advances it; due functions run on the
// caller's goroutine, in order.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	seq    int
	timers map[int]fakeTimer
}

type fakeTimer struct {
	at time.Time
	f  func()
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 3, 2, 8, 0, 0, 0, time.Local), timers: map[int]fakeTimer{}}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	id := c.seq
	c.timers[id] = fakeTimer{at: c.now.Add(d), f: f}
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.timers, id)
	}
}

// set is what a person or the network does to the clock. The timers go by
// another one that nobody sets.
func (c *fakeClock) set(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, t := range c.timers {
		t.at = t.at.Add(now.Sub(c.now))
		c.timers[id] = t
	}
	c.now = now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	end := c.now.Add(d)
	for {
		next := 0
		for id, t := range c.timers {
			if t.at.After(end) {
				continue
			}
			if b, ok := c.timers[next]; !ok || t.at.Before(b.at) || (t.at.Equal(b.at) && id < next) {
				next = id
			}
		}
		if next == 0 {
			break
		}
		t := c.timers[next]
		delete(c.timers, next)
		if t.at.After(c.now) {
			c.now = t.at
		}
		c.mu.Unlock()
		t.f()
		c.mu.Lock()
	}
	c.now = end
	c.mu.Unlock()
}

// eventually waits for work on other goroutines; it never waits for the
// clock under test.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
	}
}
