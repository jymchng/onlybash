package runtime

import "encoding/json"

// todosAt is the todo list as the first at entries leave it, and whether the
// others changed it. /rewind puts it back: the list goes into every request,
// and one that still called the undone work completed made the model report
// that work as done without doing it (card #447).
func todosAt(entries []TranscriptEntry, at int) (list []TodoItem, changed bool) {
	for i := range entries {
		calls := entries[i].ToolCalls
		for k := range calls {
			if calls[k].Name != "todo_write" {
				continue
			}
			if i >= at {
				changed = true // else it may be older than a summary, and stays
				continue
			}
			var args struct{ Todos []TodoItem }
			if json.Unmarshal([]byte(calls[k].Arguments), &args) == nil && validateTodos(args.Todos) == "" {
				list = args.Todos
			}
		}
	}
	return list, changed
}
