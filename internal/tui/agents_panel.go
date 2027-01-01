package tui

// The agent panel under the footer and its keyboard/mouse interaction.

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
)

// Panel

// idleRow stands for the idle teammates past the first maxIdleRows.
const (
	idleRow     = -3
	maxIdleRows = 3
)

// panelRow is one row of the agent panel; index -1 is `main`.
type panelRow struct {
	entry int
	idle  int // how many an idleRow stands for
}

// panelRows lists the rows the panel shows: main, then live top-level agents
// (with failed/stopped ones lingering briefly) and whichever agent is viewed.
//
// A session opened from the agents hub is its own conversation (whether via
// `onlybash agents` or the in-chat hub): neither a `main` row (it would only
// start a new, empty session) nor a row for the opened session itself is
// listed. That way returning to a backgrounded session shows it like Claude
// Code's, not as a subagent of `main`.
func (m *model) panelRows() []panelRow {
	sessionView := m.opts.AgentHub || (m.viewEntry != nil && m.viewEntry.HubSession)
	var rows []panelRow
	if !sessionView {
		rows = append(rows, panelRow{entry: -1})
	}
	now := time.Now()
	roots := m.rootTaskIDs()
	idleShown, idle, hidden := m.idleShown(roots, now), 0, 0
	for i, e := range m.subagents {
		if e.Script && e.TaskID != m.viewKey {
			continue
		}
		if e.Dismissed && e.TaskID != m.viewKey && (e.Teammate == "" || !e.live()) {
			continue
		}
		// Only the agents of the conversation on screen: main's own
		// subagents, or the viewed hub session's.
		if !m.subagentInScope(e, roots) {
			continue
		}
		viewed := m.viewKey != "" && m.viewKey == e.TaskID
		// The selected row stays put while focused, so an agent finishing
		// between ↓ and enter cannot make the selection jump or vanish.
		show := viewed || (m.panelFocus && m.panelSelKey != "" && e.TaskID == m.panelSelKey)
		if e.Depth == 0 && e.live() {
			show = true
		}
		if e.Depth == 0 && !e.live() && (e.State == core.TaskFailed || e.State == core.TaskCancelled) &&
			!e.Finished.IsZero() && now.Sub(e.Finished) < lingerFailed {
			show = true
		}
		if e.Teammate != "" && !e.live() && !show && idleShown {
			if idle++; idle > maxIdleRows && !m.idleOpen {
				hidden++
			} else {
				show = true
			}
		}
		if show {
			rows = append(rows, panelRow{entry: i})
		}
	}
	if hidden > 0 {
		rows = append(rows, panelRow{entry: idleRow, idle: hidden})
	}
	if m.viewEntry != nil && m.viewKey != "" && m.findEntry(m.viewKey) < 0 && !sessionView {
		rows = append(rows, panelRow{entry: -2})
	}
	if len(rows) == 0 || (len(rows) == 1 && rows[0].entry == -1 && m.viewKey == "") {
		return nil
	}
	return rows
}

// idleShown reports whether idle teammates have a row: while any agent works,
// and lingerFailed longer. Afterwards they are only out of sight.
func (m *model) idleShown(roots []string, now time.Time) bool {
	for _, e := range m.subagents {
		if m.subagentInScope(e, roots) && (e.live() || e.Teammate != "" && now.Sub(e.Finished) < lingerFailed) {
			return true
		}
	}
	return false
}

// subagentInScope reports whether e is a descendant of one of roots (the
// tasks of the conversation on screen). Rows the event stream reported
// without a parent (or from an older snapshot) belong to the main view.
func (m *model) subagentInScope(e subagentEntry, roots []string) bool {
	sessionView := m.viewEntry != nil && m.viewEntry.HubSession
	if e.ParentTaskID == "" {
		return !sessionView
	}
	if len(roots) == 0 {
		return !sessionView
	}
	parent := func(id string) string {
		for _, x := range m.subagents {
			if x.TaskID == id {
				return x.ParentTaskID
			}
		}
		return ""
	}
	for p, depth := e.ParentTaskID, 0; p != "" && depth < maxTreeDepth; depth++ {
		for _, r := range roots {
			if p == r {
				return true
			}
		}
		p = parent(p)
	}
	return false
}

