package store

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"testing"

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

// TestPerformanceBudgetStore guards PRD-003: a windowed ListEvents over
// 100k events uses the task index (was a ~25 ms scan) and an autosave after
// one event does not re-encode 10k events. It counts allocations and the
// events looked at: how fast the machine is does not matter.
func TestPerformanceBudgetStore(t *testing.T) {
	if testing.Short() {
		t.Skip("performance budget")
	}
	ctx := context.Background()
	m := NewMemory()
	seedEvents(t, m, 100_000)
	list := func() { _, _ = m.ListEvents(ctx, "tsk_bench", 100_000-10, 0) }
	window := m.eventsByTask["tsk_bench"][100_000-10:]
	copies := func() { // the least a caller can be given
		for _, e := range window {
			_ = cloneEvent(e)
		}
	}
	if got, least := testing.AllocsPerRun(200, list), testing.AllocsPerRun(200, copies); got > 3*least {
		t.Errorf("ListEvents(100k, window 10): %.0f allocs/op, budget 3 times the %.0f of copying the window", got, least)
	}
	// Looking at every event allocates nothing. So all are taken away but the
	// window and the few a binary search asks for: a scan meets a nil event.
	all := m.eventsByTask["tsk_bench"]
	kept := make([]*core.Event, len(all))
	copy(kept[len(all)-10:], window)
	sort.Search(len(all), func(i int) bool { kept[i] = all[i]; return all[i].Seq > 100_000-10 })
	m.eventsByTask["tsk_bench"] = kept
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("ListEvents(100k, window 10) looks at events outside the window: %v", r)
			}
		}()
		if got, err := m.ListEvents(ctx, "tsk_bench", 100_000-10, 0); err != nil || len(got) != 10 {
			t.Errorf("ListEvents(100k, window 10): %d events, %v", len(got), err)
		}
	}()

	f, err := OpenMemoryFile(filepath.Join(t.TempDir(), "store.json"))
	if err != nil {
		t.Fatal(err)
	}
	seedEvents(t, f, 10_000)
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	i := 0
	allocs := testing.AllocsPerRun(20, func() {
		i++
		_ = f.AppendEvent(ctx, &core.Event{ID: fmt.Sprintf("evt_t%d", i), TaskID: "tsk_bench", Type: "tool.start", At: core.Now()})
		_ = f.Save()
	})
	if allocs > 80 { // 34 to 40 measured; encoding every event takes 40,000
		t.Errorf("Memory.Save (10k events, one new): %.0f allocs/op, budget 80", allocs)
	}
}
