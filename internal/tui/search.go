package tui

// Transcript search (ctrl+f, /search): an incremental, case-insensitive
// search over exactly the lines the body area draws (the main conversation or
// a viewed agent's transcript). Matches are line indexes into that flat list;
// the cached lines are never modified, and highlighting happens while the
// visible window is joined, so it costs the viewport, not the transcript.

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	// searchDebounce is how long a large transcript's recompute waits after
	// the last change, so a burst of keystrokes or streamed tokens costs one
	// pass, not one per message.
	searchDebounce = 30 * time.Millisecond
	// searchDebounceLines is the transcript size above which the recompute
	// is debounced. Below it, matching is done immediately.
	searchDebounceLines = 100_000
)

// searchState is the transcript search (ctrl+f).
type searchState struct {
	active  bool
	query   string
	matches []int // line indexes into the drawn conversation lines
	sel     int   // index into matches
	saved   int   // m.scroll to restore on esc
	// selLine is the selected match's text without ANSI, so a recompute
	// after the transcript grows keeps the current match by content, not by
	// its old index.
	selLine string
	// lines is the line count the matches were last computed for (or, with
	// a debounce armed, last seen).
	lines int
	// gen identifies the newest debounce tick; older ticks are ignored.
	gen   int
	armed bool
}

// searchTickMsg fires the debounced recompute of a large transcript.
type searchTickMsg struct{ gen int }

// counter is "3/17" (current match / matches), or "0/0" with none.
func (f *searchState) counter() string {
	if f == nil || len(f.matches) == 0 {
		return "0/0"
	}
	return fmt.Sprintf("%d/%d", f.sel+1, len(f.matches))
}

// searchLines returns the lines the body area draws: the viewed agent's
// transcript, or the main conversation, with the same fallback bodyView uses.
func (m model) searchLines() []string {
	if m.viewKey != "" {
		body := m.agentViewSpaced(m.contentWidth())
		return strings.Split(strings.TrimRight(body, "\n"), "\n")
	}
	if lines, ok := m.conversationLines(); ok {
		return lines
	}
	body := m.conversationBody()
	return strings.Split(strings.TrimRight(body, "\n"), "\n")
}

// openSearch opens the search prompt, keeping the composer's draft. A query
// fills it (the /search command); otherwise the last query is kept, so
// ctrl+f again continues where it left off.
func (m *model) openSearch(query string) tea.Cmd {
	if m.find == nil {
		m.find = &searchState{saved: m.scroll}
	}
	m.find.active = true
	if query != "" {
		m.find.query = query
	}
	if e := m.earlier; e != nil && e.left > 0 {
		// Search the whole conversation: load the rest first (PRD-049).
		e.search = true
		return tea.Batch(m.searchChanged(), m.loadEarlier(true))
	}
	return m.searchChanged()
}

// closeSearch drops the search and restores the scroll saved when ctrl+f was
// pressed.
func (m *model) closeSearch() {
	f := m.find
	if f == nil {
		return
	}
	m.find = nil
	m.scroll = max(0, min(f.saved, m.maxScroll()))
}

// searchChanged recomputes the matches for the current query, debounced on a
// large transcript: the prompt shows the query at once, the match list
// follows.
func (m *model) searchChanged() tea.Cmd { return m.searchChangedLines(m.searchLines()) }

// searchChangedLines is searchChanged when the drawn lines are at hand.
func (m *model) searchChangedLines(lines []string) tea.Cmd {
	f := m.find
	if f == nil {
		return nil
	}
	f.gen++
	f.lines = len(lines)
	if len(lines) > searchDebounceLines {
		f.armed = true
		gen := f.gen
		return tea.Tick(searchDebounce, func(time.Time) tea.Msg { return searchTickMsg{gen: gen} })
	}
	f.armed = false
	m.recomputeSearchLines(lines)
	return nil
}

// syncSearch recomputes when the drawn line count changed under a kept
// search (a streaming answer, a tool row finishing).
func (m *model) syncSearch() tea.Cmd {
	if m.find == nil {
		return nil
	}
	lines := m.searchLines()
	if len(lines) == m.find.lines {
		return nil
	}
	return m.searchChangedLines(lines)
}

