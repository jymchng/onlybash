package tui

// Agent UX: the agent panel under the footer, the in-place agent view and
// the agent hub. The interaction model follows the observed
// Claude Code behaviour recorded in research/claude-code-agent-ux:
//
//   - A panel below the status line lists `main` plus every live subagent.
//     ● marks the agent whose transcript is on screen, ◯ the others.
//   - ↓ on an empty prompt focuses the panel; ↑/↓ select, enter views,
//     x stops (or dismisses a finished row), esc returns focus to the prompt.
//   - Viewing an agent swaps the transcript area for that agent's session,
//     titles the prompt rule with its description and sends typed text to it.
//   - Background completions are announced in the main transcript.
//
// Every value shown is read from the Agent API: tasks, their events and the
// child sessions' transcripts. Nothing here is decorative.

// Agent state: the subagent entry model, the API poll loop that keeps it
// current, and the lifecycle transitions announced in the main transcript.

import (
	"context"
	"fmt"
	"net/http"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

const (
	// agentPollInterval paces API polling while agents are live. It is slow
	// enough to stay cheap and fast enough that the panel feels live.
	agentPollInterval = 1200 * time.Millisecond
	// maxPanelAgents caps the agent rows shown at once; the rest scroll with
	// the selection and are summarised as "… +N more".
	maxPanelAgents = 6
	// lingerFailed is how long failed or stopped rows stay in the panel.
	lingerFailed = 30 * time.Second
	// maxTreeDepth bounds the recursive child walk (matches the server's
	// delegation depth cap).
	maxTreeDepth = 4
)

// subagentEntry is one delegated child task as the TUI knows it.
type subagentEntry struct {
	_         [0]func()
	Directory string // originating project for a session opened from the hub
	// HubSession marks a conversation opened from the agents hub: it is its
	// own session, not a subagent of "main", so the view shows "› Session
	// <id>" (not "› From main") and the panel does not list a "main" row.
	HubSession   bool
	TaskID       string
	ParentTaskID string
	AgentID      string
	Name         string
	Title        string // of a HubSession, "" without one
	Teammate     string // the name of one that stays (card #416)
	SessionID    string
	// Model and Provider are the session's stored model and provider (its
	// /model choice), when the server reported them. A subagent's Model is
	// the one it was started on.
	Model       string
	Provider    string
	State       core.TaskState
	Brief       string // description, or the first line of the input
	Input       string
	Error       string
	Background  bool
	Color       string // of its definition
	Depth       int    // 0 = direct child of a main-conversation turn
	Descendants int
	Created     time.Time
	Started     time.Time
	Finished    time.Time

	// Live activity, accumulated from the child's event stream.
	Activity string
	Tokens   int64
	costs    map[string]float64 // by task: see noteCost
	ToolUses int
	lastSeq  int64
	seqTask  string
	// Asking is the agent's open question.asked event (a permission
	// prompt) until its question.answered arrives.
	Asking *core.Event
	retry  *retryWait // it waits to ask the model again

	// Resumed is the task id of a follow-up the operator sent from the agent
	// view; while set, the row is live again.
	Resumed    string
	ResumedAt  time.Time
	resumeDone bool
	Dismissed  bool
	Script     bool // works for a workflow script: /workflows shows it
}

//go:noinline
func (e subagentEntry) live() bool {
	if e.TaskID == "" && e.SessionID != "" && e.State == "" {
		return e.Resumed != ""
	}
	return !e.State.Terminal() || e.Resumed != ""
}

// activeTask is the task whose events describe the agent right now.
func (e subagentEntry) activeTask() string {
	if e.Resumed != "" {
		return e.Resumed
	}
	return e.TaskID
}

// elapsed is the wall time the agent has run (or ran).
func (e subagentEntry) elapsed(now time.Time) time.Duration {
	start := e.Started
	// A resumed agent times its current follow-up, not its first run.
	if !e.ResumedAt.IsZero() && (e.Resumed != "" || e.Finished.After(e.ResumedAt)) {
		start = e.ResumedAt
	}
	if start.IsZero() {
		start = e.Created
	}
	if start.IsZero() {
		return 0
	}
	end := now
	if !e.live() && !e.Finished.IsZero() {
		end = e.Finished
	}
	if end.Before(start) {
		return 0
	}
	return end.Sub(start)
}

// label is what a panel row says the agent is doing.
func (e subagentEntry) label() string {
	l := e.Brief
	if e.live() && e.Activity != "" {
		l = e.Activity
	}
	if e.live() && e.retry != nil {
		l = e.retry.line(time.Now())
	}
	if e.Teammate != "" && !e.live() {
		l = i18n.T("Idle · ") + e.Brief
	}
	if e.State == core.TaskFailed && e.Error != "" && !e.live() {
		l = i18n.T("Failed: ") + previewOneLine(e.Error)
	}
	if e.State == core.TaskCancelled && !e.live() {
		l = i18n.T("Stopped · ") + e.Brief
	}
	if e.Descendants > 0 {
		l += fmt.Sprintf(" (+%d)", e.Descendants)
	}
	return l
}

func (e subagentEntry) displayName() string {
	if e.Teammate != "" {
		return e.Teammate
	}
	if e.Name != "" {
		return e.Name
	}
	return e.AgentID
}

// entryFromTask builds an entry from an API task.
func entryFromTask(t *core.Task, depth int) subagentEntry {
	e := subagentEntry{
		TaskID:       t.ID,
		ParentTaskID: t.ParentTaskID,
		AgentID:      t.AgentID,
		SessionID:    t.SessionID,
		State:        t.State,
		Input:        t.Input,
		Brief:        previewOneLine(typedPrompt(t.Input)),
		Error:        t.Error,
		Depth:        depth,
		Created:      t.CreatedAt,
	}
	if d := t.Metadata["description"]; d != "" {
		e.Brief = d
	}
	e.Background, e.Teammate = t.Metadata["background"] == "true", t.Metadata["teammate"]
	e.Model, e.Color, e.Script = t.Metadata["model"], t.Metadata["color"], t.Metadata["workflow_script"] != ""
	if t.StartedAt != nil {
		e.Started = *t.StartedAt
	}
	if t.FinishedAt != nil {
		e.Finished = *t.FinishedAt
	}
	return e
}

// carry copies client-side state from the previous snapshot of an entry.
func (e *subagentEntry) carry(p subagentEntry) {
	e.Activity, e.Tokens, e.ToolUses = p.Activity, p.Tokens, p.ToolUses
	e.lastSeq, e.seqTask = p.lastSeq, p.seqTask
	e.Asking, e.retry, e.costs = p.Asking, p.retry, p.costs
	e.Resumed, e.ResumedAt, e.Dismissed = p.Resumed, p.ResumedAt, p.Dismissed
	if e.Name == "" {
		e.Name = p.Name
	}
	if p.Background {
		e.Background = true
	}
}

// absorbEvents folds a child's events into its live activity.
func (e *subagentEntry) absorbEvents(task string, evs []*core.Event) {
	if e.seqTask != task {
		e.seqTask, e.lastSeq = task, 0
	}
	for _, ev := range evs {
		if ev.Seq > e.lastSeq {
			e.lastSeq = ev.Seq
		}
		e.noteCost(task, ev)
		if ev.Type == "model.retry" {
			e.retry = newRetryWait(ev, ev.At)
		} else {
			e.retry = nil
		}
		switch ev.Type {
		case "tool.start":
			name, _ := ev.Data["tool"].(string)
			e.ToolUses++
			act := toolDisplayName(name)
			if p := toolPreview(name, ev.Data); p != "" {
				act += "(" + p + ")"
			}
			e.Activity = act
		case "model.delta":
			// Keep the last activity; streaming text is not an activity.
		case "question.asked":
			e.Asking = ev
		case "question.answered":
			e.Asking = nil
		}
		if n, ok := ev.Data["used_tokens"].(float64); ok && int64(n) > e.Tokens {
			e.Tokens = int64(n)
		}
		if n, ok := ev.Data["tokens"].(float64); ok && int64(n) > e.Tokens {
			e.Tokens = int64(n)
		}
	}
}

// ---------------------------------------------------------------------------
// Loading and polling

// subagentsLoadedMsg carries a fresh snapshot of the agent tree.
type subagentsLoadedMsg struct {
	conv    int // model.conv when it was asked for
	entries []subagentEntry
	names   map[string]string
	err     error
}

// agentPollMsg paces the fallback poll loop (servers without push events
// and the reconciliation safety poll while anything is live).
type agentPollMsg struct{}

func agentPollTick() tea.Cmd {
	return tea.Tick(agentPollInterval, func(time.Time) tea.Msg { return agentPollMsg{} })
}

// notifyPollEvery is the slow reconciliation poll while a notification stream
// is active: push notifications drive most refreshes, and this catches a
// dropped connection or missed change.
const notifyPollEvery = 15 * time.Second

// notifyTickMsg paces the reconciliation poll on the push path.
type notifyTickMsg struct{}

func notifyPollTick() tea.Cmd {
	return tea.Tick(notifyPollEvery, func(time.Time) tea.Msg { return notifyTickMsg{} })
}

// rootTaskIDs are the tasks whose children are tracked: the main
// conversation's, or — while a session opened from the agents hub is on
// screen — that session's tasks, so its subagents show in the panel just as
// main's do.
func (m *model) rootTaskIDs() []string {
	if e := m.viewedEntry(); e != nil && e.HubSession {
		var ids []string
		if m.view != nil && m.view.replay != nil {
			for _, id := range m.view.replay.order {
				ids = append(ids, id)
			}
		}
		if e.TaskID != "" && !containsString(ids, e.TaskID) {
			ids = append(ids, e.TaskID)
		}
		if len(ids) > 6 {
			ids = ids[len(ids)-6:]
		}
		return ids
	}
	roots := append([]string{}, m.rootTasks...)
	if len(roots) == 0 {
		if m.taskID != "" {
			roots = append(roots, m.taskID)
		} else if m.lastTaskID != "" {
			roots = append(roots, m.lastTaskID)
		}
	}
	if len(roots) > 6 {
		roots = roots[len(roots)-6:]
	}
	for _, e := range m.subagents { // a teammate stays, however long ago it was started
		if e.Teammate != "" && e.Depth == 0 && e.ParentTaskID != "" && !containsString(roots, e.ParentTaskID) {
			roots = append(roots, e.ParentTaskID)
		}
	}
	return roots
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// loadSubagents fetches the agent tree under the tracked roots. It runs off
// the UI goroutine on snapshots, so it never touches model state.
func (m *model) loadSubagents() tea.Cmd {
	c := m.opts.Client
	roots := m.rootTaskIDs()
	if c == nil || len(roots) == 0 {
		return nil
	}
	if m.loading {
		m.loadLate = true
		return nil
	}
	m.loading = true
	conv := m.conv
	prev := make(map[string]subagentEntry, len(m.subagents))
	for _, e := range m.subagents {
		prev[e.TaskID] = e
	}
	names := make(map[string]string, len(m.agentNames))
	for k, v := range m.agentNames {
		names[k] = v
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		entries, err := fetchAgentTree(ctx, c, roots, prev, names)
		return subagentsLoadedMsg{conv: conv, entries: entries, names: names, err: err}
	}
}

// fetchAgentTree walks the delegation tree depth-first so nested children
// follow their parent, and refreshes live activity from each child's events.
func fetchAgentTree(ctx context.Context, c *client.Client, roots []string, prev map[string]subagentEntry, names map[string]string) ([]subagentEntry, error) {
	var out []subagentEntry
	var firstErr error
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		if depth >= maxTreeDepth {
			return
		}
		kids, err := c.Subagents(ctx, parent)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return
		}
		all := kids
		kids, later := foldTeammates(kids)
		for _, t := range kids {
			e := entryFromTask(t, depth)
			if p, ok := prev[t.ID]; ok {
				e.carry(p)
			}
			for _, k := range all { // a teammate has a task for each turn
				if k.ID == t.ID || e.Teammate != "" && k.SessionID == t.SessionID {
					e.ended(k)
				}
			}
			if n := later[t.ID]; n != nil && !e.ResumedAt.After(n.CreatedAt) {
				// The turn is read below like one the person asked for.
				e.Resumed, e.ResumedAt = n.ID, n.CreatedAt
			}
			if n, ok := names[t.AgentID]; ok {
				e.Name = n
			} else if ag, err := c.GetAgent(ctx, t.AgentID); err == nil {
				names[t.AgentID] = ag.Name
				e.Name = ag.Name
			}
			if e.Resumed != "" {
				if rt, err := c.GetTask(ctx, e.Resumed); err == nil {
					e.State = rt.State
					e.ended(rt)
					if rt.State.Terminal() {
						e.Resumed, e.resumeDone = "", true
						if rt.FinishedAt != nil {
							e.Finished = *rt.FinishedAt
						}
						e.Error = rt.Error
					} else {
						e.Finished = time.Time{}
					}
				}
			}
			// Live agents are scanned every poll; finished ones once, so the
			// token count is known without re-reading their history.
			task := e.activeTask()
			if e.live() || e.lastSeq == 0 || e.seqTask != task {
				after := e.lastSeq
				if e.seqTask != task {
					after = 0
				}
				if evs, err := c.Events(ctx, task, after); err == nil {
					e.absorbEvents(task, evs)
				}
			}
			idx := len(out)
			out = append(out, e)
			walk(t.ID, depth+1)
			out[idx].Descendants = len(out) - idx - 1
		}
	}
	for _, r := range roots {
		walk(r, 0)
	}
	return out, firstErr
}

