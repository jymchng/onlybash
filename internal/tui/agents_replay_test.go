package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// parityEvents is one turn's recorded events: shell calls with output, a
// failing call, streamed text, a context update and the completion.
func parityEvents(task string, done bool) []*core.Event {
	at := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	seq := int64(0)
	ev := func(typ string, data map[string]any) *core.Event {
		seq++
		return &core.Event{ID: task + "e", TaskID: task, Seq: seq, Type: typ, At: at, Data: data}
	}
	evs := []*core.Event{
		ev("turn.start", map[string]any{"turn": 1.0}),
		ev("tool.start", map[string]any{"tool": "bash", "name": "bash", "tool_call_id": task + "c1", "command": "ls", "arguments": `{"command":"ls"}`}),
		ev("tool.end", map[string]any{"tool": "bash", "tool_call_id": task + "c1", "summary": "main.go", "output": []any{"main.go"}}),
		ev("tool.start", map[string]any{"tool": "bash", "name": "bash", "tool_call_id": task + "c2", "command": "cat nope", "arguments": `{"command":"cat nope"}`}),
		ev("tool.end", map[string]any{"tool": "bash", "tool_call_id": task + "c2", "summary": "Error: Exit code 1", "is_error": true, "stderr": []any{"cat: nope: No such file"}}),
		ev("context.usage", map[string]any{"context_tokens": 5000.0, "autocompact_tokens": 400000.0}),
		ev("tool.start", map[string]any{"tool": "read", "name": "read", "tool_call_id": task + "c3", "path": "main.go", "arguments": `{"path":"main.go"}`}),
		ev("tool.end", map[string]any{"tool": "read", "tool_call_id": task + "c3", "summary": "Read 2 lines"}),
		ev("model.delta", map[string]any{"text": "All "}),
		ev("model.delta", map[string]any{"text": "done."}),
	}
	if !done {
		// Still running: a foreground shell in flight.
		return append(evs, ev("tool.start", map[string]any{"tool": "bash", "name": "bash", "tool_call_id": task + "c4", "command": "sleep 30", "arguments": `{"command":"sleep 30"}`}))
	}
	return append(evs, ev("task.completed", map[string]any{"tokens": 15000.0, "cost_usd": 0.0, "elapsed_ms": 6000.0}))
}

// mainDrive runs turns through the main model's real update path, as the
// live stream does.
func mainDrive(t *testing.T, m model, turns []replayTask) model {
	t.Helper()
	for _, rt := range turns {
		m.addPrompt(rt.Input)
		m.startTurn()
		m.taskID = rt.ID
		m.started = rt.Started
		for _, ev := range rt.Events {
			m = update(t, m, eventMsg{ev: ev})
			if ev.Type == "task.completed" {
				m = update(t, m, resultMsg{final: ev, res: &client.TaskResult{Output: rt.Output}})
			}
		}
	}
	return m
}

// TestAgentViewMatchesMain holds the agent view to the main conversation:
// the same recorded events must draw the same transcript, byte for byte,
// finished and running, plain and styled. The agent view has no renderer of
// its own (agents_replay.go); this test fails if one creeps back in.
func TestAgentViewMatchesMain(t *testing.T) {
	t.Parallel()
	for _, styled := range []bool{false, true} {
		started := time.Now().Add(-17 * time.Second)
		turns := []replayTask{
			{ID: "t1", Input: "Run ls, then cat nope, then read main.go.", State: core.TaskCompleted, Started: started, Events: parityEvents("t1", true), Output: "All done."},
			{ID: "t2", Input: "Now sleep.", State: core.TaskRunning, Started: started, Events: parityEvents("t2", false)},
		}
		base := agentModel()
		if styled {
			base.styles, base.plain = newStyles(false), false
		}
		base.history = nil // the banner is main's alone; the agent view starts at the first prompt
		main := mainDrive(t, base, turns)

		viewer := agentModel(subagentEntry{TaskID: "t1", AgentID: "agt_x", SessionID: "ses_x", State: core.TaskRunning, Name: "x"})
		viewer.styles, viewer.plain = base.styles, base.plain
		viewer.viewKey = "t1"
		viewer.view = &agentView{loading: true}
		viewer = update(t, viewer, agentViewMsg{key: "t1", tasks: turns})
		if viewer.view.replay == nil {
			t.Fatal("no replay")
		}
		// The spinner verb is random per turn in both; align it.
		viewer.view.replay.m.verb = main.verb
		viewer.animFrame, viewer.tip, viewer.tipStart = main.animFrame, main.tip, main.tipStart

		want := main.conversationBody()
		body := viewer.agentViewBody(viewer.contentWidth())
		got := body[strings.Index(body, "\n")+1:] // after "› From main"
		if got != want {
			t.Fatalf("styled=%v: agent view differs from main:\n--- main\n%q\n--- agent\n%q", styled, want, got)
		}
		for _, s := range []string{"Thought for 6s", "Brewed for 6s · done " + base.opts.clock(time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)) + " · 15.0k tokens", "Bash(sleep 30)", "to run in background"} {
			if !strings.Contains(stripANSI(got), s) {
				t.Fatalf("styled=%v: expected %q in:\n%s", styled, s, stripANSI(got))
			}
		}
		if live, wantLive := viewer.agentLiveStatus(), main.liveView(); live != wantLive {
			t.Fatalf("styled=%v: spinner differs:\n--- main\n%q\n--- agent\n%q", styled, wantLive, live)
		}
	}
}

