package tui

// The transcript view (ctrl+o), as in Claude Code: the conversation with each
// call's whole input and output, and the time and model of each answer. It is
// drawn from the session's stored transcript, which has what the screen
// shortens; until that is read, the screen's own rows stand unfolded.

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/export"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

type transcriptView struct {
	ctx     context.Context // ends when the view closes: nobody waits for its work
	stop    context.CancelFunc
	aside   bool // draws for another view, which has a use for laid alone
	entries []map[string]any
	loaded  bool
	loading bool
	problem string
	next    time.Time // when a running conversation is read again
	scroll  int       // the conversation's own, for the way back
	find    *searchState
	help    bool
	printed bool // [ wrote it to the terminal's scrollback

	// The layout, and what it was made for.
	lines   []string
	prompts []int // lines on which a prompt starts
	width   int
	errs    int
	laid    []laidEntry // what lay drew of each entry
	laying  bool        // they are drawn for another width, not on the way of keys
}

type transcriptMsg struct {
	view    *transcriptView
	entries []map[string]any
	laid    []laidEntry
	took    time.Duration
	err     error
}

func (m *model) openTranscript() tea.Cmd {
	ctx, stop := context.WithCancel(context.Background())
	m.transcript = &transcriptView{ctx: ctx, stop: stop, scroll: m.scroll, find: m.find}
	m.find, m.scroll, m.panelFocus, m.bgFocus = nil, 0, false, false
	return m.loadTranscript()
}

// transcriptSession is the session of the conversation on screen.
func (m *model) transcriptSession() string {
	if m.viewKey != "" {
		return m.viewedSessionID()
	}
	return m.sessionID
}

func (m *model) loadTranscript() tea.Cmd {
	t, c, id := m.transcript, m.opts.Client, m.transcriptSession()
	if c == nil || id == "" {
		return nil
	}
	t.loading = true
	lay := m.layEntries()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(t.ctx, 60*time.Second)
		defer cancel()
		start := time.Now()
		msg := transcriptMsg{view: t}
		msg.err = c.EachTranscriptEntry(ctx, id, func(d *json.Decoder) error {
			var en map[string]any
			err := d.Decode(&en)
			msg.entries = append(msg.entries, en)
			return err
		})
		if msg.err == nil {
			msg.laid = lay(msg.entries)
		}
		msg.took = time.Since(start)
		return msg
	}
}

func (m *model) applyTranscript(msg transcriptMsg) {
	t := m.transcript
	if t == nil || t != msg.view {
		return
	}
	t.loading, t.next = false, time.Now().Add(max(time.Second, 20*msg.took))
	if msg.err != nil {
		t.problem = m.errText(msg.err, "")
		return
	}
	t.entries, t.laid, t.loaded, t.lines, t.problem = msg.entries, msg.laid, true, nil, ""
}

// followTranscript reads the open view's conversation again while it goes on.
func (m *model) followTranscript(wasRunning bool) tea.Cmd {
	t := m.transcript
	if t == nil || t.loading {
		return nil
	}
	if relay := m.relayTranscript(); relay != nil {
		return relay
	}
	e := m.viewedEntry()
	if wasRunning && !m.running || (m.running || e != nil && e.live()) && time.Now().After(t.next) {
		return m.loadTranscript()
	}
	return nil
}

// transcriptLines are the body's lines while the view is open.
func (m *model) transcriptLines() []string {
	t := m.transcript
	full := m.copied() // draws every error whole
	full.transcript, full.rc, full.whole = nil, nil, true
	full.expandTools, full.expandedErrs = true, map[int]bool{}
	for id := range m.errTexts {
		full.expandedErrs[id] = true
	}
	if !t.loaded && t.loading { // for a moment: all of a long one would take longer
		full = m.copied()
		full.transcript = nil
		return full.displayLines()
	} else if !t.loaded {
		return full.displayLines()
	}
	width := m.flowCells() &^ slideBit
	if t.laying && t.lines != nil {
		width = t.width
	}
	if t.lines == nil || t.width != width || t.errs != m.errNext {
		t.width, t.errs = width, m.errNext
		t.lay(full)
	}
	tail := ""
	if m.viewKey == "" {
		tail = m.appendTail("")
	} else {
		tail = full.viewTail()
	}
	if tail = strings.Trim(spaceBlocks(tail), "\n"); tail == "" {
		return t.lines
	}
	return append(append(t.lines[:len(t.lines):len(t.lines)], ""), strings.Split(tail, "\n")...)
}

