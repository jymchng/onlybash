package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// PRD-007: store benchmarks and budgets (workloads of evidence/158).

func seedEvents(tb testing.TB, m *Memory, n int) {
	tb.Helper()
	ctx := context.Background()
	if err := m.CreateTask(ctx, &core.Task{ID: "tsk_bench", SessionID: "ses_bench", State: core.TaskRunning, Input: "x", CreatedAt: core.Now(), Version: 1}); err != nil {
		tb.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if err := m.AppendEvent(ctx, &core.Event{ID: fmt.Sprintf("evt_%d", i), TaskID: "tsk_bench", Type: "model.delta", Data: map[string]any{"text": "chunk of streamed text"}, At: core.Now()}); err != nil {
			tb.Fatal(err)
		}
	}
}

func BenchmarkListEvents(b *testing.B) {
	m := NewMemory()
	seedEvents(b, m, 100_000)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := m.ListEvents(ctx, "tsk_bench", 100_000-10, 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkAppendEvent(b *testing.B) {
	m := NewMemory()
	seedEvents(b, m, 100_000)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.AppendEvent(ctx, &core.Event{ID: fmt.Sprintf("evt_b%d", i), TaskID: "tsk_bench", Type: "model.delta", At: core.Now()})
	}
}

// BenchmarkAppendEvents is the batched path: one store call for 64 events.
func BenchmarkAppendEvents(b *testing.B) {
	m := NewMemory()
	seedEvents(b, m, 100_000)
	ctx := context.Background()
	batch := make([]*core.Event, 64)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := range batch {
			batch[j] = &core.Event{ID: fmt.Sprintf("evt_b%d_%d", i, j), TaskID: "tsk_bench", Type: "model.delta", At: core.Now()}
		}
		if err := m.AppendEvents(ctx, batch); err != nil {
			b.Fatal(err)
		}
	}
}

func seedTasks(tb testing.TB, m *Memory, n int) {
	tb.Helper()
	ctx := context.Background()
	for i := 0; i < n; i++ {
		if err := m.CreateTask(ctx, &core.Task{ID: fmt.Sprintf("tsk_%d", i), SessionID: fmt.Sprintf("ses_%d", i%100), State: core.TaskCompleted, Input: "x", CreatedAt: core.Now(), Version: 1}); err != nil {
			tb.Fatal(err)
		}
	}
}

func BenchmarkListTasks(b *testing.B) {
	m := NewMemory()
	seedTasks(b, m, 10_000)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := m.ListTasks(ctx, TaskFilter{SessionID: "ses_7", Limit: 20}); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkMemorySave is an autosave after one new event in a store of
// 10,000 events (the steady state of a running daemon).
func BenchmarkMemorySave(b *testing.B) {
	m, err := OpenMemoryFile(filepath.Join(b.TempDir(), "store.json"))
	if err != nil {
		b.Fatal(err)
	}
	seedEvents(b, m, 10_000)
	if err := m.Save(); err != nil {
		b.Fatal(err)
	}
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = m.AppendEvent(ctx, &core.Event{ID: fmt.Sprintf("evt_s%d", i), TaskID: "tsk_bench", Type: "tool.start", At: core.Now()})
		if err := m.Save(); err != nil {
			b.Fatal(err)
		}
	}
}

func timePer(runs int, f func()) time.Duration {
	start := time.Now()
	for i := 0; i < runs; i++ {
		f()
	}
	return time.Since(start) / time.Duration(runs)
}

// TestPerformanceBudgetStore guards PRD-003: a windowed ListEvents over
// 100k events uses the task index (was a ~25 ms scan) and an autosave after
// one event does not re-encode 10k events.
func TestPerformanceBudgetStore(t *testing.T) {
	if testing.Short() {
		t.Skip("performance budget")
	}
	ctx := context.Background()
	m := NewMemory()
	seedEvents(t, m, 100_000)
	if per := timePer(200, func() { _, _ = m.ListEvents(ctx, "tsk_bench", 100_000-10, 0) }); per > 100*time.Microsecond*raceSlowdown {
		t.Errorf("ListEvents(100k, window 10): %v/op, budget %v", per, 100*time.Microsecond*raceSlowdown)
	}

	f, err := OpenMemoryFile(filepath.Join(t.TempDir(), "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	seedEvents(t, f, 10_000)
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	i := 0
	per := timePer(10, func() {
		i++
		_ = f.AppendEvent(ctx, &core.Event{ID: fmt.Sprintf("evt_t%d", i), TaskID: "tsk_bench", Type: "tool.start", At: core.Now()})
		_ = f.Save()
	})
	if per > 100*time.Millisecond*raceSlowdown {
		t.Errorf("Memory.Save (10k events, one new): %v/op, budget %v", per, 100*time.Millisecond*raceSlowdown)
	}
}
