package store

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

func logEvent(task string, seq int64, typ string, size int) *core.Event {
	e := &core.Event{ID: core.NewID(core.PrefixEvent), TaskID: task, Seq: seq, Type: typ, At: time.Unix(seq, 0).UTC()}
	if size > 0 {
		e.Data = map[string]any{"text": strings.Repeat("x", size)}
	}
	return e
}

// Each session owns its file, and a load returns only that session's events.
func TestSessionLogsFilePerSession(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	l := NewSessionLogs(root, 0)
	if err := l.Append("ses_a", logEvent("tsk_a", 1, "user.message", 0)); err != nil {
		t.Fatal(err)
	}
	if err := l.Append("ses_b", logEvent("tsk_b", 1, "user.message", 0)); err != nil {
		t.Fatal(err)
	}
	for _, sid := range []string{"ses_a", "ses_b"} {
		if _, err := os.Stat(filepath.Join(root, sid, sessionEventsFile)); err != nil {
			t.Fatalf("%s: %v", sid, err)
		}
	}
	a, err := l.Load("ses_a")
	if err != nil || len(a) != 1 || a[0].TaskID != "tsk_a" {
		t.Fatalf("ses_a: %v %v", a, err)
	}
	if _, err := os.Stat(filepath.Join(root, "ses_b", sessionEventsFile)); err != nil {
		t.Fatal(err)
	}
	all := map[string]int{}
	err = l.eachLine(func(session string, _ []byte) { all[session]++ })
	if err != nil || len(all) != 2 || all["ses_b"] != 1 {
		t.Fatalf("all lines: %v %v", all, err)
	}
}

// Stream frames are bounded per task; record events are all kept; the newest
// frame survives.
func TestSessionLogsBoundsStreamFrames(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	l := NewSessionLogs(root, 1024)
	if err := l.Append("ses_1", logEvent("tsk_1", 1, "user.message", 0)); err != nil {
		t.Fatal(err)
	}
	for i := int64(2); i <= 200; i++ {
		if err := l.Append("ses_1", logEvent("tsk_1", i, "model.delta", 64)); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Append("ses_1", logEvent("tsk_1", 201, "task.completed", 0)); err != nil {
		t.Fatal(err)
	}
	evs, err := l.Load("ses_1")
	if err != nil {
		t.Fatal(err)
	}
	var frames, records int
	var newest int64
	for _, e := range evs {
		if core.EventIsStreamFrame(e) {
			frames++
			if e.Seq > newest {
				newest = e.Seq
			}
		} else {
			records++
		}
	}
	if records != 2 {
		t.Fatalf("record events dropped: %d", records)
	}
	if newest != 200 {
		t.Fatalf("newest frame %d, want 200", newest)
	}
	if frames == 0 || frames >= 199 {
		t.Fatalf("frames not bounded: %d", frames)
	}
	info, err := os.Stat(filepath.Join(root, "ses_1", sessionEventsFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 4096 {
		t.Fatalf("file grew to %d bytes", info.Size())
	}
}

// Trimming one task leaves another task's frames alone.
func TestSessionLogsBoundsOnlyTheOverflowingTask(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	l := NewSessionLogs(root, 512)
	for i := int64(1); i <= 100; i++ {
		if err := l.Append("ses_1", logEvent("tsk_1", i, "model.delta", 32)); err != nil {
			t.Fatal(err)
		}
	}
	for i := int64(1); i <= 3; i++ {
		if err := l.Append("ses_1", logEvent("tsk_2", i, "model.delta", 32)); err != nil {
			t.Fatal(err)
		}
	}
	evs, _ := l.Load("ses_1")
	var t2 int
	for _, e := range evs {
		if e.TaskID == "tsk_2" {
			t2++
		}
	}
	if t2 != 3 {
		t.Fatalf("tsk_2 lost frames: %d", t2)
	}
}

// A fresh SessionLogs (a daemon restart) learns the retained window from the
// file.
func TestSessionLogsRestartKeepsWindow(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	l := NewSessionLogs(root, 256)
	for i := int64(1); i <= 100; i++ {
		if err := l.Append("ses_1", logEvent("tsk_1", i, "model.delta", 32)); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(filepath.Join(root, "ses_1", sessionEventsFile))
	t.Logf("file %d bytes", len(data))
	before := l.FirstSeq("ses_1", "tsk_1")
	if before <= 1 {
		t.Fatalf("nothing trimmed: first %d", before)
	}
	again := NewSessionLogs(root, 256)
	if got := again.FirstSeq("ses_1", "tsk_1"); got != before {
		t.Fatalf("first after restart %d, want %d", got, before)
	}
}

// A crash mid-append leaves a partial last line: it is dropped, the rest is
// readable.
func TestSessionLogsDamagedTail(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	l := NewSessionLogs(root, 0)
	if err := l.Append("ses_1", logEvent("tsk_1", 1, "user.message", 0)); err != nil {
		t.Fatal(err)
	}
	path, _ := l.Path("ses_1")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"event_id":"evt_broken","seq":`); err != nil {
		t.Fatal(err)
	}
	f.Close()
	evs, err := l.Load("ses_1")
	if err != nil || len(evs) != 1 || evs[0].Seq != 1 {
		t.Fatalf("damaged tail: %v %v", evs, err)
	}
}

func TestSessionLogsDelete(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	l := NewSessionLogs(root, 0)
	if err := l.Append("ses_1", logEvent("tsk_1", 1, "user.message", 0)); err != nil {
		t.Fatal(err)
	}
	if err := l.Delete("ses_1"); err != nil {
		t.Fatal(err)
	}
	if evs, _ := l.Load("ses_1"); len(evs) != 0 {
		t.Fatalf("events after delete: %v", evs)
	}
}

// Dropping a task's old frames leaves the rest of the log as it is, byte for
// byte, and allocates the same however long that rest is.
func TestSessionLogsTrimIgnoresTheRestOfTheLog(t *testing.T) {
	allocs := func(others int) float64 {
		root := t.TempDir()
		l := NewSessionLogs(root, 1024)
		var batch []*core.Event
		for i := 0; i < others; i++ {
			e := logEvent(fmt.Sprintf("tsk_old%d", i), 1, "tool.end", 64)
			if i < 10 {
				e.Data["task_id"] = "tsk_1" // names the task, but is not its event
			}
			batch = append(batch, e)
		}
		if err := l.AppendAll("ses_1", batch); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, "ses_1", sessionEventsFile)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		seq := int64(0)
		frames := func() {
			for i := 0; i < 40; i++ { // about four times the bound
				seq++
				if err := l.Append("ses_1", logEvent("tsk_1", seq, "model.delta", 1)); err != nil {
					t.Fatal(err)
				}
			}
		}
		frames()
		n := testing.AllocsPerRun(5, frames)
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(after, before) || len(after)-len(before) > 1024 {
			t.Fatalf("%d others: log %d bytes, was %d", others, len(after), len(before))
		}
		return n
	}
	if few, many := allocs(10), allocs(2_000); many > few*1.5 {
		t.Errorf("trimming allocates %.0f times in a short log and %.0f in a long one", few, many)
	}
}