// lay draws the entries, and among them the errors that only this terminal
// has, by their time.
func (t *transcriptView) lay(m *model) {
	t.lines, t.prompts = []string{}, nil
	blank := true
	laid := laidEntry{width: t.width}
	put := func(s laidStep) {
		if t.aside {
			return // the view makes its lines itself, from what is laid
		}
		ce, prompt := s.text, s.prompt
		if ce == nil {
			blank = true
			return
		}
		if ce.spaced == "" || s.gap && blank {
			return
		}
		if !blank && (ce.startsOpener || prompt) {
			t.lines = append(t.lines, "")
		}
		if prompt {
			t.prompts = append(t.prompts, len(t.lines))
		}
		t.lines, blank = slices.AppendSeq(t.lines, strings.SplitSeq(strings.TrimSuffix(ce.spaced, "\n"), "\n")), !ce.lastNonblank
	}
	step := func(s laidStep) {
		laid.steps = append(laid.steps, s)
		put(s)
	}
	add := func(text string, prompt bool) {
		ce := newCachedEntry(text, false, t.width)
		ce.raw, ce.lines = "", nil // kept no longer than needed: the view has the lines
		step(laidStep{text: &ce, prompt: prompt})
	}
	from := m // whose errors: a viewed agent's come from its replay, at the end
	if m.viewKey != "" {
		from = m.copied()
		from.errTexts = nil
		if m.view != nil && m.view.replay != nil {
			from = m.view.replay.m.copied()
			from.width, from.expandedErrs = m.width, map[int]bool{}
			for id := range from.errTexts {
				from.expandedErrs[id] = true
			}
		}
	}
	errs := slices.Sorted(maps.Keys(from.errTexts))
	errorsBefore := func(at time.Time) {
		for len(errs) > 0 && (at.IsZero() || m.viewKey == "" && from.errTimes[errs[0]].Before(at)) {
			add(from.renderError(errs[0], from.errTexts[errs[0]]), false)
			errs = errs[1:]
		}
	}
	o := &m.opts
	st := stylesFor(o)
	results, done := map[string]map[string]any{}, map[string]bool{}
	(&transcriptPart{entries: t.entries}).addResults(results)
	before := t.laid
	t.laid = make([]laidEntry, 0, len(t.entries))
	for i, en := range t.entries {
		if t.ctx != nil && t.ctx.Err() != nil {
			return // the view that this is for was closed
		}
		laid = laidEntry{} // what stands between two entries is not kept
		at, _ := time.Parse(time.RFC3339, str(en["timestamp"]))
		if !at.IsZero() {
			errorsBefore(at)
		}
		laid = laidEntry{en: en, width: t.width}
		laid.uses(results, done)
		if i < len(before) && before[i].same(&laid) {
			laid = before[i]
			for _, s := range laid.steps {
				put(s)
			}
			for _, id := range laid.shows {
				done[id] = true
			}
			t.laid = append(t.laid, laid)
			continue
		}
		content := str(en["content"])
		switch str(en["role"]) {
		case "system":
		case "user":
			if strings.TrimSpace(content) == "" {
				break
			}
			shown := shownOf(en)
			for _, n := range shown.Notices {
				add(noticeRow(o, n), false)
			}
			if d, ok := shellTurn(shown.Text); ok {
				add(RenderShellCommand(o, d.command)+wholeShellOutput(o, d)+"\n\n", true)
			} else if s := renderShellTurn(o, shown.Text, flowWidth); s != "" {
				_, agents := agentTurn(shown.Text)
				add(s, !agents)
			} else if shown.Text != "" {
				add(RenderUserTurn(o, wrapPrompt(shown.Text, flowWidth)), true)
			}
			add(promptFiles(o, shown.Files, flowWidth), false)
		case "tool":
			if id := str(en["tool_call_id"]); !done[id] {
				add(fullResult(o, str(en["name"]), content)+changesBlock(o, en["changes"], 0, flowWidth), false)
			}
		default:
			if n := str(en["notice"]); n != "" {
				add(st.yellow.Render(wrapPrompt(noticeMark+stripANSI(n), flowWidth))+"\n", false)
			}
			if s := answerStamp(o, at, str(en["model"]), t.width); s != "" {
				line := newCachedEntry("\n", false, t.width)
				step(laidStep{text: &line, gap: true})
				step(laidStep{})
				add(st.dim.Render(s)+"\n", false)
				step(laidStep{})
			}
			if s := thoughts(en["reasoning"]); s != "" {
				add(renderLines(st.dim, "  ", s), false)
			}
			if strings.TrimSpace(content) != "" {
				add(answerSource(o, content), false)
			}
			calls, _ := en["tool_calls"].([]any)
			for _, c := range calls {
				call, _ := c.(map[string]any)
				name, id := str(call["name"]), str(call["id"])
				text := fullCall(o, name, str(call["arguments"]))
				if r := results[id]; r != nil && id != "" && !done[id] {
					text += fullResult(o, name, str(r["content"])) + changesBlock(o, r["changes"], 0, flowWidth)
					done[id] = true
				}
				add(text, false)
			}
		}
		if en["stopped"] == true {
			add(stoppedMark(o), false)
		}
		t.laid = append(t.laid, laid)
	}
	laid = laidEntry{}
	errorsBefore(time.Time{})
	t.lines = trimTrailingBlank(t.lines)
}

