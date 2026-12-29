package tui

// Tail-first resume (PRD-049): a long conversation is drawn from its newest
// entries before the first frame, with a row standing for the earlier ones;
// scrolling near the top loads them window by window, and ctrl+f loads the
// rest before it searches.

import (
	"context"
	"slices"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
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
	return st.dim.Render(i18n.N(n, "  … %d earlier message (scroll up to load)", "  … %d earlier messages (scroll up to load)")) + "\n\n"
}

// EarlierWindow is how many earlier entries one scroll near the top loads.
const EarlierWindow = 200

// earlierState is a tail-first resume's entries: those drawn and how many
// come before them, still on the server. Each load is a history entry of its
// own, in a place kept empty for it, so a load draws only what it brought
// and the history after it does not move (card #215).
type earlierState struct {
	left  int
	row   string         // the history's "earlier messages" row
	parts []*earlierPart // from the newest to the oldest
	// results are the drawn tool results by call id.
	results map[string]map[string]any
	// styles are what the parts were drawn with.
	styles *styles
	busy   bool
	// search is set while a ctrl+f search waits for the rest to load.
	search bool
}

// earlierPart is one load: its entries and where the history holds them.
type earlierPart struct {
	transcriptPart
	at int
}

// earlierPlaces is how many loads bring left entries.
func earlierPlaces(left int) int { return (left + EarlierWindow - 1) / EarlierWindow }

// earlierLoadedMsg carries one window of earlier entries (or, from an
// older server, the whole transcript: full).
type earlierLoadedMsg struct {
	session string
	offset  int
	entries []map[string]any
	full    bool
	err     error
}

// startEarlier records the tail of a resume, drawn right after the
// "earlier messages" row, and keeps the places for what comes before it.
func (m *model) startEarlier(entries []map[string]any, earlier int) {
	m.earlier = nil
	at := m.earlierAt
	if earlier <= 0 || at <= 0 || at+1 >= len(m.history) {
		return
	}
	places := earlierPlaces(earlier)
	m.history = slices.Insert(m.history, at+1, make([]string, places)...)
	e := &earlierState{left: earlier, row: m.history[at], results: map[string]map[string]any{}, styles: m.styles}
	e.parts = []*earlierPart{{transcriptPart{entries: entries}, at + 1 + places}}
	m.earlier = e
}

// loadEarlier fetches the window before the drawn entries; all of them
// when all is set (ctrl+f searches the whole conversation).
func (m *model) loadEarlier(all bool) tea.Cmd {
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
func (m *model) nearTop() bool {
	return m.height > 0 && m.scroll >= m.maxScroll()-m.page()
}

// maybeLoadEarlier loads the next window when the view nears the top.
func (m *model) maybeLoadEarlier() tea.Cmd {
	if m.earlier == nil || m.transcript != nil || m.focused() || !m.nearTop() {
		return nil
	}
	return m.loadEarlier(false)
}

// applyEarlier puts a window before the drawn entries, in place, so what
// came after (new turns) stays where it is; the scroll counts from the
// bottom, so the lines in view stay in view.
func (m *model) applyEarlier(msg earlierLoadedMsg) tea.Cmd {
	at, e := m.earlierAt, m.earlier
	if at == 0 || e == nil || msg.session != m.sessionID {
		return nil
	}
	tail := e.parts[0]
	if tail.at >= len(m.history) || m.history[at] != e.row {
		m.earlierAt, m.earlier = 0, nil // the conversation was cleared
		return nil
	}
	e.busy = false
	if msg.err != nil {
		m.earlierAt, m.earlier = 0, nil
		m.history[at] = m.styles.dim.Render(i18n.T("  … earlier messages could not be loaded")) + "\n\n"
		return m.resumeSearch(e)
	}
	anchor := -1
	first := e.parts[len(e.parts)-1].at
	redraw := e.styles != m.styles
	if redraw {
		anchor = m.anchor(first)
		e.styles = m.styles
	}
	if msg.full {
		clear(m.history[at+1 : tail.at])
		e.left, e.parts, e.results = 0, []*earlierPart{{transcriptPart{entries: msg.entries}, tail.at}}, map[string]map[string]any{}
		e.parts[0].addResults(e.results)
		m.history[tail.at] = e.parts[0].render(&m.opts, e.results, flowWidth)
	} else {
		if tail.calls == nil { // drawn by who opened the conversation
			tail.addResults(e.results)
			tail.render(&m.opts, e.results, flowWidth)
		}
		p := &earlierPart{transcriptPart{entries: msg.entries}, at + earlierPlaces(e.left)}
		p.addResults(e.results)
		m.history[p.at] = p.render(&m.opts, e.results, flowWidth)
		for _, q := range e.parts {
			if q.follow(p.calls, e.results) || redraw {
				m.history[q.at] = q.render(&m.opts, e.results, flowWidth)
			}
		}
		e.parts = append(e.parts, p)
		e.left = msg.offset
	}
	if e.left == 0 {
		m.history[at] = ""
		m.earlierAt, m.earlier = 0, nil
	} else {
		e.row = earlierRow(m.styles, e.left)
		m.history[at] = e.row
	}
	if anchor >= 0 && !msg.full {
		m.scrollToAnchor(first, anchor)
	}
	if m.earlier == nil {
		return m.resumeSearch(e)
	}
	if e.search {
		return m.loadEarlier(true)
	}
	return m.maybeLoadEarlier()
}

// anchor says where the top of a scrolled-up view is, as the characters
// between it and history entry at: they stay when a new width moves the line
// breaks. It is -1 when there is nothing to keep in place.
func (m *model) anchor(at int) int {
	if m.scroll == 0 || m.viewKey != "" || m.focused() {
		return -1
	}
	lines, ok := m.conversationLines()
	if !ok {
		return -1
	}
	n := 0
	for i := m.rc.flatStart[at]; i < len(lines)-m.scroll-m.viewportHeight(); i++ {
		n += inkOf(lines[i])
	}
	return n
}

// scrollToAnchor scrolls to what anchor found.
func (m *model) scrollToAnchor(at, n int) {
	lines, ok := m.conversationLines()
	if !ok {
		return
	}
	top := m.rc.flatStart[at]
	for top < len(lines) && n > 0 {
		n -= inkOf(lines[top])
		top++
	}
	m.scroll = max(1, min(len(lines)-m.viewportHeight()-top, m.maxScroll()))
}

// inkOf counts a line's characters that are not spaces.
func inkOf(line string) int {
	n := 0
	for _, r := range stripANSI(line) {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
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
