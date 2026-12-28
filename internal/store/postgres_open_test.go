package store

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #489: several servers that start at once on a database without tables,
// as after an update of all of them, make the tables together. PostgreSQL's
// CREATE TABLE IF NOT EXISTS alone fails then for all but one of them.
func TestPostgresOpenedAtOnce(t *testing.T) {
	t.Parallel()
	for round := 0; round < 5; round++ {
		dsn, schemaName := testPostgresDSN(t)
		dsn = dsnInSchema(dsn, schemaName)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				p, err := OpenPostgres(ctx, dsn)
				if err != nil {
					t.Error(err)
					return
				}
				p.Close()
			})
		}
		wg.Wait()
	}
}

// Card #489: a database of the released 0.8.60, which had no idea of leases,
// spending or unique sequences, is brought up to date with all that is in it,
// also when a server was stopped after any of the steps.
func TestPostgresOfAnOldVersion(t *testing.T) {
	t.Parallel()
	old, err := os.ReadFile("testdata/postgres/v0.8.60.sql")
	if err != nil {
		t.Fatal(err)
	}
	steps := strings.Split(schema, ";\n")
	for _, done := range []int{0, 1, len(steps) / 2, len(steps)} {
		dsn, schemaName := testPostgresDSN(t)
		dsn = dsnInSchema(dsn, schemaName)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		// The race that numbers were not safe from then: one twice.
		for _, q := range append([]string{string(old),
			`INSERT INTO events SELECT id || 'x', task_id, seq, at, data FROM events ORDER BY id LIMIT 1`}, steps[:done]...) {
			if _, err := db.ExecContext(ctx, q); err != nil {
				t.Fatalf("%.60s: %v", q, err)
			}
		}
		p, err := OpenPostgres(ctx, dsn)
		if err != nil {
			t.Fatalf("stopped after %d steps: %v", done, err)
		}
		defer p.Close()
		tasks, err := p.ListTasks(ctx, TaskFilter{Limit: 100})
		if err != nil || len(tasks) != 5 {
			t.Fatalf("%d tasks, %v", len(tasks), err)
		}
		events := 0
		for _, task := range tasks {
			if task.State != core.TaskCompleted || task.SessionID == "" || task.Result == "" {
				t.Errorf("task %+v", task)
			}
			evs, err := p.ListEvents(ctx, task.ID, 0, 1000)
			if err != nil {
				t.Fatal(err)
			}
			for i, e := range evs {
				if e.Seq != int64(i+1) {
					t.Errorf("%s: event %d has number %d", task.ID, i+1, e.Seq)
				}
			}
			events += len(evs)
		}
		if events != 45 {
			t.Errorf("%d events, not the 45 there were", events)
		}
		days, err := p.ListSpending(ctx, "")
		if err != nil || len(days) == 0 {
			t.Errorf("what the runs cost: %v, %v", days, err)
		}
	}
}
