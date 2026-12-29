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
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// retryWait is one announced wait.
type retryWait struct {
	until   time.Time
	attempt int
	max     int
	status  int
	reason  string
	silent  *silentWait // the provider sends nothing; nil: it refused or broke off
	host    string      // the server that refused
	signIn  []string    // what a command that signs in again prints
}

// readRetry records a model.retry or a model.waiting event.
func (m *model) readRetry(ev *core.Event, now time.Time) {
	switch {
	case ev.Type != "model.waiting":
		before := m.retry
		if m.retry = newRetryWait(ev, now); m.retry.signIn != nil && before != nil {
			m.retry.signIn = lastLines(append(before.signIn, m.retry.signIn...))
		}
	case ev.Data["over"] != true:
		m.retry = newSilentWait(ev, now)
	case m.retry != nil && m.retry.silent != nil:
		m.retry = nil
	}
}

func newRetryWait(ev *core.Event, now time.Time) *retryWait {
	num := func(k string) int { v, _ := ev.Data[k].(float64); return int(v) }
	reason, _ := ev.Data["reason"].(string)
	host, _ := ev.Data["host"].(string)
	return &retryWait{
		signIn:  signInLines(ev),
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
	line := m.retry.line(now)
	if m.retry.silent != nil && m.silentFits(m.retry) {
		line += " · " + m.retry.silent.hint()
	}
	return line
}

// waitHint is the line below a wait that says what a person can do: end the
// wait for a rate limit, which no fallback model does, whom to ask about an
// overloaded server, or look why a provider is silent.
func (m *model) waitHint(dim style) string {
	hint := ""
	switch {
	case m.retry == nil:
	case m.retry.signIn != nil:
		return m.signInText(dim)
	case m.retry.silent != nil && !m.silentFits(m.retry):
		hint = m.retry.silent.hint()
	case m.retry.host != "" && m.retry.overloaded():
		ask := i18n.T("ask whoever runs it")
		if m.retry.host == "api.anthropic.com" {
			ask = i18n.T("see status.claude.com")
		}
		hint = fitWidth(i18n.T("Overloaded: ")+plainLine(m.retry.host)+" · "+ask, max(10, m.width-6))
	case m.retry.status == 429:
		hint = i18n.T("esc to stop, then /model for another model")
	}
	if hint == "" {
		return ""
	}
	return "     " + dim.Render(hint) + "\n"
}

// printLimit says on w, for -p, that the run waits for a rate limit.
func printLimit(w io.Writer, ev *core.Event) {
	now := time.Now()
	if r := newRetryWait(ev, now); r.signIn != nil {
		fmt.Fprintln(termtext.Terminal(w), "↻ signing in again: "+plainLine(r.signIn[0]))
	} else if r.status == 429 {
		fmt.Fprintln(termtext.Terminal(w), "⚠ "+r.line(now)+" · Ctrl+C to stop")
	}
}

func (r *retryWait) overloaded() bool {
	return r.status == 529 || r.status != 429 && strings.Contains(strings.ToLower(r.reason), "overloaded")
}

func (r *retryWait) line(now time.Time) string {
	if r.silent != nil {
		return r.silentLine(now)
	}
	if r.signIn != nil {
		return i18n.T("The sign-in at the model's cloud is over · signing in again")
	}
	what, why := i18n.T("Model request failed"), ""
	switch {
	case r.status == 429:
		what = i18n.T("Rate limited")
	case r.overloaded():
		what = i18n.T("Provider overloaded")
	case r.status >= 500:
		what = i18n.F("Provider error %d", r.status)
	case r.status == 0 && strings.Contains(r.reason, "sent nothing for "):
		what = i18n.T("The provider sent nothing")
	case r.status == 0 && strings.HasPrefix(r.reason, "response stream interrupted"):
		what = i18n.T("Response interrupted")
	case r.status == 0:
		what = i18n.T("Connection failed")
		if r.reason != "" && !strings.Contains(r.reason, "\"http") { // an older daemon sends the request line
			why = " · " + r.reason // last: a narrow terminal cuts it off, not the wait
		}
	}
	when := i18n.T("retrying now")
	if r.status == 429 { // the agents of the daemon ask one after another
		when = i18n.T("waiting for its turn")
	}
	if left := r.until.Sub(now); left > 0 {
		when = i18n.F("retrying in %s", max(left.Round(time.Second), time.Second))
	}
	return i18n.F("%s · %s · attempt %d/%d%s", what, when, r.attempt+1, r.max, why)
}