// answerStamp is when an answer came and from which model, flush right.
func answerStamp(o *Options, at time.Time, model string, width int) string {
	var parts []string
	if at.Year() > 1 {
		parts = append(parts, o.clock(at))
	}
	if model != "" {
		parts = append(parts, termtext.Printable(model))
	}
	s := fitWidth(strings.Join(parts, " · "), width)
	if s == "" {
		return ""
	}
	return strings.Repeat(" ", max(0, width-lipgloss.Width(s))) + s
}

// renderLines styles text line by line, each behind indent.
func renderLines(st style, indent, text string) string {
	var b textBuilder
	for _, l := range strings.Split(text, "\n") {
		b.WriteString(indent + st.Render(strings.TrimSuffix(l, "\r")) + "\n")
	}
	return b.String()
}

// fullCall is a call with all it was given: a command as it was written, the
// arguments of another tool one by one.
func fullCall(o *Options, name, raw string) string {
	var args map[string]any
	if json.Unmarshal([]byte(raw), &args) != nil {
		return RenderTool(o, name, raw)
	}
	if command := str(args["command"]); name == "bash" && command != "" {
		first, rest, more := strings.Cut(strings.TrimRight(command, "\n"), "\n")
		if !more {
			return RenderTool(o, name, first)
		}
		return RenderTool(o, name, previewOneLine(first)+" …") + renderLines(stylesFor(o).dim, "     ", first+"\n"+rest)
	}
	return RenderTool(o, name, toolPreviewN(name, argsPreviewData(name, raw), previewCells)) + fields(o, args)
}

// fields are an object's values, one under the other.
func fields(o *Options, obj map[string]any) string {
	var b textBuilder
	for _, k := range slices.Sorted(maps.Keys(obj)) {
		v, isText := obj[k].(string)
		if !isText {
			j, _ := json.Marshal(obj[k])
			v = string(j)
		}
		if v = strings.TrimRight(v, "\n"); strings.Contains(v, "\n") {
			v = "\n" + v
		} else {
			v = " " + v
		}
		b.WriteString(renderLines(stylesFor(o).dim, "     ", k+":"+v))
	}
	return b.String()
}

// fullResult is all that a call gave back.
func fullResult(o *Options, name, content string) string {
	text := fullResultBlock(o, name, content)
	if comment, _ := transcriptComment(content); comment != "" {
		text += commentLine(o, comment)
	}
	if left := export.LeftOut(content); left != "" && text != "" {
		text += renderLines(stylesFor(o).yellow, resultIndent, left)
	}
	return text
}

// fullResultBlock is that without what the person said to it.
func fullResultBlock(o *Options, name, content string) string {
	summary, _, _, _, failed := transcriptToolResult(name, content)
	_, declined := transcriptComment(content)
	var obj map[string]any
	_ = json.Unmarshal([]byte(content), &obj)
	split := func(s string) []string {
		if s = strings.TrimRight(s, "\n"); s == "" {
			return nil
		}
		return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	}
	out, errOut := split(str(obj["stdout"])), split(str(obj["stderr"]))
	rest := ""
	switch {
	case declined:
		summary = "Declined"
	case obj["truncated"] == true && str(obj["preview"]) != "": // of any tool
		errOut = split(str(obj["preview"]))
	case name == "bash" && obj != nil:
		if !failed && len(out) > 0 {
			summary, out = out[0], out[1:]
		} else if !failed && len(errOut) > 0 {
			summary, errOut = errOut[0], errOut[1:]
		}
		if msg := split(str(obj["error"])); failed && len(msg) > 1 {
			errOut = append(msg, errOut...)
		}
	case obj != nil:
		rest = fields(o, obj)
	default:
		if out = split(content); len(out) > 0 {
			summary, out = out[0], out[1:]
		}
	}
	if summary == "" {
		return ""
	}
	return RenderToolBlock(o, summary, out, errOut, 0, failed) + rest
}

