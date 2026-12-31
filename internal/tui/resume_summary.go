package tui

// A long conversation that is opened again after a long time: the provider has
// none of it in its cache any more, so the first message reads all of it at the
// full price. A summary first costs that once, and no message after it does.

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
)

// resumeOldMsg is the size of the conversation conv, which is long and old.
type resumeOldMsg struct {
	conv   int
	tokens int
	at     time.Time // of its last answer
}

// lookAtResumed finds out whether the conversation that was just opened is one
// to offer a summary for.
func (m *model) lookAtResumed() tea.Cmd {
	c, id, conv := m.opts.Client, m.sessionID, m.conv
	if c == nil || id == "" || m.opts.Attached || turnedOff(m.opts.screen().IdleCompaction) ||
		config.AutoCompactThreshold() <= 0 || config.CompactDisabled() {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		used, at := contextOf(ctx, c, id)
		if used.tokens < idleThreshold() || time.Since(at) < max(time.Hour, cacheLife(switchSettings(), used.provider)) {
			return nil
		}
		return resumeOldMsg{conv, used.tokens, at}
	}
}

type contextUsed struct {
	tokens   int
	provider string
}

// contextOf is what the last answer of a conversation read, and when; nothing
// when a turn runs or the conversation was summarised since.
func contextOf(ctx context.Context, c *client.Client, session string) (used contextUsed, at time.Time) {
	tasks, err := c.ListTasks(ctx, map[string]string{"session_id": session, "roots": "true"})
	if err != nil {
		return used, at
	}
	var last *core.Task
	for _, t := range tasks {
		if last == nil || t.CreatedAt.After(last.CreatedAt) {
			last = t
		}
	}
	if last == nil || !last.State.Terminal() || time.Since(last.CreatedAt) < time.Hour {
		return used, at
	}
	events, err := c.Events(ctx, last.ID, 0)
	if err != nil {
		return used, at
	}
	for _, ev := range events {
		switch ev.Type {
		case "context.usage":
			n, _ := ev.Data["context_tokens"].(float64)
			used.tokens, at = int(n), ev.At
			used.provider, _ = ev.Data["provider"].(string)
		case "context.compacted":
			n, _ := ev.Data["tokens_after"].(float64)
			used.tokens, at = int(n), ev.At
		}
	}
	// /compact is no turn: only the conversation itself says that it ran.
	page, err := c.TranscriptTail(ctx, session, ResumeTail)
	if err != nil {
		return contextUsed{}, at
	}
	for _, e := range page.Entries {
		text, _ := e["content"].(string)
		when, _ := e["timestamp"].(string)
		if made, err := time.Parse(time.RFC3339Nano, when); err == nil && made.After(at) && runtime.IsSummary(text) {
			return contextUsed{}, made
		}
	}
	return used, at
}

// offerSummary asks, unless the person has already gone on.
func (m *model) offerSummary(msg resumeOldMsg) {
	if msg.conv != m.conv || m.running || m.compacting || m.startSource != "resume" || m.hasDraft() || m.question != nil || m.viewKey != "" || len(m.queued) > 0 {
		return
	}
	summary, all := i18n.T("Resume from a summary"), i18n.T("Resume all of it")
	m.openMenu("Resume", i18n.F("This conversation has %s tokens, and its last answer is from %s. The provider no longer has it in its cache, so your next message reads all of it at the full price. Go on from a summary?",
		humanTokens(int64(msg.tokens)), agoLabel(msg.at)), []core.QuestionOption{
		{Label: summary, Description: i18n.T("Reads it once more, then each message costs less")},
		{Label: all, Description: i18n.T("Keeps every word. Off: /config idleCompaction=false")},
	}, func(m *model, answer string) tea.Cmd {
		if answer != summary {
			return nil
		}
		ask := m.compactCommand("")
		return func() tea.Msg {
			done := ask()
			if d, ok := done.(compactDoneMsg); ok {
				d.resumed = true
				return d
			}
			return done
		}
	})
}
