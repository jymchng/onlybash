package server

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// ownDatabase is a database of the test's own, which a copy of it can replace.
type ownDatabase struct {
	t     *testing.T
	admin *sql.DB
	name  string
	url   string
}

func newOwnDatabase(t *testing.T) *ownDatabase {
	t.Helper()
	dsn := os.Getenv("ONLYBASH_TEST_DB_URL")
	if dsn == "" {
		t.Skip("ONLYBASH_TEST_DB_URL not set; skipping PostgreSQL tests")
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	d := &ownDatabase{t: t, admin: admin, name: strings.ToLower("onlybash_test_" + core.NewID(""))}
	d.do("CREATE DATABASE " + d.name)
	t.Cleanup(func() {
		for _, name := range []string{d.name, d.name + "_copy", d.name + "_old"} {
			_, _ = admin.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)")
		}
	})
	u.Path = "/" + d.name
	d.url = u.String()
	return d
}

func (d *ownDatabase) do(q string) {
	d.t.Helper()
	if _, err := d.admin.Exec(q); err != nil {
		d.t.Fatal(err)
	}
}

func (d *ownDatabase) alone() {
	d.t.Helper()
	d.do("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = '" + d.name + "'")
	time.Sleep(100 * time.Millisecond)
}

// copyNow is how far the copy gets.
func (d *ownDatabase) copyNow() {
	d.alone()
	d.do("CREATE DATABASE " + d.name + "_copy TEMPLATE " + d.name)
}

// failOver puts the copy in the place of the database.
func (d *ownDatabase) failOver() {
	d.alone()
	d.do("ALTER DATABASE " + d.name + " RENAME TO " + d.name + "_old")
	d.do("ALTER DATABASE " + d.name + "_copy RENAME TO " + d.name)
}

// Two servers whose database fails, and a copy takes over that lacks the last
// seconds: a turn that began in them, one that ended in them, the events of one that
// began before. Nothing of it is lost, and nothing runs twice.
func TestACopyThatIsBehindTakesOverPostgres(t *testing.T) {
	db := newOwnDatabase(t)
	type side struct {
		w *wakeHarness
		m *heldModel
		l *line
	}
	var sides []side
	for range 2 {
		st, l := lineTo(t, db.url)
		m := newHeldModel()
		sides = append(sides, side{newHarnessWith(t, m.answer, Options{Store: st}), m, l})
	}
	cut := func(yes bool) {
		for _, s := range sides {
			s.l.cut(yes)
		}
	}
	var before, during, ended []string
	for _, s := range sides {
		before = append(before, s.w.mustSubmit("", "a long one", nil))
		<-s.m.entered
	}
	cut(true)
	db.copyNow()
	cut(false)
	time.Sleep(300 * time.Millisecond)
	for _, s := range sides {
		id := s.w.mustSubmit("", "hello", nil)
		waitTask(t, s.w.srv, id)
		ended = append(ended, id)
		during = append(during, s.w.mustSubmit("", "another long one", nil))
		<-s.m.entered
	}
	time.Sleep(200 * time.Millisecond)
	cut(true)
	db.failOver()
	cut(false)

	// Whoever looks through the other server may not take up a turn that runs.
	for i, s := range sides {
		for _, id := range []string{before[1-i], during[1-i]} {
			if code := s.w.resume(id); code < 400 {
				t.Errorf("a turn that runs was taken up by the other server: %d", code)
			}
		}
	}
	for _, s := range sides {
		close(s.m.release)
	}
	look := openPostgresAt(t, db.url)
	for i, s := range sides {
		for name, id := range map[string]string{"began before": before[i], "began in the lost seconds": during[i], "ended in them": ended[i]} {
			got := waitTask(t, s.w.srv, id)
			if got.State != core.TaskCompleted || got.Result == "" {
				t.Errorf("server %d, %s: %s %q", i, name, got.State, got.Error)
				continue
			}
			events, err := look.ListEvents(context.Background(), id, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			for n, e := range events {
				if e.Seq != int64(n+1) {
					t.Errorf("server %d, %s: event %d has the number %d", i, name, n+1, e.Seq)
					break
				}
			}
			if e := ends(t, look, id); len(e) != 1 {
				t.Errorf("server %d, %s: %d ends", i, name, len(e))
			}
		}
		if n := s.m.calls.Load(); n != 3 {
			t.Errorf("server %d asked the model %d times for 3 turns", i, n)
		}
		// The conversation has both messages.
		next := s.w.mustSubmit(waitTask(t, s.w.srv, ended[i]).SessionID, "and now", nil)
		if got := waitTask(t, s.w.srv, next); got.State != core.TaskCompleted {
			t.Errorf("server %d, the next turn: %s %q", i, got.State, got.Error)
		}
	}
}

// Server A writes a conversation and server B then tightens it, stops its turn and
// deletes another one, all in the seconds that the copy lacks. It ends as B left it,
// whichever of them sees the copy first (card #530).
func TestTheLastChangeCountsWhoeverRepeatsFirstPostgres(t *testing.T) {
	for _, first := range []string{"A", "B"} {
		t.Run(first+" first", func(t *testing.T) {
			db := newOwnDatabase(t)
			a, la := lineTo(t, db.url)
			b, lb := lineTo(t, db.url)
			ctx := context.Background()
			ok := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			now := core.Now()
			for _, id := range []string{"ses_1", "ses_2"} {
				ok(a.CreateSession(ctx, &core.Session{ID: id, Title: "manual", CreatedAt: now, Version: 1}))
			}
			_, err := b.GetSession(ctx, "ses_1") // B knows the first database
			ok(err)
			la.cut(true)
			lb.cut(true)
			db.copyNow()
			la.cut(false)
			lb.cut(false)

			change := func(st *store.Postgres, id, title string, version int64) {
				t.Helper()
				ok(st.UpdateSession(ctx, &core.Session{ID: id, Title: title, CreatedAt: now, UpdatedAt: core.Now(), Version: version + 1}, version))
			}
			event := func(st *store.Postgres, kind string) {
				t.Helper()
				ok(st.AppendEvent(ctx, &core.Event{TaskID: "tsk_1", SessionID: "ses_1", Type: kind, At: now}))
			}
			change(a, "ses_1", "bypass", 1)
			ok(a.CreateSession(ctx, &core.Session{ID: "ses_gone", CreatedAt: now, Version: 1}))
			ok(a.CreateTask(ctx, &core.Task{ID: "tsk_1", SessionID: "ses_1", State: core.TaskRunning, CreatedAt: now, Version: 1}))
			event(a, "one")
			event(a, "two")
			change(b, "ses_1", "manual again", 2)
			ok(b.CompareAndSwapTask(ctx, &core.Task{ID: "tsk_1", SessionID: "ses_1", State: core.TaskCancelled, CreatedAt: now, Version: 2}, core.TaskRunning, 1))
			event(b, "task.cancelled")
			_, err = b.PurgeSession(ctx, "ses_gone")
			ok(err)

			la.cut(true)
			lb.cut(true)
			db.failOver()
			look := openPostgresAt(t, db.url)
			sees := func(st *store.Postgres, l *line) {
				t.Helper()
				l.cut(false)
				for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					if _, err := st.GetSession(ctx, "ses_1"); err == nil {
						return
					} else if time.Now().After(end) {
						t.Fatal(err)
					}
				}
			}
			if first == "A" {
				sees(a, la)
				time.Sleep(time.Second)
				sees(b, lb)
			} else {
				sees(b, lb)
				time.Sleep(time.Second)
				sees(a, la)
			}
			var last string
			for end := time.Now().Add(8 * time.Second); ; time.Sleep(50 * time.Millisecond) {
				s, err := look.GetSession(ctx, "ses_1")
				ok(err)
				task, err := look.GetTask(ctx, "tsk_1")
				ok(err)
				_, gone := look.GetSession(ctx, "ses_gone")
				events, err := look.ListEvents(ctx, "tsk_1", 0, 0)
				ok(err)
				last = s.Title + ", " + string(task.State)
				if gone == nil {
					last += ", the deleted one is back"
				}
				for _, e := range events {
					last += ", " + e.Type
				}
				if last == "manual again, CANCELLED, one, two, task.cancelled" {
					break
				}
				if time.Now().After(end) {
					t.Fatalf("it ended as: %s", last)
				}
			}
			// And it stays so, and what is changed now counts.
			change(a, "ses_1", "a new change", 3)
			time.Sleep(4 * time.Second)
			if s, err := look.GetSession(ctx, "ses_1"); err != nil || s.Title != "a new change" {
				t.Errorf("later: %+v %v", s, err)
			}
		})
	}
}

