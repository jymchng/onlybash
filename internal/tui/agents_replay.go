package tui

// The agent view draws an agent's session with the main conversation's own
// renderer, not a copy of it. A replay model (a second model, never shown
// directly) is fed the session's recorded task events through handleEvent
// and finishTurn, exactly as the main model is fed its live stream (the SSE
// stream is a tail of the same recorded events), and the view draws it with
// conversationBody and liveView. A change to how the main conversation draws
// anything therefore shows in every agent view too; TestAgentViewMatchesMain
// holds the two to byte equality.

import (
	"context"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// Inputs of the turns the TUI starts on its own with a server that does not
// wake sessions itself (PRD-065); like the main view, the replay draws no
// prompt line for them.
const (
	wakeAgentInput = core.WakeAgentInput
	wakeShellInput = core.WakeShellInput
)

// agentReplay is the replay model of one viewed session and how far each of
// its tasks has been applied.
type agentReplay struct {
	m     model
	seq   map[string]int64 // task id → last applied event seq
	begun map[string]bool
	ended map[string]bool
	order []string // task ids in the order their turns began
}

// replayTask is one task of the session with the events not yet applied.
type replayTask struct {
	ID       string
	Input    string
	State    core.TaskState
	Error    string // the failure diagnostic from the task snapshot
	Started  time.Time
	Finished time.Time
	Events   []*core.Event
	Output   string // the final answer, once completed
}

// replayCursor is what a load needs to fetch only new events.
type replayCursor struct {
	seq   map[string]int64
	ended map[string]bool
}

func (r *agentReplay) cursor() replayCursor {
	c := replayCursor{seq: map[string]int64{}, ended: map[string]bool{}}
	if r == nil {
		return c
	}
	for k, v := range r.seq {
		c.seq[k] = v
	}
	for k, v := range r.ended {
		c.ended[k] = v
	}
	return c
}

// unsettled reports that a turn of the replay has not ended yet, so the
// view keeps loading until it has.
func (r *agentReplay) unsettled() bool {
	if r == nil {
		return false
	}
	for _, id := range r.order {
		if !r.ended[id] {
			return true
		}
	}
	return false
}

// newAgentReplay starts an empty replay drawn like main.
func newAgentReplay(main *model) *agentReplay {
	o := main.opts
	o.Client = nil // the replay only draws; it never talks to the daemon
	r := &agentReplay{seq: map[string]int64{}, begun: map[string]bool{}, ended: map[string]bool{}}
	rm := &r.m
	rm.setUp(&o)
	rm.width, rm.height = main.width, main.height
	rm.styles, rm.plain = main.styles, main.plain
	rm.history = nil // no header: the view starts at the session's first prompt
	return r
}

// loadReplayTasks lists the session's tasks in order with the events each
// has recorded since cur, and the answer of each that completed.
func loadReplayTasks(ctx context.Context, c *client.Client, sessionID string, cur replayCursor) ([]replayTask, error) {
	tasks, err := c.ListTasks(ctx, map[string]string{"session_id": sessionID})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].CreatedAt.Before(tasks[j].CreatedAt) })
	out := make([]replayTask, 0, len(tasks))
	for _, t := range tasks {
		rt := replayTask{ID: t.ID, Input: t.Input, State: t.State, Error: t.Error}
		if t.StartedAt != nil {
			rt.Started = *t.StartedAt
		}
		if t.FinishedAt != nil {
			rt.Finished = *t.FinishedAt
		}
		if !cur.ended[t.ID] {
			evs, err := c.Events(ctx, t.ID, cur.seq[t.ID])
			if err != nil {
				return nil, err
			}
			rt.Events = evs
			if t.State == core.TaskCompleted {
				res, err := c.Result(ctx, t.ID)
				if err != nil {
					return nil, err
				}
				rt.Output = res.Output
			}
		}
		out = append(out, rt)
	}
	return out, nil
}

