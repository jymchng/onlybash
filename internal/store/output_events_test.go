package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func outputEvent(task, call, tail string) *core.Event {
	return &core.Event{TaskID: task, SessionID: "ses_o", Type: "tool.output", At: core.Now(),
		Data: map[string]any{"tool_call_id": call, "tail": tail}}
}

func taskEvent(task, kind, call string) *core.Event {
	return &core.Event{TaskID: task, SessionID: "ses_o", Type: kind, At: core.Now(), Data: map[string]any{"tool_call_id": call}}
}

// describe is "seq:type:call:tail" per event.
func describe(events []*core.Event) string {
	var out []string
	for _, e := range events {
		s := fmt.Sprintf("%d:%s", e.Seq, strings.TrimPrefix(e.Type, "tool."))
		if c, _ := e.Data["tool_call_id"].(string); c != "" {
			s += ":" + c
		}
		if tail, _ := e.Data["tail"].(string); tail != "" {
			s += ":" + tail
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// testOutputEvents is the retention every store gives tool.output (card
// #136): the newest per call, with sequence numbers never used twice.
func testOutputEvents(t *testing.T, st Store) {
	ctx := context.Background()
	add := func(events ...*core.Event) {
		t.Helper()
		if err := st.(EventBatchStore).AppendEvents(ctx, events); err != nil {
			t.Fatal(err)
		}
	}
	list := func(task string, after int64) string {
		t.Helper()
		events, err := st.ListEvents(ctx, task, after, 0)
		if err != nil {
			t.Fatal(err)
		}
		return describe(events)
	}
	add(taskEvent("tsk_o", "tool.start", "a"), taskEvent("tsk_o", "tool.start", "b"))
	add(outputEvent("tsk_o", "a", "a1"), outputEvent("tsk_o", "b", "b1"), outputEvent("tsk_o", "a", "a2"))
	add(outputEvent("tsk_o", "a", "a3"))
	if got, want := list("tsk_o", 0), "1:start:a 2:start:b 4:output:b:b1 6:output:a:a3"; got != want {
		t.Fatalf("while running: %s, want %s", got, want)
	}
	// A cursor on a replaced event reads on from there.
	if got, want := list("tsk_o", 3), "4:output:b:b1 6:output:a:a3"; got != want {
		t.Fatalf("after a replaced event: %s, want %s", got, want)
	}
	// The last lines are still there for a reader that wakes after tool.end.
	add(outputEvent("tsk_o", "a", "a4"), taskEvent("tsk_o", "tool.end", "a"))
	if got, want := list("tsk_o", 6), "7:output:a:a4 8:end:a"; got != want {
		t.Fatalf("after the end: %s, want %s", got, want)
	}
	// Ended calls keep theirs only for the newest few.
	for i := 0; i < 3*keepEndedOutputs; i++ {
		id := fmt.Sprintf("q%d", i)
		add(outputEvent("tsk_o", id, "x"), taskEvent("tsk_o", "tool.end", id))
	}
	if n := strings.Count(list("tsk_o", 0), ":output:"); n != keepEndedOutputs+1 { // and b, which runs
		t.Fatalf("%d outputs kept: %s", n, list("tsk_o", 0))
	}
}

func TestMemoryOutputEvents(t *testing.T) {
	t.Parallel()
	testOutputEvents(t, NewMemory())
}

func TestPostgresOutputEvents(t *testing.T) {
	t.Parallel()
	testOutputEvents(t, openTestPostgres(t))
}

func openLogged(t *testing.T, dir string) *Memory {
	t.Helper()
	m, err := OpenMemoryFileWithSessionLogs(filepath.Join(dir, "state.json"), filepath.Join(dir, "sessions"), 0)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// With session logs the file holds the newest output of a running command
// and none of a finished one, the answer's text keeps its own tail, and a
// restart (without a save: a crash) goes on after the last sequence given.
func TestSessionLogOutputEvents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	m := openLogged(t, dir)
	testOutputEvents(t, m)
	ctx := context.Background()
	add := func(events ...*core.Event) {
		t.Helper()
		if err := m.AppendEvents(ctx, events); err != nil {
			t.Fatal(err)
		}
	}
	add(&core.Event{TaskID: "tsk_1", SessionID: "ses_1", Type: "model.delta", At: core.Now(), Data: map[string]any{"text": "the answer so far"}})
	big := strings.Repeat("x", 2000)
	for i := 0; i < 200; i++ {
		ev := outputEvent("tsk_1", "c1", big)
		ev.SessionID = "ses_1"
		add(ev)
	}
	last := outputEvent("tsk_1", "c1", "newest")
	last.SessionID = "ses_1"
	add(last)
	logged := func() string {
		events, _, err := m.SessionEvents(ctx, "ses_1")
		if err != nil {
			t.Fatal(err)
		}
		return describe(events)
	}
	if got, want := logged(), "1:model.delta 202:output:c1:newest"; got != want {
		t.Fatalf("log while running: %s, want %s", got, want)
	}
	if fi, err := os.Stat(filepath.Join(dir, "sessions", "ses_1", "events.jsonl")); err != nil || fi.Size() > 1000 {
		t.Fatalf("log size %v %v", fi, err)
	}

	m = openLogged(t, dir) // the daemon was killed while the command ran
	ev := taskEvent("tsk_1", "task.failed", "")
	ev.SessionID = "ses_1"
	add(ev)
	events, err := m.ListEvents(ctx, "tsk_1", 202, 0)
	if err != nil || len(events) != 1 || events[0].Seq != 203 {
		t.Fatalf("a reader at 202 after a restart gets %s (%v)", describe(events), err)
	}

	end := taskEvent("tsk_1", "tool.end", "c2")
	end.SessionID = "ses_1"
	out := outputEvent("tsk_1", "c2", "last line")
	out.SessionID = "ses_1"
	add(out)
	add(end)
	if got := logged(); strings.Contains(got, "last line") || !strings.HasSuffix(got, "205:end:c2") {
		t.Fatalf("log after the end: %s", got)
	}
}

// Logs written before card #136 hold every output: they load, and none of
// the finished commands' output comes back.
func TestOldLogWithOutputEvents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "sessions", "ses_1", "events.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var old []byte
	for i, ev := range []*core.Event{taskEvent("tsk_1", "tool.start", "c1"), outputEvent("tsk_1", "c1", "one"),
		outputEvent("tsk_1", "c1", "two"), taskEvent("tsk_1", "tool.end", "c1"), outputEvent("tsk_1", "c2", "three")} {
		ev.ID, ev.Seq, ev.SessionID = fmt.Sprintf("evt_%d", i), int64(i+1), "ses_1"
		line, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		old = append(append(old, line...), '\n')
	}
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	m := openLogged(t, dir)
	next := taskEvent("tsk_1", "task.completed", "")
	next.SessionID = "ses_1"
	if err := m.AppendEvent(context.Background(), next); err != nil {
		t.Fatal(err)
	}
	events, err := m.ListEvents(context.Background(), "tsk_1", 0, 0)
	if got, want := describe(events), "1:start:c1 4:end:c1 6:task.completed"; err != nil || got != want {
		t.Fatalf("%s (%v), want %s", got, err, want)
	}
}

// The log is trimmed while calls run: later output is written at its new
// place, over nothing else, and what the trim could drop is gone.
func TestTrimWhileCallRuns(t *testing.T) {
	t.Parallel()
	l := NewSessionLogs(t.TempDir(), 2048)
	seq := int64(0)
	next := func(ev *core.Event) *core.Event {
		seq++
		ev.ID, ev.Seq = fmt.Sprintf("evt_%d", seq), seq
		return ev
	}
	add := func(events ...*core.Event) {
		t.Helper()
		if err := l.AppendAll("ses_o", events); err != nil {
			t.Fatal(err)
		}
	}
	delta := func() *core.Event {
		return &core.Event{TaskID: "tsk_1", Type: "model.delta", Data: map[string]any{"text": strings.Repeat("d", 200)}}
	}
	add(next(taskEvent("tsk_2", "task.started", "")), next(taskEvent("tsk_1", "tool.start", "a")))
	add(next(outputEvent("tsk_1", "a", "a1")), next(outputEvent("tsk_1", "b", "b1")))
	// The end of b leaves a1 inside the log, where a2 cannot replace it.
	add(next(taskEvent("tsk_1", "tool.end", "b")), next(outputEvent("tsk_1", "a", "a2")))
	var batch []*core.Event
	for i := 0; i < 12; i++ {
		batch = append(batch, next(delta()))
	}
	add(append(batch, next(outputEvent("tsk_1", "a", "a3")))...) // trims
	for i := 4; i < 8; i++ {
		add(next(outputEvent("tsk_1", "a", fmt.Sprintf("a%d", i))))
	}
	add(next(taskEvent("tsk_1", "note", "")), next(outputEvent("tsk_1", "a", "a8")))
	path, _ := l.Path("ses_o")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []*core.Event
	deltas := 0
	for _, line := range strings.Split(strings.TrimSuffix(string(data), "\n"), "\n") {
		var ev core.Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("damaged line %q", line)
		}
		if ev.Type == "model.delta" {
			deltas++
			continue
		}
		got = append(got, &ev)
	}
	// The trim dropped a1 and b1. It also forgot where a3 is, so a4 came after
	// a3 instead of over it; the next trim drops a3 as this one did a1.
	if want := "1:task.started 2:start:a 5:end:b 19:output:a:a3 23:output:a:a7 24:note 25:output:a:a8"; describe(got) != want || deltas == 0 || deltas == 12 {
		t.Fatalf("%d deltas, %s, want %s", deltas, describe(got), want)
	}
}

// The events of a finished task are read from its log (card #236): what calls
// that ran side by side left there of their output does not come back.
func TestFinishedTasksOutputStaysAway(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	m := openLogged(t, dir)
	task := &core.Task{ID: "tsk_1", AgentID: "agt_a", SessionID: "ses_o", State: core.TaskRunning, CreatedAt: core.Now()}
	if err := m.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	// The end of b leaves a1 inside the log, where a2 cannot replace it.
	if err := m.AppendEvents(ctx, []*core.Event{
		taskEvent("tsk_1", "tool.start", "a"), outputEvent("tsk_1", "a", "a1"), taskEvent("tsk_1", "tool.end", "b"),
		outputEvent("tsk_1", "a", "a2"), taskEvent("tsk_1", "tool.end", "a"), taskEvent("tsk_1", "task.completed", ""),
	}); err != nil {
		t.Fatal(err)
	}
	task.State, task.Version = core.TaskCompleted, task.Version+1
	if err := m.UpdateTask(ctx, task, task.Version-1); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	for _, m := range []*Memory{m, openLogged(t, dir)} {
		if _, ok := m.unloaded["tsk_1"]; !ok {
			t.Fatal("the finished task's events are still in memory")
		}
		events, err := m.ListEvents(ctx, "tsk_1", 0, 0)
		if got, want := describe(events), "1:start:a 3:end:b 5:end:a 6:task.completed"; err != nil || got != want {
			t.Errorf("%s (%v), want %s", got, err, want)
		}
	}
}
