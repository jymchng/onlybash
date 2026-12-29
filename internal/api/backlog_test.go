package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// A server that is behind with starting turns refuses more of them before it
// stores anything, and takes them again when it has caught up (card #514).
func TestStartsBehindAreRefused(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	if err := mem.CreateAgent(ctx, &core.Agent{ID: "agt_1", Version: 1}); err != nil {
		t.Fatal(err)
	}
	submit := func() int {
		rec := get(srv, "POST", "/v1/agents/agt_1/tasks", `{"input":"hello"}`)
		if rec.Code == http.StatusServiceUnavailable && rec.Header().Get("Retry-After") != "2" {
			t.Errorf("Retry-After: %q", rec.Header().Get("Retry-After"))
		}
		return rec.Code
	}
	tasks := func() int {
		all, err := mem.ListTasks(ctx, store.TaskFilter{})
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	var started []func()
	started = append(started, srv.backlog.add(time.Now().Add(-time.Minute)))
	if code := submit(); code != http.StatusAccepted {
		t.Errorf("one slow start: %d", code)
	}
	for range startsFew {
		started = append(started, srv.backlog.add(time.Now()))
	}
	if code := submit(); code != http.StatusServiceUnavailable || tasks() != 1 {
		t.Errorf("behind: %d, %d tasks", code, tasks())
	}
	started[0]() // the old one runs; the others are new
	if code := submit(); code != http.StatusAccepted || tasks() != 2 {
		t.Errorf("caught up: %d, %d tasks", code, tasks())
	}
}

// The task of a request that was told "try again" and never came again does
// not wait for ever.
func TestUnstartedTasksAreCancelled(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx, now := context.Background(), time.Now()
	srv.TaskActive = func(id string) bool { return id == keyedTaskPrefix+"runs" }
	for id, age := range map[string]time.Duration{
		keyedTaskPrefix + "left": time.Hour, keyedTaskPrefix + "new": time.Minute, keyedTaskPrefix + "runs": time.Hour,
		core.PrefixTask + "other": time.Hour, // accepted by another host, say
	} {
		at := now.Add(-age)
		if err := mem.CreateTask(ctx, &core.Task{ID: id, State: core.TaskAccepted, AcceptedAt: &at, CreatedAt: at, Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if n := srv.CancelUnstarted(ctx, now); n != 1 {
		t.Errorf("%d cancelled", n)
	}
	all, _ := mem.ListTasks(ctx, store.TaskFilter{})
	for _, task := range all {
		want := core.TaskAccepted
		if task.ID == keyedTaskPrefix+"left" {
			want = core.TaskCancelled
		}
		if task.State != want {
			t.Errorf("%s is %s", task.ID, task.State)
		}
	}
	if evs, _ := mem.ListEvents(ctx, keyedTaskPrefix+"left", 0, 0); len(evs) != 1 || evs[0].Type != "task.cancelled" {
		t.Errorf("events: %v", evs)
	}
}
