package tui

// How the conversation is shown: /focus and the settings viewMode, verbose,
// autoScrollEnabled and maxProseWidth, after Claude Code's documentation.
//
// The focus view leaves the last prompt, one line for the tool calls with the
// count of changed lines, and the answer. It is made of the conversation's own
// entries when it is drawn, so nothing is lost: /focus again, Ctrl+O and
// /export show the rest.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/i18n"
)

// focusView is the state of the view, in viewMetrics.
type focusView struct {
	on bool
	// earlier are the calls since the last prompt that are not of this turn:
	// of the turn before one that nobody typed, or of a resumed conversation.
	earlier []toolAct
	// diff is what the files say that changed since the last prompt, once the
	// turn is over; asked names the turn it was asked for.
	diff  focusDiffMsg
	asked string

	// What was drawn last, and from what.
	src  []string
	line string
	out  []string
	rc   renderCache
}

// focusDiffMsg is the count of changed lines of the turn named turn, from the
// file snapshots; nothing where there are none.
type focusDiffMsg struct {
	turn           string
	added, removed int
}

// focusFile keeps the last /focus for the next conversation.
type focusFile struct {
	Focus bool `json:"focus"`
}

// viewFile is beside the input history, and nowhere without one.
func (o *Options) viewFile() string {
	if o.HistoryFile == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(o.HistoryFile), "view.json")
}

// startView is the view a conversation starts in: --verbose, then viewMode,
// then the last /focus, then verbose.
func (m *model) startView() {
	s, focus := m.opts.screen(), &m.metrics.focus
	if m.opts.ScreenReader != "" {
		return // it prints lines, and takes none back
	}
	switch mode := s.ViewMode; {
	case m.opts.Verbose || mode == "verbose":
		m.expandTools = true
	case mode == "focus":
		focus.on = true
	case mode == "default":
	default:
		var last focusFile
		if path := m.opts.viewFile(); path != "" {
			if data, err := disk.ReadFile(path); err == nil {
				_ = json.Unmarshal(data, &last)
			}
		}
		focus.on = last.Focus
		m.expandTools = !last.Focus && s.Verbose != nil && *s.Verbose
	}
}

// focusCommand turns the focus view on or off, also while a turn runs. It says
// so above the prompt: a line in the conversation would take the place of the
// prompt that the view is about.
func (m *model) focusCommand() {
	say := func(text string) { m.toast, m.toastUntil = text, time.Now().Add(6*time.Second) }
	if m.opts.ScreenReader != "" {
		m.sessionReply("/focus", i18n.T("The focus view needs the full screen; in screen reader mode every line is printed once."), true)
		return
	}
	focus := &m.metrics.focus
	focus.on = !focus.on
	m.scroll = 0
	text := i18n.T("Focus view off")
	if focus.on {
		text = i18n.T("Focus view on · /focus to turn it off")
	}
	if mode := m.opts.screen().ViewMode; mode != "" {
		say(text + i18n.T(" · the next start is as viewMode says"))
		return
	}
	if err := saveFocus(m.opts.viewFile(), focus.on); err != nil {
		text += i18n.T(" · not kept for the next conversation: ") + err.Error()
	}
	say(text)
}

func saveFocus(path string, on bool) error {
	if path == "" {
		return nil
	}
	data, err := json.Marshal(focusFile{on})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return disk.Replace(path, append(data, '\n'), 0o600)
}

// focused reports that the main conversation is on screen in the focus view.
func (m *model) focused() bool {
	return m.metrics != nil && m.metrics.focus.on && m.viewKey == "" && m.transcript == nil && !m.whole
}

// focusModel is the conversation as the focus view has it, nil outside the view
// and before the first prompt: then there is nothing to leave out.
func (m *model) focusModel() *model {
	if !m.focused() {
		return nil
	}
	v := &m.metrics.focus
	line := m.focusToolLine()
	if v.src == nil || line != v.line || !slices.Equal(v.src, m.history) {
		v.src, v.line = append(v.src[:0], m.history...), line
		v.out = focusEntries(m.history, line, m.opts.Plain)
	}
	if v.out == nil {
		return nil
	}
	f := m.copied()
	f.whole, f.history, f.rc, f.liveTails = true, v.out, &v.rc, nil
	if m.joins { // laid out in another way, for once
		f.rc = nil
	}
	return f
}

// focusToolLine is the line for the tool calls since the last prompt.
func (m *model) focusToolLine() string {
	st, acts := m.styles, slices.Concat(m.metrics.focus.earlier, m.toolActs)
	if len(acts) == 0 {
		return ""
	}
	line := st.accent.Render("●") + " " + capitalize(TurnSummary(acts))
	add, del := 0, 0
	for _, a := range acts {
		if !a.Failed {
			add, del = add+a.Added, del+a.Removed
		}
	}
	if d := m.metrics.focus.diff; d.added+d.removed > 0 {
		add, del = d.added, d.removed // also what shell commands changed
	}
	if add > 0 {
		line += " " + st.green.Render(fmt.Sprintf("+%d", add))
	}
	if del > 0 {
		line += " " + st.red.Render(fmt.Sprintf("-%d", del))
	}
	return clipLine(line + st.dim.Render(i18n.T(" (ctrl+o for the details)")))
}