// findEntry returns the index of the entry with task id key, or -1.
//
//go:noinline
func (m *model) findEntry(key string) int {
	for i, e := range m.subagents {
		if e.TaskID == key {
			return i
		}
	}
	return -1
}

// rowEntry resolves a panel row to its entry (nil for main).
//
//go:noinline
func (m *model) rowEntry(r panelRow) *subagentEntry {
	switch {
	case r.entry >= 0 && r.entry < len(m.subagents):
		e := m.subagents[r.entry]
		return &e
	case r.entry == -2 && m.viewEntry != nil:
		e := *m.viewEntry
		return &e
	}
	return nil
}

// viewedEntry is the entry whose transcript is on screen, if any.
//
//go:noinline
func (m *model) viewedEntry() *subagentEntry {
	if m.viewKey == "" {
		return nil
	}
	if i := m.findEntry(m.viewKey); i >= 0 {
		e := m.subagents[i]
		return &e
	}
	if m.viewEntry != nil {
		e := *m.viewEntry
		return &e
	}
	return nil
}

// selectRow moves the panel selection and remembers which agent it is on.
func (m *model) selectRow(i int) {
	m.panelSel = i
	m.panelSelKey = ""
	rows := m.panelRows()
	if i >= 0 && i < len(rows) {
		if e := m.rowEntry(rows[i]); e != nil {
			m.panelSelKey = e.TaskID
		}
	}
}

func (m *model) clampPanel() {
	rows := m.panelRows()
	if m.panelSelKey != "" {
		for i, r := range rows {
			if e := m.rowEntry(r); e != nil && e.TaskID == m.panelSelKey {
				m.panelSel = i
				return
			}
		}
	}
	n := len(rows)
	if n == 0 {
		m.panelFocus = false
		m.panelSel = 0
		return
	}
	if m.panelSel >= n {
		m.panelSel = n - 1
	}
	if m.panelSel < 0 {
		m.panelSel = 0
	}
}

// panelHint is the contextual hint that replaces the status line while the
// panel has focus (verbatim from the reference).
func (m *model) panelHint() string {
	rows := m.panelRows()
	if m.panelSel < 0 || m.panelSel >= len(rows) {
		return i18n.T("↑/↓ to select")
	}
	r := rows[m.panelSel]
	if r.entry == idleRow {
		return i18n.T("↑/↓ to select · enter to expand")
	}
	e := m.rowEntry(r)
	if e == nil {
		if m.viewKey == "" {
			return i18n.T("↑/↓ to select")
		}
		return i18n.T("↑/↓ to select · enter to view")
	}
	if m.viewKey != "" && (e.TaskID == m.viewKey || r.entry == -2) {
		return i18n.T("↑/↓ to select · ctrl+x ctrl+k to stop all agents")
	}
	if e.live() {
		return i18n.T("enter to view · x to stop")
	}
	return i18n.T("enter to view · x to dismiss")
}

// rowsTick says that only a clock moves the time in the rows: an agent is at
// work, and nothing else draws the screen again. A screen reader is not told.
func (m *model) rowsTick() bool {
	return m.opts.ScreenReader == "" && !m.animationVisible() && slices.ContainsFunc(m.panelRows(), func(r panelRow) bool {
		e := m.rowEntry(r)
		return e != nil && e.live()
	})
}

