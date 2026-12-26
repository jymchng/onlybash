package tui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #447, what a day of work left on the screen: a TodoWrite row beside the
// list itself, a script that did not say what it is for, and the same summary
// twice, one line apart.
func TestRowsOfATurn(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 100
	m.startTurn()
	todo := func(id string) {
		m = toolEv(m, "tool.start", id, "", map[string]any{"tool": "todo_write"})
		m = toolEv(m, "tool.end", id, "", map[string]any{"tool": "todo_write", "summary": "Completed"})
	}
	script := func(id string) {
		args, _ := json.Marshal(map[string]string{"command": "python3 - <<'PY'\nx\nPY", "description": "Add the edit tests"})
		m = toolEv(m, "tool.start", id, "python3 - <<'PY'\nx\nPY", map[string]any{"arguments": string(args)})
		m = toolEv(m, "tool.end", id, "", map[string]any{"summary": "(No output)"})
	}
	todo("t1")
	script("a")
	todo("t2")
	script("b")
	todo("t3")
	draw := func() string {
		return layoutText(m.expandToolGroups(strings.Join(m.history, "")), m.contentWidth())
	}
	if out := draw(); strings.Contains(out, "Todo") || strings.Contains(out, "Completed") ||
		!strings.Contains(out, "● Ran 2 shell commands (ctrl+o to expand)\n  ⎿  Bash(python3 - <<'PY' … · Add the edit tests)\n") {
		t.Fatalf("rows:\n%s", out)
	}
	if !m.groupSaysAll() {
		t.Fatal("the group row has all calls of the turn")
	}
	m.answer = "Now the last one."
	script("c")
	if m.groupSaysAll() {
		t.Fatal("the last row is one call of three")
	}

	old := stripANSI(renderTranscriptEntries(ptr(plainOpts()), m.styles, []map[string]any{
		{"role": "assistant", "tool_calls": []any{map[string]any{"id": "x", "name": "todo_write", "arguments": `{"todos":[]}`}}},
		{"role": "tool", "tool_call_id": "x", "name": "todo_write", "content": `{"completed":0,"count":3,"ok":true}`},
		{"role": "assistant", "content": "Done."},
	}, 100))
	if strings.Contains(old, "Todo") || strings.Contains(old, "count") || !strings.Contains(old, "Done.") {
		t.Fatalf("read again:\n%s", old)
	}
}

func TestPlanAnsweredWithChanges(t *testing.T) {
	const plan = "Here is OnlyBash's plan:\n\n- one\n- two\n\nWould you like to proceed?"
	got := renderAnswered(stylesFor(ptr(plainOpts())), []core.Question{{Kind: core.QuestionPlan, Question: plan}}, map[string]string{plan: "Weeks start on Monday"}, 60)
	if want := "● Answered OnlyBash's plan:\n  ⎿  Weeks start on Monday\n\n"; got != want {
		t.Fatalf("%q", got)
	}
	if got := renderDeclined(stylesFor(ptr(plainOpts())), []core.Question{{Kind: core.QuestionPlan, Question: plan}}, 60); got != "● User rejected OnlyBash's plan\n\n" {
		t.Fatalf("%q", got)
	}
}

// A /compact can take a minute; its row stood still.
func TestCompactShowsItsTime(t *testing.T) {
	o := plainOpts()
	o.Client = client.New("http://127.0.0.1:0")
	m := newModel(o)
	m.width, m.height, m.sessionID = 100, 30, "ses_1"
	m.compactCommand("")
	m.started = m.started.Add(-75e9)
	if out := stripANSI(m.View()); strings.Count(out, "Compacting conversation… (1m 15s)") != 1 || strings.Count(out, "Compacting") != 1 || strings.Contains(out, "Tip:") {
		t.Fatalf("while it runs:\n%s", out)
	}
}
