package tui

// A result that is shown cut ("… +7 lines") opens in place with a click, and
// closes with another. Its row carries a mark, so that it is found again
// wherever it is in the conversation. Ctrl+O is the way without a mouse.

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// cutResult is a result that was opened: as it is shown cut, and whole.
type cutResult struct {
	short, full string
	loading     bool
}

// cutID names the result of a call, or of a "!" command, by its text.
func cutID(key string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	return h.Sum32()
}

// cutPen marks a result's first row with its ID, in the pens 54 and 55 ("not
// framed", "not overlined"), which draw nothing: a byte in each of four, as
// some terminals take few numbers at once.
func cutPen(id uint32) string {
	var b textBuilder
	for i := range 32 {
		if i%8 == 0 {
			b.WriteString("\x1b[54")
		}
		if id>>i&1 == 1 {
			b.WriteString(";55")
		} else {
			b.WriteString(";54")
		}
		if i%8 == 7 {
			b.WriteString("m")
		}
	}
	return b.String()
}

var cutPenRE = lazyregexp.New("(?:\x1b\\[54(?:;5[45]){8}m){4}")

func cutIn(line string) (id uint32, ok bool) {
	pen := cutPenRE.FindString(line)
	if pen == "" {
		return 0, false
	}
	for i := range 32 {
		if pen[i/8*29+4+i%8*3+2] == '5' {
			id |= 1 << i
		}
	}
	return id, true
}

// cutBlock is a result's block, marked when it leaves lines out.
func cutBlock(o *Options, key, block string, more int) string {
	if more <= 0 || key == "" || o.Plain || o.ScreenReader != "" {
		return block
	}
	return cutPen(cutID(key)) + block
}

const resultIndent = "     "

// cutAt finds the result that a line belongs to: its block, or the call
// right above it.
func cutAt(lines []string, at int) (id uint32, ok bool) {
	for i := at; i >= 0; i-- {
		if id, ok = cutIn(lines[i]); ok {
			return id, true
		}
		if !strings.HasPrefix(stripANSI(lines[i]), resultIndent) {
			break
		}
	}
	for i := at + 1; i < min(len(lines), at+20); i++ {
		if id, ok = cutIn(lines[i]); ok {
			return id, true
		}
		if l := stripANSI(lines[i]); strings.TrimSpace(l) == "" || startsBlockOpener(l) || strings.HasPrefix(l, "  ⎿") {
			break
		}
	}
	return 0, false
}

// clickText takes a click on the conversation that marked nothing.
func (m *model) clickText(at spot) tea.Cmd {
	if m.transcript != nil {
		return nil
	}
	lines := m.displayLines()
	if at.line >= len(lines) {
		return nil
	}
	if cmd, ok := m.clickPath(lines, at); ok {
		return cmd
	}
	if id, ok := cutAt(lines, at.line); ok {
		return m.toggleCut(id, at.line)
	}
	sm := m.shown()
	raw, first, ok := sm.entryAt(at.line)
	if !ok {
		return nil
	}
	if f := toolGroupMarkerRE.FindStringSubmatch(raw); f != nil {
		if g := sm.toolGroups[f[1]]; g != nil && (!g.open || first) && !m.expandTools {
			m.inPlace(at.line, func() { g.open, g.rev = !g.open, g.rev+1 })
		}
	} else if f := errMarkerRE.FindStringSubmatch(raw); f != nil {
		id, _ := strconv.Atoi(f[1])
		if len(sm.foldedErrorLines(sm.errTexts[id])) > errorFoldLines && sm.expandedErrs != nil {
			m.inPlace(at.line, func() { sm.expandedErrs[id] = !sm.expandedErrs[id] })
		}
	}
	return nil
}

// entryAt is the history entry that a line shows; first says that the line is
// its first one with text.
func (m *model) entryAt(line int) (raw string, first, ok bool) {
	rc := m.rc
	if rc == nil || !rc.flatValid || len(rc.flatStart) != len(m.history) || line >= len(rc.flat) {
		return "", false, false
	}
	i := len(rc.flatStart) - 1
	for i >= 0 && rc.flatStart[i] > line {
		i--
	}
	if i < 0 || strings.TrimSpace(stripANSI(rc.flat[line])) == "" {
		return "", false, false
	}
	top := rc.flatStart[i]
	for top < line && strings.TrimSpace(stripANSI(rc.flat[top])) == "" {
		top++
	}
	return m.history[i], top == line, true
}

// inPlace changes the conversation and leaves what is above line where it is.
func (m *model) inPlace(line int, change func()) {
	avail := m.viewportHeight()
	start, _ := viewRange(len(m.displayLines()), avail, m.scroll)
	change()
	m.scroll = max(0, min(len(m.displayLines())-avail-min(start, line), m.maxScroll()))
}

