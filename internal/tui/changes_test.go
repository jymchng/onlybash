package tui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #483: the changes of a command under it, short in the conversation and
// whole in the transcript view.
func TestChangesBlock(t *testing.T) {
	c := runtime.FileChanges{More: 2, Shared: true, Files: []runtime.ChangedFile{
		{Path: "web/a.go", Added: 1, Removed: 1, Lines: []string{"@@ -9,3 +9,3 @@ func x()", " one", "-two", "+\t2\x1b[31m"}},
		{Path: "new.txt", State: "created", Added: 30, Lines: []string{"@@ -0,0 +1,30 @@"}},
		{Path: "old.txt", State: "deleted", Removed: 1, Lines: []string{"@@ -1 +0,0 @@", "-bye"}},
	}}
	for i := range 30 {
		c.Files[1].Lines = append(c.Files[1].Lines, fmt.Sprintf("+line %d", i+1))
	}
	var v any
	b, _ := json.Marshal(c)
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	short := changesBlock(&Options{Plain: true}, v, changedShown, 60)
	for _, want := range []string{"Changed web/a.go (+1 -1)", "   9   one\n", "  10 - two\n", "  10 +     2", "Created new.txt (+30 -0)", "   1 + line 1\n", "Deleted old.txt (+0 -1)", "… +14 lines", "… and 2 more files changed (/diff)", "Another command ran meanwhile"} {
		if !strings.Contains(short, want) {
			t.Errorf("no %q in\n%s", want, short)
		}
	}
	if strings.Contains(short, "line 18") || strings.Contains(short, "bye") || strings.Contains(short, "\x1b") {
		t.Error(short)
	}
	if all := changesBlock(&Options{Plain: true}, v, 0, flowWidth); !strings.Contains(all, "line 30") || !strings.Contains(all, "bye") || strings.Contains(all, "… +") {
		t.Error(all)
	}
	if got := changesBlock(&Options{}, nil, 0, 60); got != "" {
		t.Error(got)
	}
	// A result in the transcript has them too, in a conversation that is opened again.
	entries := []map[string]any{{"role": "assistant", "tool_calls": []any{map[string]any{"id": "c1", "name": "bash", "arguments": `{"command":"make"}`}}},
		{"role": "tool", "tool_call_id": "c1", "name": "bash", "content": `{"exit_code":0,"stdout":"ok"}`, "changes": v}}
	if got := stripANSI(renderTranscriptEntries(&Options{Plain: true}, plainStyles, entries, flowWidth)); !strings.Contains(got, "Changed web/a.go") {
		t.Error(got)
	}
}