// Events arrive across polls: applying them in pieces draws the same as all
// at once, and a repeated event is applied once.
func TestAgentReplayIncremental(t *testing.T) {
	t.Parallel()
	evs := parityEvents("t1", true)
	whole := newAgentReplay(ptr(agentModel()))
	whole.apply([]replayTask{{ID: "t1", Input: "go", State: core.TaskCompleted, Events: evs, Output: "All done."}})
	parts := newAgentReplay(ptr(agentModel()))
	parts.apply([]replayTask{{ID: "t1", Input: "go", State: core.TaskRunning, Events: evs[:4]}})
	if !parts.unsettled() {
		t.Fatal("a running turn keeps the view loading")
	}
	parts.apply([]replayTask{{ID: "t1", Input: "go", State: core.TaskCompleted, Events: evs[2:], Output: "All done."}})
	if parts.unsettled() {
		t.Fatal("the turn ended")
	}
	if a, b := whole.m.conversationBody(), parts.m.conversationBody(); a != b {
		t.Fatalf("incremental replay differs:\n%q\n%q", a, b)
	}
}

// Turns the TUI starts itself (an agent or shell finished) show no prompt,
// as in main.
func TestAgentReplaySkipsWakePrompts(t *testing.T) {
	t.Parallel()
	r := newAgentReplay(ptr(agentModel()))
	r.apply([]replayTask{{ID: "t1", Input: wakeAgentInput, State: core.TaskCompleted, Events: parityEvents("t1", true), Output: "ok"}})
	if strings.Contains(r.m.conversationBody(), "background agent finished") {
		t.Fatal("wake input drawn as a prompt")
	}
}

// ctrl+b in the agent view backgrounds the agent's foreground shell.
func TestAgentViewCtrlB(t *testing.T) {
	t.Parallel()
	m := agentModel(subagentEntry{TaskID: "t1", AgentID: "a", SessionID: "s", State: core.TaskRunning, Name: "x"})
	m.viewKey = "t1"
	m.view = &agentView{}
	m = update(t, m, agentViewMsg{key: "t1", tasks: []replayTask{{ID: "t1", Input: "sleep", State: core.TaskRunning, Events: parityEvents("t1", false)}}})
	if m.view.replay.m.fgShell == "" {
		t.Fatal("the shell in flight should be foreground")
	}
	m = update(t, m, keyMsg("ctrl+b"))
	if m.view.replay.m.fgShell != "" {
		t.Fatal("ctrl+b should background the agent's shell")
	}
}

// The daemon records a second task.completed (the executor's) after the
// runtime's; main stops reading at the first, and so does the replay. A
// completion without elapsed_ms (older daemons) is timed by the task's own
// start and finish, not by when the view is opened.
func TestAgentReplayFirstCompletionOnly(t *testing.T) {
	t.Parallel()
	evs := parityEvents("t1", true)
	last := evs[len(evs)-1]
	last.Data = map[string]any{"tokens": 15000.0} // no elapsed_ms
	dup := *last
	dup.Seq++
	dup.Data = map[string]any{"tokens": 15000.0, "elapsed_ms": 9000.0}
	evs = append(evs, &dup)
	start := time.Now().Add(-time.Hour)
	r := newAgentReplay(ptr(agentModel()))
	r.apply([]replayTask{{ID: "t1", Input: "go", State: core.TaskCompleted, Started: start, Finished: start.Add(4 * time.Second), Events: evs, Output: "All done."}})
	body := stripANSI(r.m.conversationBody())
	if strings.Count(body, "✻") != 1 || strings.Count(body, "Thought for") != 1 {
		t.Fatalf("one turn end expected:\n%s", body)
	}
	if !strings.Contains(body, "Thought for 4s") || !strings.Contains(body, "Brewed for 4s") {
		t.Fatalf("the turn lasted 4s:\n%s", body)
	}
}
