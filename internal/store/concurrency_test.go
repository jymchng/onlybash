package store

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #290. These count work, not time: a store that is slow under many
// clients does too much of one of them.

func (m *Memory) waitingCalls() (n int) {
	m.waitMu.Lock()
	defer m.waitMu.Unlock()
	for _, w := range m.waiters {
		n += w.calls
	}
	return n
}

// An event woke every client that watched any task.
func TestEventWakesOnlyThoseWhoWaitForIt(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	m := NewMemory()
	var wg sync.WaitGroup
	const watchers = 100
	for i := range watchers {
		wg.Go(func() { _, _ = m.WaitEvents(ctx, fmt.Sprintf("tsk_%d", i%2), 0, 0) })
	}
	for m.waitingCalls() < watchers {
		time.Sleep(time.Millisecond)
	}
	for range 50 {
		must(t, m.AppendEvent(ctx, &core.Event{TaskID: "tsk_other", Type: "note"}))
	}
	if m.wakes != 0 {
		t.Errorf("events of another task woke %d watchers", m.wakes)
	}
	must(t, m.AppendEvent(ctx, &core.Event{TaskID: "tsk_1", Type: "note"}))
	if m.wakes != watchers/2 || m.waitingCalls() != watchers/2 {
		t.Errorf("woke %d, %d still wait; want half of %d", m.wakes, m.waitingCalls(), watchers)
	}
	cancel()
	wg.Wait()
	if len(m.waiters) != 0 {
		t.Errorf("%d tasks are still waited for", len(m.waiters))
	}
}

// Every request waited while an event was written to the disk. It must still
// be there before anybody sees the event.
func TestReadsDoNotWaitForTheDisk(t *testing.T) {
	t.Parallel()
	ctx, m, _, _, _ := setupSessionLogStore(t, 0)
	log, err := m.logs.log("ses_a")
	must(t, err)
	writing, answer := make(chan struct{}), make(chan struct{})
	log.write = func(f *os.File, b []byte, at int64) (int, error) {
		close(writing) // the one write of both events
		<-answer       // a disk that does not answer
		return f.WriteAt(b, at)
	}
	done := make(chan error, 1)
	go func() {
		done <- m.AppendEvents(ctx, []*core.Event{{TaskID: "tsk_1", SessionID: "ses_a", Type: "note"}, {TaskID: "tsk_1", SessionID: "ses_a", Type: "note"}})
	}()
	<-writing
	if !m.mu.TryLock() { // nobody else uses the store
		t.Fatal("the store is locked while the disk is written")
	}
	m.mu.Unlock()
	if evs, err := m.ListEvents(ctx, "tsk_1", 0, 0); err != nil || len(evs) != 0 {
		t.Errorf("seen before it is saved: %v, %v", evs, err)
	}
	close(answer)
	must(t, <-done)
	evs, err := m.ListEvents(ctx, "tsk_1", 0, 0)
	must(t, err)
	if len(evs) != 2 || evs[0].Seq != 1 || evs[1].Seq != 2 {
		t.Errorf("events %v", evs)
	}
}

func TestConcurrentAppendsKeepTheOrder(t *testing.T) {
	t.Parallel()
	ctx, m, _, sessions, _ := setupSessionLogStore(t, 0)
	var wg sync.WaitGroup
	const writers, each = 8, 25
	for range writers {
		wg.Go(func() {
			for range each {
				if err := m.AppendEvent(ctx, &core.Event{TaskID: "tsk_1", SessionID: "ses_a", Type: "note"}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	seen := int64(0)
	for seen < writers*each {
		evs, err := m.WaitEvents(ctx, "tsk_1", seen, 0)
		must(t, err)
		for _, e := range evs {
			if seen++; e.Seq != seen {
				t.Fatalf("event %d after %d", e.Seq, seen-1)
			}
		}
	}
	wg.Wait()
	saved, err := NewSessionLogs(sessions, 0).Load("ses_a")
	must(t, err)
	for i, e := range saved {
		if e.Seq != int64(i+1) {
			t.Fatalf("line %d of the log is event %d", i, e.Seq)
		}
	}
	if len(saved) != writers*each {
		t.Errorf("%d events in the log", len(saved))
	}
}

// A page of a long list copied and sorted all of it.
func TestListPageCostsThePage(t *testing.T) {
	ctx := context.Background()
	m := NewMemory()
	at := time.Now().UTC()
	for i := range 1000 {
		must(t, m.CreateSession(ctx, &core.Session{ID: fmt.Sprintf("ses_%d", i), Capabilities: []string{"a"}, CreatedAt: at.Add(time.Duration(i))}))
	}
	allocs := testing.AllocsPerRun(10, func() {
		if out, err := m.ListSessions(ctx, SessionFilter{Limit: 20, Descending: true}); err != nil || len(out) != 20 || out[0].ID != "ses_999" {
			t.Fatalf("%d sessions, %v", len(out), err)
		}
	})
	if allocs > 60 { // two for each session of the page, and a few
		t.Errorf("%.0f allocations for 20 of 1000 sessions", allocs)
	}
}

func TestPageOfIsASortedCut(t *testing.T) {
	t.Parallel()
	type row struct {
		at time.Time
		id string
	}
	key := func(r row) (time.Time, string) { return r.at, r.id }
	base := time.Unix(1000, 0)
	for n := range 200 {
		rows := make([]row, n)
		for i := range rows {
			rows[i] = row{base.Add(time.Duration(rand.IntN(20))), fmt.Sprintf("%03d", i)}
		}
		for _, desc := range []bool{false, true} {
			want := slices.Clone(rows)
			sort.Slice(want, func(i, j int) bool { return listLess(want[i].at, want[i].id, want[j].at, want[j].id, desc) })
			got := []row{}
			var page *Page
			for {
				p := pageOf(slices.Clone(rows), page, desc, 7, key)
				got = append(got, p...)
				if len(p) < 7 {
					break
				}
				page = &Page{AfterCreatedAt: p[6].at, AfterID: p[6].id}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("%d rows, descending %v: pages differ from the sorted list", n, desc)
			}
		}
	}
}
