package tui

// Model retries (PRD-045): while a refused model request waits to be sent
// again, the working line's tip is replaced by what is happening, counting
// down with the animation tick: "Rate limited · retrying in 8s · attempt 3/10".

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/termtext"
)

// retryWait is one announced wait.
type retryWait struct {
	until   time.Time
	attempt int
	max     int
	status  int
	reason  string
	host    string // the server that refused
}

// readRetry records a model.retry event.
func (m *model) readRetry(ev *core.Event, now time.Time) { m.retry = newRetryWait(ev, now) }

func newRetryWait(ev *core.Event, now time.Time) *retryWait {
	num := func(k string) int { v, _ := ev.Data[k].(float64); return int(v) }
	reason, _ := ev.Data["reason"].(string)
	host, _ := ev.Data["host"].(string)
	return &retryWait{
		until:   now.Add(time.Duration(num("delay_ms")) * time.Millisecond),
		attempt: num("attempt"),
		max:     num("max_attempts"),
		status:  num("status"),
		reason:  reason,
		host:    host,
	}
}

// retryLine is the working line's text during a retry wait, or "" when no
// wait is in progress. Once the wait has passed it reads "retrying now" until
// the next model event clears it.
func (m *model) retryLine(now time.Time) string {
	if m.retry == nil {
		return ""
	}
	return m.retry.line(now)
}

// limitHint is the line on how to end the wait for a rate limit, which no
// fallback model does, or on whom to ask about an overloaded server.
func (m *model) limitHint(dim style) string {
	if m.retry != nil && m.retry.host != "" && m.retry.overloaded() {
		ask := "ask whoever runs it"
		if m.retry.host == "api.anthropic.com" {
			ask = "see status.claude.com"
		}
		return "     " + dim.Render(fitWidth("Overloaded: "+plainLine(m.retry.host)+" · "+ask, max(10, m.width-6))) + "\n"
	}
	if m.retry == nil || m.retry.status != 429 {
		return ""
	}
	return "     " + dim.Render("Esc to stop, then /model for another model") + "\n"
}

// printLimit says on w, for -p, that the run waits for a rate limit.
func printLimit(w io.Writer, ev *core.Event) {
	now := time.Now()
	if r := newRetryWait(ev, now); r.status == 429 {
		fmt.Fprintln(termtext.Terminal(w), "⚠ "+r.line(now)+" · Ctrl+C to stop")
	}
}

func (r *retryWait) overloaded() bool {
	return r.status == 529 || r.status != 429 && strings.Contains(strings.ToLower(r.reason), "overloaded")
}

func (r *retryWait) line(now time.Time) string {
	what, why := "Model request failed", ""
	switch {
	case r.status == 429:
		what = "Rate limited"
	case r.overloaded():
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
	return fmt.Sprintf("%s · %s · attempt %d/%d%s", what, when, r.attempt+1, r.max, why)
}
