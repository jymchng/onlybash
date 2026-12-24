package store

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #168: a write to the file store costs the same however much it holds.

// filledFileStore is a saved store as the per-user daemon keeps it: n tasks,
// five to a session, an agent for each session and a checkpoint for each
// second task, with events in the session logs.
func filledFileStore(tb testing.TB, n int) *Memory {
	tb.Helper()
	dir := tb.TempDir()
	m, err := OpenMemoryFileWithSessionLogs(filepath.Join(dir, "state.json"), filepath.Join(dir, "sessions"), DefaultDeltaBytes)
	if err != nil {
		tb.Fatal(err)
	}
	ctx, at := context.Background(), time.Unix(1, 0).UTC()
	check := func(err error) {
		if err != nil {
			tb.Fatal(err)
		}
	}
	for i := 0; i < n; i++ {
		s := i / 5
		sid, aid := fmt.Sprintf("ses_%d", s), fmt.Sprintf("agt_%d", s)
		if i%5 == 0 {
			check(m.CreateAgent(ctx, &core.Agent{ID: aid, SystemPrompt: strings.Repeat("You are helpful. ", 20), Labels: map[string]string{"auto": "true"}, CreatedAt: at}))
			check(m.CreateSession(ctx, &core.Session{ID: sid, AgentID: aid, Status: core.SessionIdle, CreatedAt: at}))
		}
		id := fmt.Sprintf("tsk_%d", i)
		check(m.CreateTask(ctx, &core.Task{ID: id, AgentID: aid, SessionID: sid, State: core.TaskRunning, CreatedAt: at,
			Input: strings.Repeat("fix the bug ", 20), Result: strings.Repeat("done, all green ", 40), Metadata: map[string]string{"project_dir": "/home/dev/p"}}))
		if i%2 == 0 {
			check(m.PutCheckpoint(ctx, &core.Checkpoint{ID: fmt.Sprintf("ckpt_%d", i), SessionID: sid, TaskID: id, CreatedAt: at}))
		}
	}
	check(m.Save())
	return m
}

type fileStoreWrite struct {
	name string
	run  func(m *Memory) error
	// encodes is how many records the save after it has to encode.
	encodes int
}

var fileStoreWrites = []fileStoreWrite{
	{"change_state", func(m *Memory) error {
		t, err := m.GetTask(context.Background(), "tsk_7")
		if err != nil {
			return err
		}
		return m.CompareAndSwapTask(context.Background(), t, t.State, t.Version)
	}, 1},
	{"renew_session", func(m *Memory) error {
		return m.HeartbeatSession(context.Background(), "ses_1", time.Unix(2, 0).UTC(), time.Minute)
	}, 1},
	{"event", func(m *Memory) error {
		return m.AppendEvent(context.Background(), &core.Event{TaskID: "tsk_7", SessionID: "ses_1", Type: "tool.start", Data: map[string]any{"text": "chunk"}})
	}, 0}, // events are in the session's log, not in the state file
}

// TestFileStoreWriteWorkDoesNotGrow counts work, not time. A write allocates
// the same in a store of 100 and of 5,000 tasks and leaves the cache of
// encoded records alone; the save after it encodes only what changed.
func TestFileStoreWriteWorkDoesNotGrow(t *testing.T) {
	small, large := filledFileStore(t, 100), filledFileStore(t, 5000)
	for _, w := range fileStoreWrites {
		allocs := func(m *Memory) float64 {
			if err := m.Save(); err != nil {
				t.Fatal(err)
			}
			before := maps.Clone(m.encodeCache)
			// Encoding takes its buffers from a sync.Pool, which with -race
			// loses one in four, by chance. The mean of 20 runs is off by three
			// now and then; that of 200 is not.
			n := testing.AllocsPerRun(200, func() {
				if err := w.run(m); err != nil {
					t.Fatal(err)
				}
			})
			for key := range before {
				if _, ok := m.encodeCache[key]; !ok {
					t.Errorf("%s: the write searched the encoded records and dropped %v", w.name, key)
				}
			}
			if err := m.Save(); err != nil {
				t.Fatal(err)
			}
			if w.encodes > 0 && m.encodes != w.encodes {
				t.Errorf("%s: the save encoded %d records, want %d", w.name, m.encodes, w.encodes)
			}
			return n
		}
		if s, l := allocs(small), allocs(large); l > s+2 {
			t.Errorf("%s allocates %.0f times with 100 tasks and %.0f with 5,000", w.name, s, l)
		}
	}
}