// Server A is gone for good. The record that the copy has is changed anew, before and
// after server B comes, whose old change was made to what A had written: the new one
// stays, although the versions fit.
func TestAnOldChangeDoesNotReplaceANewOnePostgres(t *testing.T) {
	for _, arrives := range []string{"before", "after"} {
		t.Run("B arrives "+arrives+" the new change", func(t *testing.T) {
			db := newOwnDatabase(t)
			a, la := lineTo(t, db.url)
			b, lb := lineTo(t, db.url)
			ctx := context.Background()
			ok := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			change := func(st *store.Postgres, title string, version int64) {
				t.Helper()
				ok(st.UpdateSession(ctx, &core.Session{ID: "ses_1", Title: title, UpdatedAt: core.Now(), Version: version + 1}, version))
			}
			ok(a.CreateSession(ctx, &core.Session{ID: "ses_1", Title: "as copied", UpdatedAt: core.Now(), Version: 1}))
			_, err := b.GetSession(ctx, "ses_1")
			ok(err)
			la.cut(true)
			lb.cut(true)
			db.copyNow()
			la.cut(false)
			lb.cut(false)
			change(a, "of A", 1)
			change(b, "bypass", 2)
			la.cut(true)
			lb.cut(true)
			db.failOver()
			time.Sleep(3500 * time.Millisecond) // a takeover is not quicker
			look := openPostgresAt(t, db.url)
			arrive := func() {
				lb.cut(false)
				for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					if _, err := b.GetSession(ctx, "ses_1"); err == nil {
						return
					} else if time.Now().After(end) {
						t.Fatal(err)
					}
				}
			}
			if arrives == "before" {
				arrive()
			}
			change(look, "manual", 1)
			if arrives == "after" {
				arrive()
			}
			time.Sleep(4 * time.Second)
			if s, err := look.GetSession(ctx, "ses_1"); err != nil || s.Title != "manual" {
				t.Errorf("it ended as: %+v %v", s, err)
			}
		})
	}
}
