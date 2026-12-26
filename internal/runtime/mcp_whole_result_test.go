package runtime_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A result under its limit reaches the model whole, also when it is longer
// than other tools' results may be, by the tool's wish or written as JSON.
func TestResultUnderItsLimitIsWhole(t *testing.T) {
	t.Setenv("MAX_MCP_OUTPUT_TOKENS", "")
	for name, c := range map[string]struct {
		text     string
		max      int
		onDemand bool
	}{
		"allowed":           {strings.Repeat("a line of it\n", 11_000), 200_000, false},
		"allowed on demand": {strings.Repeat("a line of it\n", 11_000), 200_000, true},
		"quotes":            {strings.Repeat(`"\"`, 16_000), 0, false},
	} {
		tool := (&mcpServer{}).tool("files", "read", "Read", c.onDemand, "")
		tool.MaxResult = c.max
		tool.Call = func(context.Context, json.RawMessage) (string, bool, error) { return c.text, false, nil }
		ask := call("c", "mcp__files__read", map[string]any{})
		if c.onDemand {
			ask = raw("c", `{"server":"files","tool":"read","arguments":{}}`)
		}
		_, res := mcpRun(t, []runtime.ExternalTool{tool}, nil, []model.ToolCall{ask}...)
		var got struct{ Content, Error string }
		if err := json.Unmarshal([]byte(res[0]), &got); err != nil || got.Content != c.text {
			t.Errorf("%s: %d of %d bytes, %v, %.80s", name, len(got.Content), len(c.text), err, got.Error)
		}
	}
}
