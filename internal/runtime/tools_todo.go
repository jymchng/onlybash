package runtime

// todo_write, Claude Code's TodoWrite: the model's plan-of-record for the
// turn, a checklist it may rewrite in full. The state is working memory, like
// the transcript: it lives in the session folder, survives turns, and is
// never used to rebuild operational state. Each call replaces the whole list
// and is announced as a todo.updated event so clients can draw it in place.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// MaxTodoItems bounds one list; it matches the tool's schema (1–100 items).
const MaxTodoItems = 100

// todo statuses, as Claude Code's TodoWrite defines them.
const (
	TodoPending    = "pending"
	TodoInProgress = "in_progress"
	TodoCompleted  = "completed"
)

// TodoItem is one row of the checklist. Content is the task in the
// imperative ("Run the tests"); ActiveForm is the same task in the present
// continuous ("Running the tests"), shown while it is in progress.
type TodoItem struct {
	Content    string `json:"content"`
	Status     string `json:"status"`
	ActiveForm string `json:"activeForm,omitempty"`
}

// todoArgs is the argument object for the todo_write tool.
type todoArgs struct {
	Todos []TodoItem `json:"todos"`
}

// validTodoStatus reports whether s is one of the three statuses.
func validTodoStatus(s string) bool {
	return s == TodoPending || s == TodoInProgress || s == TodoCompleted
}

// validateTodos checks a list against Claude Code's contract: 1–100 items,
// content and a valid status on each, activeForm on the in-progress one, and
// at most one item in progress. It returns a description of the first
// problem, or "" when the list is valid.
func validateTodos(todos []TodoItem) string {
	if len(todos) == 0 {
		return "todos must have at least one item"
	}
	if len(todos) > MaxTodoItems {
		return fmt.Sprintf("todos must have at most %d items", MaxTodoItems)
	}
	inProgress := 0
	for i, t := range todos {
		if strings.TrimSpace(t.Content) == "" {
			return fmt.Sprintf("item %d: content is required", i+1)
		}
		if !validTodoStatus(t.Status) {
			return fmt.Sprintf("item %d: status must be pending, in_progress or completed", i+1)
		}
		if t.Status == TodoInProgress {
			inProgress++
			if strings.TrimSpace(t.ActiveForm) == "" {
				return fmt.Sprintf("item %d: activeForm is required for the in_progress item", i+1)
			}
		}
	}
	if inProgress > 1 {
		return "at most one item may be in_progress"
	}
	return ""
}

// todoPath is the checklist's file in the run's memory folder.
func todoPath(ws *Workspace) string {
	if ws == nil || ws.Memory == "" {
		return ""
	}
	return filepath.Join(ws.Memory, "todo.json")
}

// saveTodos writes the list atomically, as the transcript is saved.
func saveTodos(path string, todos []TodoItem) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return errs.Errorf("create todo dir: %w", err)
	}
	payload, err := json.MarshalIndent(todos, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".todo-*.tmp")
	if err != nil {
		return errs.Errorf("create todo temp file: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(payload); err != nil {
		cleanup()
		return errs.Errorf("write todo: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return errs.Errorf("close todo: %w", err)
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		return errs.Errorf("chmod todo: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return errs.Errorf("rename todo: %w", err)
	}
	return nil
}

// loadTodos reads a saved list, tolerating a missing or damaged file (an
// empty list either way).
func loadTodos(path string) []TodoItem {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var todos []TodoItem
	if json.Unmarshal(data, &todos) != nil {
		return nil
	}
	return todos
}

// todoTool is the todo_write tool.
func (e *EngineImpl) todoTool(cfg *Config, ws *Workspace) tool {
	statusSchema := map[string]any{
		"type":        "string",
		"description": "pending (not started), in_progress (being worked on now) or completed (done).",
		"enum":        []string{TodoPending, TodoInProgress, TodoCompleted},
	}
	return tool{
		schema: model.ToolSchema{
			Name:        "todo_write",
			Description: todoDescription,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"todos": map[string]any{
						"type":        "array",
						"description": "The full list of tasks, replacing the previous one.",
						"minItems":    1,
						"maxItems":    MaxTodoItems,
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"content":    stringSchema("The task in the imperative, e.g. \"Run the tests\"."),
								"status":     statusSchema,
								"activeForm": stringSchema("The task in the present continuous, e.g. \"Running the tests\"; required when status is in_progress."),
							},
							"required": []string{"content", "status"},
						},
					},
				},
				"required": []string{"todos"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args todoArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			if problem := validateTodos(args.Todos); problem != "" {
				return errorResult("%s", problem)
			}
			if err := saveTodos(todoPath(ws), args.Todos); err != nil {
				return errorResult("cannot save the todo list: %v", err)
			}
			ws.SetTodos(args.Todos)
			inProgress := ""
			done := 0
			for _, t := range args.Todos {
				if t.Status == TodoInProgress {
					inProgress = t.Content
				}
				if t.Status == TodoCompleted {
					done++
				}
			}
			e.emit(cfg, "todo.updated", map[string]any{
				"todos":       args.Todos,
				"count":       len(args.Todos),
				"completed":   done,
				"in_progress": inProgress,
			})
			data := map[string]any{"count": len(args.Todos), "completed": done}
			if inProgress != "" {
				data["in_progress"] = inProgress
			}
			return toolResult{Data: data}
		},
	}
}
