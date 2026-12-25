package tui

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// agentModel returns a sized plain model with the given subagents.
func agentModel(entries ...subagentEntry) model {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.subagents = entries
	return m
}

func running(id, name, brief string) subagentEntry {
	now := time.Now()
	return subagentEntry{TaskID: id, AgentID: "agt_" + id, Name: name, Brief: brief,
		State: core.TaskRunning, Created: now.Add(-12 * time.Second), Started: now.Add(-12 * time.Second)}
}

func finished(id, name, brief string, state core.TaskState, ago time.Duration) subagentEntry {
	e := running(id, name, brief)
	e.State = state
	e.Finished = time.Now().Add(-ago)
	e.Created, e.Started = e.Finished.Add(-12*time.Second), e.Finished.Add(-12*time.Second)
	return e
}

func update(t *testing.T, m model, msgs ...tea.Msg) model {
	t.Helper()
	for _, msg := range msgs {
		mm, _ := m.Update(msg)
		m = mm.(model)
	}
	return m
}

func TestPanelHiddenWithoutLiveAgents(t *testing.T) {
	t.Parallel()
	m := agentModel(finished("t1", "alpha", "done work", core.TaskCompleted, time.Second))
	if rows := m.panelRows(); rows != nil {
		t.Fatalf("completed agents must not keep the panel open: %+v", rows)
	}
	if out := m.View(); strings.Contains(out, "↓ to manage") || strings.Contains(out, "main") {
		t.Fatalf("panel rendered with no live agents:\n%s", out)
	}
}

func TestPanelShowsMainAndLiveAgents(t *testing.T) {
	t.Parallel()
	m := agentModel(
		running("t1", "alpha", "Count words"),
		finished("t2", "beta", "Inspect file", core.TaskCompleted, time.Second),
		finished("t3", "gamma", "Read missing", core.TaskFailed, time.Second),
		finished("t4", "delta", "Old failure", core.TaskFailed, time.Minute),
	)
	m.subagents[2].Error = "file not found"
	panel, spans := m.renderAgentPanel(100)
	lines := strings.Split(strings.TrimRight(panel, "\n"), "\n")
	if len(lines) != 3 || len(spans) != 3 {
		t.Fatalf("want main + running + recent failure, got:\n%s", panel)
	}
	if !strings.HasPrefix(lines[0], "  ● main") {
		t.Fatalf("main row: %q", lines[0])
	}
	if !strings.Contains(lines[1], "◯ alpha  Count words") || !strings.HasSuffix(lines[1], "12s") {
		t.Fatalf("running row: %q", lines[1])
	}
	if !strings.Contains(lines[2], "Failed: file not found") {
		t.Fatalf("failed row: %q", lines[2])
	}
	if out := m.View(); !strings.Contains(out, "← for agents · ↓ to manage") {
		t.Fatalf("footer missing manage hint:\n%s", out)
	}
}

func TestPanelRowFitsWidthWithLongDescription(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("very long description ", 12)
	e := running("t1", "general-purpose", long)
	e.Tokens = 15400
	m := agentModel(e)
	for _, w := range []int{160, 100, 70, 40} {
		panel, _ := m.renderAgentPanel(w)
		for _, l := range strings.Split(strings.TrimRight(panel, "\n"), "\n") {
			if lipgloss.Width(l) > w {
				t.Fatalf("width %d: row is %d cells: %q", w, lipgloss.Width(l), l)
			}
		}
		if w >= 70 && !strings.Contains(panel, "12s · ↓ 15.4k tokens") {
			t.Fatalf("width %d: metrics column lost:\n%s", w, panel)
		}
		if !strings.Contains(panel, "…") {
			t.Fatalf("width %d: long description not ellipsised:\n%s", w, panel)
		}
	}
}

func TestPanelScalesToManyAgents(t *testing.T) {
	t.Parallel()
	var es []subagentEntry
	for i := 0; i < 20; i++ {
		es = append(es, running(fmt.Sprintf("t%02d", i), fmt.Sprintf("agent%02d", i), "work"))
	}
	m := agentModel(es...)
	panel, spans := m.renderAgentPanel(100)
	if len(spans) != 1+maxPanelAgents {
		t.Fatalf("want %d visible rows, got %d", 1+maxPanelAgents, len(spans))
	}
	if !strings.Contains(panel, fmt.Sprintf("+%d more", 20-maxPanelAgents)) {
		t.Fatalf("overflow summary missing:\n%s", panel)
	}
	// Selecting the last agent scrolls the window to it.
	m.panelFocus, m.panelSel = true, 20
	panel, spans = m.renderAgentPanel(100)
	if !strings.Contains(panel, "❯ ◯ agent19") {
		t.Fatalf("selection not visible:\n%s", panel)
	}
	if spans[len(spans)-1].Index != 20 {
		t.Fatalf("span index %d, want 20", spans[len(spans)-1].Index)
	}
}

func TestPanelKeyboardNavigation(t *testing.T) {
	t.Parallel()
	m := agentModel(running("t1", "alpha", "Count words"), running("t2", "beta", "Inspect"))
	m = update(t, m, keyMsg("down"))
	if !m.panelFocus || m.panelSel != 0 {
		t.Fatalf("↓ should focus main row: focus=%v sel=%d", m.panelFocus, m.panelSel)
	}
	if got := m.panelHint(); got != "↑/↓ to select" {
		t.Fatalf("hint on main: %q", got)
	}
	if out := m.View(); !strings.Contains(out, "❯ ● main") || strings.Contains(out, "auto mode on") {
		t.Fatalf("focused panel should replace the status line with the hint:\n%s", out)
	}
	m = update(t, m, keyMsg("down"), keyMsg("down"), keyMsg("down"))
	if m.panelSel != 2 {
		t.Fatalf("↓ should stop at the last row, sel=%d", m.panelSel)
	}
	if got := m.panelHint(); got != "enter to view · x to stop" {
		t.Fatalf("hint on agent: %q", got)
	}
	m = update(t, m, keyMsg("up"), keyMsg("up"), keyMsg("up"))
	if m.panelFocus {
		t.Fatal("↑ from the first row should return focus to the prompt")
	}
	m = update(t, m, keyMsg("down"), keyMsg("esc"))
	if m.panelFocus {
		t.Fatal("esc should return focus to the prompt")
	}
	// Typing a character leaves the panel and reaches the prompt.
	m = update(t, m, keyMsg("down"), keyMsg("h"))
	if m.panelFocus || m.input.Value() != "h" {
		t.Fatalf("typing should go to the prompt: focus=%v input=%q", m.panelFocus, m.input.Value())
	}
}

