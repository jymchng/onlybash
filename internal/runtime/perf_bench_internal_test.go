package runtime

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	tr := benchTranscript(t, 1000)
	start := time.Now()
	const runs = 1000
	for i := 0; i < runs; i++ {
		_ = tr.Size()
	}
	if per := time.Since(start) / runs; per > 50*time.Microsecond*raceSlowdown {
		t.Errorf("Transcript.Size (1,000 entries): %v/op, budget %v", per, 50*time.Microsecond*raceSlowdown)
	}
	start = time.Now()
	_ = tr.Prune(tr.Size() / 2)
	if d := time.Since(start); d > 100*time.Millisecond*raceSlowdown {
		t.Errorf("Transcript.Prune (1,000 entries to half): %v, budget %v", d, 100*time.Millisecond*raceSlowdown)
	}
}
