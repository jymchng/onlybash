package main

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

// A handover (PRD-052) lets the daemon make way for another version. It
// interrupts nothing and holds up nothing: until a moment comes in which
// nothing runs, the daemon takes new work as always, since a question that
// waits for its person can take the whole day.
type handover struct {
	activity func() (tasks, shells int)
	leave    func(shells int) // nothing runs and nothing new is taken: end
	shellMax time.Duration    // background shells are ended after this long; 0: never
	tick     time.Duration    // between two looks
	settle   time.Duration    // for a request that was let in just before

	mu      sync.Mutex
	asked   bool
	leaving bool
}

// ask starts it, and reports whether it was already asked for.
func (h *handover) ask(ctx context.Context) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.asked {
		return true
	}
	h.asked = true
	go h.run(ctx)
	return false
}

// refuses reports that new work must go to the next daemon.
func (h *handover) refuses() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.leaving
}

func (h *handover) setLeaving(on bool) {
	h.mu.Lock()
	h.leaving = on
	h.mu.Unlock()
}

func (h *handover) run(ctx context.Context) {
	started := time.Now()
	idle := func() (int, bool) {
		tasks, shells := h.activity()
		return shells, tasks == 0 && (shells == 0 || h.shellMax > 0 && time.Since(started) > h.shellMax)
	}
	pause := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}
	for pause(h.tick) {
		if _, ok := idle(); !ok {
			continue
		}
		h.setLeaving(true)
		if !pause(h.settle) {
			return
		}
		if shells, ok := idle(); ok {
			h.leave(shells)
			return
		}
		h.setLeaving(false)
	}
}

// handoverMaxWait is ONLYBASH_HANDOVER_MAX_WAIT (a Go duration): after how long
// a handover ends background shells that still run. By default, and with 0, it
// waits for them.
func handoverMaxWait() time.Duration {
	v := strings.TrimSpace(os.Getenv("ONLYBASH_HANDOVER_MAX_WAIT"))
	if v == "" || v == "0" {
		return 0
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < 0 {
		slog.Warn("ONLYBASH_HANDOVER_MAX_WAIT is not a duration; background shells are waited for", "value", v)
		return 0
	}
	return d
}