func TestEnterViewsAgentAndBack(t *testing.T) {
	t.Parallel()
	m := agentModel(running("t1", "alpha", "Count words"))
	m = update(t, m, keyMsg("down"), keyMsg("down"), keyMsg("enter"))
	if m.viewKey != "t1" {
		t.Fatalf("enter should view t1, got %q", m.viewKey)
	}
	if m.input.Placeholder != "Message @alpha…" {
		t.Fatalf("placeholder %q", m.input.Placeholder)
	}
	m.view = &agentView{entries: []map[string]any{
		{"role": "user", "content": "count the words"},
		{"role": "tool", "content": `{"summary":"Read 3 lines from a.txt"}`},
		{"role": "assistant", "content": "There are 3 words."},
	}}
	out := m.View()
	for _, want := range []string{"› From main", "❯ count the words", "⎿  Read 3 lines from a.txt", "● There are 3 words.", "Working…", "Count words -", "esc to stop"} {
		if !strings.Contains(out, want) {
			t.Fatalf("agent view missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Try \"how does") {
		t.Fatal("main placeholder shown while viewing an agent")
	}
	// Selecting main and pressing enter returns to the main conversation.
	m = update(t, m, keyMsg("down"))
	if m.panelSel != 1 {
		t.Fatalf("focus should start on the viewed row, sel=%d", m.panelSel)
	}
	m = update(t, m, keyMsg("up"), keyMsg("enter"))
	if m.viewKey != "" || m.input.Placeholder != defaultPlaceholder {
		t.Fatalf("enter on main should return: viewKey=%q placeholder=%q", m.viewKey, m.input.Placeholder)
	}
}

func TestEscOnFinishedAgentReturnsToMain(t *testing.T) {
	t.Parallel()
	m := agentModel(finished("t1", "alpha", "Count", core.TaskCompleted, time.Second))
	m.viewAgent(m.subagents[0])
	m = update(t, m, keyMsg("esc"))
	if m.viewKey != "" {
		t.Fatal("esc on a finished agent should return to main")
	}
}

func TestXDismissesFinishedRow(t *testing.T) {
	t.Parallel()
	m := agentModel(finished("t1", "alpha", "Count", core.TaskFailed, time.Second), running("t2", "beta", "b"))
	m = update(t, m, keyMsg("down"), keyMsg("down"), keyMsg("x"))
	if !m.subagents[0].Dismissed {
		t.Fatal("x should dismiss a finished row")
	}
	if len(m.panelRows()) != 2 {
		t.Fatalf("dismissed row still shown: %+v", m.panelRows())
	}
}

func TestMergeAnnouncesFinishes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		background bool
		mainBusy   bool
		state      core.TaskState
		want       string
	}{
		{"background finished", true, true, core.TaskCompleted, `● Agent "Count" finished · `},
		{"idle main", false, false, core.TaskFailed, `● Agent "Count" failed · `},
		{"foreground child is reported by its tool line", false, true, core.TaskCompleted, ""},
		{"stopped background", true, true, core.TaskCancelled, `● Agent "Count" was stopped`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := running("t1", "alpha", "Count")
			e.Background = tc.background
			m := agentModel(e)
			m.running = tc.mainBusy
			done := e
			done.State, done.Finished = tc.state, time.Now()
			m.mergeSubagents([]subagentEntry{done})
			got := strings.Join(m.history, "")
			if tc.want == "" {
				if strings.Contains(got, "Agent \"Count\"") {
					t.Fatalf("unexpected notice: %q", got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("want %q in %q", tc.want, got)
			}
			// A second identical snapshot must not announce again.
			m.mergeSubagents([]subagentEntry{done})
			if strings.Count(strings.Join(m.history, ""), "Agent \"Count\"") != 1 {
				t.Fatal("finish announced twice")
			}
		})
	}
}

func TestMergeIgnoresStaleActivity(t *testing.T) {
	t.Parallel()
	e := running("t1", "alpha", "Count")
	e.Activity, e.lastSeq, e.seqTask, e.Tokens = "Bash(ls)", 9, "t1", 900
	m := agentModel(e)
	stale := running("t1", "alpha", "Count")
	stale.Activity, stale.lastSeq, stale.seqTask, stale.Tokens = "Read(a)", 4, "t1", 300
	m.mergeSubagents([]subagentEntry{stale})
	if got := m.subagents[0]; got.Activity != "Bash(ls)" || got.Tokens != 900 {
		t.Fatalf("stale snapshot regressed activity: %+v", got)
	}
}

func TestMergeKeepsLocalResume(t *testing.T) {
	t.Parallel()
	e := finished("t1", "alpha", "Count", core.TaskCompleted, time.Second)
	m := agentModel(e)
	m.applyAgentAction(agentActionMsg{key: "t1", what: "send", resumed: "t9"})
	if !m.subagents[0].live() {
		t.Fatal("a follow-up should make the agent live")
	}
	// A snapshot requested before the follow-up must not end it.
	m.mergeSubagents([]subagentEntry{e})
	if !m.subagents[0].live() || m.subagents[0].Resumed != "t9" {
		t.Fatalf("resume lost: %+v", m.subagents[0])
	}
	if !strings.Contains(strings.Join(m.history, ""), `Agent "Count" was resumed by the user`) {
		t.Fatal("resume not announced")
	}
}

func TestSubagentStreamEvents(t *testing.T) {
	t.Parallel()
	m := agentModel()
	m.running = true
	at := time.Now().Add(-3 * time.Second)
	m.applySubagentEvent(&core.Event{Type: "subagent.started", TaskID: "root", At: at, Data: map[string]any{
		"child_task_id": "c1", "agent_id": "agt_c1", "agent_name": "researcher",
		"description": "Survey the code", "background": true, "depth": float64(1),
	}})
	if len(m.subagents) != 1 || m.subagents[0].Name != "researcher" || !m.subagents[0].Background {
		t.Fatalf("started event not applied: %+v", m.subagents)
	}
	if m.agentNames["agt_c1"] != "researcher" {
		t.Fatal("name not cached")
	}
	// Duplicate start is ignored.
	m.applySubagentEvent(&core.Event{Type: "subagent.started", Data: map[string]any{"child_task_id": "c1"}})
	if len(m.subagents) != 1 {
		t.Fatal("duplicate start added a row")
	}
	m.applySubagentEvent(&core.Event{Type: "subagent.finished", At: time.Now(), Data: map[string]any{
		"child_task_id": "c1", "state": "COMPLETED", "elapsed_ms": float64(3000),
	}})
	if m.subagents[0].State != core.TaskCompleted {
		t.Fatalf("state %s", m.subagents[0].State)
	}
	if got := strings.Join(m.history, ""); !strings.Contains(got, `Agent "Survey the code" finished · 3s`) {
		t.Fatalf("notice: %q", got)
	}
}

func TestAbsorbEventsTracksActivity(t *testing.T) {
	t.Parallel()
	var e subagentEntry
	e.absorbEvents("t1", []*core.Event{
		{Seq: 1, Type: "tool.start", Data: map[string]any{"tool": "bash", "command": "ls -la"}},
		{Seq: 2, Type: "task.progress", Data: map[string]any{"used_tokens": float64(15400)}},
		{Seq: 3, Type: "tool.start", Data: map[string]any{"tool": "read", "path": "a.txt"}},
	})
	if e.Activity != "Read(a.txt)" || e.ToolUses != 2 || e.Tokens != 15400 || e.lastSeq != 3 {
		t.Fatalf("activity: %+v", e)
	}
	// Events from a resumed task restart the cursor.
	e.absorbEvents("t2", []*core.Event{{Seq: 1, Type: "tool.start", Data: map[string]any{"tool": "bash", "command": "pwd"}}})
	if e.seqTask != "t2" || e.lastSeq != 1 || e.Activity != "Bash(pwd)" {
		t.Fatalf("resumed cursor: %+v", e)
	}
}

func TestMouseClickViewsAgentAndOpensHub(t *testing.T) {
	t.Parallel()
	m := agentModel(running("t1", "alpha", "Count words"))
	_, spans := m.layout()
	var row, hub *footerSpan
	for i := range spans {
		switch spans[i].Index {
		case 1:
			row = &spans[i]
		case -1:
			hub = &spans[i]
		}
	}
	if row == nil || hub == nil {
		t.Fatalf("spans missing row or hub: %+v", spans)
	}
	lines := strings.Split(m.View(), "\n")
	if !strings.Contains(lines[row.Line], "alpha") {
		t.Fatalf("row span points at %q", lines[row.Line])
	}
	if got := cellsFrom(lines[hub.Line], hub.Col); !strings.HasPrefix(got, "← for agents") {
		t.Fatalf("hub span points at %q", got)
	}
	mm, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, X: 4, Y: row.Line})
	if mm.(model).viewKey != "t1" {
		t.Fatal("click should view the agent")
	}
}

