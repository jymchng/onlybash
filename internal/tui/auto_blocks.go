package tui

// What auto mode blocked, and how the person allows it (PRD-076), after
// Claude Code:
//
//   - the "Recently blocked" tab of /permissions approves a command for one
//     retry: r (and tell the agent), enter (for later, or take it back),
//     esc applies, ctrl+c twice discards;
//   - the question about repeated blocks has two minutes, which ↑/↓ lift;
//   - when a turn ends without a command it was refused, a note above the
//     input offers it: ctrl+x o (once), ctrl+x y (always, this session),
//     ctrl+x d (take the note away, see stopped_note.go).

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// actionAutoBlock is runtime.ActionAutoBlock.
const actionAutoBlock = "auto_mode_block"

// toolNetwork is runtime.ToolNetwork: the block is about a host.
const toolNetwork = "network"

// toolPath is runtime.ToolPath: the block is about a path that the settings
// close until the person allows it.
const toolPath = "path"

func cannotApprove() string { return i18n.T("This row can't be approved here") }

// autoBlocksMsg brings a session's blocked actions, for the dialog or, with
// offer, for the note after a turn.
type autoBlocksMsg struct {
	session string
	offer   bool
	blocks  []core.AutoBlock
	err     error
}

// blocksApprovedMsg reports approvals sent to the daemon. retry are the
// commands the agent is told about.
type blocksApprovedMsg struct {
	session  string
	approved int
	hosts    []string // of approved, those about a host
	paths    []string // and those about a closed path
	retry    []string
	agents   []string // the subagents that some of retry are of
	always   bool
	err      error
}

type countdownMsg struct{}

// commandLines is a command as it is, cut to width; no space is dropped.
func commandLines(command string, width int) []string {
	return strings.Split(ansi.Hardwrap(strings.ReplaceAll(command, "\t", "    "), max(10, width), true), "\n")
}

func (m *model) loadAutoBlocks(offer bool) tea.Cmd {
	c, session := m.opts.Client, m.sessionID
	if c == nil || session == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		blocks, err := c.AutoBlocks(ctx, session)
		return autoBlocksMsg{session: session, offer: offer, blocks: blocks, err: err}
	}
}

func (m *model) applyAutoBlocks(msg autoBlocksMsg) {
	if msg.session != m.sessionID {
		return
	}
	if s := m.permPanel; s != nil && !msg.offer {
		s.blocks = msg.blocks
		if msg.err != nil {
			s.failed = i18n.T("The commands auto mode blocked cannot be listed. ") + m.errText(msg.err, "")
		}
		return
	}
	// Only a command this turn was refused, and only if all of it fits.
	// What a subagent was refused can be older than the turn.
	if msg.offer && msg.err == nil && !m.running && len(msg.blocks) > 0 {
		b, agent := msg.blocks[0], m.agentBlocked
		if i := slices.IndexFunc(msg.blocks, func(b core.AutoBlock) bool { return b.Agent != "" || b.ID == m.offeredTwice }); agent && !(b.Agent == "" && b.At.After(m.started)) {
			m.agentBlocked = false
			if i < 0 || msg.blocks[i].ID == m.offeredTwice {
				return
			}
			b = msg.blocks[i]
		}
		if b.Approvable && (b.At.After(m.started) || agent && b.Agent != "") && len(commandLines(b.Detail, m.contentWidth()-6)) <= 8 {
			m.stopped = &stoppedBlock{AutoBlock: b, before: m.blocksBefore(msg.blocks, &b)}
			if b.Tool == toolNetwork || b.Tool == toolPath {
				m.toast = "" // it says the same
			}
		}
	}
}

func (m *model) approveBlocks(blocks, retry []core.AutoBlock, always bool) tea.Cmd {
	c, session := m.opts.Client, m.sessionID
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out := blocksApprovedMsg{session: session, always: always}
		for _, b := range blocks {
			if err := c.ApproveBlock(ctx, session, b.ID, always); err != nil {
				out.err = err
				continue
			}
			out.approved++
			if b.Tool == toolNetwork {
				out.hosts = append(out.hosts, b.Detail)
			}
			if b.Tool == toolPath {
				out.paths = append(out.paths, b.Detail)
			}
			if slices.ContainsFunc(retry, func(r core.AutoBlock) bool { return r.ID == b.ID }) {
				out.retry = append(out.retry, b.Detail)
				if b.Agent != "" {
					out.agents = append(out.agents, fmt.Sprintf("%s, a subagent, in the folder %s", b.Agent, b.Dir))
				}
			}
		}
		return out
	}
}

