package agentdefs

import (
	"slices"
	"testing"
)

func TestAgentTypesInTools(t *testing.T) {
	d, err := Parse("---\nname: a\ndescription: d\ntools: Agent(worker, my-plugin:x), Read\ninitialPrompt: Begin.\n---\n")
	if err != nil || !slices.Equal(d.Tools, []string{"task", "read"}) || !slices.Equal(d.Agents, []string{"worker", "my-plugin:x"}) || d.InitialPrompt != "Begin." || len(d.Warnings) > 0 {
		t.Errorf("%+v %v", d, err)
	}
	for _, bad := range []string{"Agent()", "Agent(a", "Bash(ls)"} {
		if d, err := Parse("---\nname: a\ndescription: d\ntools: " + bad + "\n---\n"); err == nil {
			t.Errorf("%s: %+v", bad, d)
		}
	}
}
