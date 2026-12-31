package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func seqsOf(events []*core.Event) (out []int64) {
	for _, e := range events {
		out = append(out, e.Seq)
	}
	return out
}

func waitWithin(t *testing.T, p *Postgres, d time.Duration, after int64, limit int) []*core.Event {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), d)
	defer cancel()
	evs, err := p.WaitEvents(ctx, "tsk_w", after, limit)
	if err != nil {
		t.Fatalf("after %d: %v", after, err)
	}
	return evs
}

// What the tails keep is what the database holds, whatever comes between.
func TestEventTails(t *testing.T) {
	ev := func(seqs ...int64) (out []*core.Event) {
		for _, n := range seqs {
			out = append(out, &core.Event{TaskID: "t", Seq: n})
		}
		return out
	}
	var ts eventTails
	ts.add("t", 0, ev(1, 2)) // nobody reads
	tail := ts.enter("t")
	look := func(after int64, limit int) string {
		v := ts.after(tail, after, limit)
		return fmt.Sprint(seqsOf(v.events), !v.ask)
	}
	for _, c := range []struct {
		do    func()
		after int64
		limit int
		want  string
	}{
		{nil, 0, 0, "[] false"}, // not kept: ask the database
		{nil, 2, 0, "[] true"},
		{func() { ts.add("t", 2, ev(3, 4)) }, 2, 0, "[3 4] true"},
		{nil, 2, 1, "[3] true"},
		{nil, 1, 0, "[] false"},
		{func() { ts.add("t", 7, ev(8)) }, 4, 0, "[] false"}, // another server stored 5 to 7
		{nil, 7, 0, "[8] true"},
		{func() { ts.add("t", 4, ev(5, 6, 7)) }, 6, 0, "[] false"}, // or this one, told late
		{nil, 7, 0, "[8] true"},
		{func() {
			for n := int64(8); n < 8+tailEvents+10; n++ {
				ts.add("t", n, ev(n+1))
			}
		}, 7, 0, "[] false"}, // too far behind
	} {
		if c.do != nil {
			c.do()
		}
		if got := look(c.after, c.limit); got != c.want {
			t.Errorf("after %d: %s, want %s", c.after, got, c.want)
		}
	}
	if n := len(tail.events); n != tailEvents {
		t.Errorf("%d events are kept", n)
	}
	ts.leave(tail)
	old := time.Now().Add(-2 * tailIdle)
	tail.stored, tail.read, ts.swept = old, old, old
	ts.add("other", 0, []*core.Event{{TaskID: "other", Seq: 1}})
	if len(ts.tasks) != 1 {
		t.Errorf("%d tasks are remembered", len(ts.tasks))
	}
}

