package hooks

import (
	"encoding/json"
	"testing"
)

// Card #504: hooks on Edit or Write hear of files that a command changed;
// those on Bash too have heard of them with the command.
func TestForFiles(t *testing.T) {
	for matcher, want := range map[string]bool{"Edit|Write": true, "Edit": true, "Write": true, "Edit|MultiEdit|Write": true, "Write.*": true,
		"Bash|Edit": false, "*": false, "": false, "Bash": false, "WebFetch": false} {
		h := parseHandler(PostToolUse, matcher, nil, []byte(`{"type":"command","command":"true"}`))
		r := NewRunner(&Set{Sources: []Source{{Path: "/s.json", Status: StatusApproved, Handlers: []Handler{h}}}}, t.TempDir(), nil)
		if got := r.ForFiles(PostToolUse); got != want || r.ForFiles(PreToolUse) {
			t.Errorf("%q: %v", matcher, got)
		}
		input := json.RawMessage(`{"path":"/w/a.go"}`)
		if got := len(r.jobs(PostToolUse, "edit", input, true))+len(r.jobs(PostToolUse, "write", input, true)) > 0; got != want {
			t.Errorf("%q runs: %v", matcher, got)
		}
	}
	h := parseHandler(PostToolUse, "Edit", nil, []byte(`{"type":"command","command":"true"}`))
	if NewRunner(&Set{Sources: []Source{{Path: "/s.json", Status: StatusUnapproved, Handlers: []Handler{h}}}}, t.TempDir(), nil).ForFiles(PostToolUse) {
		t.Error("nobody approved it")
	}
}