// recomputeSearchLines refreshes the match list for the current query,
// keeping the selected match by line content when it is still there.
func (m *model) recomputeSearchLines(lines []string) {
	f := m.find
	if f == nil {
		return
	}
	oldSel, oldLine := f.sel, f.selLine
	f.lines = len(lines)
	f.matches = searchMatchesInto(f.matches[:0], lines, f.query)
	if len(f.matches) == 0 {
		f.sel, f.selLine = 0, ""
		return
	}
	sel := max(0, min(oldSel, len(f.matches)-1))
	if oldLine != "" {
		best, bestDist := -1, 0
		for k, idx := range f.matches {
			if idx >= len(lines) || stripANSI(lines[idx]) != oldLine {
				continue
			}
			d := k - oldSel
			if d < 0 {
				d = -d
			}
			if best < 0 || d < bestDist {
				best, bestDist = k, d
			}
		}
		if best >= 0 {
			sel = best
		}
	}
	f.sel = sel
	f.selLine = stripANSI(lines[f.matches[sel]])
}

// viewportHeight is the transcript's visible height, as bodyView gets it.
func (m model) viewportHeight() int {
	avail := m.height - 8
	if m.metrics != nil && m.metrics.avail > 0 {
		avail = m.metrics.avail
	}
	return max(1, avail)
}

// jumpToMatch centres match line i in the viewport:
// scroll = clamp(len(lines) - i - avail/2, 0, maxScroll).
func (m *model) jumpToMatch(lines []string, i int) {
	avail := m.viewportHeight()
	maxScroll := max(0, len(lines)-avail)
	m.scroll = max(0, min(len(lines)-i-avail/2, maxScroll))
}

// matchFromViewport is the index into matches of the first match at or after
// the viewport's top line, wrapping to the first. -1 with no matches.
func (m *model) matchFromViewport(lines []string) int {
	f := m.find
	if f == nil || len(f.matches) == 0 {
		return -1
	}
	avail := m.viewportHeight()
	end := len(lines) - m.scroll
	if end < min(avail, len(lines)) {
		end = min(avail, len(lines))
	}
	end = min(end, len(lines))
	start := max(0, end-avail)
	for k, idx := range f.matches {
		if idx >= start {
			return k
		}
	}
	return 0
}

// moveMatch selects the next (delta 1) or previous (-1) match, wrapping, and
// centres it.
func (m *model) moveMatch(delta int) {
	f := m.find
	if f == nil || len(f.matches) == 0 {
		return
	}
	lines := m.searchLines()
	f.sel = (f.sel + delta + len(f.matches)) % len(f.matches)
	if idx := f.matches[f.sel]; idx < len(lines) {
		f.selLine = stripANSI(lines[idx])
	}
	m.jumpToMatch(lines, f.matches[f.sel])
}

// handleSearchKey routes a key to the search prompt (active) or to the match
// list kept after enter. handled is false when the key belongs to the rest of
// the TUI.
func (m *model) handleSearchKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	f := m.find
	if f == nil {
		return nil, false
	}
	key := msg.String()
	if !f.active {
		switch key {
		case "esc":
			m.closeSearch()
			return nil, true
		case "ctrl+f":
			f.active = true
			return nil, true
		case "n", "ctrl+n":
			m.moveMatch(1)
			return nil, true
		case "N", "ctrl+p":
			m.moveMatch(-1)
			return nil, true
		}
		m.find = nil // any other key goes back to the conversation
		return nil, false
	}
	switch key {
	case "esc":
		m.closeSearch()
		return nil, true
	case "ctrl+f":
		f.active = false // keep the matches, like enter
		return nil, true
	case "enter":
		if len(f.matches) > 0 {
			lines := m.searchLines()
			f.sel = m.matchFromViewport(lines)
			if idx := f.matches[f.sel]; idx < len(lines) {
				f.selLine = stripANSI(lines[idx])
			}
			m.jumpToMatch(lines, f.matches[f.sel])
			f.active = false
		}
		return nil, true
	case "ctrl+n":
		m.moveMatch(1)
		return nil, true
	case "ctrl+p":
		m.moveMatch(-1)
		return nil, true
	case "backspace":
		if r := []rune(f.query); len(r) > 0 {
			f.query = string(r[:len(r)-1])
			return m.searchChanged(), true
		}
		return nil, true
	case "ctrl+u":
		f.query = ""
		return m.searchChanged(), true
	}
	if msg.Type == tea.KeyRunes && !msg.Alt {
		f.query += string(msg.Runes)
		return m.searchChanged(), true
	}
	// Keep the rest of the TUI out of the way while the prompt is open,
	// except for the keys that must always work.
	switch key {
	case "ctrl+c", "ctrl+d", "ctrl+z":
		return nil, false
	}
	return nil, true
}