// A reader gets an event when it is stored, not at the next look, and without
// a query for each.
func TestWaitEventsPostgres(t *testing.T) {
	p, queries := openCountedPostgres(t)
	add := func(p *Postgres, types ...string) {
		t.Helper()
		var evs []*core.Event
		for _, typ := range types {
			evs = append(evs, &core.Event{TaskID: "tsk_w", Type: typ, At: core.Now()})
		}
		if err := p.AppendEvents(t.Context(), evs); err != nil {
			t.Fatal(err)
		}
	}
	add(p, "a", "b")
	if got := seqsOf(waitWithin(t, p, 10*time.Second, 0, 0)); !slices.Equal(got, []int64{1, 2}) {
		t.Fatalf("what was there: %v", got)
	}
	if got := seqsOf(waitWithin(t, p, 10*time.Second, 0, 1)); !slices.Equal(got, []int64{1}) {
		t.Errorf("with a limit: %v", got)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := p.WaitEvents(ctx, "tsk_w", 2, 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("nothing new: %v", err)
	}
	// Fifty events, each asked for before it is stored.
	queries.reset()
	ready, done := make(chan struct{}), make(chan []int64)
	go func() {
		var got []int64
		for after := int64(2); after < 52; {
			if after == 2 {
				close(ready)
			}
			evs, err := p.WaitEvents(t.Context(), "tsk_w", after, 0)
			if err != nil {
				t.Error(err)
				break
			}
			for _, e := range evs {
				got = append(got, e.Seq)
				after = e.Seq
			}
		}
		done <- got
	}()
	<-ready
	for range 50 {
		add(p, "more")
	}
	if got := <-done; len(got) != 50 || got[0] != 3 || got[49] != 52 || !slices.IsSorted(got) {
		t.Errorf("%v", got)
	}
	asked := 0
	for _, q := range queries.statements() {
		if strings.Contains(q, "SELECT seq, data FROM events") {
			asked++
		}
	}
	if asked > 5 { // when it falls behind the tail; not for each event
		t.Errorf("the reader asked the database %d times", asked)
	}
}

// The events of a task that another server on the same database runs arrive
// too, also when it takes the task over.
func TestWaitEventsOfAnotherServerPostgres(t *testing.T) {
	dsn, schema := testPostgresDSN(t)
	open := func() *Postgres {
		p, err := OpenPostgres(t.Context(), dsnInSchema(dsn, schema))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { p.Close() })
		return p
	}
	here, there := open(), open()
	var wg sync.WaitGroup
	defer wg.Wait()
	for i, p := range []*Postgres{there, here, there} {
		got := make(chan []int64, 1)
		wg.Go(func() {
			after := int64(i)
			for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second) // as the API asks
				evs, _ := here.WaitEvents(ctx, "tsk_w", after, 0)
				cancel()
				if len(evs) > 0 {
					got <- seqsOf(evs)
					return
				}
			}
			got <- nil
		})
		time.Sleep(50 * time.Millisecond)
		if err := p.AppendEvents(t.Context(), []*core.Event{{TaskID: "tsk_w", Type: "x", At: core.Now()}}); err != nil {
			t.Fatal(err)
		}
		if g := <-got; !slices.Equal(g, []int64{int64(i + 1)}) {
			t.Fatalf("event %d: %v", i+1, g)
		}
	}
}

// openCountedPostgres is a store in a schema of its own that counts its statements.
func openCountedPostgres(t *testing.T) (*Postgres, *countingDriver) {
	t.Helper()
	dsn, schemaName := testPostgresDSN(t)
	dsn = dsnInSchema(dsn, schemaName)
	first, err := OpenPostgres(t.Context(), dsn) // makes the tables
	if err != nil {
		t.Fatal(err)
	}
	first.Close()
	name, counter := newCountingDriver()
	db, err := sql.Open(name, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &Postgres{db: db}, counter
}

// However many tasks a batch has events of, the database is asked as often.
func TestAppendEventsRoundTripsPostgres(t *testing.T) {
	p, queries := openCountedPostgres(t)
	statements := func(tasks int) int {
		var evs []*core.Event
		for range tasks {
			// Names of its own: the lock of a task is one for the whole
			// database, and another run of the tests may use it, too.
			evs = append(evs, &core.Event{TaskID: core.NewID(core.PrefixTask), Type: "x", At: core.Now()})
		}
		for round := range 2 {
			queries.reset()
			if err := p.AppendEvents(t.Context(), evs); err != nil {
				t.Fatal(err)
			}
			for _, e := range evs {
				if e.Seq != int64(round+1) {
					t.Fatalf("%s has %d in round %d", e.TaskID, e.Seq, round)
				}
				e.ID, e.Seq = "", 0
			}
		}
		return len(queries.statements())
	}
	if one, many := statements(1), statements(90); many != one || one > 1 {
		t.Errorf("%d statements for one task, %d for 90; the last: %q", one, many, queries.statements())
	}
}

// A look that a reader could not finish is not counted: the next one looks.
func TestUnfinishedLookIsDueAgain(t *testing.T) {
	t.Parallel()
	var tails eventTails
	tail := tails.enter("tsk")
	defer tails.leave(tail)
	tails.add("tsk", 0, []*core.Event{{TaskID: "tsk", Seq: 1}})
	tails.mu.Lock()
	tail.look = time.Now() // tailQuiet is over
	tails.mu.Unlock()
	if !tails.after(tail, 1, 0).ask {
		t.Fatal("no look when one is due")
	}
	if tails.after(tail, 1, 0).ask {
		t.Fatal("a second look at once")
	}
	tails.unasked(tail)
	if !tails.after(tail, 1, 0).ask {
		t.Error("the look that was cut off is not made up for")
	}
}
