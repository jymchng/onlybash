package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func demoRun(state string) client.Shell {
	start := time.Now().Add(-90 * time.Second)
	end := start.Add(40 * time.Second)
	s := client.Shell{ID: "sh_1", State: state, Background: true, StartedAt: start, Workflow: &client.WorkflowRun{
		Name: "triage", Phases: []client.WorkflowPhase{{Title: "Read"}, {Title: "Sort"}}, Tokens: 12400, CostUSD: 0.5,
		Agents: []client.WorkflowAgent{
			{ID: 1, Label: "issue 12", Phase: "Read", State: "completed", TaskID: "t1", StartedAt: &start, EndedAt: &end, Prompt: "Read issue 12", Result: "It needs a test"},
			{ID: 2, Label: "issue 14 \x1b[31mred", Phase: "Read", State: "running", TaskID: "t2", StartedAt: &start},
			{ID: 3, Label: "issue 20", Phase: "Read", State: "queued"},
			{ID: 4, Label: "early", State: "completed", StartedAt: &start, EndedAt: &end},
		}}}
	if state != "running" {
		s.EndedAt = &end
	}
	return s
}

func runsModel(t *testing.T, shells ...client.Shell) *model {
	t.Helper()
	m := &model{opts: Options{}, styles: newStyles(false), width: 80, height: 30, shells: shells}
	return m
}

func TestWorkflowRunsView(t *testing.T) {
	run := demoRun("running")
	other := demoRun("killed")
	other.ID, other.Workflow = "sh_0", &client.WorkflowRun{Name: "old"}
	m := runsModel(t, other, run)
	m.openRuns("")
	see := func(want ...string) {
		t.Helper()
		v := ansi.Strip(m.renderRunsSheet(80))
		for _, w := range want {
			if !strings.Contains(v, w) {
				t.Fatalf("%q is not in:\n%s", w, v)
			}
		}
		for l := range strings.SplitSeq(m.renderRunsSheet(60), "\n") {
			if lipgloss.Width(l) > 60 {
				t.Fatalf("wider than 60: %q", l)
			}
		}
	}
	press := func(keys ...tea.KeyType) {
		for _, k := range keys {
			m.handleRunsKey(tea.KeyMsg{Type: k})
		}
	}
	see("❯ ● triage · running · 2/4 agents · 1m 30s · 12.4k tokens · $0.50", "old · stopped")
	press(tea.KeyEnter)
	if m.runs.run != "sh_1" {
		t.Fatalf("opened %q", m.runs.run)
	}
	m.runs.got(m, shellDetailMsg{id: "sh_1", shell: &run})
	see("❯ ● Read  1/3 agents", "○ Sort  0/0 agents", "✔ Agents  1/1 agent", "x to stop the run")
	press(tea.KeyEnter)
	see("❯ ✔ issue 12 · completed · 40s", "○ issue 20 · queued")
	if v := m.renderRunsSheet(80); strings.Contains(v, "\x1b[31mred") {
		t.Fatal("an agent's label coloured the screen")
	}
	press(tea.KeyEnter)
	see("Read issue 12", "It needs a test")
	press(tea.KeyLeft, tea.KeyLeft, tea.KeyLeft)
	if m.runs.run != "" || m.runs.cursor != 0 {
		t.Fatalf("%+v", m.runs)
	}
	press(tea.KeyEsc)
	if m.runs != nil {
		t.Fatal("still open")
	}
}

// All of a script can be read before the answer, and what is left is said.
func TestWorkflowQuestionScrolls(t *testing.T) {
	var script []string
	for i := range 100 {
		script = append(script, fmt.Sprintf("  line%03d()", i))
	}
	m := runsModel(t)
	m.question = &questionSheet{questions: []core.Question{{Kind: core.QuestionPermission, Header: "Run a workflow", Action: actionWorkflow,
		Question: "w: d\n\n" + strings.Join(script, "\n"), Options: []core.QuestionOption{{Label: "Yes, run it"}, {Label: "No"}}}},
		cursor: []int{0}, picked: []map[int]bool{{}}, other: []string{""}, ready: true}
	seen := map[string]bool{}
	for range 20 {
		v := ansi.Strip(m.renderQuestionSheet(80))
		if n := strings.Count(v, "\n"); n > m.height {
			t.Fatalf("%d lines in a window of %d", n, m.height)
		}
		for _, l := range script {
			if strings.Contains(v, "  "+l+"\n") {
				seen[l] = true
			}
		}
		if strings.Contains(v, "the end") {
			break
		}
		if !strings.Contains(v, "pgdown to read on") {
			t.Fatal("it does not say that there is more:\n" + v)
		}
		m.questionKey(tea.KeyMsg{Type: tea.KeyPgDown})
	}
	if len(seen) != 100 {
		t.Fatalf("%d of 100 lines could be read", len(seen))
	}
	m.questionKey(tea.KeyMsg{Type: tea.KeyPgUp})
	if v := m.renderQuestionSheet(80); strings.Contains(v, "the end") {
		t.Fatal("pgup does nothing")
	}
}