func TestHubGroupsSessionsLikeReference(t *testing.T) {
	t.Parallel()
	m := agentModel()
	now := time.Now()
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{
		{Current: true, SessionID: "ses_me", State: core.TaskCompleted},
		{SessionID: "ses_w", AgentID: "agt_w", Name: "builder", TaskID: "t_w", State: core.TaskRunning, Brief: "Build the API", Started: now.Add(-40 * time.Second)},
		{SessionID: "ses_a", AgentID: "agt_a", Name: "deployer", TaskID: "t_a", State: core.TaskWaitingApproval, Brief: "Deploy"},
		{SessionID: "ses_c", AgentID: "agt_c", Name: "fixer", TaskID: "t_c", State: core.TaskCompleted, Brief: "Fix bug", Started: now.Add(-time.Minute), Finished: now.Add(-50 * time.Second)},
	}})
	if m.agents != 2 {
		t.Fatalf("badge should count working + needs-input sessions other than mine, got %d", m.agents)
	}
	out := m.View()
	order := []string{"2 awaiting input", "Needs input", "❯ ✻ current session", "? deployer", "Working", "◯ builder  Build the API", "40s", "Completed", "✔ fixer", "10s", "describe a task for a new session", "? for shortcuts"}
	pos := 0
	for _, want := range order {
		i := strings.Index(out[pos:], want)
		if i < 0 {
			t.Fatalf("hub missing %q after offset %d:\n%s", want, pos, out)
		}
		pos += i
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) > m.height {
		t.Fatalf("hub is %d lines for height %d", len(lines), m.height)
	}
	// ↓↓ selects builder (needs: me, deployer; then working: builder).
	m = update(t, m, keyMsg("down"), keyMsg("down"), keyMsg("enter"))
	if m.overlay != nil || m.viewKey != "t_w" {
		t.Fatalf("enter should view builder: overlay=%v key=%q", m.overlay != nil, m.viewKey)
	}
	if !strings.Contains(m.View(), "Message @builder…") {
		t.Fatal("viewing a hub session should address it")
	}
}

func TestHubCurrentSessionReturnsToMain(t *testing.T) {
	t.Parallel()
	m := agentModel(running("t1", "alpha", "x"))
	m.viewAgent(m.subagents[0])
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{{Current: true}}})
	m = update(t, m, keyMsg("enter"))
	if m.overlay != nil || m.viewKey != "" {
		t.Fatal("enter on the current session should return to main")
	}
}

func TestHubTypingAndShortcuts(t *testing.T) {
	t.Parallel()
	m := agentModel()
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{{Current: true}}})
	m = update(t, m, keyMsg("?"))
	if !m.overlay.shortcuts || !strings.Contains(m.View(), "ctrl+x to stop") {
		t.Fatal("? should show the shortcut sheet")
	}
	m = update(t, m, keyMsg("?"), keyMsg("f"), keyMsg("i"), keyMsg("x"))
	if m.overlay.input != "fix" || !strings.Contains(m.View(), "❯ fix") {
		t.Fatalf("typing should fill the new-session prompt, got %q", m.overlay.input)
	}
	m = update(t, m, keyMsg("esc"), keyMsg("esc"))
	if m.overlay == nil || m.overlay.input != "" {
		t.Fatal("esc should first clear the prompt")
	}
	m = update(t, m, keyMsg("esc"))
	if m.overlay != nil {
		t.Fatal("second esc should return")
	}
}

func TestLeftOpensHubOnlyOnEmptyPrompt(t *testing.T) {
	t.Parallel()
	m := agentModel()
	_, cmd := m.Update(keyMsg("left"))
	if cmd != nil {
		t.Fatal("without a client the hub has nothing to load")
	}
	m.input.SetValue("abc")
	mm, _ := m.Update(keyMsg("left"))
	if ptr(mm.(model)).input.Position() != 2 {
		t.Fatal("← in a non-empty prompt must move the cursor")
	}
}

func TestLiveSessionCount(t *testing.T) {
	t.Parallel()
	got := liveSessionCount([]hubSession{
		{Current: true, State: core.TaskRunning},
		{State: core.TaskRunning},
		{State: core.TaskWaitingApproval},
		{State: core.TaskCompleted},
	})
	if got != 2 {
		t.Fatalf("got %d", got)
	}
}

func TestStopAllChord(t *testing.T) {
	t.Parallel()
	m := agentModel(running("t1", "a", "x"), running("t2", "b", "y"))
	m = update(t, m, keyMsg("ctrl+x"))
	if !m.chordX {
		t.Fatal("ctrl+x should arm the chord")
	}
	// No client: stopAgent is a no-op but the chord must disarm.
	m = update(t, m, keyMsg("ctrl+k"))
	if m.chordX {
		t.Fatal("ctrl+k should consume the chord")
	}
}

