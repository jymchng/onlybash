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
			// The state is stored before the event that tells of it.
			for end := time.Now().Add(20 * time.Second); len(ends(t, look, id)) == 0 && time.Now().Before(end); {
				time.Sleep(25 * time.Millisecond)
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