// renderAgentPanel renders the panel rows and their clickable spans (line
// numbers relative to the first panel row).
func (m *model) renderAgentPanel(width int) (string, []footerSpan) {
	rows := m.panelRows()
	if len(rows) == 0 {
		return "", nil
	}
	st := m.styles
	now := time.Now()
	if width <= 0 {
		width = 80
	}
	// Window the agent rows around the selection so the panel stays compact
	// with many agents; main, when listed, is always first.
	head := 0
	if rows[0].entry == -1 {
		head = 1
	}
	agents := rows[head:]
	start := 0
	if len(agents) > maxPanelAgents {
		sel := m.panelSel - head
		if sel >= maxPanelAgents {
			start = sel - maxPanelAgents + 1
		}
		if start+maxPanelAgents > len(agents) {
			start = len(agents) - maxPanelAgents
		}
	}
	end := len(agents)
	if end-start > maxPanelAgents {
		end = start + maxPanelAgents
	}
	visible := append(append([]panelRow{}, rows[:head]...), agents[start:end]...)
	indexOf := func(k int) int {
		if k < head {
			return k
		}
		return start + k
	}

	var b textBuilder
	var spans []footerSpan
	for k, r := range visible {
		ri := indexOf(k)
		selected := m.panelFocus && ri == m.panelSel
		e := m.rowEntry(r)
		viewed := (e == nil && r.entry != idleRow && m.viewKey == "") || (e != nil && m.viewKey != "" && (e.TaskID == m.viewKey || r.entry == -2))
		marker := "◯"
		if viewed {
			marker = "●"
		}
		pointer := "  "
		if selected {
			pointer = "❯ "
		}
		var left, right string
		if r.entry == idleRow {
			left = marker + " " + i18n.F("%d idle agents", r.idle)
		} else if e == nil {
			left = marker + " main"
		} else {
			left = marker + " " + e.displayName() + "  " + e.label()
			right = shortDuration(e.elapsed(now))
			if e.Tokens > 0 {
				right += " · ↓ " + i18n.F("%s tokens", humanTokens(e.Tokens))
			}
		}
		// Fit: the label truncates first, the metrics column stays put.
		avail := width - lipgloss.Width(pointer) - 1
		if right != "" {
			avail -= lipgloss.Width(right) + 2
		}
		left = fitWidth(left, avail)
		line := left
		if right != "" {
			gap := width - 1 - lipgloss.Width(pointer) - lipgloss.Width(left) - lipgloss.Width(right)
			if gap < 2 {
				gap = 2
			}
			line = left + strings.Repeat(" ", gap) + right
		}
		plainLine := pointer + line
		switch {
		case st.plain:
			b.WriteString(plainLine)
		case selected:
			b.WriteString(st.accent.Render("❯ ") + st.accent.lipgloss().Bold(true).Render(line))
		case viewed:
			b.WriteString(pointer + st.bold.Render(line))
		case e != nil && e.State == core.TaskFailed:
			b.WriteString(pointer + st.red.Render(line))
		case e != nil && e.State == core.TaskCancelled:
			b.WriteString(pointer + st.yellow.Render(line))
		default:
			// The definition's colour is on the mark and the name.
			name := ""
			if e != nil && agentColour(e.Color) != "" {
				name = marker + " " + e.displayName()
			}
			if rest, ok := strings.CutPrefix(line, name); ok && name != "" {
				b.WriteString(pointer + coloured(agentColour(e.Color), "").Render(name) + st.dim.Render(rest))
			} else {
				b.WriteString(pointer + st.dim.Render(line))
			}
		}
		b.WriteString("\n")
		spans = append(spans, footerSpan{Line: k, Col: 0, End: lipgloss.Width(plainLine), Index: ri})
	}
	if hidden := len(agents) - (end - start); hidden > 0 {
		more := i18n.F("  … +%d more", hidden)
		b.WriteString(st.dim.Render(more) + "\n")
	}
	return b.String(), spans
}

// agentColours are the colours an agent file may name, for dark themes, light
// ones, those with the terminal's own colours, and the dark and the light one
// with high contrast.
var agentColours = map[string][5]string{
	"red": {"203", "160", "1", "210", "124"}, "blue": {"75", "25", "4", "117", "18"},
	"green": {"42", "28", "2", "120", "22"}, "yellow": {"220", "94", "3", "226", "58"},
	"purple": {"141", "91", "5", "183", "54"}, "orange": {"208", "130", "3", "215", "52"},
	"pink": {"205", "126", "13", "219", "90"}, "cyan": {"44", "23", "6", "123", "23"},
}

// agentColour is the colour of name in the active theme, "" for none.
func agentColour(name string) string {
	return ofTheme(agentColours[name])
}

func ofTheme(c [5]string) string {
	theme := themeName()
	switch {
	case strings.HasSuffix(theme, "-ansi"):
		return c[2]
	case theme == "dark-contrast":
		return c[3]
	case theme == "light-contrast":
		return c[4]
	case strings.HasPrefix(theme, "light"):
		return c[1]
	}
	return c[0]
}

