package tui

import (
	"strings"
	"testing"
)

// A prompt posted to the viewed agent's running turn shows in the agent view
// as a queued block, exactly like main's, and disappears once the child's
// user.message marks it read.
func TestAgentPendingShowsThenClears(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	e := running("kid", "kid", "research")
	e.SessionID = "ses_kid"
	m.subagents = []subagentEntry{e}
	m.viewKey = "kid"
	m.viewEntry = &m.subagents[0]
	m.view = &agentView{}

	m.addAgentPending("msg_1", "also check the tests")
	got := stripANSI(m.renderAgentPending())
	if !strings.Contains(got, "also check the tests") || !strings.Contains(got, "Queued · ctrl+x ctrl+s to send now") {
		t.Fatalf("queued block missing:\n%s", got)
	}

	m.clearAgentPending([]string{"msg_1"})
	if s := m.renderAgentPending(); s != "" {
		t.Fatalf("pending should clear on read, got %q", s)
	}
}

// The agent view body includes the queued block under the conversation, so a
// mid-turn message to a subagent looks identical to main's queue.
func TestAgentViewBodyShowsPending(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	e := running("kid", "kid", "research")
	e.SessionID = "ses_kid"
	m.subagents = []subagentEntry{e}
	m.viewKey = "kid"
	m.viewEntry = &m.subagents[0]
	m.view = &agentView{replay: newAgentReplay(&m)}
	m.view.replay.order = []string{"t1"} // mark the replay as the drawing path
	m.addAgentPending("msg_1", "please also fix lint")

	body := stripANSI(m.agentViewBody(m.width))
	if !strings.Contains(body, "please also fix lint") || !strings.Contains(body, "Queued · ctrl+x ctrl+s to send now") {
		t.Fatalf("agent view body lacks the queued block:\n%s", body)
	}
}
