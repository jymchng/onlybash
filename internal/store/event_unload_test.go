package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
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

// Whoever opens a long conversation asks for the events of each task: that
// reads the log about twice, not once for each task.
func TestTaskEventsReadTheLogOnce(t *testing.T) {
	l := NewSessionLogs(t.TempDir(), 0)
	const tasks = 200
	name := func(i int) string { return fmt.Sprintf("tsk_%d", i) }
	seq := int64(0)
	add := func(task, typ string, size int) {
		t.Helper()
		seq++
		if err := l.Append("s", logEvent(task, seq, typ, size)); err != nil {
			t.Fatal(err)
		}
	}
	for i := range tasks {
		add(name(i), "tool.start", 300)
		add(name(i), "tool.end", 90_000/tasks) // longer than nothing, shorter than the buffer
		if i > 0 {
			add(name(i-1), "task.completed", 10) // between those of the next
		}
	}
	add("tsk_long", "tool.end", 200_000) // longer than the buffer
	path, _ := l.Path("s")
	check := func() {
		t.Helper()
		all, err := readEventFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string][]*core.Event{}
		for _, e := range all {
			want[e.TaskID] = append(want[e.TaskID], e)
		}
		want["tsk_none"] = nil
		for id, evs := range want {
			got, err := l.taskEvents("s", id)
			if err != nil || eventsJSON(t, got) != eventsJSON(t, evs) {
				t.Fatalf("%s: %d events, want %d (%v)", id, len(got), len(evs), err)
			}
		}
	}
	check()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := l.log("s")
	if read := f.places.bytes; read < fi.Size() || read > 3*fi.Size() {
		t.Errorf("read %d bytes of a log of %d for its %d tasks", read, fi.Size(), tasks)
	}

	add(name(0), "tool.end", 50) // far from its others
	add("tsk_new", "tool.output", 50)
	check()
	add("tsk_new", "tool.end", 50) // written over the output
	check()
	for range 40 { // more frames than the log keeps
		add("tsk_new", "model.delta", 4_000)
	}
	check()
	if err := l.dropTasks("s", map[string]bool{name(3): true}); err != nil {
		t.Fatal(err)
	}
	check()
	// Cut by a crash, and gone on.
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, data[:len(data)-20], 0o600); err != nil {
		t.Fatal(err)
	}
	check()
	add(name(5), "tool.start", 10)
	check()
}

// BenchmarkTaskEvents is a conversation of 200 turns that somebody opens.
func BenchmarkTaskEvents(b *testing.B) {
	l := NewSessionLogs(b.TempDir(), 0)
	const tasks = 200
	seq := int64(0)
	for i := range tasks {
		var evs []*core.Event
		for range 20 {
			seq++
			evs = append(evs, logEvent(fmt.Sprintf("tsk_%d", i), seq, "tool.end", 1000))
		}
		if err := l.AppendAll("s", evs); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		for i := range tasks {
			if evs, err := l.taskEvents("s", fmt.Sprintf("tsk_%d", i)); err != nil || len(evs) != 20 {
				b.Fatal(len(evs), err)
			}
		}
	}
}