// foldTeammates leaves one task for each teammate, its first, which names the
// row from then on; later has the newest turn of those with several.
func foldTeammates(kids []*core.Task) (rows []*core.Task, later map[string]*core.Task) {
	first := map[string]*core.Task{}
	later = map[string]*core.Task{}
	for _, t := range kids {
		f := first[t.SessionID]
		if t.Metadata["teammate"] == "" || t.SessionID == "" || f == nil {
			first[t.SessionID] = t
			rows = append(rows, t)
		} else if n := later[f.ID]; n == nil || t.CreatedAt.After(n.CreatedAt) {
			later[f.ID] = t
		}
	}
	return rows, later
}

// ensurePolling starts the poll loop if it is not already running.
func (m *model) ensurePolling() tea.Cmd {
	if m.polling {
		return nil
	}
	m.polling = true
	// When push notifications are open, only the slow reconciliation tick
	// runs; otherwise the legacy 1.2s poll drives refreshes.
	if m.notes != nil && m.notes.Status == http.StatusOK {
		return notifyPollTick()
	}
	return agentPollTick()
}

// needsPolling reports whether anything on screen can still change.
func (m *model) needsPolling() bool {
	if r := m.keptGoal(); m.running || m.viewKey != "" || m.overlay != nil || r != nil && r.Status != core.GoalPaused {
		return true
	}
	for _, e := range m.subagents {
		if e.live() {
			return true
		}
	}
	return agentsStarting(m, time.Now())
}

