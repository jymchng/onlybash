package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/runtime"
)

// A turn that another agent's message began shows as its message, not as a
// prompt that the person typed: live and read back.
func TestATurnThatAnAgentBeganIsNoPrompt(t *testing.T) {
	o := &Options{Plain: true}
	in := runtime.PeerText(`subagent "look at <it>"`, "ses_a", "a subagent of this conversation, not from the user", "two\nlines", false)
	got := renderShellTurn(o, in, 80)
	if !strings.HasPrefix(got, `● Message from subagent "look at <it>"`) || !strings.Contains(got, "⎿  two") || strings.Contains(got, "agent-message") || strings.Contains(got, "❯") {
		t.Errorf("%q", got)
	}
	for _, typed := range []string{`<agent-message from="x"> what is this?`, "hello"} {
		if got := renderShellTurn(o, typed, 80); got != "" {
			t.Errorf("%q is typed: %q", typed, got)
		}
	}
	m := &model{opts: *o}
	m.addPrompt(in)
	if row := strings.Join(m.history, ""); strings.Contains(row, "❯") || !strings.Contains(row, "● Message from") {
		t.Errorf("live: %q", row)
	}
}
