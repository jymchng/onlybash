package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// lossyDB stands before PostgreSQL. The next statement with the armed text is
// carried out, and its answer lost with the connection; while gone, nobody gets
// through.
type lossyDB struct {
	target string
	mu     sync.Mutex
	arm    []byte
	lost   int
	gone   bool
	open   map[net.Conn]bool
}

func (l *lossyDB) loseAnswerTo(text string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.arm = []byte(text)
}

func (l *lossyDB) losses() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lost
}

func (l *lossyDB) goAway(gone bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gone = gone
	for c := range l.open {
		c.Close()
	}
}

func (l *lossyDB) serve(c net.Conn) {
	defer c.Close()
	l.mu.Lock()
	gone := l.gone
	l.open[c] = true
	l.mu.Unlock()
	defer func() { l.mu.Lock(); delete(l.open, c); l.mu.Unlock() }()
	if gone {
		return
	}
	s, err := net.Dial("tcp", l.target)
	if err != nil {
		return
	}
	defer s.Close()
	lose := make(chan struct{})
	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := s.Read(buf)
			select {
			case <-lose: // it is carried out: now the line breaks
				c.Close()
				return
			default:
			}
			if _, werr := c.Write(buf[:n]); err != nil || werr != nil {
				c.Close()
				return
			}
		}
	}()
	buf := make([]byte, 64<<10)
	for {
		n, err := c.Read(buf)
		l.mu.Lock()
		if len(l.arm) > 0 && bytes.Contains(buf[:n], l.arm) {
			l.arm = nil
			l.lost++
			close(lose)
		}
		l.mu.Unlock()
		if _, werr := s.Write(buf[:n]); err != nil || werr != nil {
			return
		}
	}
}

func openLossy(t *testing.T) (*Postgres, *lossyDB) {
	t.Helper()
	dsn, schemaName := testPostgresDSN(t)
	u, err := url.Parse(dsnInSchema(dsn, schemaName))
	if err != nil {
		t.Skip("ONLYBASH_TEST_DB_URL is no URL")
	}
	l := &lossyDB{target: u.Host, open: map[net.Conn]bool{}}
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
			go l.serve(c)
		}
	}()
	u.Host = ln.Addr().String()
	p, err := OpenPostgres(t.Context(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	return p, l
}

// What a turn saves is saved once, also when the answer to it is lost and it is
// tried again (card #514).
func TestLostAnswersSaveNothingTwice(t *testing.T) {
	t.Parallel()
	p, l := openLossy(t)
	ctx, now := Patient(t.Context()), core.Now()
	lose := func(text string, f func() error) {
		t.Helper()
		l.loseAnswerTo(text)
		before := l.losses()
		if err := f(); err != nil {
			t.Errorf("%s: %v", text, err)
		}
		if l.losses() != before+1 {
			t.Fatalf("no answer to %q was lost", text)
		}
	}
	task := &core.Task{ID: "tsk", State: core.TaskAccepted, CreatedAt: now, Version: 1}
	lose("INSERT INTO tasks", func() error { return p.CreateTask(ctx, task) })
	lose("INSERT INTO sessions", func() error { return p.CreateSession(ctx, &core.Session{ID: "ses", CreatedAt: now, Version: 1}) })
	lose("UPDATE tasks SET lease_owner", func() error { return p.ClaimTask(ctx, "tsk", "run_1", time.Minute) })
	if err := p.ClaimTask(ctx, "tsk", "run_2", time.Minute); !errors.Is(err, ErrConflict) {
		t.Errorf("a second run got the lease: %v", err)
	}
	task.State = core.TaskRunning
	lose("UPDATE tasks SET data", func() error { return p.CompareAndSwapTask(ctx, task, core.TaskAccepted, 1) })
	if err := p.CompareAndSwapTask(ctx, task, core.TaskAccepted, 1); !errors.Is(err, ErrConflict) {
		t.Errorf("an old version was taken: %v", err)
	}
	for i := range 3 {
		evs := []*core.Event{{TaskID: "tsk", Type: "a", Data: map[string]any{"n": 2 * i}, At: now}, {TaskID: "tsk", Type: "a", Data: map[string]any{"n": 2*i + 1}, At: now}}
		lose("INSERT INTO events", func() error { return p.AppendEvents(ctx, evs) })
		if evs[0].Seq != int64(2*i+1) || evs[1].Seq != int64(2*i+2) {
			t.Errorf("numbers %d, %d in round %d", evs[0].Seq, evs[1].Seq, i)
		}
	}
	for range 2 {
		lose("INSERT INTO spending ", func() error {
			err := p.AddSpendingOnce(ctx, "one", core.Spending{Day: "2026-12-29", Model: "m", Session: "ses", Provider: "p", InputTokens: 5})
			if err != nil {
				err = p.AddSpendingOnce(ctx, "one", core.Spending{Day: "2026-12-29", Model: "m", Session: "ses", Provider: "p", InputTokens: 5})
			}
			return err
		})
	}
	if spent, err := p.ListSpending(ctx, "2026-12-29"); err != nil || len(spent) != 1 || spent[0].InputTokens != 5 {
		t.Errorf("spent %+v, %v", spent, err)
	}
	got, err := p.ListEvents(ctx, "tsk", 0, 0)
	if err != nil || len(got) != 6 {
		t.Fatalf("%d events, %v", len(got), err)
	}
	for i, e := range got {
		if e.Seq != int64(i+1) || fmt.Sprint(e.Data["n"]) != fmt.Sprint(i) {
			t.Errorf("event %d: %d %v", i, e.Seq, e.Data)
		}
	}
}

// A turn waits for a database that is away; a request gets its error at once.
func TestTurnsWaitForTheDatabase(t *testing.T) {
	t.Parallel()
	p, l := openLossy(t)
	if err := p.CreateTask(t.Context(), &core.Task{ID: "tsk", CreatedAt: core.Now(), Version: 1}); err != nil {
		t.Fatal(err)
	}
	l.goAway(true)
	began := time.Now()
	if _, err := p.GetTask(t.Context(), "tsk"); err == nil || time.Since(began) > 5*time.Second {
		t.Errorf("a request: %v after %s", err, time.Since(began))
	}
	ctx, cancel := context.WithCancel(Patient(t.Context()))
	stopped := make(chan error, 1)
	go func() { _, err := p.GetTask(ctx, "tsk"); stopped <- err }()
	wrote := make(chan error, 1)
	go func() {
		wrote <- p.AppendEvents(Patient(t.Context()), []*core.Event{{TaskID: "tsk", Type: "a", At: core.Now()}})
	}()
	time.Sleep(time.Second)
	cancel()
	select {
	case err := <-stopped:
		if err == nil {
			t.Error("read from a database that is away")
		}
	case <-time.After(5 * time.Second):
		t.Error("a stopped turn still waits")
	}
	select {
	case err := <-wrote:
		t.Fatalf("did not wait: %v", err)
	default:
	}
	l.goAway(false)
	select {
	case err := <-wrote:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("the event is not stored after the database came back")
	}
	if evs, err := p.ListEvents(t.Context(), "tsk", 0, 0); err != nil || len(evs) != 1 {
		t.Errorf("%d events, %v", len(evs), err)
	}
}