// TestFileStoreSavesTheNewestRecord: a record deleted and made again with the
// same id and version is saved as it is now, not as it was encoded before.
func TestFileStoreSavesTheNewestRecord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.json")
	m, err := OpenMemoryFile(path)
	must(t, err)
	must(t, m.CreateAgent(ctx, &core.Agent{ID: "agt_1", Name: "first"}))
	must(t, m.PutArtifact(ctx, &core.Artifact{ID: "art_1", URI: "file:///first"}))
	must(t, m.PutCheckpoint(ctx, &core.Checkpoint{ID: "ckpt_1", SessionID: "ses_1", Turn: 1}))
	must(t, m.Save())
	must(t, m.DeleteAgent(ctx, "agt_1"))
	must(t, m.CreateAgent(ctx, &core.Agent{ID: "agt_1", Name: "second"}))
	must(t, m.PutArtifact(ctx, &core.Artifact{ID: "art_1", URI: "file:///second"}))
	must(t, m.PutCheckpoint(ctx, &core.Checkpoint{ID: "ckpt_1", SessionID: "ses_1", Turn: 2}))
	must(t, m.Close())
	r, err := OpenMemoryFile(path)
	must(t, err)
	a, err := r.GetAgent(ctx, "agt_1")
	must(t, err)
	f, err := r.GetArtifact(ctx, "art_1")
	must(t, err)
	c, err := r.LatestCheckpoint(ctx, "ses_1")
	must(t, err)
	if a.Name != "second" || f.URI != "file:///second" || c.Turn != 2 {
		t.Fatalf("restored agent %q, artifact %q, checkpoint turn %d; want the second of each", a.Name, f.URI, c.Turn)
	}
}

// logSize is the size of the event logs of the session the writes are for.
func logSize(tb testing.TB, m *Memory) (n int64) {
	tb.Helper()
	files, err := filepath.Glob(filepath.Join(filepath.Dir(m.path), "sessions", "ses_1", "*"))
	if err != nil {
		tb.Fatal(err)
	}
	for _, f := range files {
		if st, err := os.Stat(f); err == nil {
			n += st.Size()
		}
	}
	return n
}

// BenchmarkFileStoreWrites measures one write in memory and the save after it
// with 1,000, 10,000 and 100,000 tasks: the records encoded and the bytes
// written, which do not depend on the clock, and the time.
//
//	go test ./internal/store -run '^$' -bench FileStoreWrites -benchtime 10x
func BenchmarkFileStoreWrites(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 100_000} {
		m := filledFileStore(b, n)
		runtime.GC()
		for _, w := range fileStoreWrites {
			b.Run(fmt.Sprintf("%s/tasks=%d", w.name, n), func(b *testing.B) {
				var write, save time.Duration
				var encodes, bytes int64
				log := logSize(b, m)
				for i := 0; i < b.N; i++ {
					start := time.Now()
					if err := w.run(m); err != nil {
						b.Fatal(err)
					}
					write += time.Since(start)
					_ = os.Remove(m.path)
					m.encodes = 0
					start = time.Now()
					if err := m.Save(); err != nil {
						b.Fatal(err)
					}
					save += time.Since(start)
					encodes += int64(m.encodes)
					if st, err := os.Stat(m.path); err == nil {
						bytes += st.Size()
					}
				}
				b.ReportMetric(float64(write.Microseconds())/float64(b.N), "write-us")
				b.ReportMetric(float64(save.Microseconds())/float64(b.N), "save-us")
				b.ReportMetric(float64(encodes)/float64(b.N), "encoded")
				b.ReportMetric(float64(bytes)/float64(b.N), "file-B")
				b.ReportMetric(float64(logSize(b, m)-log)/float64(b.N), "log-B")
			})
		}
	}
}
