package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/charmbracelet/bubbles/cursor"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// keyMsg builds a tea.KeyMsg for the given key string.
func keyMsg(s string) tea.KeyMsg {
	switch s {
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "ctrl+x":
		return tea.KeyMsg{Type: tea.KeyCtrlX}
	case "ctrl+k":
		return tea.KeyMsg{Type: tea.KeyCtrlK}
	default:
		// Named keys ("ctrl+b", "tab", "pgdown") are real key events, not
		// text: Update types multi-rune text one rune at a time.
		if k, ok := keyMsgFor(s); ok {
			return k
		}
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
	}
}

// tuiStub serves the endpoints the plain renderer touches.
func tuiStub(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/agents/agt_1/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"task_id":"tsk_1","state":"CREATED"}`))
	})
	mux.HandleFunc("/v1/tasks/tsk_1/events/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		frames := []string{
			`data: {"type":"task.started"}`,
			`data: {"type":"tool.start","data":{"tool":"read_file","command":"README.md"}}`,
			`data: {"type":"task.completed","data":{"tokens":12400,"cost_usd":0.04,"elapsed_ms":18000}}`,
		}
		for _, f := range frames {
			_, _ = io.WriteString(w, f+"\n\n")
			if fl != nil {
				fl.Flush()
			}
		}
	})
	mux.HandleFunc("/v1/tasks/tsk_1/result", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"task_id": "tsk_1", "state": "COMPLETED", "output": "The repository is a Go agent runtime.",
		})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestPlainRendererStreamsTurn(t *testing.T) {
	srv := tuiStub(t)
	stdinReader = strings.NewReader("explain this repository")
	defer func() { stdinReader = nil }()

	var out bytes.Buffer
	o := plainOpts()
	o.Client = client.New(srv.URL)
	o.Out = &out

	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		"OnlyBash v0.1.0",
		"❯ explain this repository",
		"● The repository is a Go agent runtime.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("plain output missing %q:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "● Read") {
		t.Fatalf("plain output missing tool line:\n%s", got)
	}
	if !strings.Contains(got, "Thought for") {
		t.Fatalf("plain output missing status line:\n%s", got)
	}
	if !strings.Contains(got, "Brewed for 18s") || !strings.Contains(got, "12.4k tokens") || !strings.Contains(got, "$0.04") {
		t.Fatalf("plain output missing cost line:\n%s", got)
	}
	if strings.Contains(got, "\x1b[") {
		t.Fatalf("plain output contains ANSI:\n%q", got)
	}
}

func TestPlainRendererNoInput(t *testing.T) {
	stdinReader = strings.NewReader("")
	defer func() { stdinReader = nil }()

	var out bytes.Buffer
	o := plainOpts()
	o.Out = &out
	o.Client = client.New("http://127.0.0.1:0")
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "pipe a task on stdin") {
		t.Fatalf("out %q", out.String())
	}
}

func TestCostVerbCyclesDeterministically(t *testing.T) {
	t.Parallel()
	want := []string{"Brewed", "Pondered", "Noodled", "Brewed", "Marinating", "Simmering", "Cogitating", "Brewed"}
	for i, w := range want {
		if got := CostVerb(i); got != w {
			t.Fatalf("turn %d: got %q want %q", i, got, w)
		}
	}
}

func TestToolSummary(t *testing.T) {
	t.Parallel()
	cases := []struct {
		tools []string
		want  string
	}{
		{nil, ""},
		{[]string{"read_file"}, "read 1 file"},
		{[]string{"read_file", "read_file"}, "read 2 files"},
		{[]string{"bash"}, "ran 1 shell command"},
		{[]string{"bash", "bash"}, "ran 2 shell commands"},
		{[]string{"bash", "read_file"}, "read 1 file, ran 1 shell command"},
		{[]string{"web_search"}, "used 1 tool"},
	}
	for _, c := range cases {
		if got := ToolSummary(len(c.tools), c.tools); got != c.want {
			t.Fatalf("%v: got %q want %q", c.tools, got, c.want)
		}
	}
}

func TestUpdateStreamsEventsIntoTranscript(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 80, 40
	m.startTurn()
	m.running = true

	// A tool event commits a tool line.
	mm, _ := m.Update(eventMsg{ev: &core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "command": "ls"}}})
	m = mm.(model)
	if m.tools != 1 {
		t.Fatalf("tools %d", m.tools)
	}
	if !strings.Contains(strings.Join(m.history, ""), "● Bash") {
		t.Fatalf("history %q", strings.Join(m.history, ""))
	}

	// A completed turn commits status, assistant and cost blocks.
	mm, _ = m.Update(resultMsg{
		final: &core.Event{Type: "task.completed", Data: map[string]any{"tokens": float64(12400), "cost_usd": 0.04, "elapsed_ms": float64(18000)}},
		res:   &client.TaskResult{Output: "done"},
	})
	m = mm.(model)
	joined := strings.Join(m.history, "")
	for _, want := range []string{"Thought for 18s", "● done", "Brewed for 18s", "12.4k tokens", "$0.04"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("history missing %q:\n%s", want, joined)
		}
	}
	if m.running {
		t.Fatal("still running after completion")
	}
}

// shift+tab cycles Claude Code's permission modes: auto → manual →
// accept edits → plan → auto; bypass joins only when allowed at launch.
func TestShiftTabCyclesMode(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	var got []core.PermissionMode
	for i := 0; i < 4; i++ {
		mm, _ := m.Update(keyMsg("shift+tab"))
		m = mm.(model)
		got = append(got, m.opts.Permission)
	}
	want := []core.PermissionMode{core.PermManual, core.PermAcceptEdits, core.PermPlan, core.PermAuto}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("cycle = %v, want %v", got, want)
		}
	}
	if nextPerm(core.PermPlan, true, false) != core.PermBypass || nextPerm(core.PermBypass, true, false) != core.PermAuto {
		t.Fatal("bypass not in the allowed cycle")
	}
	// Card #393: disableAutoMode takes auto out of the cycle.
	if nextPerm(core.PermPlan, false, true) != core.PermManual || nextPerm(core.PermBypass, true, true) != core.PermManual {
		t.Fatal("auto in the cycle although the settings forbid it")
	}
}

func TestEscClosesHelp(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.showHelp = true
	mm, _ := m.Update(keyMsg("esc"))
	m = mm.(model)
	if m.showHelp {
		t.Fatal("help still open")
	}
}

func TestCtrlCTwiceWithFooterNotice(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 30
	mm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = mm.(model)
	if cmd == nil || m.exitArmed.IsZero() {
		t.Fatal("first ctrl+c did not arm exit")
	}
	if !strings.Contains(m.View(), "ctrl+c again to exit") {
		t.Fatalf("no footer notice:\n%s", m.View())
	}
	// Expiry disarms and removes the notice.
	mm, _ = m.Update(exitDisarmMsg{at: m.exitArmed})
	m = mm.(model)
	if strings.Contains(m.View(), "Press Ctrl-C again") {
		t.Fatal("notice survived the timeout")
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = mm.(model)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil || fmt.Sprint(cmd()) != fmt.Sprint(tea.Quit()) {
		t.Fatal("second ctrl+c did not quit")
	}
}

func TestPromptCursorStaysVisible(t *testing.T) {
	m := newModel(plainOpts())
	if m.input.Cursor.Mode() != cursor.CursorStatic || m.input.Cursor.Blink {
		t.Fatal("focused input needs a steady visible cursor")
	}
	if cmd := m.input.Focus(); cmd != nil {
		t.Fatal("refocusing should not schedule a blink")
	}
}

func TestPrintWritesOnlyFinalAnswer(t *testing.T) {
	srv := tuiStub(t)
	o := plainOpts()
	var out bytes.Buffer
	o.Client, o.Out = client.New(srv.URL), &out
	o.PrintResult, o.InitialPrompt = true, "explain"
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "The repository is a Go agent runtime.\n" {
		t.Fatalf("print output %q", got)
	}
}

func TestAnimationRestartsAfterAnIdlePrompt(t *testing.T) {
	m := newModel(plainOpts())
	m = update(t, m, animTickMsg{})
	if m.animScheduled {
		t.Fatal("idle client has a pending animation")
	}
	m = update(t, m, keyMsg("hello"), keyMsg("enter"))
	if !m.running || !m.animScheduled {
		t.Fatal("turn did not schedule its first frame")
	}
	before := m.spinnerGlyph()
	m = update(t, m, animTickMsg{})
	if before == m.spinnerGlyph() || !m.animScheduled {
		t.Fatal("timer failed to advance and reschedule")
	}
	m = update(t, m, turnErrMsg{err: io.EOF}, animTickMsg{})
	if m.animScheduled {
		t.Fatal("animation still scheduled after the final tick")
	}
}

func TestPrintBudgetPreservesAgentLimits(t *testing.T) {
	opts := plainOpts()
	opts.Execution = core.DefaultExecutionConfig() // unlimited by default
	// --max-budget-usd applies: with no agent budget, the flag is the cap.
	opts.MaxCost = 0.25
	if exec := opts.turnExecution(); exec.MaxBudgetUSD != 0.25 {
		t.Fatalf("print budget not applied: %+v", exec)
	}
	// A tighter agent budget is preserved when one is set explicitly.
	opts.Execution.MaxBudgetUSD = 0.10
	opts.MaxCost = 5
	if exec := opts.turnExecution(); exec.MaxBudgetUSD != 0.10 {
		t.Fatalf("did not keep the tighter agent budget: %+v", exec)
	}
	// With no budget anywhere, the run stays unlimited.
	opts.Execution.MaxBudgetUSD = 0
	opts.MaxCost = 0
	if exec := opts.turnExecution(); exec.MaxBudgetUSD != 0 {
		t.Fatalf("unlimited run got a budget: %+v", exec)
	}
	// --max-turns caps an unlimited run, and a tighter explicit agent cap wins.
	opts.MaxTurns = 2
	if exec := opts.turnExecution(); exec.MaxTurns != 2 {
		t.Fatalf("print turn cap not applied: %+v", exec)
	}
	opts.Execution.MaxTurns = 1
	opts.MaxTurns = 5
	if exec := opts.turnExecution(); exec.MaxTurns != 1 {
		t.Fatalf("did not keep the tighter agent turn cap: %+v", exec)
	}
	opts.Execution.MaxTurns = 0
	opts.MaxTurns = 0
	if exec := opts.turnExecution(); exec.MaxTurns != 0 {
		t.Fatalf("unlimited run got a turn cap: %+v", exec)
	}
}

func TestHelpSheetNavigation(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 80, 32
	m.skillCmds = []slashCommand{{Name: "/project-helper", Skill: true, Description: "Explain the project"}}
	m = update(t, m, keyMsg("/help"), keyMsg("enter"), keyMsg("enter"))
	if !strings.Contains(m.View(), "Shortcuts") || !strings.Contains(m.View(), "Help") {
		t.Fatal(m.View())
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRight}, keyMsg("down"), keyMsg("enter"))
	if !strings.Contains(m.View(), "❯ /autocompact") {
		t.Fatal(m.View())
	}
	m = update(t, m, tea.KeyMsg{Type: tea.KeyRight})
	if !strings.Contains(m.View(), "❯ /project-helper") {
		t.Fatal(m.View())
	}
	m = update(t, m, keyMsg("esc"), keyMsg("?"))
	if !strings.Contains(m.View(), defaultPlaceholder) || !strings.Contains(m.View(), "ctrl+s to stash prompt") {
		t.Fatal(m.View())
	}
	m = update(t, m, keyMsg("draft"))
	if m.showHelp || m.input.Value() != "draft" || strings.Contains(strings.Join(m.history, ""), "Shortcuts") {
		t.Fatal(m.View())
	}
}

func TestAttachedCtrlZDetachesFromRunningTask(t *testing.T) {
	opts := plainOpts()
	opts.Attached, opts.ResumeTask, opts.SessionID = true, "tsk_running", "ses_running"
	m := newModel(opts)
	closed := false
	m.cancel = func() { closed = true }
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlZ})
	m = next.(model)
	if cmd == nil || !closed || !m.running || m.steerPending || m.interrupts != 0 {
		t.Fatal("detach should close only the client stream")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("detach should return to the shell")
	}
}

// shellStub serves a print-mode run whose session has the given shells.
func shellStub(t *testing.T, shells string) *client.Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/agents/agt_1/tasks", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"task_id":"tsk_1","state":"CREATED"}`)
	})
	mux.HandleFunc("/v1/tasks/tsk_1/events/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"type":"task.completed","session_id":"ses_1","data":{"output":"done","elapsed_ms":5}}`+"\n\n")
	})
	mux.HandleFunc("/v1/tasks/tsk_1/result", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"task_id":"tsk_1","state":"COMPLETED","output":"done"}`)
	})
	mux.HandleFunc("/v1/sessions/ses_1/shells", func(w http.ResponseWriter, r *http.Request) {
		if shells == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"shells":`+shells+`}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return client.New(srv.URL)
}

// S62-11: print mode names the shells it leaves running, on stderr in text
// mode and in the JSON result, and changes nothing without one.
func TestPrintModeReportsRunningShells(t *testing.T) {
	const running = `[{"id":"sh_1","command":"npm run\ndev \u001b[31m","background":true,"state":"running"},
		{"id":"sh_2","command":"ls","background":true,"state":"completed"},
		{"id":"sh_3","command":"ls","background":false,"state":"running"}]`
	const jsonDone = `{"duration_api_ms":0,"duration_ms":5,"is_error":false,"modelUsage":{},"num_turns":0,"permission_denials":[],"result":"done","session_id":"ses_1","stop_reason":null,"subtype":"success","terminal_reason":"completed","total_cost_usd":0,"type":"result","usage":{"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"input_tokens":0,"output_tokens":0},"uuid":"UUID"}` + "\n"
	jsonShells := `{"background_shells":[{"id":"sh_1","command":"npm run\ndev \u001b[31m"}],` + jsonDone[1:]
	for _, tc := range []struct {
		name, format, shells string
		forget               bool
		out, err             string
	}{
		{"text", "", running, false, "done\n", "1 background shell still running: sh_1 (npm run dev [31m)\n"},
		{"text, none", "", "[]", false, "done\n", ""},
		{"text, older daemon", "", "", false, "done\n", ""},
		{"text, forgotten session", "", running, true, "done\n", ""},
		{"json", "json", running, false, jsonShells, ""},
		{"json, none", "json", "[]", false, jsonDone, ""},
		{"json, older daemon", "json", "", false, jsonDone, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			o := plainOpts()
			o.Client, o.Out, o.Err = shellStub(t, tc.shells), &out, &errOut
			o.PrintResult, o.InitialPrompt, o.OutputFormat, o.NoPersistence = true, "go", tc.format, tc.forget
			if err := Run(context.Background(), o); err != nil {
				t.Fatal(err)
			}
			if sameUUID(out.String()) != tc.out || errOut.String() != tc.err {
				t.Fatalf("stdout %q\nwant   %q\nstderr %q\nwant   %q", out.String(), tc.out, errOut.String(), tc.err)
			}
		})
	}
}