func TestResizeKeepsPromptAnchored(t *testing.T) {
	t.Parallel()
	m := agentModel(running("t1", "alpha", "Count words"), running("t2", "beta", "Inspect"))
	for _, sz := range [][2]int{{160, 45}, {80, 24}, {60, 18}} {
		m = update(t, m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		lines := strings.Split(strings.TrimRight(m.View(), "\n"), "\n")
		if len(lines) > sz[1] {
			t.Fatalf("%dx%d: view is %d lines", sz[0], sz[1], len(lines))
		}
		if !strings.Contains(lines[len(lines)-1], "beta") {
			t.Fatalf("%dx%d: panel not at the bottom: %q", sz[0], sz[1], lines[len(lines)-1])
		}
		for _, l := range lines {
			if lipgloss.Width(l) > sz[0] {
				t.Fatalf("%dx%d: line overflows (%d): %q", sz[0], sz[1], lipgloss.Width(l), l)
			}
		}
	}
}

func TestHitTestFooter(t *testing.T) {
	t.Parallel()
	spans := []footerSpan{{Line: 2, Col: 0, End: 20, Index: 0}, {Line: 3, Col: 0, End: 20, Index: 1}}
	if got := hitTestFooter(spans, 3, 5); got != 1 {
		t.Fatalf("got %d, want 1", got)
	}
	if got := hitTestFooter(spans, 3, 40); got != noHit {
		t.Fatalf("out of range click got %d", got)
	}
}

func TestFitWidthAndTruncateAreRuneSafe(t *testing.T) {
	t.Parallel()
	if got := fitWidth("héllo wörld", 6); lipgloss.Width(got) != 6 || !strings.HasSuffix(got, "…") {
		t.Fatalf("fitWidth: %q", got)
	}
	if got := truncate("日本語テキスト", 3); got != "日本語…" {
		t.Fatalf("truncate: %q", got)
	}
	if agentsLabel(0) != "← for agents" || agentsLabel(1) != "← 1 agent" || agentsLabel(2) != "← 2 agents" {
		t.Fatal("agents label plural")
	}
}

// cellsFrom returns s from display column col onwards.
func cellsFrom(s string, col int) string {
	used := 0
	for i, r := range s {
		if used >= col {
			return s[i:]
		}
		used += lipgloss.Width(string(r))
	}
	return ""
}

func TestSelectionSticksWhenAgentFinishes(t *testing.T) {
	t.Parallel()
	m := agentModel(running("t1", "alpha", "a"), running("t2", "beta", "b"))
	m = update(t, m, keyMsg("down"), keyMsg("down"), keyMsg("down"))
	if m.panelSelKey != "t2" {
		t.Fatalf("selected %q, want t2", m.panelSelKey)
	}
	// t1 and t2 finish while the panel is focused on t2.
	m.mergeSubagents([]subagentEntry{
		finished("t1", "alpha", "a", core.TaskCompleted, 0),
		finished("t2", "beta", "b", core.TaskCompleted, 0),
	})
	rows := m.panelRows()
	if len(rows) != 2 || m.panelSel != 1 {
		t.Fatalf("selected finished row should stay: rows=%d sel=%d", len(rows), m.panelSel)
	}
	if got := m.panelHint(); got != "enter to view · x to dismiss" {
		t.Fatalf("hint %q", got)
	}
	m = update(t, m, keyMsg("enter"))
	if m.viewKey != "t2" {
		t.Fatalf("enter should still view t2, got %q", m.viewKey)
	}
}

func TestResumedAgentTimesFollowUp(t *testing.T) {
	t.Parallel()
	e := finished("t1", "alpha", "Count", core.TaskCompleted, time.Minute)
	m := agentModel(e)
	m.applyAgentAction(agentActionMsg{key: "t1", what: "send", resumed: "t9"})
	if d := m.subagents[0].elapsed(time.Now()); d > 2*time.Second {
		t.Fatalf("resumed agent should time its follow-up, got %s", d)
	}
}

func TestHubSpaceIsSingle(t *testing.T) {
	t.Parallel()
	m := agentModel()
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{{Current: true}}})
	m = update(t, m, keyMsg("a"), tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}, keyMsg("b"))
	if m.overlay.input != "a b" {
		t.Fatalf("input %q", m.overlay.input)
	}
}

func TestHubRenameAndReply(t *testing.T) {
	t.Parallel()
	m := agentModel()
	m.width, m.height = 100, 40
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{
		{Current: true},
		{SessionID: "ses_2", AgentID: "agt_2", Name: "helper", Brief: "fix the tests", State: core.TaskCompleted},
	}})
	m = update(t, m, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyCtrlR})
	if !m.overlay.renaming || m.overlay.renameText != "helper" {
		t.Fatalf("rename: %+v", m.overlay)
	}
	if v := m.View(); !strings.Contains(v, "helper█") || !strings.Contains(v, "enter to save · esc to cancel") {
		t.Fatalf("rename view:\n%s", v)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlU}, keyMsg("tests"), tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}, keyMsg("run"), tea.KeyMsg{Type: tea.KeyEnter})
	if m.overlay.renaming || hubDisplayName(m.overlay.sessions[1]) != "tests run" {
		t.Fatalf("renamed: %+v", m.overlay.sessions[1])
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	v := m.View()
	if !m.overlay.replying || !strings.Contains(v, "│ fix the tests") || !strings.Contains(v, "❯ reply") || !strings.Contains(v, "enter to open · space to close") {
		t.Fatalf("reply box:\n%s", v)
	}
	m = update(t, m, keyMsg("again"))
	if v := m.View(); !strings.Contains(v, "❯ again█") || !strings.Contains(v, "enter to send · esc to close") {
		t.Fatalf("typing:\n%s", v)
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.overlay == nil || m.overlay.replying {
		t.Fatal("esc should close only the box")
	}
}

// The conversation one is in can be named from the hub, before its first
// message too; the input rule follows.
func TestHubRenameCurrent(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"", "ses_1"} {
		m := agentModel()
		m.width, m.height, m.sessionID = 100, 40, id
		rows := func() []hubSession { return []hubSession{{Current: true, SessionID: id}} }
		m = update(t, m, agentHubLoadedMsg{sessions: rows()}, tea.KeyMsg{Type: tea.KeyCtrlR})
		if !m.overlay.renaming || m.overlay.renameText != "" {
			t.Fatalf("%q: rename: %+v", id, m.overlay)
		}
		m = update(t, m, keyMsg("tidy"), tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}, keyMsg("shop"), tea.KeyMsg{Type: tea.KeyEnter})
		if m.opts.SessionTitle != "tidy shop" || hubDisplayName(m.overlay.sessions[0]) != "tidy shop" {
			t.Fatalf("%q: title %q, row %+v", id, m.opts.SessionTitle, m.overlay.sessions[0])
		}
		if id == "" {
			if m.pendingTitle != "tidy shop" {
				t.Fatalf("the new session will not get the name: %q", m.pendingTitle)
			}
			m = update(t, m, agentHubLoadedMsg{sessions: rows(), refresh: true})
			if v := m.View(); !strings.Contains(v, "tidy shop") {
				t.Fatalf("gone with the refresh:\n%s", v)
			}
		}
		m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc})
		if v := m.View(); m.overlay != nil || !strings.Contains(v, "tidy shop") {
			t.Fatalf("%q: not on the input rule:\n%s", id, v)
		}
	}
}

