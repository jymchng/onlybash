package tui

// Cached transcript rendering (PRD-001, PRD-040).
//
// Rendering a conversation used to re-join, replace the header, expand every
// view-time marker and run spaceBlocks over the whole transcript on every
// View (and twice more from Update while scrolled). History entries are
// immutable strings, and almost all of them carry no view-time marker, so
// each entry's spaced layout is cached per history position. Dynamic
// (marker) entries cache their expansion too, keyed by the inputs it depends
// on, and the flat line list is spliced from the first entry that changed
// instead of being rebuilt. bodyView and bodyLines then work on lines instead
// of a joined string, and what follows the history (the streamed answer, the
// queue) is laid out against its last two lines only (card #176).

import (
	"math"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/i18n"
)

type cachedEntry struct {
	raw          string
	width        int // the width it is laid out for, 0 for not yet
	wide         int // static: its widest line
	dynamic      bool
	key          dynKey   // dynamic: what expanded was drawn from
	expanded     string   // dynamic: the last expansion, to detect changes
	spaced       string   // expanded + spaceBlocks'd text
	lines        []string // spaced text split, terminal newline removed
	startsOpener bool
	lastNonblank bool
	endsNL       bool
}

// dynKey is what one marker entry's expansion depends on besides the
// window's width: the state behind the marker. Two equal keys draw the same text.
type dynKey struct {
	env    uint64
	styles *styles
	group  *toolGroup
	row    *agentRow
	rev    int // of group or row
	err    string
	open   bool // the error is expanded
}

type renderCache struct {
	entries    []cachedEntry
	dirty      int      // the first entry prepareCache found changed
	flat       []string // lead and flattened spaced history lines, terminal newline removed
	flatStart  []int    // where each entry's lines begin in flat
	flatN      int      // how many entries flat holds
	flatLead   string   // the lead flat was built with
	flatEndsNL bool     // flattened text ends with a newline
	flatValid  bool
	// body caches the joined flat lines; it is dropped whenever flat changes.
	body      string
	bodyValid bool
	answer    mdLayout // the streamed answer's lines
	// width is what the entries are laid out for. After a resize the ones
	// from next on down to the first follow in pieces: behind says so,
	// touched is the first one done since the last frame, laid counts them.
	width   int
	behind  bool
	next    int
	touched int
	laid    int
	away    bool // a big entry is being laid out: big_layout.go
}

// markerEntry reports whether raw needs view-time expansion.
//
//go:noinline
func markerEntry(raw string) bool { return strings.IndexByte(raw, 0) >= 0 }

// newCachedEntry builds a static entry's spaced layout and boundary flags.
func newCachedEntry(raw string, dynamic bool, width int) cachedEntry {
	ce := cachedEntry{raw: raw, dynamic: dynamic}
	if dynamic {
		return ce
	}
	ce.width, ce.wide = width, wideOf(settled(raw))
	ce.spaced = spaceBlocks(layoutText(raw, width))
	ce.fillFlags()
	return ce
}

func (ce *cachedEntry) fillFlags() {
	if ce.spaced == "" {
		ce.lines, ce.startsOpener, ce.lastNonblank, ce.endsNL = nil, false, false, false
		return
	}
	ce.endsNL = strings.HasSuffix(ce.spaced, "\n")
	body := ce.spaced
	if ce.endsNL {
		body = body[:len(body)-1]
	}
	ce.lines = strings.Split(body, "\n")
	ce.startsOpener = startsBlockOpener(ce.lines[0])
	ce.lastNonblank = strings.TrimSpace(stripANSI(ce.lines[len(ce.lines)-1])) != ""
}

func startsBlockOpener(line string) bool {
	plain := stripANSI(line)
	for _, p := range blockOpeners {
		if strings.HasPrefix(plain, p) {
			return true
		}
	}
	return false
}

// prepareCache syncs m.rc.entries with m.history. Entries whose raw string
// changed or that were appended are rebuilt; dirty is the first of them.
func (m *model) prepareCache() *renderCache {
	rc := m.rc
	if rc == nil {
		rc = &renderCache{}
		m.rc = rc
	}
	rc.dirty = min(len(rc.entries), len(m.history), rc.touched)
	rc.touched = math.MaxInt
	if cap(rc.entries) < len(m.history) {
		grown := make([]cachedEntry, len(m.history), len(m.history)+len(m.history)/4+16)
		copy(grown, rc.entries)
		rc.entries = grown
	} else {
		rc.entries = rc.entries[:len(m.history)]
	}
	for i, raw := range m.history {
		ce := &rc.entries[i]
		if ce.raw == raw && (ce.dynamic || raw == "" || ce.lines != nil) {
			continue
		}
		*ce = newCachedEntry(raw, markerEntry(raw), m.flowCells())
		rc.laid++
		rc.dirty = min(rc.dirty, i)
	}
	if width := m.flowCells(); rc.width != width {
		// A width that did not come through resizeConversation.
		rc.width, rc.behind = width, false
		for i := range rc.entries {
			rc.layout(i)
		}
		rc.dirty = min(rc.dirty, rc.touched)
		rc.touched = math.MaxInt
	}
	return rc
}

