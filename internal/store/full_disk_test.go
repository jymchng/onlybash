package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func diskEvent(i int) *core.Event {
	return &core.Event{TaskID: "tsk_1", SessionID: "ses_1", Type: "turn.start", Data: map[string]any{"n": i}}
}

// Events that a full disk does not take are in the log once there is room,
// in order, and the log is never cut.
func TestEventsOutliveAFullDisk(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	state := filepath.Join(dir, "state.json")
	m, err := OpenMemoryFileWithSessionLogs(state, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	add := func(from, to int) {
		t.Helper()
		var evs []*core.Event
		for i := from; i <= to; i++ {
			evs = append(evs, diskEvent(i))
		}
		if err := m.AppendEvents(ctx, evs); err != nil {
			t.Error(err)
		}
	}
	add(1, 1)
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "ses_1", sessionEventsFile)
	if err := os.Rename(log, log+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(log, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	add(2, 4)
	if err := m.Save(); err == nil {
		t.Error("a save that left events out reports nothing")
	}
	_ = os.RemoveAll(log)
	if err := os.Rename(log+".aside", log); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := OpenMemoryFileWithSessionLogs(state, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	evs, err := again.ListEvents(ctx, "tsk_1", 0, 0)
	if err != nil || len(evs) != 4 || evs[3].Seq != 4 {
		t.Fatalf("%d events, %v", len(evs), err)
	}
}

// A line that is only half written is taken back: the next one would be
// glued to it, and both lost.
func TestHalfWrittenEventIsTakenBack(t *testing.T) {
	l := NewSessionLogs(t.TempDir(), 0)
	full := false
	l.write = func(f *os.File, b []byte, at int64) (int, error) {
		if !full {
			return f.WriteAt(b, at)
		}
		n, _ := f.WriteAt(b[:len(b)/2], at)
		return n, syscall.ENOSPC
	}
	path, _ := l.Path("ses_1")
	ev := func(i int) *core.Event {
		e := diskEvent(i)
		e.ID, e.Seq = "evt_"+string(rune('0'+i)), int64(i)
		return e
	}
	count := func() int {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for line := range bytes.Lines(b) {
			if n++; !json.Valid(line) {
				t.Errorf("damaged line %q", line)
			}
		}
		return n
	}
	for i := 1; i <= 4; i++ {
		full = i == 2 || i == 3
		if err := l.Append("ses_1", ev(i)); err != nil {
			t.Fatal(err)
		}
		if want := map[int]int{1: 1, 2: 1, 3: 1, 4: 4}[i]; count() != want {
			t.Fatalf("after event %d: %d lines, want %d", i, count(), want)
		}
		if evs, err := l.Load("ses_1"); err != nil || len(evs) != i {
			t.Fatalf("after event %d: %d events, %v", i, len(evs), err)
		}
	}
}

// A line that a crash cut does not take the next one with it.
func TestEventAfterACutLine(t *testing.T) {
	l := NewSessionLogs(t.TempDir(), 0)
	if err := l.Append("ses_1", diskEvent(1)); err != nil {
		t.Fatal(err)
	}
	path, _ := l.Path("ses_1")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, b[:len(b)/2]...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := l.Append("ses_1", diskEvent(2)); err != nil {
		t.Fatal(err)
	}
	if evs, err := l.Load("ses_1"); err != nil || len(evs) != 2 {
		t.Fatalf("%d events, %v", len(evs), err)
	}
}

// While nothing can be written, streamed text is let go and events are not.
func TestPendingEventsAreBounded(t *testing.T) {
	l := NewSessionLogs(t.TempDir(), 0)
	l.write = func(*os.File, []byte, int64) (int, error) { return 0, syscall.ENOSPC }
	for i := range 200 {
		e := diskEvent(i)
		if i%2 == 0 {
			e.Type, e.Data = "model.delta", map[string]any{"text": strings.Repeat("x", 20<<10)}
		}
		if err := l.Append("ses_1", e); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(l.files["ses_1"].pending); n > maxPending {
		t.Errorf("%d bytes are kept", n)
	}
	evs, err := l.Load("ses_1")
	kept := 0
	for _, e := range evs {
		if e.Type != "model.delta" {
			kept++
		}
	}
	if err != nil || kept != 100 {
		t.Errorf("%d of 100 events kept, %v", kept, err)
	}
}

// The disk fills while a running command's output lines are replaced in
// place, at any byte of any write. No line is ever half there, the newest
// output of each call and every other event is, and once there is room the
// file holds them.
func TestFullDiskWhileOutputIsReplaced(t *testing.T) {
	ev := func(seq int64, kind, call, tail string) *core.Event {
		e := outputEvent("tsk_1", call, tail)
		e.ID, e.Seq, e.Type = fmt.Sprint("evt_", seq), seq, kind
		return e
	}
	steps := []*core.Event{
		ev(1, "tool.start", "a", ""), ev(2, "tool.start", "b", ""),
		ev(3, "tool.output", "a", "a1"), ev(4, "tool.output", "b", "b1 longer"),
		ev(5, "tool.output", "a", "a2 much longer than before"), ev(6, "tool.output", "b", "b2"),
		ev(7, "turn.start", "", ""), ev(8, "tool.output", "a", "a3"),
		ev(9, "tool.end", "a", ""), ev(10, "tool.output", "b", "b3"),
	}
	// newest is what has to be there after n steps, output that a newer line
	// made superfluous left out.
	newest := func(evs []*core.Event) string {
		last := map[string]int64{}
		for _, e := range evs {
			if isOutputEvent(e) {
				last[eventCall(e)] = e.Seq
			}
			if e.Type == "tool.end" {
				last[eventCall(e)] = -1
			}
		}
		var out []*core.Event
		for _, e := range evs {
			if !isOutputEvent(e) || last[eventCall(e)] == e.Seq {
				out = append(out, e)
			}
		}
		slices.SortFunc(out, func(a, b *core.Event) int { return int(a.Seq - b.Seq) })
		return describe(out)
	}
	for _, stuck := range []bool{false, true} { // taking a write back fails too
		stops := 0
		for from := range steps {
			for room := 0; room < 700; room += 23 {
				l := NewSessionLogs(t.TempDir(), 0)
				full, left, stopped := false, room, false
				l.write = func(f *os.File, b []byte, at int64) (int, error) {
					if !full || stopped && !stuck {
						return f.WriteAt(b, at)
					}
					if len(b) <= left {
						left -= len(b)
						return f.WriteAt(b, at)
					}
					n, _ := f.WriteAt(b[:left], at)
					left, stopped = 0, true
					stops++
					return n, syscall.ENOSPC
				}
				path, _ := l.Path("ses_o")
				for i, e := range steps {
					full, stopped = i >= from && i < from+3, false
					if err := l.Append("ses_o", e); err != nil {
						t.Fatal(err)
					}
					want := newest(steps[:i+1])
					evs, err := l.Load("ses_o")
					if got := newest(evs); err != nil || got != want {
						t.Fatalf("full from step %d with %d bytes left, step %d: %s, %v\nwant %s", from, room, i, got, err, want)
					}
					if stopped && stuck {
						continue // the file ends at cut, which Load knows
					}
					b, _ := os.ReadFile(path)
					for line := range bytes.Lines(b) {
						if !json.Valid(line) {
							t.Fatalf("full from step %d with %d bytes left, step %d: half a line: %q", from, room, i, line)
						}
					}
				}
				full = false
				if err := l.Flush(); err != nil {
					t.Fatal(err)
				}
				evs, err := NewSessionLogs(l.Root, 0).Load("ses_o") // as after a restart
				if got, want := newest(evs), newest(steps); err != nil || got != want {
					t.Fatalf("full from step %d with %d bytes left, in the end: %s, %v\nwant %s", from, room, got, err, want)
				}
			}
		}
		if stops < 100 {
			t.Errorf("only %d writes were stopped", stops)
		}
	}
}

// The events of a finished task are read from its log (card #236), also those
// that a full disk has not taken.
func TestFinishedTasksEventsOnAFullDisk(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	m, err := OpenMemoryFileWithSessionLogs(filepath.Join(dir, "state.json"), dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	task := &core.Task{ID: "tsk_1", AgentID: "agt_a", SessionID: "ses_1", State: core.TaskCompleted, CreatedAt: core.Now()}
	if err := m.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := m.AppendEvents(ctx, []*core.Event{diskEvent(1), diskEvent(2)}); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.unloaded["tsk_1"]; !ok {
		t.Fatal("the finished task's events are still in memory")
	}
	m.logs.files["ses_1"].write = func(f *os.File, b []byte, at int64) (int, error) {
		n, _ := f.WriteAt(b[:len(b)/2], at)
		return n, syscall.ENOSPC
	}
	if err := m.AppendEvent(ctx, diskEvent(3)); err != nil {
		t.Fatal(err)
	}
	if err := m.Save(); err == nil {
		t.Error("a save that left an event out reports nothing")
	}
	if evs, err := m.ListEvents(ctx, "tsk_1", 0, 0); err != nil || len(evs) != 3 || evs[2].Seq != 3 {
		t.Fatalf("%d events, %v", len(evs), err)
	}
}