func TestHubOpenSurvivesRefresh(t *testing.T) {
	for _, key := range []tea.KeyType{tea.KeyEnter, tea.KeyRight} {
		m := agentModel()
		rows := []hubSession{{SessionID: "ses_selected", TaskID: "tsk_selected", Name: "selected", State: core.TaskCompleted}}
		m = update(t, m, agentHubLoadedMsg{sessions: rows}, tea.KeyMsg{Type: key})
		m = update(t, m, agentHubLoadedMsg{sessions: rows, refresh: true}, agentViewMsg{key: "tsk_selected", entries: []map[string]any{{"role": "assistant", "content": "selected transcript"}}})
		if m.overlay != nil || m.viewKey != "tsk_selected" || !strings.Contains(m.View(), "selected transcript") {
			t.Fatalf("%v did not keep the selected session open", key)
		}
	}
}

func TestHubExitAndDraftRecovery(t *testing.T) {
	m := agentModel()
	m.overlay = &overlayState{input: "draft"}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlJ}, keyMsg("two"))
	if m.overlay.input != "draft\ntwo" {
		t.Fatal(m.overlay.input)
	}
	m = update(t, m, keyMsg("esc"))
	if m.overlay.input == "" || !strings.Contains(m.View(), "esc again") {
		t.Fatal(m.View())
	}
	m = update(t, m, keyMsg("esc"), tea.KeyMsg{Type: tea.KeyCtrlY})
	if m.overlay.input != "draft\ntwo" {
		t.Fatal("draft not restored")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	if m.overlay.input != "" || !strings.Contains(m.View(), "ctrl+c again to exit") {
		t.Fatal(m.View())
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("second Ctrl+C should exit")
	}
	m = update(t, m, exitDisarmMsg{at: m.exitArmed}, tea.KeyMsg{Type: tea.KeyCtrlC})
	if !strings.Contains(m.View(), "ctrl+c again to exit") {
		t.Fatal("expired confirmation should rearm")
	}
}

func TestHubFindPinGroupAndRemove(t *testing.T) {
	rows := []hubSession{{SessionID: "one", Directory: "/a", Name: "alpha", State: core.TaskRunning}, {SessionID: "two", Directory: "/b", Name: "beta", State: core.TaskCompleted}}
	m := update(t, agentModel(), agentHubLoadedMsg{sessions: rows}, tea.KeyMsg{Type: tea.KeyCtrlF}, keyMsg("beta"))
	if flat := m.overlay.flat(); len(flat) != 1 || flat[0] != 1 {
		t.Fatal(flat)
	}
	m = update(t, m, keyMsg("esc"), tea.KeyMsg{Type: tea.KeyDown, Alt: true}, tea.KeyMsg{Type: tea.KeyCtrlT})
	if !m.overlay.pinned["two"] || m.overlay.flat()[0] != 1 {
		t.Fatal("pin or group jump failed")
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlS}, agentHubLoadedMsg{sessions: rows, refresh: true})
	if m.overlay.sel != 0 || !strings.Contains(m.View(), "/a") {
		t.Fatal(m.View())
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlX})
	if len(m.overlay.flat()) != 2 || !strings.Contains(m.View(), "again to remove") {
		t.Fatal(m.View())
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyCtrlX}, agentHubLoadedMsg{sessions: rows, refresh: true})
	if len(m.overlay.flat()) != 1 {
		t.Fatal("removed row came back on refresh")
	}
}

func TestHubFailedSessionShowsReason(t *testing.T) {
	t.Parallel()
	m := agentModel()
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{
		{Current: true, SessionID: "ses_me", State: core.TaskCompleted},
		{SessionID: "ses_f", AgentID: "agt_f", Name: "onlybash-cli", TaskID: "t_f", State: core.TaskFailed, Brief: "hi", Error: "provider: 401 unauthorized"},
	}})
	m = update(t, m, keyMsg("down"), keyMsg("enter"))
	if m.viewKey != "t_f" {
		t.Fatalf("enter should view the failed session, key=%q", m.viewKey)
	}
	if out := stripANSI(m.View()); !strings.Contains(out, "✗ Failed: provider: 401 unauthorized") {
		t.Fatalf("failure reason missing:\n%s", out)
	}
}

// A follow-up sent from a session opened in the hub (not a subagent row)
// keeps the view live until the follow-up ends, so its reply is shown.
func TestHubSessionFollowUpRefreshesView(t *testing.T) {
	t.Parallel()
	m := agentModel()
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{
		{Current: true, SessionID: "ses_me", State: core.TaskCompleted},
		{SessionID: "ses_h", AgentID: "agt_h", Name: "onlybash-cli", TaskID: "t_h", State: core.TaskCompleted, Brief: "PELICAN"},
	}})
	m = update(t, m, keyMsg("down"), keyMsg("enter"))
	if m.viewKey != "t_h" {
		t.Fatalf("enter should view the hub session, key=%q", m.viewKey)
	}
	m = update(t, m, agentActionMsg{key: "t_h", what: "send", resumed: "t_f"})
	e := m.viewedEntry()
	if e == nil || !e.live() || e.Resumed != "t_f" {
		t.Fatalf("viewed entry should be live after a follow-up: %+v", e)
	}
	if !m.needsPolling() {
		t.Fatal("the view should keep polling")
	}
	reply := []map[string]any{{"role": "user", "content": "Now reply HERON"}, {"role": "assistant", "content": "HERON"}}
	// A transcript read while the follow-up still runs keeps it live.
	m = update(t, m, agentViewMsg{key: "t_h", entries: reply[:1], resumed: "t_f"})
	if e := m.viewedEntry(); !e.live() {
		t.Fatal("still running: should stay live")
	}
	fin := time.Now()
	m = update(t, m, agentViewMsg{key: "t_h", entries: reply, resumed: "t_f", done: &core.Task{State: core.TaskCompleted, FinishedAt: &fin}})
	if e := m.viewedEntry(); e.live() || e.State != core.TaskCompleted {
		t.Fatalf("follow-up finished: entry should settle, got %+v", e)
	}
}