// applyApproved tells the outcome and, when the agent is idle, lets it go on
// with the commands it may now run.
func (m *model) applyApproved(msg blocksApprovedMsg) tea.Cmd {
	if msg.session != m.sessionID {
		return nil
	}
	if msg.err != nil {
		m.history = append(m.history, m.errorLine(i18n.T("Could not approve the blocked command. ")+m.errText(msg.err, "/permissions")))
	}
	if msg.approved == 0 {
		return nil
	}
	note := i18n.N(msg.approved, "Approved %d blocked command for one retry", "Approved %d blocked commands for one retry")
	if msg.always {
		note = i18n.T("Allowed the blocked command for this session")
	}
	hosts := strings.Join(msg.hosts, ", ")
	if hosts != "" {
		note = i18n.F("Commands may connect to %s in this session", hosts)
		if msg.always {
			note = i18n.F("Commands may always connect to %s", hosts)
		}
		if more := msg.approved - len(msg.hosts); more > 0 {
			note += i18n.N(more, " · approved %d blocked command for one retry", " · approved %d blocked commands for one retry")
		}
	}
	paths := strings.Join(msg.paths, ", ")
	if paths != "" {
		said := i18n.F("Commands may use %s in this session", paths)
		if msg.always {
			said = i18n.F("Commands may always use %s · /permissions has the rule", paths)
		}
		if hosts != "" || msg.approved > len(msg.paths) {
			said += " · " + note
		}
		note = said
	}
	if len(msg.retry) > 0 && m.running {
		note += i18n.T(" · send a message when OnlyBash has finished to let it retry")
	}
	m.history = append(m.history, m.styles.dim.Render("  ⎿  "+note)+"\n\n")
	if len(msg.retry) == 0 || m.running {
		return nil
	}
	many := "once"
	if msg.always {
		many = "for the rest of this session"
	}
	commands := slices.DeleteFunc(slices.Clone(msg.retry), func(d string) bool { return slices.Contains(msg.hosts, d) || slices.Contains(msg.paths, d) })
	text := fmt.Sprintf("I allowed what auto mode had blocked, %s and exactly as written. Retry it if it is still needed:\n\n%s", many, strings.Join(commands, "\n\n"))
	if len(msg.agents) > 0 {
		slices.Sort(msg.agents)
		text += "\n\nThis was blocked for " + strings.Join(slices.Compact(msg.agents), "; ") + ". The approval holds for you and your subagents, in that folder only."
	}
	if len(commands) == 0 {
		text = ""
	}
	if paths != "" {
		text = strings.TrimSpace(fmt.Sprintf("Commands in the sandbox may use %s now. Run again what needs it.\n\n%s", paths, text))
	}
	if hosts != "" {
		text = strings.TrimSpace(fmt.Sprintf("Commands in the sandbox may connect to %s now. Run again what needs it.\n\n%s", hosts, text))
	}
	m.history = append(m.history, RenderUserTurn(&m.opts, wrapPrompt(text, flowWidth)))
	m.startTurn()
	return m.submit(text)
}

// stoppedKey answers the note after a turn: o, y or d after ctrl+x.
func (m *model) stoppedKey(key string) (tea.Cmd, bool) {
	if !m.chordX || m.stopped == nil || (key != "o" && key != "y" && key != "d") {
		return nil, false
	}
	if key == "d" {
		m.dismissStopped()
		return nil, true
	}
	if key == "y" && m.stopped.Once {
		return nil, false // no such yes is offered
	}
	b := []core.AutoBlock{m.stopped.AutoBlock}
	m.chordX, m.stopped = false, nil
	return m.approveBlocks(b, b, key == "y"), true
}

// stoppedLines is that note as it stands above the prompt.
func (m *model) stoppedLines(width int) string {
	note := m.stoppedNote(width)
	if len(note) == 0 {
		return ""
	}
	return strings.Join(note, "\n") + "\n"
}

