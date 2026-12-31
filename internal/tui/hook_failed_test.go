package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// A hook that gave no answer is said in the conversation: nothing else shows
// that the call or the prompt was not checked.
func TestHookWithoutAnAnswerIsSaid(t *testing.T) {
	for _, c := range []struct {
		kind string
		data map[string]any
		want string
	}{
		{"hook.missed", map[string]any{"event": "UserPromptSubmit", "source": "managed settings", "name": "/no/such/program", "why": "could not be started (exit code 127)"},
			`⚠ Your administrator's UserPromptSubmit hook "/no/such/program" could not be started (exit code 127). The run goes on without it.`},
		{"hook.finished", map[string]any{"event": "PreToolUse", "source": ".onlybash/settings.json", "command": "./check.sh", "outcome": "error"}, "PreToolUse hook failed: ./check.sh"},
		{"hook.finished", map[string]any{"event": "PreToolUse", "source": ".onlybash/settings.json", "command": "./check.sh", "outcome": "ok"}, ""},
		{"hook.finished", map[string]any{"event": "PostToolUse", "source": ".onlybash/settings.json", "command": "./check.sh", "outcome": "error"}, ""},
	} {
		for _, width := range []int{100, 60} {
			m := newModel(plainOpts())
			m.width, m.height = width, 30
			n := len(m.history)
			m.handleEvent(&core.Event{Type: c.kind, Data: c.data})
			out, _ := m.expandErrors(strings.Join(m.history[n:], ""))
			if got := strings.Join(strings.Fields(stripANSI(out)), " "); got != c.want {
				t.Errorf("%s at %d columns: %q, want %q", c.kind, width, got, c.want)
			}
		}
	}
}
