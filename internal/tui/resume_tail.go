package tui

// Tail-first resume (PRD-049): a long conversation is drawn from its newest
// entries before the first frame, with a row standing for the earlier ones;
// the whole transcript is fetched after the first frame and replaces both.

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
)

// ResumeTail is how many of the newest entries a resume draws first.
const ResumeTail = 200

// ResumeEntries fetches what a resume draws first: the newest ResumeTail
// entries and how many came before them. An older server sends them all.
func ResumeEntries(ctx context.Context, c *client.Client, sessionID string) (entries []map[string]any, earlier int, err error) {
	page, err := c.TranscriptTail(ctx, sessionID, ResumeTail)
	if err != nil {
		return nil, 0, err
	}
	return page.Entries, page.Offset, nil
}

// earlierRow stands for the entries not drawn yet.
func earlierRow(st *styles, n int) string {
	return st.dim.Render(fmt.Sprintf("  … %s (loading)", plural(n, "earlier message", "earlier messages"))) + "\n\n"
}

// earlierLoadedMsg carries the whole transcript of a tail-first resume.
type earlierLoadedMsg struct {
	session string
	entries []map[string]any
	err     error
}

// loadEarlier fetches the whole transcript when the resume drew only its
// tail.
func (m model) loadEarlier() tea.Cmd {
	c, id := m.opts.Client, m.sessionID
	if m.earlierAt == 0 || c == nil || id == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		tr, err := c.Transcript(ctx, id)
		msg := earlierLoadedMsg{session: id, err: err}
		raw, _ := tr["entries"].([]any)
		for _, v := range raw {
			if e, ok := v.(map[string]any); ok {
				msg.entries = append(msg.entries, e)
			}
		}
		return msg
	}
}

// applyEarlier swaps the row and the tail for the whole conversation, in
// place, so what came after (new turns) stays where it is.
func (m *model) applyEarlier(msg earlierLoadedMsg) {
	at := m.earlierAt
	if at == 0 || msg.session != m.sessionID || at+1 >= len(m.history) {
		return
	}
	m.earlierAt = 0
	if msg.err != nil || len(msg.entries) == 0 {
		m.history[at] = m.styles.dim.Render("  … earlier messages could not be loaded") + "\n\n"
		return
	}
	m.history[at] = ""
	m.history[at+1] = renderTranscriptEntries(m.opts, m.styles, msg.entries, m.contentWidth())
}