// mergeSubagents applies a snapshot, announcing agents that finished. A stale
// snapshot (issued before a newer one landed) never regresses live activity.
func (m *model) mergeSubagents(fresh []subagentEntry) {
	now := time.Now()
	index := make(map[string]int, len(m.subagents))
	for i, e := range m.subagents {
		index[e.TaskID] = i
	}
	seen := make(map[string]bool, len(fresh))
	merged := make([]subagentEntry, 0, len(fresh)+len(m.subagents))
	for _, e := range fresh {
		seen[e.TaskID] = true
		if i, ok := index[e.TaskID]; ok {
			old := m.subagents[i]
			if old.seqTask == e.seqTask && old.lastSeq > e.lastSeq {
				e.Activity, e.Tokens, e.ToolUses, e.retry = old.Activity, old.Tokens, old.ToolUses, old.retry
				e.lastSeq = old.lastSeq
				for task, usd := range old.costs {
					e.paid(task, usd)
				}
			}
			// A follow-up sent after this snapshot was requested stays live.
			if old.Resumed != "" && e.Resumed == "" && !e.resumeDone {
				e.Resumed, e.ResumedAt, e.State, e.Finished = old.Resumed, old.ResumedAt, old.State, time.Time{}
			}
			e.Dismissed = e.Dismissed || old.Dismissed
			if old.Background {
				e.Background = true
			}
			m.noteTransition(old, e, now)
		}
		e.resumeDone = false
		merged = append(merged, e)
	}
	// Keep entries the snapshot did not cover (older roots, event-only rows).
	for _, e := range m.subagents {
		if !seen[e.TaskID] {
			merged = append(merged, e)
		}
	}
	m.subagents = merged
	m.clampPanel()
}

