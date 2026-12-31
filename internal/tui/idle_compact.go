package tui

// A long conversation that the person has left alone is compacted before the
// provider's one-hour cache of it expires (idleCompaction), as in Claude Code:
// the summary is made while reading the conversation is still cheap, and the
// next message sends the summary instead of all of it.

import (
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
)

const (
	idleBefore    = 6 * time.Minute // the end of the cache
	idleMinTokens = 200_000
	idleLeast     = 100_000
)

type idleCompact struct {
	left int // the tokens that the last one left
}

// idleDueMsg asks whether nothing was sent since the answer of at.
type idleDueMsg struct {
	conv int
	at   time.Time
}

// idleFailedMsg ends one that did not work: nobody asked for it.
type idleFailedMsg struct{ err error }

func idleThreshold() int {
	if n, ok := envvar.Int("ONLYBASH_IDLE_COMPACT_MIN_TOKENS"); ok && n > 0 {
		return max(n, idleLeast)
	}
	return idleMinTokens
}

// mayCompactIdle reports whether the conversation is one for it.
func (m *model) mayCompactIdle() bool {
	if m.answered == nil || m.opts.Client == nil || m.sessionID == "" || m.opts.Attached || turnedOff(m.opts.screen().IdleCompaction) {
		return false
	}
	least := idleThreshold()
	if left := m.aside.idle.left; left > 0 {
		least = max(least, left+idleLeast) // not again for what cannot get smaller
	}
	return m.ctxUsed >= least && config.AutoCompactThreshold() > 0 && !config.CompactDisabled() &&
		cacheLife(switchSettings(), m.answered.provider) >= time.Hour
}

// idleDue sets the clock when a turn has ended.
func (m *model) idleDue(was *model, now time.Time) tea.Cmd {
	if !was.running || m.running || !m.mayCompactIdle() {
		return nil
	}
	due := idleDueMsg{m.conv, m.answered.at}
	return tea.Tick(due.at.Add(time.Hour-idleBefore).Sub(now), func(time.Time) tea.Msg { return due })
}

func (m *model) compactIdle(msg idleDueMsg, now time.Time) tea.Cmd {
	if msg.conv != m.conv || m.answered == nil || !m.answered.at.Equal(msg.at) || !m.mayCompactIdle() ||
		now.Sub(msg.at) >= time.Hour { // the computer slept: the cache is gone
		return nil
	}
	if !m.mayStartTurn() || len(m.queued) > 0 {
		return tea.Tick(time.Minute, func(time.Time) tea.Msg { return msg })
	}
	ask := m.compactCommand("")
	return func() tea.Msg {
		switch done := ask().(type) {
		case compactDoneMsg:
			done.idle = true
			return done
		case commandResultMsg:
			return idleFailedMsg{done.err}
		}
		return idleFailedMsg{}
	}
}

// compactedIdle says so, and what to do about it.
func (m *model) compactedIdle(msg *compactDoneMsg) bool {
	switch {
	case msg.resumed:
		m.answered = nil
		m.history = append(m.history, m.styles.dim.Render(i18n.F("✻ Resumed from a summary to save usage · %s → %s tokens of messages",
			humanTokens(int64(msg.res.TokensBefore)), humanTokens(int64(msg.res.TokensAfter))))+"\n\n")
		for _, s := range msg.res.HookMessages {
			m.hookNote(s)
		}
		return true
	case !msg.idle:
		return false
	}
	m.answered, m.aside.idle.left = nil, msg.res.TokensAfter
	m.notify.turnEnd = turnStopped // no notice that something is done
	m.history = append(m.history, m.styles.dim.Render(i18n.F(
		"✻ Compacted while idle, before the prompt cache expired · %s → %s tokens of messages · /config idleCompaction=false turns this off",
		humanTokens(int64(msg.res.TokensBefore)), humanTokens(int64(msg.res.TokensAfter))))+"\n\n")
	for _, s := range msg.res.HookMessages {
		m.hookNote(s)
	}
	return true
}

// addFailedCompact counts what a compaction without a result has spent.
func (m *model) addFailedCompact(err error) {
	var failed *client.APIError
	if errors.As(err, &failed) && failed.Usage != nil {
		m.addSessionCost(failed.Usage.CostUSD)
		m.sessTokens += failed.Usage.Tokens
	}
}
