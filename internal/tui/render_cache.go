package tui

// Cached transcript rendering (PRD-001, PRD-040).
//
// Rendering a conversation used to re-join, replace the header, expand every
// view-time marker and run spaceBlocks over the whole transcript on every
// View (and twice more from Update while scrolled). History entries are
// immutable strings, and almost all of them carry no view-time marker, so
// each entry's spaced layout is cached per history position. Dynamic
// (marker) entries cache their expansion too, keyed by a cheap hash of the
// inputs it depends on, and the flat line list is spliced from the first
// entry that changed instead of being rebuilt. bodyView and bodyLines then
// work on lines instead of a joined string.

import (
	"strconv"
	"strings"
)

type cachedEntry struct {
	raw          string
	dynamic      bool
	expanded     string   // dynamic: the last expansion, to detect changes
	spaced       string   // expanded + spaceBlocks'd text
	lines        []string // spaced text split, terminal newline removed
	startsOpener bool
	lastNonblank bool
	endsNL       bool
}

type renderCache struct {
	entries    []cachedEntry
	flat       []string // flattened spaced history lines, terminal newline removed
	flatStart  []int    // where each entry's lines begin in flat
	flatEndsNL bool     // flattened text ends with a newline
	flatValid  bool
	flatEnv    uint64 // hash of the global expansion inputs (width/plain/expandTools)
	dynCount   int    // dynamic entries, so hasDynamic is O(1)
	// body caches the joined flat lines; it is dropped whenever flat changes.
	body      string
	bodyValid bool
}

// markerEntry reports whether raw needs view-time expansion.
func markerEntry(raw string) bool { return strings.IndexByte(raw, 0) >= 0 }

