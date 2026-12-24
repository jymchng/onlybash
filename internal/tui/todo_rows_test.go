package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// todoEvent builds a todo.updated event as the runtime emits it.
func todoEvent(items ...[3]string) *core.Event {
	todos := make([]any, 0, len(items))
	for _, it := range items {
		todos = append(todos, map[string]any{"content": it[0], "status": it[1], "activeForm": it[2]})
	}
	return &core.Event{Type: "todo.updated", Data: map[string]any{"todos": todos, "count": len(items)}}
}

// TestTodoRows: the checklist renders with the status glyphs, the in-progress
// item's activeForm, no redundant header, and folds past six rows to "… +N more".
func TestTodoRows(t *testing.T) {
	t.Parallel()
	o := plainOpts()
	items := []todoItem{
		{Content: "Read the code", Status: "completed"},
		{Content: "Run the tests", Status: "in_progress", ActiveForm: "Running the tests"},
		{Content: "Write the docs", Status: "pending"},
	}
	got := RenderTodoBlock(&o, items)
	want := "■ Read the code\n▸ Running the tests\n□ Write the docs\n"
	if got != want {
		t.Fatalf("block:\ngot  %q\nwant %q", got, want)
	}

	// More than six rows folds, keeping the in-progress item visible.
	var many []todoItem
	for i := 0; i < 8; i++ {
		many = append(many, todoItem{Content: "task", Status: "completed"})
	}
	many[7] = todoItem{Content: "the current one", Status: "in_progress", ActiveForm: "Doing the current one"}
	folded := RenderTodoBlock(&o, many)
	if rows := strings.Count(folded, "\n"); rows != maxTodoRows+1 { // 6 rows + tail
		t.Fatalf("folded to %d lines:\n%s", rows, folded)
	}
	if !strings.Contains(folded, "▸ Doing the current one") || !strings.Contains(folded, "… +2 more") {
		t.Fatalf("folded block lost the current item or the tail:\n%s", folded)
	}

	// An empty list draws nothing.
	if RenderTodoBlock(&o, nil) != "" {
		t.Fatal("empty list should draw nothing")
	}
}

// TestTodoEventUpdatesModelInPlace: a second todo.updated replaces the list,
// and the turn summary gains "· N/M todos".
func TestTodoEventUpdatesModelInPlace(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	next, _ := m.Update(eventMsg{ev: todoEvent(
		[3]string{"Read the code", "completed", ""},
		[3]string{"Run the tests", "in_progress", "Running the tests"},
	)})
	m = next.(model)
	if len(m.todos) != 2 || m.todos[1].Status != "in_progress" {
		t.Fatalf("todos after first event: %+v", m.todos)
	}
	// Replacing in full.
	next, _ = m.Update(eventMsg{ev: todoEvent(
		[3]string{"Read the code", "completed", ""},
		[3]string{"Run the tests", "completed", ""},
		[3]string{"Write the docs", "in_progress", "Writing the docs"},
	)})
	m = next.(model)
	if len(m.todos) != 3 || m.todos[2].ActiveForm != "Writing the docs" {
		t.Fatalf("todos after second event: %+v", m.todos)
	}
	if done, total := m.todoCounts(); done != 2 || total != 3 {
		t.Fatalf("counts = %d/%d, want 2/3", done, total)
	}
}

func TestTodoBlockHasNoCounterLabel(t *testing.T) {
	t.Parallel()
	for _, plain := range []bool{true, false} {
		m := newModel(plainOpts())
		m.width, m.height = 80, 30
		m.opts.Plain = plain
		m.todos = []todoItem{{Content: "First", Status: "completed"}, {Content: "Second", Status: "in_progress", ActiveForm: "Doing second"}, {Content: "Third", Status: "pending"}}
		out := stripANSI(RenderTodoBlock(&m.opts, m.todos))
		if strings.Contains(out, "Todos (") || !strings.HasPrefix(out, "■ First\n") || !strings.Contains(out, "▸ Doing second") || !strings.Contains(out, "□ Third") {
			t.Fatalf("block: %q", out)
		}
		if strings.Contains(m.View(), "Todos (") {
			t.Fatal(m.View())
		}
	}
}