// TestHubCtrlXTwiceDeletesSession: the second ctrl+x deletes the session on
// the daemon whatever its state (a running one, and a background session
// with no task, were only hidden before), and a failed delete shows the
// row again.
func TestHubCtrlXTwiceDeletesSession(t *testing.T) {
	var mu sync.Mutex
	var deleted []string
	fail := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/v1/sessions/") {
			if fail {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			deleted = append(deleted, strings.TrimPrefix(r.URL.Path, "/v1/sessions/"))
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	rows := []hubSession{
		{SessionID: "ses_run", Name: "a", TaskID: "t_run", State: core.TaskRunning},
		{SessionID: "ses_bg", Name: "b", Background: true}, // no task: state ""
	}
	m = update(t, m, agentHubLoadedMsg{sessions: rows})
	for _, want := range []string{"ses_run", "ses_bg"} {
		for i, idx := range m.overlay.flat() {
			if m.overlay.sessions[idx].SessionID == want {
				m.overlay.sel = i
			}
		}
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
		m = next.(model)
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
		m = next.(model)
		if cmd == nil {
			t.Fatalf("%s: second ctrl+x sent no delete", want)
		}
		cmd()
		mu.Lock()
		got := append([]string(nil), deleted...)
		mu.Unlock()
		if len(got) == 0 || got[len(got)-1] != want {
			t.Fatalf("deleted %v, want %s", got, want)
		}
	}
	if len(m.overlay.flat()) != 0 {
		t.Fatalf("rows left: %v", m.overlay.flat())
	}

	mu.Lock()
	fail = true
	mu.Unlock()
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{{SessionID: "ses_x", Name: "x", State: core.TaskCompleted}}, refresh: true})
	m.overlay.sel = 0
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	m = next.(model)
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	m = next.(model)
	m = update(t, m, cmd())
	if len(m.overlay.flat()) != 1 {
		t.Fatal("a failed delete should show the row again")
	}
}

// TestHubReplyHidesInputCursor: with the reply box open the cursor is in
// it, so the hub's own "describe a task" bar shows none.
func TestHubReplyHidesInputCursor(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(prev)
	m := newModel(plainOpts())
	m.styles, m.plain = newStyles(false), false
	m.width, m.height = 100, 40
	rows := []hubSession{{SessionID: "ses_a", Name: "a", TaskID: "t_a", State: core.TaskCompleted, Brief: "hi"}}
	m = update(t, m, agentHubLoadedMsg{sessions: rows})
	line := func() string {
		for _, l := range strings.Split(m.View(), "\n") {
			if strings.Contains(stripANSI(l), "escribe a task for a new session") {
				return l
			}
		}
		t.Fatal("no hub input line")
		return ""
	}
	if !strings.Contains(line(), "\x1b[7m") {
		t.Fatalf("focused hub input should show its cursor: %q", line())
	}
	m.overlay.replying = true
	if l := line(); strings.Contains(l, "\x1b[7m") {
		t.Fatalf("cursor left in the hub input while replying: %q", l)
	}
}

// Under `onlybash agents` there is no main conversation: a session opened
// from the hub is the conversation (as with attach), so the footer must not
// list a `main` row that would only start a new, empty session.
func TestAgentsCommandOpensOnlyTheSession(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	o.AgentHub = true
	m := newModel(o)
	m.width, m.height = 100, 40
	rows := []hubSession{{SessionID: "ses_cli", TaskID: "tsk_cli", AgentID: "agt_cli", Name: "onlybash-cli", State: core.TaskCompleted}}
	m = update(t, m, agentHubLoadedMsg{sessions: rows}, tea.KeyMsg{Type: tea.KeyEnter},
		agentViewMsg{key: "tsk_cli", entries: []map[string]any{{"role": "assistant", "content": "cli transcript"}}})
	if m.overlay != nil || m.viewKey != "tsk_cli" {
		t.Fatalf("enter did not open the session: viewKey=%q", m.viewKey)
	}
	if rows := m.panelRows(); len(rows) != 0 {
		t.Fatalf("panel rows = %d, want none (no main, no second copy of the session)", len(rows))
	}
	v := m.View()
	if !strings.Contains(v, "cli transcript") || strings.Contains(v, "main") || strings.Contains(v, "↓ to manage") {
		t.Fatalf("footer should show only the opened session:\n%s", v)
	}
	// Esc on the finished session goes back to the hub, never to a blank main.
	m = update(t, m, keyMsg("esc"))
	if m.viewKey != "tsk_cli" {
		t.Fatal("esc dropped the session into an empty main conversation")
	}

	// Outside `onlybash agents`, main stays listed beside the viewed session.
	n := agentModel()
	n.viewAgent(subagentEntry{TaskID: "tsk_cli", SessionID: "ses_cli", AgentID: "agt_cli", Name: "onlybash-cli", State: core.TaskCompleted})
	if rows := n.panelRows(); len(rows) != 2 || rows[0].entry != -1 {
		t.Fatalf("chat panel rows = %+v, want main + session", rows)
	}
}

// Typing while a live subagent is viewed posts to its running turn
// (POST /v1/sessions/{id}/messages) — the same mid-turn delivery the main
// conversation gets — instead of starting a new follow-up task.
func TestTypingToLiveSubagentPostsToTurn(t *testing.T) {
	var mu sync.Mutex
	var posted []string
	var submitted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/messages"):
			posted = append(posted, strings.TrimPrefix(r.URL.Path, "/v1/sessions/"))
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"status":"queued"}`))
		case r.Method == "POST" && strings.Contains(r.URL.Path, "/tasks"):
			submitted = append(submitted, r.URL.Path)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"task_id":"t_new","agent_id":"agt_kid","state":"ACCEPTED"}`))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	// A live child with a session id, viewed.
	e := running("kid", "kid", "research")
	e.SessionID = "ses_kid"
	m.subagents = []subagentEntry{e}
	m.viewKey = "kid"
	m.viewEntry = &m.subagents[0]
	m = update(t, m, keyMsg("please also check the tests"))
	next, cmd := m.Update(keyMsg("enter"))
	m = next.(model)
	if cmd != nil {
		if msg := cmd(); msg != nil {
			next, _ = m.Update(msg)
			m = next.(model)
		}
	}
	mu.Lock()
	gotPosted, gotSubmitted := append([]string(nil), posted...), append([]string(nil), submitted...)
	mu.Unlock()
	if len(gotPosted) != 1 || gotPosted[0] != "ses_kid/messages" {
		t.Fatalf("expected a post to ses_kid, got %v", gotPosted)
	}
	if len(gotSubmitted) != 0 {
		t.Fatalf("should not start a follow-up task, got %v", gotSubmitted)
	}
	// Parity with main: the accepted prompt shows as queued in the agent view.
	if body := stripANSI(m.renderAgentPending()); !strings.Contains(body, "please also check the tests") || !strings.Contains(body, "Queued") {
		t.Fatalf("queued block missing in the agent view:\n%s", body)
	}
}

