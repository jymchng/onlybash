package runtime

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// A copy taken in the middle of a step ends before it: a model takes no tool
// call without its result.
func TestForkTranscript(t *testing.T) {
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "copy")
	tr := NewTranscript(filepath.Join(from, "memory", "transcript.json"))
	call := func(ids ...string) (out []model.ToolCall) {
		for _, id := range ids {
			out = append(out, model.ToolCall{ID: id, Name: "bash", Arguments: "{}"})
		}
		return out
	}
	entries := []TranscriptEntry{
		{Role: model.RoleUser, Content: "one"},
		{Role: model.RoleAssistant, ToolCalls: call("a", "b")},
		{Role: model.RoleTool, ToolCallID: "a"},
		{Role: model.RoleTool, ToolCallID: "b"},
		{Role: model.RoleAssistant, ToolCalls: call("c", "d")},
		{Role: model.RoleTool, ToolCallID: "c"},
	}
	copied := func(n int) int {
		t.Helper()
		if err := tr.Replace(entries[:n]); err != nil {
			t.Fatal(err)
		}
		if err := ForkTranscript(nil, from, to); err != nil {
			t.Fatal(err)
		}
		c := NewTranscript(filepath.Join(to, "memory", "transcript.json"))
		if err := c.Load(); err != nil {
			t.Fatal(err)
		}
		return c.Len()
	}
	if err := os.MkdirAll(filepath.Join(from, "memory"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(from, "memory", "turn-context.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	for n, want := range map[int]int{1: 1, 2: 1, 3: 1, 4: 4, 5: 4, 6: 4} {
		if got := copied(n); got != want {
			t.Errorf("%d entries: %d copied, want %d", n, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(to, "memory", "turn-context.json")); err != nil {
		t.Error(err)
	}
}
