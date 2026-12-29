package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
)

// What ran in the background when the daemon was killed does not just vanish.
func TestLostShellsAreTold(t *testing.T) {
	m := newModel(plainOpts())
	m.sessionID = "ses_1"
	run := client.Shell{ID: "sh_1", State: "running", Background: true, Workflow: &client.WorkflowRun{Name: "walk"}}
	dev := client.Shell{ID: "sh_2", State: "running", Background: true, Command: "npm run dev"}
	over := client.Shell{ID: "sh_3", State: "completed", Background: true, Command: "over"}
	m.applyShells(shellsMsg{session: "ses_1", shells: []client.Shell{run, dev, over}})
	m.applyShells(shellsMsg{session: "ses_1"})
	m.applyShells(shellsMsg{session: "ses_1"})
	h := strings.Join(m.history, "")
	for _, want := range []string{`Workflow "walk" ended with the OnlyBash daemon`, `Background command "npm run dev" ended with the OnlyBash daemon`} {
		if strings.Count(h, want) != 1 {
			t.Errorf("%q is not there once:\n%s", want, h)
		}
	}
	if strings.Count(h, "ended with") != 2 {
		t.Error(h)
	}
}

func TestWorkflowRowNamesFailedAgents(t *testing.T) {
	n := runNotice(&client.Shell{State: "completed", Workflow: &client.WorkflowRun{Name: "walk", Agents: []client.WorkflowAgent{{State: "completed"}, {State: "failed"}}}})
	if !strings.Contains(n.Text, "2 agents, 1 failed") || n.State != "failed" {
		t.Errorf("%+v", n)
	}
}
