package tui

// What nobody typed a question for: the suggested next prompt, grey in the
// empty prompt line, and the recap for a person who was away. Both are asked
// in the background, and what comes too late is dropped.

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
)

const (
	// recapAfter is how long the last answer must be ago for a recap.
	recapAfter = 3 * time.Minute
	// asideWait is how long an answer is waited for.
	asideWait = time.Minute
)

// asides is the state of both, and of rate limits, shared by the model's copies.
type asides struct {
	goalLast   string    // what the last check of the turn that ends says (goal_kept.go)
	wait       *hostWait // a host that is silent; nil: it answers
	suggestion string
	cancel     context.CancelFunc // the suggestion's request, nil without one
	endedAt    time.Time          // when a turn last ended well, zero while one runs
	wentBack   bool               // the conversation went back elsewhere and is to be drawn anew (went_back.go)
	limits     limits             // the wait for a rate limit to end (limit_wait.go)
	recapped   int                // the turn after which the last recap came, -1 for none
	asked      []*sideExchange    // the questions of /btw (side_panel.go)
	at         int                // the one its sheet shows
	askedIn    int                // the conversation they belong to: model.conv
	tips       tipShow            // spinnerTipsOverride (tips.go)
	links      footerLinks        // footerLinksRegexes (footer_links.go)
	idle       idleCompact        // idleCompaction (idle_compact.go)
	keys       keysFile           // keybindings.json (keybindings_fresh.go)
	paid       paidSum            // what the server has counted (conversation_cost.go)
}

// asideMsg is an answer, for the conversation as it was after turn.
type asideMsg struct {
	kind    runtime.AsideKind
	session string
	turn    int
	res     *client.Aside
}

// recapDueMsg asks, after recapAfter, whether the person is still away.
type recapDueMsg struct{ turn int }

// suggests reports whether a suggestion can be shown at all: for a screen
// reader it would read like typed text.
func (o *Options) suggests() bool { return o.Suggestions && o.ScreenReader == "" }

// dropSuggestion forgets the suggestion and one that is still asked for.
func (m *model) dropSuggestion() {
	a := m.aside
	a.suggestion = ""
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
}

// asideDue compares the model before and after an update: a turn that ended
// well brings a suggestion, typing and the next turn remove it.
func (m *model) asideDue(was *model) tea.Cmd {
	a := m.aside
	if was.running || m.running || m.sessionID != was.sessionID || m.answered == nil {
		a.endedAt = time.Time{}
	}
	if (a.suggestion != "" || a.cancel != nil) && !m.takesSuggestion() {
		m.dropSuggestion()
	}
	if !was.running || m.running || m.notify.turnEnd != turnEndedWell || m.answered == nil || m.sessionID == "" || m.opts.Client == nil {
		return nil
	}
	a.endedAt = time.Now()
	recap := m.planRecap()
	if !m.opts.suggests() || !m.takesSuggestion() || m.opts.Permission == core.PermPlan || m.turn == 0 && len(m.opts.History) == 0 {
		return recap
	}
	ctx, cancel := context.WithTimeout(context.Background(), asideWait)
	a.cancel = cancel
	return tea.Batch(recap, m.askAside(ctx, cancel, runtime.AsideSuggestion))
}

// takesSuggestion reports an empty prompt that waits for the person.
func (m *model) takesSuggestion() bool {
	return !m.running && !m.hasDraft() && len(m.queued) == 0 && m.goal == nil && !m.aside.endedAt.IsZero()
}

func (m *model) askAside(ctx context.Context, cancel context.CancelFunc, kind runtime.AsideKind) tea.Cmd {
	c, msg := m.opts.Client, asideMsg{kind: kind, session: m.sessionID, turn: m.turn}
	return func() tea.Msg {
		defer cancel()
		msg.res, _ = c.Aside(ctx, msg.session, string(kind)) // nobody asked: a failure is not said
		return msg
	}
}

func (m *model) applyAside(msg asideMsg) {
	if msg.res == nil || msg.session != m.sessionID {
		return
	}
	m.addSessionCost(msg.res.CostUSD)
	if msg.res.Text == "" || msg.turn != m.turn || m.aside.endedAt.IsZero() {
		return
	}
	switch msg.kind {
	case runtime.AsideSuggestion:
		if m.opts.suggests() && m.takesSuggestion() && m.opts.Permission != core.PermPlan {
			m.aside.suggestion = msg.res.Text
		}
	case runtime.AsideRecap:
		if m.opts.Recap {
			m.history = append(m.history, m.styles.dim.Render("※ recap: "+msg.res.Text)+"\n\n")
		}
	}
}

// takeSuggestion puts the suggestion into the prompt.
func (m *model) takeSuggestion() bool {
	text := m.shownSuggestion()
	if text == "" {
		return false
	}
	m.input.SetValue(text)
	m.input.CursorEnd()
	m.aside.suggestion = ""
	return true
}

// shownSuggestion is what the empty prompt shows, "" for nothing.
func (m *model) shownSuggestion() string {
	if m.aside == nil || m.aside.suggestion == "" || m.viewKey != "" || !m.takesSuggestion() {
		return ""
	}
	return m.aside.suggestion
}

// planRecap comes back when the recap is due, if the terminal has said that
// the person left.
func (m *model) planRecap() tea.Cmd {
	a := m.aside
	if a == nil || !m.opts.Recap || a.endedAt.IsZero() || a.recapped == m.turn || m.notify.focus != focusAway {
		return nil
	}
	due := recapDueMsg{m.turn}
	return tea.Tick(max(0, recapAfter-time.Since(a.endedAt)), func(time.Time) tea.Msg { return due })
}

func (m *model) sendRecap(msg recapDueMsg) tea.Cmd {
	a := m.aside
	if !m.opts.Recap || msg.turn != m.turn || a.recapped == m.turn || a.endedAt.IsZero() || m.notify.focus != focusAway || m.atWork() {
		return nil
	}
	a.recapped = m.turn
	ctx, cancel := context.WithTimeout(context.Background(), asideWait)
	return m.askAside(ctx, cancel, runtime.AsideRecap)
}

// followFocus has the terminal say when the person leaves.
func (m *model) followFocus() tea.Cmd {
	if !m.opts.Recap && questionLimit(&m.opts) == 0 || m.opts.Plain {
		return nil
	}
	return tea.EnableReportFocus
}

// readAsides takes both switches over from the settings.
func (m *model) readAsides() tea.Cmd {
	s, err := config.LoadSettings()
	if err != nil {
		return nil
	}
	m.opts.Suggestions, m.opts.Recap = config.PromptSuggestions(s), config.SessionRecap(s)
	if !m.opts.Suggestions {
		m.dropSuggestion()
	}
	return m.followFocus()
}
