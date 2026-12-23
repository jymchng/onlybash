package runtime

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/steadytest"
)

// PRD-007: transcript benchmarks and budgets (1,000 entries, evidence/158).

func benchTranscript(tb testing.TB, n int) *Transcript {
	tb.Helper()
	t := NewTranscript(filepath.Join(tb.TempDir(), "transcript.json"))
	for i := 0; i < n; i++ {
		role := model.RoleUser
		if i%2 == 1 {
			role = model.RoleAssistant
		}
		t.Append(TranscriptEntry{Role: role, Content: fmt.Sprintf("entry %d: %s", i, strings.Repeat("some conversation text ", 10))})
	}
	return t
}

func BenchmarkTranscriptSize(b *testing.B) {
	t := benchTranscript(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = t.Size()
	}
}

func BenchmarkTranscriptSave(b *testing.B) {
	t := benchTranscript(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := t.Save(); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTranscriptSaveAsyncBurst measures a burst of 100 asynchronous
// saves over a 1,000-entry transcript, followed by the Save durability
// barrier. The burst must coalesce: the transcript is encoded for the writer's
// first write and at most once more, not once per SaveAsync call.
func BenchmarkTranscriptSaveAsyncBurst(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		tr := benchTranscript(b, 1000)
		b.StartTimer()
		for j := 0; j < 100; j++ {
			tr.SaveAsync()
		}
		if err := tr.Save(); err != nil {
			b.Fatal(err)
		}
	}
}

// TestPerformanceBudgetTranscriptSaveAsync guards PRD-031: a burst of 100
// SaveAsync calls over a 1,000-entry transcript, then one Save, must allocate
// like at most two payload builds (~707 KB) instead of one per call (~35 MB),
// and write the file at most twice. The byte bound is exact, not a timing
// bound, so -race does not loosen it.
func TestPerformanceBudgetTranscriptSaveAsync(t *testing.T) {
	if testing.Short() {
		t.Skip("performance budget")
	}
	const (
		burst = 100
		runs  = 5
	)
	trs := make([]*Transcript, runs)
	for i := range trs {
		trs[i] = benchTranscript(t, 1000)
	}
	writes := transcriptWrites.Load()
	var ms runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&ms)
	startAlloc := ms.TotalAlloc
	for _, tr := range trs {
		for j := 0; j < burst; j++ {
			tr.SaveAsync()
		}
		if err := tr.Save(); err != nil {
			t.Fatal(err)
		}
	}
	runtime.ReadMemStats(&ms)
	if perRun := (ms.TotalAlloc - startAlloc) / runs; perRun > 1<<20 {
		t.Errorf("SaveAsync burst at 1,000 entries: %d B/op allocated, budget %d", perRun, 1<<20)
	}
	if w := transcriptWrites.Load() - writes; w > 2*runs {
		t.Errorf("SaveAsync burst at 1,000 entries: %d file writes, budget %d", w, 2*runs)
	}
}

func BenchmarkTranscriptPrune(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		t := benchTranscript(b, 1000)
		limit := t.Size() / 2
		b.StartTimer()
		_ = t.Prune(limit)
	}
}

func BenchmarkTranscriptMessages(b *testing.B) {
	t := benchTranscript(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = t.ModelMessages()
	}
}

func BenchmarkContextBreakdown(b *testing.B) {
	t := benchTranscript(b, 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = contextBreakdown(20_000, t.MessageBytes(), 30_000, 5_000)
	}
}

// TestPerformanceBudgetTranscript guards PRD-004: Size is O(1) (was a full
// marshal, ~100 ms at 1,000 entries) and Prune is not quadratic.
func TestPerformanceBudgetTranscript(t *testing.T) {
	if testing.Short() {
		t.Skip("performance budget")
	}
	size := func(entries int) func() {
		tr := benchTranscript(t, entries)
		return func() { _ = tr.Size() }
	}
	// prune drops the older half, and then puts it back.
	prune := func(entries int) func() {
		tr := benchTranscript(t, entries)
		half := tr.Size() / 2
		all, encoded, total, entryBytes, messageBytes := tr.entries, tr.entryJSON, tr.size, tr.entryBytes, tr.messageBytes
		return func() {
			_ = tr.Prune(half)
			tr.entries, tr.entryJSON, tr.size, tr.entryBytes, tr.messageBytes = all, encoded, total, entryBytes, messageBytes
		}
	}
	for name, f := range map[string]func(){"Size": size(1000), "Prune": prune(1000)} {
		if allocs := testing.AllocsPerRun(20, f); allocs > 0 { // encodes nothing
			t.Errorf("Transcript.%s (1,000 entries): %.0f allocs/op, budget 0", name, allocs)
		}
	}
	steadytest.Ratio(t, "Transcript.Size, 1,000 entries against 10", 3, size(1000), size(10))
	// 4 when each entry costs the same, 16 when it is quadratic.
	steadytest.Ratio(t, "Transcript.Prune, 4,000 entries against 1,000", 8, prune(4000), prune(1000))
}