// noteTransition announces an agent that just reached a terminal state. Like
// the reference, background agents (and anything the operator stopped or
// resumed, or that finishes while main is idle) get a line in the main
// transcript; a foreground child is already reported by its ⎿ result line.
func (m *model) noteTransition(old, cur subagentEntry, now time.Time) {
	if !old.live() || cur.live() || cur.Script {
		return
	}
	m.agentBlocked = true // perhaps: its event does not come while nothing runs here
	stopped := m.stopRequested[cur.TaskID]
	if !(cur.Background || !m.running || old.Resumed != "" || stopped) {
		return
	}
	delete(m.stopRequested, cur.TaskID)
	m.addNotice(renderAgentNotice(m.styles, cur, now))
	if cur.Background && !stopped && !m.running {
		// Finished while main is idle: start a turn so it hears (a run in
		// progress is told by the server itself).
		m.agentWake = true
	}
}

// renderAgentNotice renders the reference's completion line:
// `● Agent "Count words" finished · 22s`.
func renderAgentNotice(st *styles, e subagentEntry, now time.Time) string {
	done, failed, cut := i18n.F("Agent %q finished", e.Brief), i18n.F("Agent %q failed", e.Brief), i18n.F("Agent %q was stopped", e.Brief)
	if e.Teammate != "" {
		done, failed, cut = i18n.F("Teammate %q is idle", e.Teammate), i18n.F("Teammate %q failed", e.Teammate), i18n.F("Teammate %q was stopped", e.Teammate)
	}
	dur := shortDuration(e.elapsed(now))
	switch e.State {
	case core.TaskFailed:
		detail := " · " + dur
		if e.Error != "" {
			detail += " · " + truncate(previewOneLine(e.Error), 60)
		}
		return st.red.Render("●") + " " + failed + st.dim.Render(detail) + "\n\n"
	case core.TaskCancelled:
		return st.yellow.Render("●") + " " + cut + st.dim.Render(" · "+dur) + "\n\n"
	default:
		return st.green.Render("●") + " " + done + st.dim.Render(" · "+dur) + "\n\n"
	}
}