// A 409 from POST …/messages (the child's turn ended first) falls back to a
// follow-up task, so a message is never lost.
func TestTypingToEndingSubagentFallsBack(t *testing.T) {
	var mu sync.Mutex
	var submitted int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/messages") {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"no turn is running"}`))
			return
		}
		if r.Method == "POST" && strings.Contains(r.URL.Path, "/tasks") {
			submitted++
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"task_id":"t_new","agent_id":"agt_kid","state":"ACCEPTED"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	e := running("kid", "kid", "research")
	e.SessionID = "ses_kid"
	m.subagents = []subagentEntry{e}
	m.viewKey = "kid"
	m.viewEntry = &m.subagents[0]
	m = update(t, m, keyMsg("are you done"))
	next, cmd := m.Update(keyMsg("enter"))
	m = next.(model)
	if cmd != nil {
		if msg := cmd(); msg != nil {
			next, cmd2 := m.Update(msg)
			m = next.(model)
			if cmd2 != nil {
				cmd2()
			}
		}
	}
	mu.Lock()
	got := submitted
	mu.Unlock()
	if got != 1 {
		t.Fatalf("expected a follow-up task after 409, got %d", got)
	}
}

// Opening a backgrounded session from the in-chat agents hub (←) shows it as
// its own conversation — `› Session <id>` and no `main` row — exactly like
// `onlybash agents`, not as a subagent of main.
func TestChatHubSessionOpensAsOwnConversation(t *testing.T) {
	t.Parallel()
	m := agentModel() // AgentHub false: normal `onlybash` chat
	m.width, m.height = 100, 40
	rows := []hubSession{
		{Current: true, SessionID: "ses_me", State: core.TaskCompleted},
		{SessionID: "ses_a", TaskID: "t_a", AgentID: "agt_a", Name: "onlybash-cli", Directory: "/root/python_projects/agt", State: core.TaskCompleted, Brief: "session A"},
		{SessionID: "ses_b", TaskID: "t_b", AgentID: "agt_b", Name: "onlybash-cli", Directory: "/root/python_projects/agt", State: core.TaskCompleted, Brief: "session B"},
	}
	m = update(t, m, agentHubLoadedMsg{sessions: rows})
	for i, idx := range m.overlay.flat() {
		if m.overlay.sessions[idx].SessionID == "ses_a" {
			m.overlay.sel = i
		}
	}
	m = update(t, m, keyMsg("enter"))
	if m.viewKey != "t_a" {
		t.Fatalf("enter did not open session A: viewKey=%q", m.viewKey)
	}
	if rows := m.panelRows(); len(rows) != 0 {
		t.Fatalf("panel rows = %+v, want none (no main, no session row)", rows)
	}
	body := stripANSI(m.agentViewBody(m.width))
	if !strings.HasPrefix(body, "› Session ses_a\n") {
		t.Fatalf("origin = %q, want › Session ses_a", strings.SplitN(body, "\n", 2)[0])
	}
	view := stripANSI(m.View())
	if strings.Contains(view, "From main") || strings.Contains(view, "◯ main") {
		t.Fatalf("hub session shown as a subagent of main:\n%s", view)
	}
}

// A real subagent (delegated child) viewed in the panel still reads
// `› From main` with the `main` row, so the fix does not over-broaden.
func TestPanelSubagentStillFromMain(t *testing.T) {
	t.Parallel()
	e := running("t1", "alpha", "a")
	e.Model = "small-1"
	m := agentModel(e)
	m.width, m.height = 100, 40
	m = update(t, m, keyMsg("down"), keyMsg("down"), keyMsg("enter"))
	if m.viewKey != "t1" {
		t.Fatalf("enter did not view subagent: viewKey=%q", m.viewKey)
	}
	if e := m.viewedEntry(); e == nil || e.HubSession {
		t.Fatalf("subagent wrongly marked HubSession: %+v", e)
	}
	if got := strings.SplitN(m.agentViewBody(m.width), "\n", 2)[0]; stripANSI(got) != "› From main · small-1" {
		t.Fatalf("origin = %q, want › From main and the model", got)
	}
	rows := m.panelRows()
	if len(rows) != 2 || rows[0].entry != -1 {
		t.Fatalf("panel rows = %+v, want main + subagent", rows)
	}
}

// TestHubMarksSpawnedSessions: a session another session started with
// spawn_session shows who started it.
func TestHubMarksSpawnedSessions(t *testing.T) {
	t.Parallel()
	m := agentModel()
	m = update(t, m, agentHubLoadedMsg{sessions: []hubSession{
		{Current: true, SessionID: "ses_me", State: core.TaskCompleted},
		{SessionID: "ses_s", AgentID: "agt_s", Name: "onlybash-cli", Title: "demo", TaskID: "t_s", State: core.TaskRunning, Brief: "write hello", SpawnedBy: "main"},
	}})
	if out := stripANSI(m.View()); !strings.Contains(out, "demo  ↳ main · write hello") {
		t.Fatalf("spawned row missing marker:\n%s", out)
	}
}

func TestSessionNoticeRow(t *testing.T) {
	t.Parallel()
	got := sessionNoticeRow(&Options{Plain: true}, map[string]any{"name": "demo", "outcome": "completed", "summary": "hello.txt written"})
	if got != "● Session \"demo\" finished: completed\n  ⎿  hello.txt written\n" {
		t.Fatalf("row: %q", got)
	}
}

func TestSpawnToolRowsHavePreviews(t *testing.T) {
	t.Parallel()
	if got := toolPreview("spawn_session", map[string]any{"command": "demo · ./demo"}); got != "demo · ./demo" {
		t.Fatalf("spawn_session preview %q", got)
	}
	if got := toolPreview("session_status", map[string]any{"command": "list"}); got != "list" {
		t.Fatalf("session_status preview %q", got)
	}
	if toolDisplayName("spawn_session") != "Session" || toolDisplayName("session_status") != "SessionStatus" {
		t.Fatal("display names")
	}
}

