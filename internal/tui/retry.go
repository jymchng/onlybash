package tui

// Model retries (PRD-045): while a refused model request waits to be sent
// again, the working line's tip is replaced by what is happening, counting
// down with the animation tick: "Rate limited · retrying in 8s (3/10)".

import (
	"fmt"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// retryWait is one announced wait.
type retryWait struct {
	until   time.Time
	attempt int
	max     int
	status  int
	reason  string
}

// readRetry records a model.retry event.
func (m *model) readRetry(ev *core.Event, now time.Time) {
	num := func(k string) int { v, _ := ev.Data[k].(float64); return int(v) }
	reason, _ := ev.Data["reason"].(string)
	m.retry = &retryWait{
		until:   now.Add(time.Duration(num("delay_ms")) * time.Millisecond),
		attempt: num("attempt"),
		max:     num("max_attempts"),
		status:  num("status"),
		reason:  reason,
	}
}

// retryLine is the working line's text during a retry wait, or "" when no
// wait is in progress. Once the wait has passed it reads "retrying now" until
// the next model event clears it.
func (m *model) retryLine(now time.Time) string {
	r := m.retry
	if r == nil {
		return ""
	}
	what, why := "Model request failed", ""
	switch {
	case r.status == 429:
		what = "Rate limited"
	case r.status == 529 || strings.Contains(strings.ToLower(r.reason), "overloaded"):
		what = "Provider overloaded"
	case r.status >= 500:
		what = fmt.Sprintf("Provider error %d", r.status)
	case r.status == 0 && strings.HasPrefix(r.reason, "response stream interrupted"):
		what = "Response interrupted"
	case r.status == 0:
		what = "Connection failed"
		if r.reason != "" && !strings.Contains(r.reason, "\"http") { // an older daemon sends the request line
			why = " · " + r.reason // last: a narrow terminal cuts it off, not the wait
		}
	}
	when := "retrying now"
	if left := r.until.Sub(now); left > 0 {
		when = "retrying in " + left.Round(time.Second).String()
		if left < time.Second {
			when = "retrying in 1s"
		}
	}
	return fmt.Sprintf("%s · %s (%d/%d)%s", what, when, r.attempt+1, r.max, why)
}
