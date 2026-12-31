package server

import (
	"context"
	"net"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// line is a server's way to the database. While it is cut nobody gets through.
type line struct {
	target string
	mu     sync.Mutex
	isCut  bool
	open   map[net.Conn]bool
}

func (l *line) cut(yes bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.isCut = yes
	for c := range l.open {
		c.Close()
	}
}

func (l *line) pass(c net.Conn) {
	defer c.Close()
	s, err := net.Dial("tcp", l.target)
	if err != nil {
		return
	}
	defer s.Close()
	l.mu.Lock()
	if l.isCut {
		l.mu.Unlock()
		return
	}
	l.open[c], l.open[s] = true, true
	l.mu.Unlock()
	defer func() { l.mu.Lock(); delete(l.open, c); delete(l.open, s); l.mu.Unlock() }()
	copyTo := func(to, from net.Conn) {
		buf := make([]byte, 64<<10)
		for {
			n, err := from.Read(buf)
			if _, werr := to.Write(buf[:n]); err != nil || werr != nil {
				to.Close()
				return
			}
		}
	}
	go copyTo(c, s)
	copyTo(s, c)
}

// lineTo opens the database through a line of its own.
func lineTo(t *testing.T, dsn string) (*store.Postgres, *line) {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	l := &line{target: u.Host, open: map[net.Conn]bool{}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go l.pass(c)
		}
	}()
	u.Host = ln.Addr().String()
	return openPostgresAt(t, u.String()), l
}

// heldModel answers when it is let, and counts.
type heldModel struct {
	calls   atomic.Int32
	entered chan struct{}
	release chan struct{}
}

func newHeldModel() *heldModel {
	return &heldModel{entered: make(chan struct{}, 16), release: make(chan struct{})}
}

func (h *heldModel) answer(ctx context.Context, req model.Request) (*model.Response, error) {
	h.calls.Add(1)
	if !strings.Contains(lastMessage(req), "long") {
		return say("ok")
	}
	h.entered <- struct{}{}
	select {
	case <-h.release:
		return say("the answer")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

const shortLease = 300 * time.Millisecond // for 30 seconds: 100 times as fast

// ends are how the task ended, by its events.
func ends(t *testing.T, st store.Store, id string) (out []*core.Event) {
	t.Helper()
	all, err := st.ListEvents(context.Background(), id, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range all {
		switch ev.Type {
		case "task.completed", "task.failed", "task.cancelled":
			out = append(out, ev)
		}
	}
	return out
}

// waitEnd waits for the event of a task's end: the state is stored before it.
func waitEnd(t *testing.T, st store.Store, id string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); len(ends(t, st, id)) == 0 && time.Now().Before(end); {
		time.Sleep(25 * time.Millisecond)
	}
}

// Two servers, and a database that is away for a quarter of an hour: the turns of both end
// when it is back, once.
func TestTurnsOutlastALongOutagePostgres(t *testing.T) {
	dsn := postgresURL(t)
	look := openPostgresAt(t, dsn)
	var all []*heldModel
	var lines []*line
	var ids []string
	for range 2 {
		st, l := lineTo(t, dsn)
		m := newHeldModel()
		w := newHarnessWith(t, m.answer, Options{Store: st, leaseTTL: shortLease})
		all, lines, ids = append(all, m), append(lines, l), append(ids, w.mustSubmit("", "a long one", nil))
		<-m.entered
	}
	for _, l := range lines {
		l.cut(true)
	}
	time.Sleep(time.Second)
	for _, m := range all {
		close(m.release) // the answers come while nobody can store them
	}
	time.Sleep(30*shortLease - time.Second)
	for _, l := range lines {
		l.cut(false)
	}
	for i, id := range ids {
		var got *core.Task
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			var err error
			if got, err = look.GetTask(context.Background(), id); err == nil && got.State.Terminal() {
				break
			}
		}
		if got.State != core.TaskCompleted || got.Result != "the answer" || all[i].calls.Load() != 1 {
			t.Errorf("server %d: %s %q %q after %d questions to the model", i, got.State, got.Result, got.Error, all[i].calls.Load())
		}
		waitEnd(t, look, id)
		time.Sleep(200 * time.Millisecond) // a second one
		if e := ends(t, look, id); len(e) != 1 {
			t.Errorf("server %d: the turn ended %d times", i, len(e))
		}
	}
}

// The network of one server is cut for 7 minutes, that of the other is not. A
// person who looks there sees the turn end; the server that comes back stops it and
// writes nothing over that. After a short cut it goes on.
func TestATurnWhoseServerIsCutOffEndsPostgres(t *testing.T) {
	dsn := postgresURL(t)
	st, l := lineTo(t, dsn)
	m := newHeldModel()
	a := newHarnessWith(t, m.answer, Options{Store: st, leaseTTL: shortLease})
	other := openPostgresAt(t, dsn)
	newHarnessWith(t, okProvider, Options{Store: other, leaseTTL: shortLease})
	state := func(id string) *core.Task {
		got, err := other.GetTask(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	short := a.mustSubmit("", "a long one", nil)
	<-m.entered
	l.cut(true)
	time.Sleep(4 * shortLease)
	l.cut(false)
	time.Sleep(10 * shortLease)
	if got := state(short); got.State != core.TaskRunning {
		t.Fatalf("after a short cut: %s %q", got.State, got.Error)
	}

	long := a.mustSubmit("", "another long one", nil)
	<-m.entered
	l.cut(true)
	time.Sleep(15 * shortLease)
	for _, id := range []string{short, long} {
		got := state(id)
		if got.State != core.TaskFailed || !strings.Contains(got.Error, "did not reach the database") || !strings.Contains(got.Error, "send a message to go on") {
			t.Errorf("while the server is away: %s %q", got.State, got.Error)
		}
	}
	l.cut(false)
	for end := time.Now().Add(20 * time.Second); a.srv.executor.active(long) || a.srv.executor.active(short); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the server that is back still runs the turn")
		}
	}
	close(m.release)
	time.Sleep(500 * time.Millisecond)
	for _, id := range []string{short, long} {
		if got, e := state(id), ends(t, other, id); got.State != core.TaskFailed || len(e) != 1 || e[0].Data[core.EventInterrupted] != true {
			t.Errorf("after the server is back: %s %q, %d ends", got.State, got.Error, len(e))
		}
	}
	// The conversation goes on.
	next := a.mustSubmit(state(long).SessionID, "go on", nil)
	if got := waitTask(t, a.srv, next); got.State != core.TaskCompleted {
		t.Errorf("the next turn: %s %q", got.State, got.Error)
	}
}
