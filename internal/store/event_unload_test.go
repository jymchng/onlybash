package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func eventsJSON(t *testing.T, evs []*core.Event) string {
	t.Helper()
	var b strings.Builder
	for _, e := range evs {
		if e.Type == "events.gap" {
			e.At = time.Time{}
		}
		raw, err := json.Marshal(e)
		must(t, err)
		b.Write(append(raw, '\n'))
	}
	return b.String()
}

// heldEventBytes counts the text the store's events keep in memory.
func heldEventBytes(m *Memory) (n int) {
	seen := map[*core.Event]bool{}
	count := func(evs []*core.Event) {
		for _, e := range evs {
			if e != nil && !seen[e] {
				seen[e] = true
				s, _ := e.Data["output"].(string)
				n += len(s)
			}
		}
	}
	count(m.events[:cap(m.events)])
	for _, evs := range m.eventsByTask {
		count(evs[:cap(evs)])
	}
	return n
}

// The daemon kept every event of every conversation, commands' output
// included, although the session logs have them (card #236).
func TestFinishedTasksEventsLeaveMemory(t *testing.T) {
	t.Parallel()
	ctx, m, path, sessions, _ := setupSessionLogStore(t, 1024)
	const tasks, output = 10, 16 << 10
	ids := []string{}
	before := map[string]string{}
	for i := range tasks {
		id := fmt.Sprintf("tsk_f%d", i)
		ids = append(ids, id)
		task := &core.Task{ID: id, AgentID: "agt_a", State: core.TaskAccepted, CreatedAt: time.Now().UTC()}
		must(t, m.CreateTask(ctx, task))
		// Before the task has its session, as a subagent's first event.
		must(t, m.AppendEvent(ctx, &core.Event{TaskID: id, Type: "task.accepted"}))
		task.SessionID, task.State, task.Version = "ses_a", core.TaskRunning, task.Version+1
		must(t, m.UpdateTask(ctx, task, task.Version-1))
		for range 20 { // more than the log keeps of them
			must(t, m.AppendEvent(ctx, &core.Event{TaskID: id, SessionID: "ses_a", Type: "model.delta", Data: map[string]any{"text": strings.Repeat("d", 100)}}))
		}
		must(t, m.AppendEvent(ctx, &core.Event{TaskID: id, SessionID: "ses_a", Type: "tool.end", Data: map[string]any{"output": strings.Repeat("o", output), "tool_call_id": ids[0]}}))
		must(t, m.AppendEvent(ctx, &core.Event{TaskID: id, SessionID: "ses_a", Type: "task.completed", Data: map[string]any{"turns": 1}}))
		task.State, task.Version = core.TaskCompleted, task.Version+1
		must(t, m.UpdateTask(ctx, task, task.Version-1))
		evs, err := m.ListEvents(ctx, id, 0, 0)
		must(t, err)
		before[id] = eventsJSON(t, evs)
	}
	must(t, m.AppendEvent(ctx, &core.Event{TaskID: "tsk_1", SessionID: "ses_a", Type: "tool.end", Data: map[string]any{"output": strings.Repeat("r", output)}}))
	check := func(m *Memory, want int) {
		t.Helper()
		if n := heldEventBytes(m); n != want {
			t.Errorf("%d finished tasks of %d bytes and a running one: %d bytes held, want %d", tasks, output, n, want)
		}
		for _, id := range ids {
			evs, err := m.ListEvents(ctx, id, 0, 0)
			must(t, err)
			if got := eventsJSON(t, evs); got != before[id] {
				t.Fatalf("%s: %d bytes of events, before %d", id, len(got), len(before[id]))
			}
		}
	}
	must(t, m.Save())
	check(m, output)

	// Cursors, limits and waiting work as for a task in memory.
	id := ids[3]
	last := m.eventSeq[id]
	evs, err := m.ListEvents(ctx, id, last-2, 1)
	if err != nil || len(evs) != 1 || evs[0].Type != "tool.end" {
		t.Errorf("one event after %d: %v %v", last-2, evs, err)
	}
	if evs, err := m.ListEvents(ctx, id, last, 0); err != nil || evs == nil || len(evs) != 0 {
		t.Errorf("after the last event: %v %v", evs, err)
	}
	short, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if _, err := m.WaitEvents(short, id, last, 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("waiting past the end: %v", err)
	}
	got := make(chan []*core.Event, 1)
	go func() {
		evs, _ := m.WaitEvents(ctx, id, last, 0)
		got <- evs
	}()
	must(t, m.AppendEvent(ctx, &core.Event{TaskID: id, SessionID: "ses_a", Type: "task.note"}))
	if evs := <-got; len(evs) != 1 || evs[0].Seq != last+1 {
		t.Errorf("a late event: %v", evs)
	}
	late, err := m.ListEvents(ctx, id, 0, 0)
	must(t, err)
	before[id] = eventsJSON(t, late)

	// So does a store opened again; the task that ran has ended by then.
	must(t, m.Save())
	r, err := OpenMemoryFileWithSessionLogs(path, sessions, 1024)
	must(t, err)
	check(r, 0)
	if _, err := r.PurgeSession(ctx, "ses_a"); err != nil {
		t.Fatal(err)
	}
	if evs, err := r.ListEvents(ctx, id, 0, 0); err != nil || len(evs) != 0 {
		t.Errorf("after the purge: %d events, %v", len(evs), err)
	}
	if slices.Contains([]int{len(r.unloaded), len(r.unlogged)}, tasks) {
		t.Error("the purge left the tasks' places")
	}
}