// fitWidth truncates s to at most w display cells, ending in "…".
func fitWidth(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if s = flatRow(s); lipgloss.Width(s) <= w {
		return s
	}
	var b textBuilder
	used := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if used+rw > w-1 {
			break
		}
		b.WriteRune(r)
		used += rw
	}
	return b.String() + "…"
}

// footerSpan records where a clickable region sits on one rendered line.
type footerSpan struct {
	Line int
	Col  int
	End  int
	// Index is the panel row this span selects; -1 means the agent hub.
	Index int
}

// noHit is returned by hitTestFooter when nothing matched.
const noHit = -2

func hitTestFooter(spans []footerSpan, y, x int) int {
	for _, s := range spans {
		if s.Line == y && x >= s.Col && x <= s.End {
			return s.Index
		}
	}
	return noHit
}

// shiftSpans offsets relative spans to absolute view lines.
func shiftSpans(spans []footerSpan, by int) []footerSpan {
	out := make([]footerSpan, len(spans))
	for i, s := range spans {
		s.Line += by
		out[i] = s
	}
	return out
}

// handleMouse routes clicks: a panel row views that agent, the `← N agents`
// segment opens the agent hub.
func (m *model) handleMouse(msg tea.MouseMsg) (*model, tea.Cmd) {
	if !tea.MouseEvent(msg).IsWheel() && envvar.Truthy(envvar.DisableMouseClicks) {
		return m, nil
	}
	if m.sel != nil && m.sel.dragging { // also over the panel beside it
		cmd, _ := m.selectMouse(msg)
		return m, cmd
	}
	if cmd, ok := m.sideMouse(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.selectMouse(msg); ok {
		return m, cmd
	}
	// The TUI owns the screen (alternate screen, mouse reporting), so the
	// terminal's own scrollback cannot move the conversation: the wheel
	// scrolls it here.
	if msg.Action == tea.MouseActionPress {
		if m.slideWheel(msg) {
			return m, nil
		}
		if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
			if cmd, ok := m.wheelList(msg); ok {
				return m, cmd
			}
		}
		if m.overlay != nil && msg.Button != tea.MouseButtonLeft {
			return m, nil
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			m.scrollBy(m.wheelLines())
			return m, nil
		case tea.MouseButtonWheelDown:
			m.scrollBy(-m.wheelLines())
			return m, nil
		}
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	rows, spans := m.hitRows()
	idx := hitTestFooter(spans, msg.Y, msg.X)
	switch {
	case idx == noHit:
		return m, m.clickBelow(rows, msg)
	case idx == -1:
		return m, m.openAgentHub()
	default:
		m.selectRow(idx)
		cmd := m.viewRow(idx)
		return m, cmd
	}
}

// ---------------------------------------------------------------------------
// Keys

// handlePanelKey handles a key while the panel has focus. ok=false means the
// key was not consumed and focus returned to the prompt.
func (m *model) handlePanelKey(key string) (tea.Cmd, bool) {
	rows := m.panelRows()
	if len(rows) == 0 {
		m.panelFocus = false
		return nil, false
	}
	if m.chordX {
		m.chordX = false
		if key == "ctrl+k" {
			return m.stopAll(), true
		}
	}
	switch key {
	case "up":
		if m.panelSel == 0 {
			m.panelFocus = false
		} else {
			m.selectRow(m.panelSel - 1)
		}
		return nil, true
	case "down":
		if m.panelSel < len(rows)-1 {
			m.selectRow(m.panelSel + 1)
		}
		return nil, true
	case "enter":
		cmd := m.viewRow(m.panelSel)
		return cmd, true
	case "esc":
		if m.idleOpen {
			m.idleOpen = false
			m.clampPanel()
			return nil, true
		}
		m.panelFocus = false
		return nil, true
	case "ctrl+x":
		m.startChord()
		return nil, true
	case "x":
		e := m.rowEntry(rows[m.panelSel])
		if e == nil || (m.viewKey != "" && e.TaskID == m.viewKey) {
			// On main or the viewed agent, x types into the prompt.
			m.panelFocus = false
			return nil, false
		}
		if e.live() {
			return m.stopAgent(*e), true
		}
		if i := m.findEntry(e.TaskID); i >= 0 {
			m.subagents[i].Dismissed = true
		}
		m.panelSelKey = ""
		m.clampPanel()
		return nil, true
	}
	m.panelFocus = false
	return nil, false
}

// viewRow switches the transcript area to the agent on panel row idx.
func (m *model) viewRow(idx int) tea.Cmd {
	rows := m.panelRows()
	if idx < 0 || idx >= len(rows) {
		return nil
	}
	if rows[idx].entry == idleRow {
		m.idleOpen = true
		return nil
	}
	e := m.rowEntry(rows[idx])
	if e == nil {
		m.viewMain()
		return nil
	}
	if rows[idx].entry == -2 {
		return nil // already viewed
	}
	return m.viewAgent(*e)
}

// viewMain returns to the main conversation.
func (m *model) viewMain() {
	m.leaveViewGoal()
	m.restoreMainPermission()
	m.viewKey = ""
	m.viewEntry = nil
	m.view = nil
	m.scroll = 0
	m.panelFocus = false
	m.selectRow(0)
	m.syncPlaceholder()
}

// viewAgent shows an agent's session transcript in place of main's.
func (m *model) viewAgent(e subagentEntry) tea.Cmd {
	if m.viewedSessionID() != e.SessionID || e.SessionID == "" {
		m.leaveViewGoal()
	}
	m.viewKey = e.TaskID
	if m.viewKey == "" {
		m.viewKey = "session:" + e.SessionID
	}
	m.viewEntry = &e
	m.view = &agentView{loading: true}
	m.scroll = 0
	m.panelFocus = false
	m.overlay = nil
	m.syncPlaceholder()
	// Keep the selection on the viewed row, as the reference does.
	for i, r := range m.panelRows() {
		if x := m.rowEntry(r); x != nil && x.TaskID == e.TaskID {
			m.selectRow(i)
		}
	}
	return tea.Batch(m.loadView(), m.ensurePolling(), m.loadViewPermission(e.SessionID))
}

// syncPlaceholder sets the prompt placeholder for the current view.
func (m *model) syncPlaceholder() {
	if e := m.viewedEntry(); e != nil {
		m.input.Placeholder = i18n.F("Message @%s…", e.displayName())
		return
	}
	m.input.Placeholder = defaultPlaceholder
}

// agentActionMsg reports the result of a stop or send.
type agentActionMsg struct {
	_       [0]func()
	key     string
	resumed string
	err     error
	what    string
}

// stopAgent cancels an agent's active task.
func (m *model) stopAgent(e subagentEntry) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	m.stopRequested[e.TaskID] = true
	task := e.activeTask()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		return agentActionMsg{key: e.TaskID, what: "stop", err: c.CancelTask(ctx, task)}
	}
}