// keepWhole remembers all that a "!" command wrote: the model may never be
// told of it, and is told of a part when it is much.
func (m *model) keepWhole(input string, d shellDoneMsg) {
	c, id := m.clicked(), cutID(input)
	if len(splitOutput(d.stdout))+len(splitOutput(d.stderr)) <= shellBlockLines {
		return
	}
	if c.cuts == nil {
		c.cuts = map[uint32]*cutResult{}
	}
	c.cuts[id] = &cutResult{full: cutPen(id) + wholeShellOutput(&m.opts, d)}
}

// toggleCut opens or closes a result; line is one of its lines.
func (m *model) toggleCut(id uint32, line int) tea.Cmd {
	c := m.clicked()
	if c.cuts == nil {
		c.cuts = map[uint32]*cutResult{}
	}
	r := c.cuts[id]
	if r == nil {
		r = &cutResult{}
		c.cuts[id] = r
	}
	if r.full != "" {
		m.swapCut(id, line)
		return nil
	}
	if r.loading {
		return nil
	}
	session, api := m.transcriptSession(), m.opts.Client
	if api == nil || session == "" {
		return nil
	}
	r.loading = true
	o := m.opts
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		full := ""
		names := map[string]string{}
		err := api.EachTranscriptEntry(ctx, session, func(d *json.Decoder) error {
			var en map[string]any
			if err := d.Decode(&en); err != nil {
				return err
			}
			if text := wholeResult(&o, en, names, id); text != "" {
				full = text
			}
			return nil
		})
		return bgMsg(func(m *model) tea.Cmd {
			r.loading = false
			switch {
			case err != nil:
				m.toast, m.toastUntil = i18n.T("Could not read the whole result. ")+m.errText(err, ""), time.Now().Add(5*time.Second)
				return nil
			case full == "":
				m.toast, m.toastUntil = i18n.T("The whole result is not there yet"), time.Now().Add(5*time.Second)
				return nil
			}
			r.full = full
			if m.transcriptSession() == session && m.transcript == nil {
				m.openCut(id)
			}
			return nil
		})
	}
}

// openCut opens a result whose text has come since the click.
func (m *model) openCut(id uint32) {
	for i, l := range m.displayLines() {
		if got, ok := cutIn(l); ok && got == id {
			m.swapCut(id, i)
			return
		}
	}
}

// wholeResult draws an entry's result when it is the one looked for. names
// are the calls' tools.
func wholeResult(o *Options, en map[string]any, names map[string]string, id uint32) string {
	content := str(en["content"])
	switch str(en["role"]) {
	case "tool":
		call := str(en["tool_call_id"])
		if call != "" && cutID(call) == id {
			return cutPen(id) + fullResultBlock(o, firstNonEmptyStr(str(en["name"]), names[call]), content)
		}
	case "user":
		text := shownOf(en).Text
		if d, ok := shellTurn(text); ok && cutID(text) == id {
			return cutPen(id) + wholeShellOutput(o, d)
		}
	default:
		calls, _ := en["tool_calls"].([]any)
		for _, c := range calls {
			call, _ := c.(map[string]any)
			names[str(call["id"])] = str(call["name"])
		}
	}
	return ""
}

// swapCut puts the whole block in the place of the cut one, or the other way
// round.
func (m *model) swapCut(id uint32, line int) {
	r, sm := m.clicked().cuts[id], m.shown()
	swap := func(text string) (string, bool) {
		from, to, ok := findCut(text, id)
		if !ok {
			return text, false
		}
		put := r.full
		if text[from:to] == r.full {
			put = r.short
		} else {
			r.short = text[from:to]
		}
		return text[:from] + put + text[to:], true
	}
	m.inPlace(line, func() {
		for i := len(sm.history) - 1; i >= 0; i-- {
			if text, ok := swap(sm.history[i]); ok {
				sm.history[i] = text
				return
			}
		}
		for _, g := range sm.toolGroups {
			for _, a := range g.acts {
				if text, ok := swap(a.block); ok {
					a.block, g.rev = text, g.rev+1
					return
				}
			}
		}
	})
}

// findCut is where a result's block is in a text: its marked line and the
// lines under it.
func findCut(text string, id uint32) (from, to int, ok bool) {
	if from = strings.Index(text, cutPen(id)); from < 0 {
		return 0, 0, false
	}
	to = from
	for {
		n := strings.IndexByte(text[to:], '\n')
		if n < 0 {
			return from, len(text), true
		}
		to += n + 1
		if next, _, _ := strings.Cut(text[to:], "\n"); !strings.HasPrefix(stripANSI(next), resultIndent) {
			return from, to, true
		}
	}
}
