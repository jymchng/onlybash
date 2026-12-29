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
	if got := m.retryLine(now); got != "Rate limited · retrying in 8s · attempt 3/10" {
		t.Fatalf("line %q", got)
	}
	if got := m.retryLine(now.Add(9 * time.Second)); !strings.Contains(got, "waiting for its turn") {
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
	for _, width := range []int{100, 60} {
		m.width = width
		m.retry = &retryWait{status: 429, attempt: 1, max: 10}
		if got := stripANSI(m.liveView()); !strings.HasSuffix(got, "· attempt 2/10\n     esc to stop, then /model for another model\n") {
			t.Errorf("how to stop is not said at %d columns:\n%s", width, got)
		}
	}
	m.retry = &retryWait{status: 529, attempt: 1, max: 10}
	if got := m.retryLine(now); !strings.HasPrefix(got, "Provider overloaded") || strings.Contains(m.liveView(), "/model") {
		t.Fatalf("529 %q", got)
	}
	for host, want := range map[string]string{
		"gw.example:8443":   "     Overloaded: gw.example:8443 · ask whoever runs it\n",
		"api.anthropic.com": "     Overloaded: api.anthropic.com · see status.claude.com\n",
		"":                  "",
	} {
		for _, width := range []int{100, 60} {
			m.width = width
			m.readRetry(&core.Event{Type: "model.retry", Data: map[string]any{"delay_ms": 8000.0, "attempt": 1.0, "max_attempts": 10.0, "status": 529.0, "host": host}}, now)
			if got := stripANSI(m.liveView()); !strings.HasSuffix(got, "attempt 2/10\n"+want) {
				t.Errorf("host %q at %d columns:\n%s", host, width, got)
			}
		}
	}
	for _, reason := range []string{"The provider sent nothing for 5m", "response stream interrupted: the provider sent nothing for 5m"} {
		m.retry = &retryWait{attempt: 1, max: 2, reason: reason}
		if got := m.retryLine(now); got != "The provider sent nothing · retrying now · attempt 2/2" {
			t.Errorf("silent %q", got)
		}
	}
	m.retry = &retryWait{attempt: 1, max: 10, reason: "The address of x cannot be found (no such host)"}
	if got := m.retryLine(now); got != "Connection failed · retrying now · attempt 2/10 · The address of x cannot be found (no such host)" {
		t.Fatalf("no connection %q", got)
	}
}

// Which model answers now is said live, in a view of the session's events,
// and when the conversation is opened again.
func TestFallbackIsSaid(t *testing.T) {
	want := core.SwitchedModel("big", "small")
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	m.retry = &retryWait{status: 503, attempt: 9, max: 10}
	next, _ := m.handleEvent(&core.Event{Type: "model.fallback", Data: map[string]any{"from": "big", "to": "small", "error": "HTTP 503"}})
	if next.retry != nil {
		t.Error("the wait for the first model is still shown")
	}
	if got := strings.Join(strings.Fields(stripANSI(next.View())), " "); !strings.Contains(got, want) {
		t.Errorf("live:\n%s", got)
	}
	o := plainOpts()
	p := transcriptPart{entries: []map[string]any{{"role": "assistant", "content": "hello", "notice": want}}}
	if got := strings.Join(strings.Fields(stripANSI(p.render(&o, nil, 60))), " "); !strings.HasPrefix(got, "⚠ "+want) {
		t.Errorf("reopened:\n%s", got)
	}
	// A wait read again later does not begin anew.
	next, _ = next.handleEvent(&core.Event{Type: "model.retry", At: time.Now().Add(-6 * time.Second), Data: map[string]any{"delay_ms": 8000.0, "attempt": 1.0, "max_attempts": 10.0, "status": 429.0}})
	if left := time.Until(next.retry.until); left > 3*time.Second {
		t.Errorf("%s left of 8 s after 6", left)
	}
}
