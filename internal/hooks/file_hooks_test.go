package hooks

import (
	"strings"
	"testing"
)

// Card #393: a hook that waits for Claude Code's file tools sees no change
// made with bash, and that is said once for each matcher.
func TestFileHooks(t *testing.T) {
	for matcher, said := range map[string]bool{
		"Edit|Write": true, "Edit": true, "Write.*": true, "Edit|WebFetch": true,
		"Bash|Edit|Write": false, "Bash": false, "": false, "*": false, ".*": false, "WebFetch": false, "mcp__.*": false,
	} {
		h := parseHandler("PreToolUse", matcher, nil, []byte(`{"type":"command","command":"true"}`))
		got := FileHooks(&Set{Sources: []Source{{Path: "/s.json", Handlers: []Handler{h, h}}}})
		if (len(got) == 1) != said || said && !strings.Contains(got[0], "on "+matcher+" in /s.json") {
			t.Errorf("%q: %q", matcher, got)
		}
	}
}