// stopAll cancels every live agent (ctrl+x ctrl+k).
func (m *model) stopAll() tea.Cmd {
	var cmds []tea.Cmd
	for _, e := range m.subagents {
		if e.live() {
			cmds = append(cmds, m.stopAgent(e))
		}
	}
	return tea.Batch(cmds...)
}

// postToAgentTurn hands a prompt typed while a subagent is working to its
// running turn, which reads it at the next tool boundary — exactly as the
// main conversation does (postToTurn). The prompt shows in the agent view at
// once and rejoins the input if the child turn ends before taking it (409).
func (m *model) postToAgentTurn(sessionID, text string) tea.Cmd {
	c := m.opts.Client
	if c == nil || sessionID == "" || strings.TrimSpace(text) == "" {
		return nil
	}
	id := m.nextPostID()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ok, err := c.PostMessage(ctx, sessionID, "", id, text)
		if err != nil || !ok {
			// No turn is running there after all: send it as a follow-up.
			return agentFollowUpMsg{sessionID: sessionID, text: text}
		}
		// Posted: show it under the child's conversation as queued until its
		// user.message event marks it read (parity with main).
		return agentPostedMsg{sessionID: sessionID, id: id, text: text}
	}
}

// agentPostedMsg confirms a prompt was queued on the viewed agent's turn.
type agentPostedMsg struct{ sessionID, id, text string }

