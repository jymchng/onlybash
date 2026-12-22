package tui

// Tail-first resume (PRD-049): a long conversation is drawn from its newest
// entries before the first frame, with a row standing for the earlier ones;
// scrolling near the top loads them window by window, and ctrl+f loads the
// rest before it searches.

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
	return st.dim.Render(fmt.Sprintf("  … %s (scroll up to load)", plural(n, "earlier message", "earlier messages"))) + "\n\n"
}

// EarlierWindow is how many earlier entries one scroll near the top loads.
const EarlierWindow = 200

// earlierState is a tail-first resume's entries: those drawn (oldest
// first) and how many come before them, still on the server.
type earlierState struct {
	left    int
	entries []map[string]any
	busy    bool
	// search is set while a ctrl+f search waits for the rest to load.
	search bool
}

// earlierLoadedMsg carries one window of earlier entries (or, from an
// older server, the whole transcript: full).
type earlierLoadedMsg struct {
	session string
	offset  int
	entries []map[string]any
	full    bool
	err     error
}

// startEarlier records the drawn tail of a resume with earlier entries.
func (m *model) startEarlier(entries []map[string]any, earlier int) {
	m.earlier = nil
	if earlier > 0 && m.earlierAt > 0 {
		m.earlier = &earlierState{left: earlier, entries: entries}
	}
}

// loadEarlier fetches the window before the drawn entries; all of them
// when all is set (ctrl+f searches the whole conversation).
func (m model) loadEarlier(all bool) tea.Cmd {
	c, id, e := m.opts.Client, m.sessionID, m.earlier
	if m.earlierAt == 0 || e == nil || e.busy || e.left == 0 || c == nil || id == "" {
		return nil
	}
	e.busy = true
	offset, limit := max(0, e.left-EarlierWindow), min(e.left, EarlierWindow)
	if all {
		offset, limit = 0, e.left
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		page, err := c.TranscriptWindow(ctx, id, offset, limit)
		msg := earlierLoadedMsg{session: id, offset: offset, err: err}
		if err == nil {
			msg.entries, msg.full = page.Entries, page.Offset != offset || len(page.Entries) > limit
		}
		return msg
	}
}

// nearTop reports a view within a page of the conversation's top.
func (m model) nearTop() bool {
	return m.height > 0 && m.scroll >= m.maxScroll()-m.page()
}

// maybeLoadEarlier loads the next window when the view nears the top.
func (m model) maybeLoadEarlier() tea.Cmd {
	if m.earlier == nil || !m.nearTop() {
		return nil
	}
	return m.loadEarlier(false)
}

// applyEarlier puts a window before the drawn entries, in place, so what
// came after (new turns) stays where it is; the scroll counts from the
// bottom, so the lines in view stay in view.
func (m *model) applyEarlier(msg earlierLoadedMsg) tea.Cmd {
	at, e := m.earlierAt, m.earlier
	if at == 0 || e == nil || msg.session != m.sessionID || at+1 >= len(m.history) {
		return nil
	}
	e.busy = false
	if msg.err != nil {
		m.earlierAt, m.earlier = 0, nil
		m.history[at] = m.styles.dim.Render("  … earlier messages could not be loaded") + "\n\n"
		return m.resumeSearch(e)
	}
	if msg.full {
		e.entries, e.left = msg.entries, 0
	} else {
		e.entries = append(append(make([]map[string]any, 0, len(msg.entries)+len(e.entries)), msg.entries...), e.entries...)
		e.left = msg.offset
	}
	if e.left == 0 {
		m.history[at] = ""
		m.earlierAt, m.earlier = 0, nil
	} else {
		m.history[at] = earlierRow(m.styles, e.left)
	}
	m.history[at+1] = renderTranscriptEntries(m.opts, m.styles, e.entries, m.contentWidth())
	if m.earlier == nil {
		return m.resumeSearch(e)
	}
	if e.search {
		return m.loadEarlier(true)
	}
	return m.maybeLoadEarlier()
}

// resumeSearch reruns the ctrl+f search that waited for the rest, if it
// is still open.
func (m *model) resumeSearch(e *earlierState) tea.Cmd {
	if !e.search || m.find == nil || !m.find.active {
		return nil
	}
	e.search = false
	return m.searchChanged()
}
