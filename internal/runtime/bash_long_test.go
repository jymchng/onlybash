package runtime_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/sandbox"
)

// Card #483: a command with long output that went well is not an error for the
// model: its output is cut, and the JSON around it is not cut once more.
func TestLongOutputOfACommandIsNoError(t *testing.T) {
	tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": "make"})), done())
	tr.cfg.Execution.MaxToolOutput = 64 << 10
	tr.exec.results = []*sandbox.ExecResult{{Stdout: "first\n" + strings.Repeat("a line of it\n", 9000) + "last"}}
	if _, err := tr.engine.Run(t.Context(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	result := toolResults(tr.script.requests[1])[0]
	var got struct {
		OK      bool   `json:"ok"`
		Stdout  string `json:"stdout"`
		Omitted int    `json:"stdout_bytes_omitted"`
	}
	if err := json.Unmarshal([]byte(result), &got); err != nil {
		t.Fatal(err)
	}
	if !got.OK || got.Omitted == 0 || !strings.HasPrefix(got.Stdout, "first\n") || !strings.HasSuffix(got.Stdout, "\nlast") || len(got.Stdout) > 66<<10 {
		t.Fatalf("ok %v, %d left out, %d bytes: %.300s", got.OK, got.Omitted, len(got.Stdout), result)
	}
}