// agentFollowUpMsg is a message the viewed subagent's turn could not take
// mid-run; it becomes a follow-up task.
type agentFollowUpMsg struct{ sessionID, text string }

// sendToAgent continues the viewed agent's session with a follow-up, which
// resumes it with its full history.
func (m *model) sendToAgent(e subagentEntry, text string) tea.Cmd {
	o := m.opts
	if e.Directory != "" {
		o.Workspace = e.Directory
	}
	if m.findEntry(e.TaskID) >= 0 && !e.HubSession {
		o.SavedEffort = nil // a subagent: its own level or the session's, not a saved one
	} else if e.Model != "" {
		o.Model = e.Model
	}
	c, meta := o.Client, taskMetadata(&o)
	if c == nil || e.AgentID == "" {
		return nil
	}
	submit := client.TaskSubmit{Input: text, SessionID: e.SessionID, Metadata: meta}
	if m.findEntry(e.TaskID) < 0 {
		// A session opened from the hub runs its follow-ups with the
		// conversation's execution settings, as the hub's own reply does.
		execution := o.turnExecution()
		submit.Execution = &execution
	}
	hub, own := m.findEntry(e.TaskID) < 0, m.ownFlags()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if hub {
			flags, err := keptBy(ctx, &o, c, e.SessionID, own)
			if err != nil {
				return agentActionMsg{key: e.TaskID, what: "send", err: err}
			}
			putFlags(meta, flags)
		}
		ref, err := c.SubmitTask(ctx, e.AgentID, submit, "")
		if err != nil {
			return agentActionMsg{key: e.TaskID, what: "send", err: err}
		}
		return agentActionMsg{key: e.TaskID, what: "send", resumed: ref.TaskID}
	}
}

// agentActionFailed says what did not happen, before errText's reason.
var agentActionFailed = map[string]string{
	"stop":       i18n.Mark("Could not stop the agent. "),
	"send":       i18n.Mark("Your message was not sent. "),
	"reply":      i18n.Mark("Your reply was not sent. "),
	"delete":     i18n.Mark("The session is not deleted. "),
	"start":      i18n.Mark("The session did not start. "),
	"rename":     i18n.Mark("The new name is not saved. "),
	"pin":        i18n.Mark("The pin is not saved. "),
	"clear goal": i18n.Mark("The goal is not cleared. "),
}

// applyAgentAction folds a stop/send result into the model.
func (m *model) applyAgentAction(msg agentActionMsg) tea.Cmd {
	if msg.err != nil {
		delete(m.stopRequested, msg.key)
		if msg.what == "pin" {
			delete(m.hubPreferences.pinned, msg.key)
			if m.overlay != nil {
				delete(m.overlay.pinned, msg.key)
			}
		}
		if msg.what == "delete" {
			// The session is still there: show its hub row again.
			delete(m.hubPreferences.removed, msg.key)
			if m.overlay != nil {
				delete(m.overlay.removed, msg.key)
			}
		}
		text := i18n.Look(agentActionFailed[msg.what]) + m.errText(msg.err, "")
		switch {
		case m.overlay != nil: // the hub covers the conversation
			m.overlay.failed = text
		case m.viewKey != "":
			m.goalViewNote(m.errorLine(text))
		default:
			m.history = append(m.history, m.errorLine(text))
		}
		return nil
	}
	if msg.what == "send" {
		var e *subagentEntry
		if i := m.findEntry(msg.key); i >= 0 {
			e = &m.subagents[i]
		} else if m.viewEntry != nil && m.viewKey == msg.key {
			// A session opened from the hub is not a subagent row: mark the
			// viewed entry live so polling reloads its transcript until the
			// follow-up finishes (see agentViewMsg).
			e = m.viewEntry
		}
		if e != nil {
			e.Resumed = msg.resumed
			e.ResumedAt = time.Now()
			e.State = core.TaskRunning
			e.Finished = time.Time{}
			e.Activity = ""
			m.history = append(m.history, m.styles.dim.Render("● "+i18n.F("Agent %q was resumed by the user", cmp.Or(e.Teammate, e.Brief)))+"\n\n")
		}
		return tea.Batch(m.ensurePolling(), m.loadView())
	}
	return m.ensurePolling()
}