// newCachedEntry builds a static entry's spaced layout and boundary flags.
func newCachedEntry(raw string, dynamic bool) cachedEntry {
	ce := cachedEntry{raw: raw, dynamic: dynamic}
	if dynamic {
		return ce
	}
	ce.spaced = spaceBlocks(raw)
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
// changed or that were appended are rebuilt; a rebuild invalidates the flat
// line cache.
func (m *model) prepareCache() *renderCache {
	rc := m.rc
	if rc == nil {
		rc = &renderCache{}
		m.rc = rc
	}
	changed := len(rc.entries) != len(m.history)
	if cap(rc.entries) < len(m.history) {
		grown := make([]cachedEntry, len(m.history), len(m.history)+16)
		copy(grown, rc.entries)
		rc.entries = grown
	} else {
		rc.entries = rc.entries[:len(m.history)]
	}
	if cap(rc.flatStart) < len(rc.entries) {
		rc.flatStart = make([]int, len(rc.entries))
	} else {
		rc.flatStart = rc.flatStart[:len(rc.entries)]
	}
	rc.dynCount = 0
	for i, raw := range m.history {
		ce := &rc.entries[i]
		if ce.raw == raw && (ce.dynamic || raw == "" || ce.lines != nil) {
			if ce.dynamic {
				rc.dynCount++
			}
			continue
		}
		*ce = newCachedEntry(raw, markerEntry(raw))
		if ce.dynamic {
			rc.dynCount++
		}
		changed = true
	}
	if changed {
		rc.flatValid = false
	}
	return rc
}

// expandEntry applies view-time marker replacement to one dynamic entry.
// headerDone enforces the legacy first-header replacement over the joined
// body.
func (m model) expandEntry(raw string, headerDone *bool) string {
	out := raw
	if !*headerDone && strings.Contains(out, headerMarker) {
		out = strings.Replace(out, headerMarker, RenderHeader(m.opts, m.contentWidth()), 1)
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

func (rc *renderCache) hasDynamic() bool { return rc.dynCount > 0 }

// flatEnvKey hashes the global inputs every dynamic expansion depends on.
func flatEnvKey(m model) uint64 {
	h := uint64(14695981039346656037)
	h = fnv1a(h, strconv.Itoa(m.contentWidth()))
	if m.plain {
		h = fnv1a(h, "p")
	}
	if m.expandTools {
		h = fnv1a(h, "e")
	}
	return h
}

// historyFlatLines returns the flattened spaced history lines and whether the
// text ends with a newline. ok is false for layouts the per-entry cache cannot
// represent (a block without a terminating newline followed by more content).
// Dynamic entries are expanded only when their inputs changed, and the flat
// list is spliced from the first changed entry.
func (m model) historyFlatLines() (flat []string, endsNL bool, ok bool) {
	rc := m.prepareCache()
	env := flatEnvKey(m)
	headerDone := false
	firstChanged := -1
	for i := range rc.entries {
		ce := &rc.entries[i]
		if !ce.dynamic {
			continue
		}
		// Expanded from live state every call: tool groups, agent rows and
		// error folds can change while the raw entry stays the same. The
		// previous expansion is the cheap change detector.
		expanded := m.expandEntry(ce.raw, &headerDone)
		if expanded != ce.expanded {
			ce.expanded = expanded
			ce.spaced = spaceBlocks(expanded)
			ce.fillFlags()
			if firstChanged < 0 {
				firstChanged = i
			}
		}
	}
	sameEnv := rc.dynCount == 0 || rc.flatEnv == env
	if rc.flatValid && sameEnv && firstChanged < 0 {
		return rc.flat, rc.flatEndsNL, true
	}
	from := 0
	if rc.flatValid && sameEnv && firstChanged > 0 {
		from = firstChanged
	}
	lastNonEmpty := -1
	for i, raw := range m.history {
		if raw != "" {
			lastNonEmpty = i
		}
	}
	flat = rc.flat[:0]
	emitted, prevNonblank := false, false
	if from > 0 {
		flat = rc.flat[:rc.flatStart[from]]
		for i := 0; i < from; i++ {
			ce := &rc.entries[i]
			if ce.spaced == "" {
				continue
			}
			emitted = true
			prevNonblank = ce.lastNonblank
			endsNL = ce.endsNL
		}
	}
	for i := from; i < len(rc.entries); i++ {
		ce := &rc.entries[i]
		rc.flatStart[i] = len(flat)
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
	rc.flat = flat
	rc.flatEndsNL = endsNL
	rc.flatEnv = env
	rc.flatValid = true
	rc.bodyValid = false
	return flat, endsNL, true
}

// legacyHistoryBody is the original full-history rendering: join, header and
// marker expansion, then spaceBlocks over the whole text. It is the fallback
// for layouts the per-entry cache cannot represent.
func legacyHistoryBody(m model) string {
	body := strings.Replace(strings.Join(m.history, ""), headerMarker, RenderHeader(m.opts, m.contentWidth()), 1)
	body = m.expandToolGroups(m.expandAgentRows(body))
	body, _ = m.expandErrors(body)
	return spaceBlocks(body)
}

// cachedHistoryBody is the history part of conversationBody (everything up to
// the live shell/answer/queue tail). ok is false when the legacy joined body
// is needed.
func (m model) cachedHistoryBody() (string, bool) {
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
	var b strings.Builder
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
func (m model) hasTail() bool {
	return (m.running && m.fgShell != "") || m.shellRunning || (m.running && m.answer != "") || len(m.queued) > 0 || len(m.posted) > 0
}

// appendTail appends the post-history blocks to body exactly as
// conversationBody always has.
func (m model) appendTail(body string) string {
	if m.running && m.fgShell != "" {
		body += m.liveTailBlock()
		body += "     " + m.styles.dim.Render(ctrlBHint()) + "\n"
	}
	if m.shellRunning {
		body += "  " + m.styles.dim.Render("⎿  Running…") + "\n"
	}
	if m.running && m.answer != "" {
		body += RenderAssistant(m.opts, m.answer, m.contentWidth())
	}
	if len(m.queued) > 0 || len(m.posted) > 0 {
		// The queue is one block after the transcript, set off by a blank
		// line like every other block; its prompts share one hint.
		if body != "" && !strings.HasSuffix(body, "\n\n") {
			body += "\n"
		}
		for _, text := range m.queuedTexts() {
			body += strings.TrimRight(RenderUserTurn(m.opts, wrapPrompt(text, m.contentWidth())), "\n") + "\n"
		}
		body += m.styles.dim.Render("  ⎿  Queued · ctrl+x ctrl+s to send now") + "\n"
	}
	return body
}

// conversationBodyCached returns the full conversation body from the cache
// when the tail is empty.
func (m model) conversationBodyCached() (string, bool) {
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
func (m model) conversationLines() (lines []string, ok bool) {
	flat, endsNL, ok := m.historyFlatLines()
	if !ok {
		return nil, false
	}
	if !m.hasTail() {
		return trimTrailingBlank(flat), true
	}
	var b strings.Builder
	b.Grow(len(flat) * 8)
	for i, l := range flat {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l)
	}
	if endsNL {
		b.WriteByte('\n')
	}
	body := m.appendTail(b.String())
	return strings.Split(strings.TrimRight(body, "\n"), "\n"), true
}