// S33-2: at 10k tasks over 1k sessions the hub's request returns one task per
// session, and the same rows as grouping the old full scan with the same code.
func TestHubNarrowRequestMatchesFullScan(t *testing.T) {
	tasks, sessions := seedHubStore(1000, 10)
	hub := newHubServer(tasks, sessions, nil)
	srv := httptest.NewServer(hub)
	defer srv.Close()
	c := client.New(srv.URL)
	ctx := context.Background()
	current := "ses_0001"

	hub.setIgnore(true) // the old hub saw both lists whole
	fullTasks, err := c.ListTasks(ctx, map[string]string{"slim": "true"})
	if err != nil {
		t.Fatal(err)
	}
	fullSessions, err := c.ListSessions(ctx, map[string]string{"slim": "true"})
	if err != nil {
		t.Fatal(err)
	}
	want := groupHubSessions(fullTasks, fullSessions, current, "")

	hub.setIgnore(false) // the hub's own request
	hub.resetCounts()
	got, _, err := fetchHubSessions(ctx, c, current, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	hub.mu.Lock()
	taskRows := hub.taskRows
	hub.mu.Unlock()
	if taskRows != 1000 {
		t.Fatalf("hub request returned %d task rows, want one per session (1000)", taskRows)
	}
	sameHubRows(t, want, got)
}

// S33-5: HubDirectory=/p includes /p/x and excludes /project2: it is a path
// prefix, not a string prefix.
func TestHubDirectoryIsAPathPrefix(t *testing.T) {
	t.Parallel()
	tasks := []*core.Task{
		{ID: "tsk_exact", SessionID: "ses_exact", AgentID: "agt_1", Metadata: map[string]string{"project_dir": filepath.FromSlash("/p")}},
		{ID: "tsk_below", SessionID: "ses_below", AgentID: "agt_2", Metadata: map[string]string{"project_dir": filepath.FromSlash("/p/x")}},
		{ID: "tsk_sibling", SessionID: "ses_sibling", AgentID: "agt_3", Metadata: map[string]string{"project_dir": filepath.FromSlash("/project2")}},
	}
	sessions := []*core.Session{
		{ID: "ses_ws_below", Workspace: filepath.FromSlash("/p/x"), Title: "below"},
		{ID: "ses_ws_sibling", Workspace: filepath.FromSlash("/project2"), Title: "sibling"},
	}
	rows := groupHubSessions(tasks, sessions, "", filepath.FromSlash("/p"))
	got := map[string]bool{}
	for _, h := range rows {
		got[h.SessionID] = true
	}
	for _, id := range []string{"ses_exact", "ses_below", "ses_ws_below"} {
		if !got[id] {
			t.Fatalf("%s should be under /p: %+v", id, rows)
		}
	}
	for _, id := range []string{"ses_sibling", "ses_ws_sibling"} {
		if got[id] {
			t.Fatalf("%s is /project2, not under /p: %+v", id, rows)
		}
	}
}

// S33-6: against a server that ignores the new parameters, the hub renders
// every row it did before (the fallback is transparent).
func TestHubFallsBackWhenServerIgnoresFilters(t *testing.T) {
	tasks, sessions := seedHubStore(30, 4)
	hub := newHubServer(tasks, sessions, nil)
	hub.setIgnore(true) // an older server
	srv := httptest.NewServer(hub)
	defer srv.Close()
	c := client.New(srv.URL)
	ctx := context.Background()

	got, _, err := fetchHubSessions(ctx, c, "ses_0001", nil, "/p")
	if err != nil {
		t.Fatal(err)
	}
	allTasks, err := c.ListTasks(ctx, map[string]string{"slim": "true"})
	if err != nil {
		t.Fatal(err)
	}
	allSessions, err := c.ListSessions(ctx, map[string]string{"slim": "true"})
	if err != nil {
		t.Fatal(err)
	}
	want := groupHubSessions(allTasks, allSessions, "ses_0001", "/p")
	sameHubRows(t, want, got)

	m := agentModel()
	m.width, m.height = 100, 40
	m.overlay = &overlayState{sessions: got}
	out := stripANSI(m.renderAgentHub(100, 40))
	for _, h := range got {
		if h.SessionID == "" {
			continue
		}
		if !strings.Contains(out, h.SessionID) && !strings.Contains(out, hubDisplayName(h)) {
			t.Fatalf("row %s missing from the hub:\n%s", h.SessionID, out)
		}
	}
}

// A pin is the session's, so it is there again in the next hub, and what was
// just chosen here wins over a list that was fetched before.
func TestHubPinIsStored(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+strings.TrimSpace(string(b)))
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	rows := []hubSession{{SessionID: "one", State: core.TaskCompleted}, {SessionID: "two", State: core.TaskCompleted, Pinned: true}}
	m := agentModel()
	m.opts.Client = client.New(srv.URL)
	m = update(t, m, agentHubLoadedMsg{sessions: rows})
	if m.overlay.flat()[0] != 1 {
		t.Fatal("the stored pin is not shown")
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	if msg := cmd(); msg != nil {
		t.Fatal(msg)
	}
	if len(got) != 1 || got[0] != `PATCH /v1/sessions/two {"pinned":false}` {
		t.Fatal(got)
	}
	m = update(t, next.(model), agentHubLoadedMsg{sessions: rows, refresh: true})
	if m.overlay.isPinned(rows[1]) {
		t.Fatal("an older list pinned it again")
	}
	m = update(t, m, agentActionMsg{key: "two", what: "pin", err: io.EOF})
	if !m.overlay.isPinned(rows[1]) {
		t.Fatal("a pin that was not taken off is not shown")
	}
}

// The colour of an agent file is on the mark and the name, not on the rest.
func TestPanelAgentColour(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	defer lipgloss.SetColorProfile(prev)
	e := running("t1", "alpha", "Count words")
	e.Color = "purple"
	m := agentModel(e, running("t2", "beta", "Read"))
	m.styles = newStyles(false)
	panel, _ := m.renderAgentPanel(100)
	lines := strings.Split(panel, "\n")
	name := coloured(agentColour("purple"), "").Render("◯ alpha")
	if !strings.HasPrefix(lines[1], "  "+name) || !strings.Contains(name, "141") || strings.Contains(lines[2], "141") {
		t.Errorf("%q\n%q", lines[1], lines[2])
	}
}

// The model of a subagent comes with the event of its start, and with its task
// for who opens the conversation later (card #425).
func TestSubagentNamesItsModel(t *testing.T) {
	t.Parallel()
	m := agentModel()
	m.applySubagentEvent(&core.Event{Type: "subagent.started", TaskID: "root", Data: map[string]any{"child_task_id": "c1", "model": "small-1"}})
	if got := m.subagents[0].Model; got != "small-1" {
		t.Errorf("from the event: %q", got)
	}
	if e := entryFromTask(&core.Task{ID: "c1", Metadata: map[string]string{"model": "small-1"}}, 0); e.Model != "small-1" {
		t.Errorf("from the task: %q", e.Model)
	}
}