func (m *model) stoppedNote(width int) []string {
	if m.stopped == nil || m.running {
		return nil
	}
	title, keys := i18n.T("Blocked by auto mode"), i18n.T("ctrl+x o to allow it once · ctrl+x y to always allow it in this session")
	if m.stopped.Tool == toolNetwork {
		title, keys = i18n.T("The sandbox refused a connection to"), i18n.T("ctrl+x o to allow it in this session · ctrl+x y to always allow it")
	}
	if m.stopped.Tool == toolPath {
		title, keys = i18n.T("The settings close this path to commands"), i18n.T("ctrl+x o to allow it in this session · ctrl+x y to always allow it")
		if m.stopped.Write {
			title = i18n.T("The settings close this path to commands that write")
		}
		if m.stopped.Once {
			keys = i18n.T("ctrl+x o to allow it in this session")
		}
	}
	if m.stopped.Agent != "" {
		title += i18n.F(" in the subagent %s", shownText(m.stopped.Agent))
	}
	out := []string{"  " + m.styles.yellow.Render(fitWidth(title, max(10, width-2)))}
	for _, l := range commandLines(m.stopped.Detail, width-6) {
		out = append(out, "    "+l)
	}
	if m.stopped.Dir != "" {
		out = append(out, "  "+m.styles.dim.Render(fitWidth(i18n.F("Allowed, it runs in %s", shownText(m.stopped.Dir)), max(10, width-2))))
	}
	if why := m.stopped.Why; why != "" {
		for _, l := range wrapText(shownText(why), max(10, width-4)) {
			out = append(out, "  "+m.styles.dim.Render(l))
		}
	}
	return append(out, m.keyLines(keys+i18n.T(" · ctrl+x d to dismiss"), width)...)
}

// The question's time limit.

func (s *questionSheet) counting() bool { return s != nil && !s.deadline.IsZero() }

// holdQuestion stops the countdown: the person is there.
//
//go:noinline
func (m *model) holdQuestion() tea.Cmd {
	m.question.deadline = time.Time{}
	c, id := m.opts.Client, m.question.approvalID
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.HoldQuestion(ctx, id); err != nil {
			return questionAnsweredMsg{err: err}
		}
		return nil
	}
}

func (s *questionSheet) countdown(now time.Time, say tongue) string {
	left := max(0, s.deadline.Sub(now)).Round(time.Second)
	return say.sayf(i18n.Mark("OnlyBash will automatically block this request in %d:%02d · ↑/↓ to keep it waiting"), int(left.Minutes()), int(left.Seconds())%60)
}

// closeAnswered closes a dialog whose question was settled elsewhere: in
// another terminal, or because its time ran out.
func (m *model) closeAnswered(ev *core.Event) {
	id, _ := ev.Data["approval_id"].(string)
	if m.question == nil || m.question.approvalID != id {
		return
	}
	m.markAnswered(m.question)
	if ev.Data["withdrawn"] == true {
		m.history = append(m.history, m.styles.dim.Render("  ⎿  "+shownText(m.question.questions[0].From)+i18n.T(" no longer waits for an answer"))+"\n\n")
	}
	m.question = nil
	if ev.Data["expired"] == true {
		m.history = append(m.history, m.styles.dim.Render("  ⎿  "+i18n.T("Nobody answered in time: blocked · /permissions to approve it"))+"\n\n")
	}
}

// The "Recently blocked" tab.

// blockRow is a row of the tab: an action auto mode blocked, or a refusal by
// a rule or the sandbox, which cannot be approved.
type blockRow struct {
	label, reason string
	at            time.Time
	auto          *core.AutoBlock
}

func (m *model) blockRows() []blockRow {
	var rows []blockRow
	for i := range m.permPanel.blocks {
		b := &m.permPanel.blocks[i]
		rows = append(rows, blockRow{label: toolDisplayName(b.Tool) + "(" + oneLine(b.Detail) + ")", reason: cmp.Or(refusalWords(b.Refusal), b.Reason), at: b.At, auto: b})
	}
	for _, b := range m.permBlocks {
		rows = append(rows, blockRow{label: b.label, reason: b.reason, at: b.at})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].at.After(rows[j].at) })
	return rows
}

// blockListRows is how many rows of the tab show at once.
func (m *model) blockListRows() int { return max(3, min(10, m.height/3)) }

// blockText is the selected row's whole text, and whether it can be approved:
// not when the daemon says so, nor when it does not fit the window.
func (m *model) blockText(r blockRow) (lines []string, ok bool) {
	width := m.contentWidth() - 6
	if r.auto == nil {
		return commandLines(r.label, width), false
	}
	lines = commandLines(r.auto.Detail, width)
	list := min(m.blockListRows(), len(m.blockRows())) // over it, and the whole reason under it
	room := max(3, m.height-list-11-len(wrapText(r.reason, width)))
	if len(lines) > room {
		return append(lines[:room-1:room-1], i18n.F("… %d lines not shown", len(lines)-room+1)), false
	}
	return lines, r.auto.Approvable
}