// renderSearchPrompt draws the search line in the composer's place:
// "⌕ query" with the match counter on the right.
func (m model) renderSearchPrompt(width int) string {
	f := m.find
	st := m.styles
	glyph := "⌕ "
	if !m.plain {
		glyph = st.accent.Render(glyph)
	}
	cursor := " "
	if !m.plain {
		cursor = cursorStyle.Render(" ")
	}
	counter := st.dim.Render(f.counter())
	queryRoom := width - lipgloss.Width(glyph) - lipgloss.Width(cursor) - lipgloss.Width(counter) - 1
	left := glyph + fitWidth(f.query, max(1, queryRoom)) + cursor
	room := width - lipgloss.Width(left) - lipgloss.Width(counter) - 1
	if room < 1 {
		room = 1
	}
	return left + strings.Repeat(" ", room) + counter
}

// highlightSearch styles the visible window's matching lines: the current
// match with the accent background, the others subtly. Only the window is
// copied; the cached line list is never touched.
func (m model) highlightSearch(shown []string, start int) []string {
	f := m.find
	if f == nil || len(f.matches) == 0 || m.plain {
		return shown
	}
	lo := sort.SearchInts(f.matches, start)
	hi := sort.SearchInts(f.matches, start+len(shown))
	if lo >= hi {
		return shown
	}
	out := make([]string, len(shown))
	copy(out, shown)
	for k := lo; k < hi; k++ {
		i := f.matches[k] - start
		if i < 0 || i >= len(out) {
			continue
		}
		if k == f.sel {
			out[i] = m.styles.find.Render(out[i])
		} else {
			out[i] = m.styles.findOther.Render(out[i])
		}
	}
	return out
}

// foldNeedle is a query prepared for case-insensitive matching.
type foldNeedle struct {
	ascii bool
	lower string // ascii: the lowercased query
	runes []rune // non-ascii: the query as runes
}

func prepareNeedle(q string) foldNeedle {
	if isASCII(q) {
		lower := strings.ToLower(q)
		return foldNeedle{ascii: true, lower: lower, runes: []rune(lower)}
	}
	return foldNeedle{runes: []rune(q)}
}

// matches reports whether line contains the needle, case-insensitively, with
// the same simple case folding as strings.EqualFold.
func (n foldNeedle) matches(line string) bool {
	if n.ascii && isASCII(line) {
		return asciiContainsFold(line, n.lower)
	}
	return runesContainsFold([]rune(line), n.runes)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// asciiContainsFold reports whether s contains lower, ignoring ASCII case.
// lower must already be lowercase.
func asciiContainsFold(s, lower string) bool {
	if lower == "" {
		return false
	}
	first := lower[0]
	for i := 0; i+len(lower) <= len(s); i++ {
		if lowerASCII(s[i]) != first {
			continue
		}
		j := 1
		for ; j < len(lower); j++ {
			if lowerASCII(s[i+j]) != lower[j] {
				break
			}
		}
		if j == len(lower) {
			return true
		}
	}
	return false
}

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + 'a' - 'A'
	}
	return b
}

// runesContainsFold reports whether hay contains need, comparing runes with
// strings.EqualFold's simple folding.
func runesContainsFold(hay, need []rune) bool {
	if len(need) == 0 || len(need) > len(hay) {
		return false
	}
	for i := 0; i+len(need) <= len(hay); i++ {
		ok := true
		for j := range need {
			if !runeEqualFold(hay[i+j], need[j]) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// runeEqualFold reports whether a and b are equal under simple case folding.
func runeEqualFold(a, b rune) bool {
	if a == b {
		return true
	}
	for r := unicode.SimpleFold(a); r != a; r = unicode.SimpleFold(r) {
		if r == b {
			return true
		}
	}
	return false
}

// searchMatchesInto appends the indexes of lines matching query,
// case-insensitively, to dst.
func searchMatchesInto(dst []int, lines []string, query string) []int {
	dst = dst[:0]
	if query == "" {
		return dst
	}
	needle := prepareNeedle(query)
	for i, line := range lines {
		if needle.matches(stripANSI(line)) {
			dst = append(dst, i)
		}
	}
	return dst
}

// searchMatches returns the indexes of lines matching query.
func searchMatches(lines []string, query string) []int {
	return searchMatchesInto(nil, lines, query)
}