// expansionKey is the key of an entry that is one marker and nothing else.
// ok is false for what is drawn afresh on every frame: the header, and an
// agent row that still counts its time.
func (m *model) expansionKey(raw string, env uint64) (k dynKey, ok bool) {
	kind, id, found := strings.Cut(strings.TrimPrefix(raw, "\x00"), ":")
	id, closed := strings.CutSuffix(id, "\x00")
	if !found || !closed || raw[0] != 0 || strings.IndexByte(id, 0) >= 0 {
		return k, false
	}
	k = dynKey{env: env, styles: m.styles}
	switch kind {
	case "tools":
		if k.group = m.toolGroups[id]; k.group != nil {
			k.rev = k.group.rev
		}
	case "agent":
		if k.row = m.agentRows[id]; k.row != nil {
			k.rev = k.row.rev
			if (k.row.Finished || k.row.Ended) && k.row.Elapsed == 0 {
				return k, false
			}
		}
	case "err":
		n, err := strconv.Atoi(id)
		if err != nil {
			return k, false
		}
		k.err, k.open = m.errTexts[n], m.expandedErrs[n]
	default:
		return k, false
	}
	return k, true
}

// expandEntry applies view-time marker replacement to one dynamic entry.
// headerDone enforces the legacy first-header replacement over the joined
// body.
func (m *model) expandEntry(raw string, headerDone *bool) string {
	out := raw
	if !*headerDone && strings.Contains(out, headerMarker) {
		out = strings.Replace(out, headerMarker, RenderHeader(&m.opts, m.contentWidth()), 1)
		*headerDone = true
	}
	if strings.IndexByte(out, 0) >= 0 {
		out = m.expandToolGroups(out)
		out = m.expandAgentRows(out)
		out, _ = m.expandErrors(out)
	}
	return out
}