// markBlock handles r and enter on the selected row.
func (m *model) markBlock(retry bool) {
	s := m.permPanel
	rows := m.blockRows()
	if !s.focus || s.sel >= len(rows) {
		return
	}
	r := rows[s.sel]
	if _, ok := m.blockText(r); !ok {
		return
	}
	_, marked := s.approve[r.auto.ID]
	switch {
	case marked && !retry:
		delete(s.approve, r.auto.ID)
		return
	case s.approve == nil:
		s.approve = map[string]bool{}
	}
	s.approve[r.auto.ID] = retry
}

// sendApprovals applies the marks when the dialog closes.
func (m *model) sendApprovals(s *permSheet) tea.Cmd {
	var all, retry []core.AutoBlock
	for _, b := range slices.Backward(s.blocks) { // oldest first
		again, ok := s.approve[b.ID]
		if !ok {
			continue
		}
		all = append(all, b)
		if again {
			retry = append(retry, b)
		}
	}
	if len(all) == 0 {
		return nil
	}
	return m.approveBlocks(all, retry, false)
}

func (m *model) renderBlockedTab(width int, line func(string), pointer func(bool, string) string) {
	s, st := m.permPanel, m.styles
	if s.failed != "" {
		line(st.red.Render(fitWidth(s.failed, max(10, width-4))))
	}
	rows := m.blockRows()
	if len(rows) == 0 {
		line(st.dim.Render(i18n.T("No recent blocks. Tool calls OnlyBash refuses will appear here.")))
		line(st.dim.Render(i18n.T("←/→ to switch · esc to close")))
		return
	}
	line(st.dim.Render(i18n.T("Tool calls refused in this conversation, newest first.")))
	n := m.blockListRows()
	from := max(0, min(s.sel-n+1, len(rows)-n))
	for i := from; i < min(len(rows), from+n); i++ {
		r, mark := rows[i], ""
		if r.auto != nil {
			if again, ok := s.approve[r.auto.ID]; ok {
				mark = i18n.T("✔ approved")
				if again {
					mark = i18n.T("✔ approved, retry")
				}
			}
		}
		text := pointer(s.focus && s.sel == i, fitWidth(r.label, max(10, width-26)))
		if mark != "" {
			text += "  " + st.green.Render(mark)
		}
		line(text)
		if !s.focus {
			line("    " + st.dim.Render(fitWidth(r.reason, max(10, width-8))))
		}
	}
	if len(rows) > n {
		line(st.dim.Render(i18n.F("%d of %d", min(len(rows), from+n)-from, len(rows))))
	}
	if !s.focus {
		line(st.dim.Render(i18n.T("↓ to navigate · ←/→ to switch · esc to close")))
		return
	}
	r := rows[min(s.sel, len(rows)-1)]
	text, ok := m.blockText(r)
	line("")
	for _, l := range text {
		line("  " + l)
	}
	for _, l := range wrapText(r.reason, m.contentWidth()-6) {
		line("  " + st.dim.Render(l))
	}
	keys := i18n.T("r to approve and retry · enter to approve for later · ")
	if r.auto != nil && (r.auto.Tool == toolNetwork || r.auto.Tool == toolPath) {
		keys = i18n.T("r to allow it in this session and retry · enter to allow it for later · ")
	}
	if blockedRule(r) != "" {
		keys += i18n.T("a to add an allow rule · ")
	}
	if !ok {
		line("  " + cannotApprove())
		keys = ""
	} else if _, marked := s.approve[r.auto.ID]; marked {
		keys = i18n.T("enter to take back · ")
	}
	switch {
	case s.discard:
		line(st.yellow.Render(i18n.T("ctrl+c again to close and discard the approvals")))
	case len(s.approve) > 0:
		line(st.dim.Render(i18n.T("↑/↓ to navigate · ") + keys + i18n.T("esc to apply")))
	default:
		line(st.dim.Render(i18n.T("↑/↓ to navigate · ") + keys + i18n.T("esc to close")))
	}
}

// blockRule names the rule that auto mode's judge gave for a block, " · Auto
// mode: [Git Destructive]", or is "" for one of the fixed rules.
func blockRule(summary string) string {
	_, rest, ok := strings.Cut(summary, "after a model checked it ([")
	rule, _, end := strings.Cut(rest, "]")
	if !ok || !end {
		return ""
	}
	return i18n.F(" · Auto mode: [%s]", rule)
}