type focusKind byte

const (
	focusOther focusKind = iota
	focusPrompt
	focusWork
	focusTools
	focusAnswer
)

type focusBlock struct {
	kind focusKind
	text string
}

// focusBlocks cuts entries into blocks: a line that starts at the left edge
// begins one, and what is indented under it belongs to it.
func focusBlocks(entries []string, plain bool) (blocks []focusBlock) {
	for _, raw := range entries {
		if strings.IndexByte(raw, 0) >= 0 {
			b := focusBlock{text: raw}
			switch {
			case strings.HasPrefix(raw, "\x00tools:"), strings.HasPrefix(raw, "\x00agent:"):
				b.kind = focusTools
			case raw == headerMarker, raw == warningMarker:
				b.kind = focusWork
			}
			blocks = append(blocks, b)
			continue
		}
		start, at, joined := 0, 0, "" // the last block is joined and raw[start:at]
		for line := range strings.Lines(raw) {
			at += len(line)
			// The start of a line tells: a resumed conversation can be long.
			bare := strings.TrimPrefix(stripANSI(line[:min(len(line), 80)]), clipMark)
			if n := len(blocks); n > 0 && strings.IndexByte(blocks[n-1].text, 0) < 0 && (strings.TrimSpace(bare) == "" || bare[0] == ' ') {
				if at == len(line) {
					joined = blocks[n-1].text
				}
				if blocks[n-1].text = raw[start:at]; joined != "" {
					blocks[n-1].text = joined + raw[start:at]
				}
				continue
			}
			start, joined = at-len(line), ""
			b := focusBlock{text: line}
			switch dot := strings.HasPrefix(bare, "● "); {
			case strings.HasPrefix(bare, promptMark), strings.HasPrefix(bare, shellPrompt):
				b.kind = focusPrompt
			case dot && strings.HasPrefix(line, clipMark):
				b.kind = focusTools
			case dot && (plain || strings.HasSuffix(strings.TrimSuffix(line, "\n"), mdMark)):
				b.kind = focusAnswer
			case dot, strings.HasPrefix(bare, "✻ "), isThought(bare):
				b.kind = focusWork
			}
			blocks = append(blocks, b)
		}
	}
	for i := range blocks {
		// A command that was answered in place is a note, not the last prompt.
		if b := &blocks[i]; b.kind == focusPrompt && strings.Contains(b.text, "⎿") && strings.HasPrefix(stripANSI(b.text), promptMark+"/") {
			b.kind = focusOther
		}
	}
	return blocks
}

// isThought reports the line about how long a turn took, which is in English
// where it was written before the language was changed.
func isThought(line string) bool {
	in, _, _ := strings.Cut(i18n.Look(thoughtFor), "%s")
	return strings.HasPrefix(line, in) || strings.HasPrefix(line, "Thought for ")
}

// focusEntries is the history of the focus view, nil without a prompt.
func focusEntries(history []string, line string, plain bool) []string {
	hasPrompt := func(blocks []focusBlock) int {
		for i := len(blocks) - 1; i >= 0; i-- {
			if blocks[i].kind == focusPrompt {
				return i
			}
		}
		return -1
	}
	from, last := len(history)-1, -1
	var blocks []focusBlock
	for ; from >= 0 && last < 0; from-- {
		if raw := history[from]; strings.Contains(raw, "❯") || strings.Contains(raw, shellPrompt) {
			// With the next one, which may be the answer to a command.
			blocks = focusBlocks(history[from:min(from+2, len(history))], plain)
			if last = hasPrompt(blocks); last >= 0 {
				blocks = focusBlocks(history[from:], plain)
				last = hasPrompt(blocks)
			}
		}
	}
	if last < 0 {
		return nil
	}
	blocks = blocks[last:]
	answer, tools := -1, -1
	for i, b := range blocks {
		switch b.kind {
		case focusAnswer:
			answer = i
		case focusTools:
			if tools < 0 {
				tools = i
			}
			answer = -1 // it said what it was about to do
		}
	}
	var out []string
	for i, b := range blocks {
		switch {
		case i == tools && line != "":
			out = append(out, line+"\n\n")
		case b.kind == focusOther, b.kind == focusPrompt, i == answer:
			out = append(out, strings.TrimRight(b.text, "\n")+"\n\n")
		}
	}
	return out
}