// fnv1a appends a string to a 64-bit FNV-1a hash.
func fnv1a(h uint64, s string) uint64 {
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

// flatEnvKey hashes the global inputs every dynamic expansion depends on,
// but for the width.
func flatEnvKey(m *model) uint64 {
	h := uint64(14695981039346656037)
	if m.plain {
		h = fnv1a(h, "p")
	}
	if m.expandTools {
		h = fnv1a(h, "e")
	}
	return h
}

// historyFlatLines returns the flattened spaced history lines (after the
// lead line, if the view has one) and whether the text ends with a newline.
// ok is false for layouts the per-entry cache cannot represent (a block
// without a terminating newline followed by more content). Dynamic entries
// are expanded only when their inputs changed, and the flat list is spliced
// from the first changed entry.
func (m *model) historyFlatLines() (flat []string, endsNL bool, ok bool) {
	rc := m.prepareCache()
	env := flatEnvKey(m)
	headerDone := false
	dirty := rc.dirty
	for i := range rc.entries {
		ce := &rc.entries[i]
		if !ce.dynamic {
			continue
		}
		// Tool groups, agent rows and error folds can change while the raw
		// entry stays the same: their key tells.
		key, keyed := m.expansionKey(ce.raw, env)
		if keyed && key == ce.key && (ce.width == rc.width || rc.behind && ce.width != 0) {
			continue
		}
		ce.key, ce.width = key, rc.width
		if !keyed {
			ce.key = dynKey{}
		}
		if expanded := layoutText(m.expandEntry(ce.raw, &headerDone), rc.width); expanded != ce.expanded {
			ce.expanded = expanded
			ce.spaced = spaceBlocks(expanded)
			ce.fillFlags()
			dirty = min(dirty, i)
		}
	}
	valid := rc.flatValid && rc.flatLead == m.lead
	if valid && dirty == len(rc.entries) && rc.flatN == dirty {
		return rc.flat, rc.flatEndsNL, true
	}
	from, flat := 0, rc.flat[:0]
	if valid {
		from = min(dirty, rc.flatN)
		if from == rc.flatN {
			flat = rc.flat
		} else if from > 0 {
			flat = rc.flat[:rc.flatStart[from]]
		}
	}
	rc.flatValid, rc.bodyValid = false, false
	lastNonEmpty := len(m.history) - 1
	for lastNonEmpty >= 0 && m.history[lastNonEmpty] == "" {
		lastNonEmpty--
	}
	if from == 0 {
		flat = flat[:0]
		if m.lead != "" {
			flat = append(flat, m.lead)
		}
	}
	emitted, prevNonblank := m.lead != "", m.lead != ""
	endsNL = m.lead != ""
	for i := from - 1; i >= 0; i-- {
		if ce := &rc.entries[i]; ce.spaced != "" {
			if !ce.endsNL && i < lastNonEmpty {
				return nil, false, false
			}
			emitted, prevNonblank, endsNL = true, ce.lastNonblank, ce.endsNL
			break
		}
	}
	rc.flatStart = rc.flatStart[:from]
	for i := from; i < len(rc.entries); i++ {
		ce := &rc.entries[i]
		rc.flatStart = append(rc.flatStart, len(flat))
		if ce.spaced == "" {
			continue
		}
		if !ce.endsNL && i < lastNonEmpty {
			return nil, false, false
		}
		if emitted && prevNonblank && ce.startsOpener {
			flat = append(flat, "")
		}
		flat = append(flat, ce.lines...)
		emitted = true
		prevNonblank = ce.lastNonblank
		endsNL = ce.endsNL
	}
	rc.flat, rc.flatN, rc.flatLead = flat, len(rc.entries), m.lead
	rc.flatEndsNL = endsNL
	rc.flatValid = true
	return flat, endsNL, true
}

// legacyHistoryBody is the original full-history rendering: join, header and
// marker expansion, then spaceBlocks over the whole text. It is the fallback
// for layouts the per-entry cache cannot represent.
func legacyHistoryBody(m *model) string {
	body := strings.Replace(strings.Join(m.history, ""), headerMarker, RenderHeader(&m.opts, m.contentWidth()), 1)
	body = m.expandToolGroups(m.expandAgentRows(body))
	body, _ = m.expandErrors(body)
	return spaceBlocks(layoutText(body, m.flowCells()))
}

// cachedHistoryBody is the history part of conversationBody (everything up to
// the live shell/answer/queue tail). ok is false when the legacy joined body
// is needed.
func (m *model) cachedHistoryBody() (string, bool) {
	flat, endsNL, ok := m.historyFlatLines()
	if !ok {
		return legacyHistoryBody(m), false
	}
	rc := m.rc
	if rc != nil && rc.bodyValid {
		return rc.body, true
	}
	if len(flat) == 0 {
		if rc != nil {
			rc.body, rc.bodyValid = "", true
		}
		return "", true
	}
	est := 0
	for _, l := range flat {
		est += len(l) + 1
	}
	var b textBuilder
	b.Grow(est)
	for i, l := range flat {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l)
	}
	if endsNL {
		b.WriteByte('\n')
	}
	if rc != nil {
		rc.body, rc.bodyValid = b.String(), true
	}
	return b.String(), true
}

var emptyDisplayLines = []string{""}

// trimTrailingBlank drops trailing empty lines (as strings.TrimRight(body,
// "\n") + Split does) and returns at least one line for display.
func trimTrailingBlank(lines []string) []string {
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return emptyDisplayLines
	}
	return lines
}

// hasTail reports whether conversationBody appends anything after history.
func (m *model) hasTail() bool {
	return (m.running && m.fgShell != "") || m.shellRunning || (m.running && m.answer != "") || len(m.queued) > 0 || len(m.posted) > 0
}

// appendTail appends the post-history blocks to body exactly as
// conversationBody always has, a blank line before a streamed answer.
func (m *model) appendTail(body string) string {
	body = m.appendLive(body)
	if m.running && m.answer != "" {
		body = spaceJoin(body, m.streamedAnswer())
	}
	return m.appendQueue(body)
}

// streamedAnswer is the answer so far, laid out for the window.
func (m *model) streamedAnswer() string {
	width := m.flowCells()
	if m.opts.ScreenReader != "" {
		return layoutText(RenderAssistant(&m.opts, m.answer, flowWidth), width)
	}
	if m.transcript != nil {
		return layoutText(answerSource(&m.opts, m.answer), width)
	}
	var a mdLayout
	return strings.Join(a.appendTo(nil, m.answer, width-len(answerIndent), answerMark(&m.opts), stylesFor(&m.opts), false, true), "\n") + "\n"
}

// appendLive appends what stands before a streamed answer: the running
// command.
func (m *model) appendLive(body string) string {
	if m.commandRuns() {
		body += m.liveTailBlock()
		body += layoutText("     "+m.styles.dim.Render(ctrlBHint())+"\n", m.contentWidth())
	}
	if m.shellRunning {
		body += "  " + m.styles.dim.Render("⎿  Running…") + "\n"
	}
	return body
}

