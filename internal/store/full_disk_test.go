package store

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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
	l.write = func(f *os.File, b []byte) (int, error) {
		if !full {
			return f.Write(b)
		}
		n, _ := f.Write(b[:len(b)/2])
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
	l.write = func(*os.File, []byte) (int, error) { return 0, syscall.ENOSPC }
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