func (m *model) closeTranscript() tea.Cmd {
	t := m.transcript
	if t.stop != nil {
		t.stop()
	}
	m.transcript, m.find = nil, t.find
	m.scroll = max(0, min(t.scroll, m.maxScroll()))
	if t.printed {
		return tea.Batch(tea.EnterAltScreen, tea.EnableMouseCellMotion)
	}
	return nil
}

func (m *model) handleTranscriptKey(msg tea.KeyMsg) tea.Cmd {
	t, key := m.transcript, msg.String()
	if t.printed {
		if key == "esc" || key == "q" || key == "ctrl+c" || key == "ctrl+o" {
			return m.closeTranscript()
		}
		return nil
	}
	if m.find != nil && m.find.active && key != "ctrl+c" {
		cmd, _ := m.handleSearchKey(msg)
		return cmd
	}
	page := m.fullPage()
	switch key {
	case "esc", "q", "ctrl+c", "ctrl+o":
		return m.closeTranscript()
	case "?":
		t.help = !t.help
	case "/":
		if m.find == nil {
			m.find = &searchState{}
		}
		m.find.active, m.find.saved = true, m.scroll
		return m.searchChanged()
	case "n":
		m.moveMatch(1)
	case "N":
		m.moveMatch(-1)
	case "k", "up":
		m.scrollBy(1)
	case "j", "down":
		m.scrollBy(-1)
	case "g", "home":
		m.scroll = m.maxScroll()
	case "G", "end":
		m.scroll = 0
	case "ctrl+u":
		m.scrollBy(max(1, page/2))
	case "ctrl+d":
		m.scrollBy(-max(1, page/2))
	case "b", "ctrl+b", "pgup":
		m.scrollBy(page)
	case " ", "ctrl+f", "pgdown":
		m.scrollBy(-page)
	case "{", "}":
		m.jumpToPrompt(key == "}")
	case "v":
		return editFile("onlybash-transcript-*.md", m.transcriptText(), func(_ string, err error) tea.Msg {
			return externalEditorMsg{err: err}
		})
	case "[":
		if m.opts.ScreenReader == "" {
			text := m.transcriptText()
			t.printed = true
			return tea.Sequence(tea.DisableMouse, tea.ExitAltScreen, tea.Println(text))
		}
	}
	return nil
}

func (m *model) transcriptText() string {
	return termtext.Filter(stripANSI(strings.Join(m.displayLines(), "\n"))) + "\n"
}

// jumpToPrompt puts the next or previous prompt on the screen's first line.
func (m *model) jumpToPrompt(next bool) {
	t, total := m.transcript, m.bodyLines()
	if !t.loaded {
		return
	}
	avail := m.viewportHeight()
	top := max(0, total-m.scroll-avail)
	i := sort.SearchInts(t.prompts, top)
	if next {
		if i < len(t.prompts) && t.prompts[i] == top {
			i++
		}
	} else {
		i--
	}
	if i >= 0 && i < len(t.prompts) {
		m.scroll = max(0, min(total-t.prompts[i]-avail, m.maxScroll()))
	}
}

func (m *model) renderTranscriptBar(width int) string {
	t, st := m.transcript, m.styles
	if t.printed {
		return st.dim.Render(fitWidth("  "+i18n.T("The conversation is above · esc to return"), width)) + "\n"
	}
	rule := st.dim.Render(strings.Repeat("▔", width)) + "\n"
	if m.find != nil && m.find.active {
		return rule + m.renderSearchPrompt(width) + "\n"
	}
	text := i18n.T("Transcript · ctrl+o or esc to close · ? for keys")
	if m.find != nil {
		text = i18n.F("Transcript · %s · n/N for the next/previous match · esc to close", m.find.counter())
	}
	switch {
	case t.problem != "":
		text = i18n.T("Could not read the whole transcript. ") + t.problem
	case t.loading && !t.loaded:
		text = i18n.T("Reading the transcript… · ctrl+o or esc to close")
	}
	out := rule + st.dim.Render(layoutText("  "+text, width)) + "\n"
	if t.help {
		out += m.keyGrid(width, []string{i18n.T("/ to search"), i18n.T("n/N for next/previous match"), i18n.T("j/k or ↑/↓ by a line"), i18n.T("ctrl+u/ctrl+d by half a page"), i18n.T("space/b by a page"), i18n.T("g/G to the top/bottom"), i18n.T("{/} for previous/next prompt"), i18n.T("[ to print to the terminal"), i18n.T("v to open in $EDITOR"), i18n.T("ctrl+o, q or esc to close")})
	}
	return out
}
