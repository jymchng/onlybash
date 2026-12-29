package tui

// The wait for a rate limit to end (Claude Code's "Wait for a usage limit to
// reset"): when a turn stops at a limit whose end the provider names, the
// lines above the prompt say when it goes on, and then it does.

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/i18n"
)

const (
	limitContinue = "The rate limit has ended. Go on with the task where it stopped."
	// limitFarthest is the farthest end of a limit that is waited for.
	limitFarthest = 24 * time.Hour
	// limitRepeats is how often it goes on without a word from the person.
	limitRepeats = 3
	// limitSpare lets the provider's clock be a little behind.
	limitSpare = 2 * time.Second
	limitLook  = 10 * time.Second
	// limitSlept is the sleep of the computer after which nobody expects it
	// to go on by itself.
	limitSlept = 30 * time.Minute
)

// limits is what a window knows of rate limits; it is in the model's asides.
type limits struct {
	wait *limitWait
	last *limitWait // the limit that stopped the last turn, waited for or not
	left time.Time  // the end of the one that the person cancelled
	runs int        // turns started since the person last wrote
	task string     // the last turn that this window sent
}

// limitWait is one wait.
type limitWait struct {
	ends    time.Time
	seen    time.Time // when the clock was last looked at
	turn    int
	session string
	goal    bool // the turn worked on a goal
	asks    bool // the computer slept: Enter goes on
	picked  bool // in /rate-limit-options, whatever the setting says
}

type limitTickMsg struct{ w *limitWait }

// waitForLimit starts the wait after a task.failed that names the limit's end.
// Only the window that sent the turn waits, so that two do not both go on.
func (m *model) waitForLimit(ev *core.Event, now time.Time) tea.Cmd {
	text, _ := ev.Data["retry_at"].(string)
	ends, err := time.Parse(time.RFC3339, text)
	if err != nil || m.taskID == "" || m.taskID != m.aside.limits.task || m.flow.active() ||
		!ends.After(now) || ends.Sub(now) > limitFarthest {
		return nil
	}
	w := &limitWait{ends: ends, seen: now.Round(0), turn: m.turn, session: m.sessionID, goal: m.goal != nil && !m.goal.paused}
	m.aside.limits.last = w
	if turnedOff(m.opts.screen().AutoContinueAtUsageLimit) {
		return nil
	}
	if d := ends.Sub(m.aside.limits.left); d.Abs() < time.Minute {
		return nil // the person cancelled the wait for this one
	}
	if m.aside.limits.runs >= limitRepeats {
		m.history = append(m.history, m.noticeLine(i18n.T("Automatic continue stopped after repeated rate limits. Send a message to go on, or wait again with /rate-limit-options.")))
		return m.limitHook("disabled", "OnlyBash does not continue after repeated rate limits")
	}
	m.aside.limits.wait = w
	return w.tick(now)
}

func (w *limitWait) tick(now time.Time) tea.Cmd {
	return tea.Tick(max(time.Second, min(limitLook, w.ends.Add(limitSpare).Sub(now))), func(time.Time) tea.Msg { return limitTickMsg{w} })
}

// limitWaiting is the wait that still holds: a new turn, another conversation
// or the setting ends it.
func (m *model) limitWaiting() *limitWait {
	w := m.aside.limits.wait
	if w == nil || w.turn != m.turn || w.session != "" && w.session != m.sessionID || !w.picked && turnedOff(m.opts.screen().AutoContinueAtUsageLimit) {
		return nil
	}
	return w
}

// lookAtLimit goes on when the time has come. now is compared by the clock on
// the wall: the other one stands still while the computer sleeps.
func (m *model) lookAtLimit(w *limitWait, now time.Time) tea.Cmd {
	if w != m.limitWaiting() || w == nil || w.asks {
		return nil
	}
	now = now.Round(0)
	slept := now.Sub(w.seen) > limitSlept
	w.seen = now
	if now.Before(w.ends.Add(limitSpare)) {
		return w.tick(now)
	}
	if slept {
		w.asks = true
		return m.limitHook("stale", "The rate limit has ended. Press Enter to continue")
	}
	if m.running || m.moving || m.compacting || m.shellRunning || m.question != nil {
		return w.tick(now)
	}
	return m.goOnAfterLimit(w)
}

func (m *model) goOnAfterLimit(w *limitWait) tea.Cmd {
	m.history = append(m.history, m.noticeLine(i18n.T("Rate limit ended · Continuing automatically")))
	if w.goal && m.goal != nil {
		m.goal.paused = false
	}
	m.aside.limits.wait = nil
	m.aside.limits.runs++
	m.startTurn()
	return tea.Batch(m.limitHook("fired", "The rate limit has ended. OnlyBash continues"), m.submit(limitContinue))
}

// limitHook runs the Notification hooks for the end of a wait.
//
//go:noinline
func (m *model) limitHook(kind, text string) tea.Cmd {
	if m.opts.Client == nil || m.sessionID == "" {
		return nil
	}
	return m.runSessionHook(m.sessionID, hooks.Notification, "quota_auto_resume_"+kind, text)
}

// leaveLimit is Esc or Ctrl+C during the wait.
func (m *model) leaveLimit() bool {
	w := m.limitWaiting()
	if w == nil || m.hasDraft() || m.viewKey != "" {
		return false
	}
	m.endLimitWait()
	return true
}

func (m *model) endLimitWait() {
	if w := m.aside.limits.wait; w != nil {
		m.aside.limits.wait, m.aside.limits.left = nil, w.ends
		m.history = append(m.history, m.styles.dim.Render("  "+i18n.T("Automatic continue cancelled. Send a message to go on, or wait again with /rate-limit-options."))+"\n\n")
	}
}

// limitLines stand above the prompt during the wait.
func (m *model) limitLines(width int) string {
	w := m.limitWaiting()
	if w == nil || m.viewKey != "" {
		return ""
	}
	at := m.opts.clock(w.ends)
	first, then := i18n.F("Rate limit reached · it ends %s", at), i18n.F("Continuing automatically at %s · esc to cancel", at)
	switch {
	case w.asks:
		first, then = i18n.T("The rate limit has ended"), i18n.T("Enter to continue · esc to cancel")
	case !time.Now().Before(w.ends):
		then = i18n.T("Continuing shortly · esc to cancel")
	}
	room := max(10, width-2)
	return "  " + m.styles.yellow.Render(fitWidth(first, room)) + "\n  " + m.styles.dim.Render(fitWidth(then, room)) + "\n"
}