// appendQueue appends what stands after it: the prompts not yet read.
func (m *model) appendQueue(body string) string {
	if len(m.queued) > 0 || len(m.posted) > 0 {
		// The queue is one block after the transcript, set off by a blank
		// line like every other block; its prompts share one hint.
		if body != "" && !strings.HasSuffix(body, "\n\n") {
			body += "\n"
		}
		for _, text := range m.queuedTexts() {
			body += strings.TrimRight(layoutText(renderUserTurn(&m.opts, wrapPrompt(text, flowWidth), true), m.flowCells()), "\n") + "\n"
		}
		body += layoutText(m.styles.dim.Render("  ⎿  "+i18n.T("Queued · ctrl+x ctrl+s to send now"))+"\n", m.contentWidth())
	}
	return body
}

// conversationBodyCached returns the full conversation body from the cache
// when the tail is empty.
func (m *model) conversationBodyCached() (string, bool) {
	if m.hasTail() {
		return "", false
	}
	return m.cachedHistoryBody()
}

// conversationLines returns conversationBody as display lines with trailing
// blank lines trimmed. ok is false for the rare layout needing the legacy
// string path (an unterminated block followed by more content); callers then
// use conversationBody + TrimRight + Split. The returned slice may alias the
// cache and must not be mutated.
func (m *model) conversationLines() (lines []string, ok bool) {
	flat, endsNL, ok := m.historyFlatLines()
	if !ok {
		return nil, false
	}
	if !m.hasTail() {
		return trimTrailingBlank(flat), true
	}
	return m.withTail(flat, endsNL, false, ""), true
}

// withTail returns flat followed by the lines of the running command, the
// streamed answer, the queue and extra; spaced puts them through spaceBlocks.
// The answer always gets its blank line: it would jump down when it is whole.
// Nothing looks further back than the last two lines, so a frame does not
// read the history. The result may use flat's spare capacity: it holds until
// the next call.
func (m *model) withTail(flat []string, endsNL, spaced bool, extra string) []string {
	rc := m.rc
	if rc == nil {
		rc = &renderCache{}
	}
	join := func(end, tail string) string {
		if spaced {
			return spaceJoin(end, spaceBlocks(tail))
		}
		return end + tail
	}
	lines, nl := extendLines(flat, endsNL, func(end string) string {
		return join(end, m.appendLive(""))
	})
	if m.running && m.answer != "" {
		if width := m.flowCells() - len(answerIndent); width > 0 && (nl || len(lines) == 0) {
			st := newStyles(m.opts.Plain || m.opts.ScreenReader != "")
			if m.transcript != nil {
				width &^= slideBit
			}
			lines, nl = rc.answer.appendTo(lines, m.answer, width, answerMark(&m.opts), st, spaced, true), true
		} else {
			lines, nl = extendLines(lines, nl, func(end string) string {
				return spaceJoin(end, m.streamedAnswer())
			})
		}
	} else {
		rc.answer = mdLayout{}
	}
	lines, _ = extendLines(lines, nl, func(end string) string {
		return join(end, m.appendQueue(end)[len(end):]+extra)
	})
	if endsNL {
		rc.flat = lines[:len(flat)] // keep the room for the next tail
	}
	return trimTrailingBlank(lines)
}

// extendLines appends to lines what join puts after them. join gets the end
// of their text, the last two lines, and returns it with the addition. endsNL
// says whether the last line is finished.
func extendLines(lines []string, endsNL bool, join func(end string) string) ([]string, bool) {
	from := max(0, len(lines)-2)
	end := strings.Join(lines[from:], "\n")
	if endsNL {
		end += "\n"
	}
	text := join(end)
	if text == end {
		return lines, endsNL
	}
	text, nl := strings.CutSuffix(text, "\n")
	added := strings.Split(text, "\n")
	if !endsNL && len(lines) > 0 {
		// The addition goes on in the last line, which the cache keeps as
		// it is.
		n := len(lines) - 1
		return append(lines[:n:n], added[n-from:]...), nl
	}
	return append(lines, added[len(lines)-from:]...), nl
}

// displayLines returns the body area's lines: the viewed agent's
// conversation or the main one. They must not be changed or kept.
func (m *model) displayLines() []string {
	if m.transcript != nil {
		return m.transcriptLines()
	}
	var body string
	if m.viewKey != "" {
		if lines, ok := m.agentViewLines(); ok {
			return lines
		}
		body = m.agentViewSpaced(m.contentWidth())
	} else if f := m.focusModel(); f != nil {
		return f.displayLines()
	} else {
		if lines, ok := m.conversationLines(); ok {
			return lines
		}
		body = m.conversationBody()
	}
	return strings.Split(strings.TrimRight(body, "\n"), "\n")
}
