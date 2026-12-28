package tui

import (
	"strings"
	"testing"
)

// Card #483: the transcript view names what the conversation does not have.
func TestTranscriptNamesWhatWasLeftOut(t *testing.T) {
	opts := plainOpts()
	o := &opts
	for name, tc := range map[string]struct{ tool, content, want string }{
		"a command": {"bash", `{"ok":true,"exit_code":0,"stdout":"one\ntwo\n","stdout_bytes_omitted":70000,"output_path":"/tmp/out.log"}`,
			"[Not in the conversation: 70.0 KB of stdout, from the middle. The whole output was written to /tmp/out.log.]"},
		"any tool": {"mcp__x__y", `{"ok":false,"error":"tool result exceeded the output cap","truncated":true,"bytes_omitted":5000,"preview":"first\nlast"}`,
			"[Not in the conversation: 5.0 KB of the result, from the middle.]"},
	} {
		got := stripANSI(fullResult(o, tc.tool, tc.content))
		if strings.Count(got, tc.want) != 1 {
			t.Errorf("%s:\n%s", name, got)
		}
		if strings.Contains(tc.content, "preview") && (!strings.Contains(got, "last") || strings.Contains(got, `\n`)) {
			t.Errorf("%s: the part that is there:\n%s", name, got)
		}
	}
	if got := stripANSI(fullResult(o, "bash", `{"ok":true,"stdout":"one\n","exit_code":0}`)); strings.Contains(got, "Not in the") {
		t.Errorf("%s", got)
	}
}
