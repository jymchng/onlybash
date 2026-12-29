package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
)

// An agent of a workflow shows its latest tool calls with their state and its
// list; enter shows what each was given and the start of what came back.
func TestWorkflowAgentCalls(t *testing.T) {
	var events []map[string]any
	add := func(kind string, data map[string]any) {
		events = append(events, map[string]any{"seq": len(events) + 1, "type": kind, "data": data})
	}
	start := func(id, command string) {
		add("tool.start", map[string]any{"tool_call_id": id, "tool": "bash", "command": command})
	}
	end := func(id, summary string, failed bool, output ...any) {
		add("tool.end", map[string]any{"tool_call_id": id, "summary": summary, "is_error": failed, "output": output})
	}
	for range 9 {
		start("old", "true")
		end("old", "Done", false)
	}
	start("c1", "go vet ./parser")
	end("c1", "Exit code 0", false, "first line", "second line", "third line")
	start("c2", "go test ./parser")
	end("c2", "Error: exit code 1", true, "FAIL parser")
	add("todo.updated", map[string]any{"todos": []any{map[string]any{"content": "Mend the parser", "status": "in_progress"}}})
	start("c3", "sleep 5\necho \x1b[31mred")
	asked := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.String()
		_ = json.NewEncoder(w).Encode(map[string]any{"events": events})
	}))
	t.Cleanup(srv.Close)
	run := demoRun("running")
	run.Workflow.Agents[1].Prompt = strings.Repeat("Read issue 14 well.\n", 12)
	m := runsModel(t, run)
	m.opts.Client = client.New(srv.URL)
	m.openRuns("sh_1")
	m.runs.got(m, shellDetailMsg{id: "sh_1", shell: &run})
	press := func(k tea.KeyMsg) {
		if cmd := m.handleRunsKey(k); cmd != nil {
			if msg, ok := cmd().(runCallsMsg); ok {
				m.runs.calls.add(msg)
				m.runs.calls.add(msg) // twice does no harm
			}
		}
	}
	press(kEnter)
	press(kDown)
	press(kEnter)
	if !strings.HasPrefix(asked, "/v1/tasks/t2/events") {
		t.Fatalf("asked %q", asked)
	}
	view := func() string {
		t.Helper()
		m.runs.scroll = 0
		var all strings.Builder
		for range 60 {
			v := ansi.Strip(m.renderRunsSheet(60))
			for l := range strings.SplitSeq(v, "\n") {
				if lipgloss.Width(l) > 60 {
					t.Fatalf("wider than 60: %q", l)
				}
			}
			all.WriteString(v)
			press(keyRunes("j"))
		}
		return all.String()
	}
	v := view()
	for _, want := range []string{"… 6 more lines", "4 earlier calls", "✔ bash go vet ./parser", "✗ bash go test ./parser · Error: exit code 1", "● bash sleep 5", "▸ Mend the parser", "enter to see all"} {
		if !strings.Contains(v, want) {
			t.Errorf("no %q in\n%s", want, v)
		}
	}
	if strings.Contains(v, "second line") || strings.Contains(m.renderRunsSheet(60), "\x1b[31mred") {
		t.Error("too much is shown")
	}
	press(kEnter)
	v = view()
	for _, want := range []string{"⎿ second line", "⎿ FAIL parser", "enter to see less"} {
		if !strings.Contains(v, want) {
			t.Errorf("whole: no %q in\n%s", want, v)
		}
	}
	if strings.Contains(v, "earlier call") || strings.Contains(v, "more lines") {
		t.Error("not whole:\n" + v)
	}
}
