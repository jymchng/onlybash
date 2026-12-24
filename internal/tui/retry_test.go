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
	if next.retry != nil {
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

// Which model answers now is said live, in a view of the session's events,
// and when the conversation is opened again.
func TestFallbackIsSaid(t *testing.T) {
	var next *model
	for want, data := range map[string]map[string]any{
		"Switched to small because big is not available. Your next message tries big first.": {"from": "big", "to": "small", "error": "HTTP 503"},
		"Switched to small because big is rate limited. Your next message tries big first.":  {"from": "big", "to": "small", "error": "HTTP 429", "rate_limited": true},
	} {
		m := newModel(plainOpts())
		m.width, m.height = 100, 30
		m.retry = &retryWait{status: 503, attempt: 9, max: 10}
		next, _ = m.handleEvent(&core.Event{Type: "model.fallback", Data: data})
		if next.retry != nil {
			t.Error("the wait for the first model is still shown")
		}
		if got := strings.Join(strings.Fields(stripANSI(next.View())), " "); !strings.Contains(got, want) {
			t.Errorf("live, want %s:\n%s", want, got)
		}
		o := plainOpts()
		if got := RenderEvent(&o, &core.Event{Type: "model.fallback", Data: data}); !strings.Contains(stripANSI(got), want) { // -p
			t.Errorf("-p, want %s: %s", want, got)
		}
		p := transcriptPart{entries: []map[string]any{{"role": "assistant", "content": "hello", "notice": want}}}
		if got := strings.Join(strings.Fields(stripANSI(p.render(&o, nil, 60))), " "); !strings.HasPrefix(got, "⚠ "+want) {
			t.Errorf("reopened, want %s:\n%s", want, got)
		}
	}
	// A wait read again later does not begin anew.
	next, _ = next.handleEvent(&core.Event{Type: "model.retry", At: time.Now().Add(-6 * time.Second), Data: map[string]any{"delay_ms": 8000.0, "attempt": 1.0, "max_attempts": 10.0, "status": 429.0}})
	if left := time.Until(next.retry.until); left > 3*time.Second {
		t.Errorf("%s left of 8 s after 6", left)
	}
}
