package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// PRD-045 S45-7: the working line counts down a retry and clears when the
// model answers.
func TestRetryCountdownLine(t *testing.T) {
	m := newModel(plainOpts())
	now := time.Now()
	m.readRetry(&core.Event{Type: "model.retry", Data: map[string]any{
		"delay_ms": float64(8000), "attempt": float64(2), "max_attempts": float64(10), "status": float64(429), "reason": "rate_limit_error: slow down",
	}}, now)
	if got := m.retryLine(now); got != "Rate limited · retrying in 8s (3/10)" {
		t.Fatalf("line %q", got)
	}
	if got := m.retryLine(now.Add(9 * time.Second)); !strings.Contains(got, "retrying now") {
		t.Fatalf("after the wait %q", got)
	}
	m.running = true
	if !strings.Contains(stripANSI(m.liveView()), "Rate limited") {
		t.Fatalf("live view lacks the retry line:\n%s", m.liveView())
	}
	next, _ := m.handleEvent(&core.Event{Type: "model.delta", Data: map[string]any{"text": "hi"}})
	if next.(model).retry != nil {
		t.Fatal("retry not cleared by the answer")
	}
	m.retry = &retryWait{status: 529, attempt: 1, max: 10}
	if got := m.retryLine(now); !strings.HasPrefix(got, "Provider overloaded") {
		t.Fatalf("529 %q", got)
	}
	m.retry = &retryWait{attempt: 1, max: 10, reason: "The address of x cannot be found (no such host)"}
	if got := m.retryLine(now); got != "Connection failed · retrying now (2/10) · The address of x cannot be found (no such host)" {
		t.Fatalf("no connection %q", got)
	}
}