// apply folds newly loaded tasks into the replay model through the main
// conversation's own handlers.
func (r *agentReplay) apply(tasks []replayTask) {
	for _, t := range tasks {
		if r.ended[t.ID] {
			continue
		}
		if !r.begun[t.ID] {
			if !r.m.running {
				r.begin(t)
			} else {
				break // the previous turn is still being replayed
			}
		}
		for _, ev := range t.Events {
			if r.ended[t.ID] {
				break // main stops reading a task's stream at its end
			}
			if ev.Seq <= r.seq[t.ID] {
				continue
			}
			r.seq[t.ID] = ev.Seq
			r.event(t, ev)
		}
		if !r.ended[t.ID] {
			// Events has no page limit: this batch contains every recorded
			// event after the cursor. Only fall back to the terminal snapshot
			// after replaying them, so a recorded terminal event wins.
			switch t.State {
			case core.TaskFailed:
				r.event(t, &core.Event{TaskID: t.ID, Type: "task.failed", At: t.Finished, Data: map[string]any{"error": t.Error}})
			case core.TaskCancelled:
				r.event(t, &core.Event{TaskID: t.ID, Type: "task.cancelled", At: t.Finished})
			}
		}
		if !r.ended[t.ID] {
			break // later turns wait for this one, as in main
		}
	}
}

// begin starts a turn the way the main view does when a prompt is sent.
func (r *agentReplay) begin(t replayTask) {
	if !core.IsWakeInput(t.Input) {
		r.m.addPrompt(t.Input)
	}
	r.m.startTurn()
	r.m.taskID = t.ID
	if !t.Started.IsZero() {
		r.m.started = t.Started
	}
	r.begun[t.ID] = true
	r.order = append(r.order, t.ID)
}

// event applies one recorded event as the main view applies a streamed one.
func (r *agentReplay) event(t replayTask, ev *core.Event) {
	if ev.Type == "task.completed" {
		if _, ok := ev.Data["elapsed_ms"]; !ok && !t.Started.IsZero() && t.Finished.After(t.Started) {
			// Recorded by a daemon whose completion carried no elapsed_ms:
			// main timed that turn by its own clock; the task's start and
			// finish stand in for it (not the time of viewing).
			data := make(map[string]any, len(ev.Data)+1)
			for k, v := range ev.Data {
				data[k] = v
			}
			data["elapsed_ms"] = float64(t.Finished.Sub(t.Started).Milliseconds())
			cp := *ev
			cp.Data = data
			ev = &cp
		}
	}
	r.m.handleEvent(ev)
	switch ev.Type {
	case "task.completed":
		// Main fetches the result, then finishes the turn (resultMsg).
		r.m.finishTurn(ev, &client.TaskResult{Output: t.Output}, nil)
		r.ended[t.ID] = true
	case "task.failed", "task.cancelled":
		r.ended[t.ID] = true
	}
}

// view returns the replay model ready to draw with main's animation state.
//
//go:noinline
func (r *agentReplay) view(main *model) *model {
	rm := &model{}
	*rm = r.m
	if main.joins {
		rm.joins, rm.rc = true, nil
	}
	rm.width, rm.height = main.width, main.height
	rm.animFrame, rm.tip, rm.tipStart = main.animFrame, main.tip, main.tipStart
	return rm
}

// agentLiveStatus is the viewed agent's spinner and tip, drawn by liveView
// above the composer where the main conversation draws its own.
func (m *model) agentLiveStatus() string {
	if m.viewKey == "" || m.view == nil || m.view.replay == nil {
		return ""
	}
	if m.overlay != nil || m.info != nil || m.question != nil || m.picker != nil || m.memoryPanel != nil || m.skillsPanel != nil || m.pluginPanel != nil || m.autocompact != nil || m.mcpPanel != nil || m.login != nil || m.hooksPanel != nil || m.bg != nil || m.runs != nil || m.rewindPanel != nil || m.diff != nil || m.resumePanel != nil {
		return ""
	}
	rm := m.view.replay.view(m)
	if !rm.running {
		return ""
	}
	return rm.liveView()
}

// backgroundAgentShell moves the viewed agent's foreground shell to the
// background (ctrl+b), as backgroundNow does for the main conversation's.
func (m *model) backgroundAgentShell() (tea.Cmd, bool) {
	if m.view == nil || m.view.replay == nil {
		return nil, false
	}
	r := m.view.replay
	if !r.m.running || r.m.fgShell == "" {
		return nil, false
	}
	r.m.fgShell = ""
	m.toast, m.toastUntil = i18n.T("command moved to the background"), time.Now().Add(3*time.Second)
	c, task := m.opts.Client, r.m.taskID
	if c == nil || task == "" {
		return nil, true
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = c.BackgroundTask(ctx, task)
		return nil
	}, true
}