// changedLines counts the lines that a call of a file tool adds and removes,
// from its arguments, for as long as the turn runs and where the project has no
// file snapshots: what a file had before it was written over is not known,
// and replace_all counts once.
func changedLines(name string, args map[string]any) (add, del int) {
	name = strings.ToLower(name)
	switch name {
	case "write", "write_file", "edit", "str_replace":
	default:
		return 0, 0
	}
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	}
	was, now := split(str(args["old_string"])), split(str(args["new_string"]))
	if strings.HasPrefix(name, "write") {
		was, now = nil, split(str(args["content"]))
	}
	for len(was) > 0 && len(now) > 0 && was[0] == now[0] {
		was, now = was[1:], now[1:]
	}
	for len(was) > 0 && len(now) > 0 && was[len(was)-1] == now[len(now)-1] {
		was, now = was[:len(was)-1], now[:len(now)-1]
	}
	same := 0
	if len(was)*len(now) <= 1<<20 { // the longest common subsequence
		row := make([]int, len(now)+1)
		for _, w := range was {
			diagonal := 0
			for j, n := range now {
				above := row[j+1]
				if w == n {
					row[j+1] = diagonal + 1
				} else {
					row[j+1] = max(above, row[j])
				}
				diagonal = above
			}
		}
		same = row[len(now)]
	}
	return len(now) - same, len(was) - same
}

// focusTurn is a new turn. What was called before it counts on when nobody
// typed a prompt for it.
func (m *model) focusTurn() {
	if m.metrics == nil {
		return
	}
	v := &m.metrics.focus
	v.diff = focusDiffMsg{}
	if v.earlier = append(v.earlier, m.toolActs...); !m.autoTurn {
		v.earlier = nil
	}
}

// askFocusDiff asks what the files say that the turn before changed.
func (m *model) askFocusDiff() tea.Cmd {
	c, session := m.opts.Client, m.sessionID
	if !m.focused() || m.running || c == nil || session == "" || len(m.toolActs)+len(m.metrics.focus.earlier) == 0 {
		return nil
	}
	v, turn := &m.metrics.focus, fmt.Sprint(session, " ", m.turn)
	if v.asked == turn {
		return nil
	}
	v.asked = turn
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		info, err := c.RewindInfo(ctx, session)
		if err != nil || info.FilesOff != "" || len(info.Prompts) == 0 {
			return nil
		}
		p := info.Prompts[len(info.Prompts)-1]
		return focusDiffMsg{turn, p.Insertions, p.Deletions}
	}
}

func (m *model) takeFocusDiff(msg focusDiffMsg) {
	if v := &m.metrics.focus; msg.turn == v.asked && !m.running {
		v.diff = msg
	}
}

// focusResumed takes the calls since the last prompt of a conversation that
// was read back.
func (m *model) focusResumed(entries []map[string]any) {
	m.lastPlan = planOf(entries)
	v := &m.metrics.focus
	v.earlier, m.toolActs, v.diff, v.asked = nil, nil, focusDiffMsg{}, ""
	failed := map[string]bool{}
	for i := len(entries) - 1; i >= 0; i-- {
		en := entries[i]
		switch en["role"] {
		case "user":
			if shownOf(en).Text != "" {
				return
			}
		case "tool":
			if _, _, _, _, bad := transcriptToolResult(str(en["name"]), str(en["content"])); bad {
				failed[str(en["tool_call_id"])] = true
			}
		case "assistant":
			calls, _ := en["tool_calls"].([]any)
			for _, c := range calls {
				call, _ := c.(map[string]any)
				name, args := str(call["name"]), decodeArgsMap(call["arguments"])
				if name == "todo_write" || name == "ask_user_question" || name == "exit_plan_mode" {
					continue
				}
				a := toolAct{Name: name, Command: str(args["command"]), Failed: failed[str(call["id"])]}
				a.Added, a.Removed = changedLines(name, args)
				v.earlier = append(v.earlier, a)
			}
		}
	}
}

// follow goes to the end of the conversation, unless autoScrollEnabled is off.
func (m *model) follow() {
	if !m.staysPut() {
		m.scroll = 0
	}
}

// staysPut says that new output never moves the view.
func (m *model) staysPut() bool { return turnedOff(m.opts.screen().AutoScrollEnabled) }

// stayPut keeps the first line on the screen where it is while lines arrive
// below; before is how many there were.
func (m *model) stayPut(before int) {
	total, avail := m.bodyLines(), m.viewportHeight()
	if total > before {
		m.scroll = max(0, min(total-avail-max(0, before-avail), m.maxScroll()))
	}
}

// proseWidth is the setting maxProseWidth, 0 for none.
var proseWidth atomic.Int32

// setProseWidth takes it over and has what is on the screen drawn again.
func (m *model) setProseWidth() {
	width := int32(m.opts.screen().MaxProseWidth)
	if proseWidth.Swap(width) == width {
		return
	}
	if m.rc != nil {
		*m.rc = renderCache{}
	}
	m.metrics.focus.rc = renderCache{}
}