// applySubagentEvent reacts to the parent stream's subagent.* events, so a
// spawn shows in the panel before the next poll.
func (m *model) applySubagentEvent(ev *core.Event) {
	id, _ := ev.Data["child_task_id"].(string)
	if id == "" {
		return
	}
	i := -1
	for k, e := range m.subagents {
		if e.TaskID == id {
			i = k
			break
		}
	}
	switch ev.Type {
	case "subagent.started":
		if i >= 0 {
			return
		}
		e := subagentEntry{TaskID: id, ParentTaskID: ev.TaskID, State: core.TaskRunning, Created: ev.At, Started: ev.At}
		e.AgentID, _ = ev.Data["agent_id"].(string)
		e.Name, _ = ev.Data["agent_name"].(string)
		e.Teammate, _ = ev.Data["teammate"].(string)
		e.Brief, _ = ev.Data["description"].(string)
		e.Background, _ = ev.Data["background"].(bool)
		e.Color, _ = ev.Data["color"].(string)
		e.Model, _ = ev.Data["model"].(string)
		e.Script = ev.Data["workflow_script"] != nil
		if d, ok := ev.Data["depth"].(float64); ok && d > 1 {
			e.Depth = int(d) - 1
		}
		if e.Brief == "" {
			e.Brief = e.displayName()
		}
		if e.Name != "" && e.AgentID != "" {
			m.agentNames[e.AgentID] = e.Name
		}
		m.subagents = append(m.subagents, e)
	case "subagent.finished":
		if i < 0 {
			return
		}
		old := m.subagents[i]
		cur := old
		if s, _ := ev.Data["state"].(string); s != "" {
			cur.State = core.TaskState(s)
		} else {
			cur.State = core.TaskCompleted
		}
		if msg, _ := ev.Data["error"].(string); msg != "" {
			cur.Error = msg
		}
		cur.Finished = ev.At
		if ms, ok := ev.Data["elapsed_ms"].(float64); ok && !cur.Started.IsZero() {
			cur.Finished = cur.Started.Add(time.Duration(ms) * time.Millisecond)
		}
		if cur.Resumed != "" {
			return // the follow-up's own task decides
		}
		m.subagents[i] = cur
		m.noteTransition(old, cur, time.Now())
	}
}

// wakeForAgents starts a turn when a background agent finished while the
// main agent is idle, so it hears the answer (delivered by the server as a
// task notification), as Claude Code does.
func (m *model) wakeForAgents() tea.Cmd {
	if !m.agentWake || m.running || m.question != nil {
		return nil
	}
	m.agentWake = false
	if m.serverWakes {
		return m.checkInbox() // the server's turn is shown like a message's
	}
	m.startTurn()
	m.autoTurn = true
	return m.submit(wakeAgentInput)
}
