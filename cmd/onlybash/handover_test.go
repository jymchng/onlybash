package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// Card #501: after an update with a question open in one terminal, every other
// conversation was refused for up to 30 minutes, and its prompt was lost.
func TestHandoverHoldsUpNothing(t *testing.T) {
	var tasks, shells atomic.Int32
	left := make(chan int, 1)
	h := &handover{tick: time.Millisecond, settle: 20 * time.Millisecond,
		activity: func() (int, int) { return int(tasks.Load()), int(shells.Load()) },
		leave:    func(n int) { left <- n }}
	tasks.Store(1)
	if h.ask(t.Context()) || !h.ask(t.Context()) {
		t.Fatal("the first call asks, the second finds it asked")
	}
	stays := func(why string) {
		t.Helper()
		for range 50 {
			if h.refuses() {
				t.Fatalf("new work is refused while %s", why)
			}
			time.Sleep(time.Millisecond)
		}
		select {
		case <-left:
			t.Fatalf("it left while %s", why)
		default:
		}
	}
	stays("a task runs")
	shells.Store(1)
	tasks.Store(0)
	stays("a background shell runs")

	// A prompt that was let in just before it refuses: it stays for it.
	shells.Store(0)
	for !h.refuses() {
		time.Sleep(100 * time.Microsecond)
	}
	tasks.Store(1)
	for h.refuses() {
		time.Sleep(100 * time.Microsecond)
	}
	stays("a task runs that came at the last moment")

	tasks.Store(0)
	<-left
	if !h.refuses() {
		t.Fatal("new work was taken by a daemon that ends")
	}
}

// With a limit it ends background shells, but never a task.
func TestHandoverLimitIsForShells(t *testing.T) {
	var tasks atomic.Int32
	tasks.Store(1)
	left := make(chan int, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := &handover{tick: time.Millisecond, shellMax: 5 * time.Millisecond,
		activity: func() (int, int) { return int(tasks.Load()), 2 },
		leave:    func(n int) { left <- n }}
	h.ask(ctx)
	select {
	case <-left:
		t.Fatal("it left with a task running")
	case <-time.After(50 * time.Millisecond):
	}
	tasks.Store(0)
	if n := <-left; n != 2 {
		t.Fatalf("%d shells", n)
	}
}
