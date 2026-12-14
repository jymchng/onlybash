package tui

// The todo list the agent records with todo_write (todo.updated): a compact
// checklist drawn above the composer while a turn runs, and the turn summary
// line ending in "· 3/7 todos". The list is the model's working memory, redrawn
// in place as each call replaces it; it is not part of the transcript.

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/core"
)

// todoItem is one row of the checklist as the TUI keeps it.
type todoItem struct {
	Content    string
	Status     string
	ActiveForm string
}

// maxTodoRows is how many rows the live checklist shows before "… +N more".
const maxTodoRows = 6

// applyTodo folds a todo.updated event into the model.
func (m *model) applyTodo(ev *core.Event) {
	raw, _ := ev.Data["todos"].([]any)
	items := make([]todoItem, 0, len(raw))
	for _, r := range raw {
		obj, ok := r.(map[string]any)
		if !ok {
			continue
		}
		content, _ := obj["content"].(string)
		status, _ := obj["status"].(string)
		active, _ := obj["activeForm"].(string)
		items = append(items, todoItem{Content: content, Status: status, ActiveForm: active})
	}
	m.todos = items
}

// todoCounts reports done and total for the turn summary ("3/7").
func (m model) todoCounts() (done, total int) {
	for _, t := range m.todos {
		if t.Status == "completed" {
			done++
		}
	}
	return done, len(m.todos)
}

// RenderTodoBlock draws the checklist above the composer: a glyph per status
// (■ done, ▸ in progress, □ pending), the in-progress item's activeForm, and
// at most maxTodoRows rows before "… +N more". Empty when there is no list.
func RenderTodoBlock(o Options, todos []todoItem) string {
	if len(todos) == 0 {
		return ""
	}
	st := newStyles(o.Plain)
	var b strings.Builder
	done := 0
	for _, t := range todos {
		if t.Status == "completed" {
			done++
		}
	}
	writeLine := func(style lipgloss.Style, line string) {
		if o.Plain {
			b.WriteString(line + "\n")
		} else {
			b.WriteString(style.Render(line) + "\n")
		}
	}
	writeLine(st.dim, fmt.Sprintf("Todos (%d/%d)", done, len(todos)))
	shown := todosVisible(todos, maxTodoRows)
	for _, t := range shown {
		glyph, label := todoGlyph(t)
		writeLine(todoStyle(st, t), glyph+" "+label)
	}
	if more := len(todos) - len(shown); more > 0 {
		writeLine(st.dim, fmt.Sprintf("  … +%d more", more))
	}
	return b.String()
}

// todosVisible returns the rows to draw: the first limit, with an in-progress
// item drawn after them swapped in so the current task never scrolls off.
func todosVisible(todos []todoItem, limit int) []todoItem {
	if len(todos) <= limit {
		return todos
	}
	shown := append([]todoItem(nil), todos[:limit]...)
	for _, t := range todos[limit:] {
		if t.Status == "in_progress" {
			shown[limit-1] = t
			break
		}
	}
	return shown
}

// todoGlyph returns the status glyph and the label to show for an item: the
// activeForm while in progress, the content otherwise.
func todoGlyph(t todoItem) (glyph, label string) {
	switch t.Status {
	case "completed":
		return "■", t.Content
	case "in_progress":
		if t.ActiveForm != "" {
			return "▸", t.ActiveForm
		}
		return "▸", t.Content
	default:
		return "□", t.Content
	}
}

// todoStyle colours a row by status: done dim, in progress accent, pending
// dim.
func todoStyle(st styles, t todoItem) lipgloss.Style {
	switch t.Status {
	case "in_progress":
		return st.accent
	}
	return st.dim
}
