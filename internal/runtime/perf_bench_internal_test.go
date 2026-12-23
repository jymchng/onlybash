package runtime

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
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
// marshal, ~100 ms at 1,000 entries) and Prune is not quadratic. Adding up the
// entries allocates nothing, so entries are emptied behind the transcript's
// back: whoever looks at them again gets another sum.
func TestPerformanceBudgetTranscript(t *testing.T) {
	if testing.Short() {
		t.Skip("performance budget")
	}
	const entries = 1000
	tr := benchTranscript(t, entries)
	size := tr.Size()
	if allocs := testing.AllocsPerRun(20, func() { _ = tr.Size() }); allocs > 0 { // encodes nothing
		t.Errorf("Transcript.Size (1,000 entries): %.0f allocs/op, budget 0", allocs)
	}
	all, encoded, total, entryBytes, messageBytes := tr.entries, tr.entryJSON, tr.size, tr.entryBytes, tr.messageBytes
	restore := func() {
		tr.entries, tr.entryJSON, tr.size, tr.entryBytes, tr.messageBytes = all, encoded, total, entryBytes, messageBytes
	}
	if allocs := testing.AllocsPerRun(20, func() { _ = tr.Prune(size / 2); restore() }); allocs > 0 {
		t.Errorf("Transcript.Prune (1,000 entries): %.0f allocs/op, budget 0", allocs)
	}

	// Prune drops the older half. Without the newer half it still does: it
	// looks only at what it drops.
	_ = tr.Prune(size / 2)
	left := len(tr.entries)
	restore()
	tr.entries, tr.entryJSON = slices.Clone(all), slices.Clone(encoded)
	for i := entries - left; i < entries; i++ {
		tr.entries[i], tr.entryJSON[i] = TranscriptEntry{}, nil
	}
	if got := tr.Size(); got != size {
		t.Errorf("Transcript.Size adds up the entries again: %d, want %d", got, size)
	}
	was := tr.entries
	if _ = tr.Prune(size / 2); len(tr.entries) != left {
		t.Errorf("Transcript.Prune looks at entries it keeps: %d left, want %d", len(tr.entries), left)
	} else if &tr.entries[0] != &was[entries-left] {
		t.Error("Transcript.Prune moves the entries it keeps")
	}
}
