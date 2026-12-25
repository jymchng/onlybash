package api

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// finishedTurns is a server whose finished turns are in the session log only.
func finishedTurns(t testing.TB, turns int) (*Server, *store.Memory) {
	t.Helper()
	ctx, dir := context.Background(), t.TempDir()
	mem, err := store.OpenMemoryFileWithSessionLogs(filepath.Join(dir, "state.json"), filepath.Join(dir, "sessions"), 4096)
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := range turns {
		task := &core.Task{ID: fmt.Sprintf("tsk_%d", i), AgentID: "agt_a", SessionID: "ses_a", State: core.TaskRunning, CreatedAt: core.Now(), Version: 1}
		must(mem.CreateTask(ctx, task))
		add := func(typ string, data map[string]any) {
			must(mem.AppendEvent(ctx, &core.Event{ID: core.NewID(core.PrefixEvent), TaskID: task.ID, SessionID: "ses_a", Type: typ, Data: data, At: core.Now()}))
		}
		add("task.started", nil)
		for c := range 6 {
			call := fmt.Sprintf("c%d", c)
			add("turn.start", map[string]any{"turn": c, "mode": "autonomous", "budget": map[string]any{"max_cost": 0, "used_tokens": 13, "max_tokens": 0}})
			add("context.usage", map[string]any{"context_tokens": 1300, "breakdown": map[string]any{"messages": 265, "tools": 3987}, "input_tokens": 10})
			add("tool.start", map[string]any{"tool_call_id": call, "name": "bash", "command": "echo <a> & b", "turn": c})
			add("tool.output", map[string]any{"tool_call_id": call, "output": "half"})
			add("tool.end", map[string]any{"tool_call_id": call, "output": strings.Repeat("line of output\n", 20)})
		}
		if i == 1 { // more than the log keeps: the oldest go
			for range 100 {
				add("model.delta", map[string]any{"text": strings.Repeat("d", 100)})
			}
		}
		add("task.completed", map[string]any{"turns": 6})
		task.State, task.Version = core.TaskCompleted, 2
		must(mem.UpdateTask(ctx, task, 1))
	}
	srv, _ := newTestAPI(t)
	deps := srv.deps
	deps.Store = mem
	return New(deps), mem
}

// The events of a finished turn are answered as they stand in the log: byte
// for byte what they are otherwise.
func TestFinishedTurnsEventsAsLogged(t *testing.T) {
	srv, mem := finishedTurns(t, 3)
	h := srv.Handler()
	if err := mem.Save(); err != nil { // lets go of them
		t.Fatal(err)
	}
	for i := range 3 {
		id := fmt.Sprintf("tsk_%d", i)
		for _, q := range []struct {
			query string
			after int64
			limit int
		}{{"", 0, 0}, {"?after_seq=4", 4, 0}, {"?limit=3", 0, 3}, {"?after_seq=6&limit=2", 6, 2}, {"?after_seq=99999", 99999, 0}} {
			events, err := mem.ListEvents(t.Context(), id, q.after, q.limit)
			if err != nil || len(events) == 0 && q.after < 99999 {
				t.Fatalf("%d events, %v", len(events), err)
			}
			want := httptest.NewRecorder()
			list(want, "events", events)
			lines, ok, err := mem.LoggedEvents(t.Context(), id, q.after, q.limit)
			if !ok || err != nil || len(lines) != len(events) {
				t.Errorf("%s%s: %d from the log, want %d (%v)", id, q.query, len(lines), len(events), err)
			}
			got := doReq(t, h, "GET", "/v1/tasks/"+id+"/events"+q.query, nil, nil)
			if got.Body.String() != want.Body.String() || got.Header().Get("Content-Type") != want.Header().Get("Content-Type") {
				t.Errorf("%s%s\n%.300s\nwant\n%.300s", id, q.query, got.Body, want.Body)
			}
		}
	}
	// None of their content is taken apart: that would cost a map for each.
	allocs := testing.AllocsPerRun(20, func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/tasks/tsk_0/events", nil))
	})
	if allocs > 400 { // 272 with Go 1.26; decoding takes more than 1000
		t.Errorf("%.0f allocations for the 26 events of a turn", allocs)
	}
	t.Logf("%.0f allocations", allocs)
}

func BenchmarkFinishedTurnEvents(b *testing.B) {
	srv, mem := finishedTurns(b, 50)
	if os.Getenv("BENCH_HELD") == "" {
		if err := mem.Save(); err != nil {
			b.Fatal(err)
		}
	}
	h := srv.Handler()
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		i++
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", fmt.Sprintf("/v1/tasks/tsk_%d/events", i%50), nil))
	}
}
