package runtime

import (
	"encoding/json"
	"path/filepath"
)

// CutTranscript keeps the first at entries, for /rewind, and puts the todo
// list back to what it was there. The list goes into every request: one that
// still called the undone work completed made the model report that work as
// done without doing it (card #447).
func CutTranscript(tr *Transcript, at int) error {
	entries := tr.Entries()
	var list []TodoItem // as the kept entries leave it
	changed := false    // by the others; else it may be older than a summary, and stays
	for i := range entries {
		calls := entries[i].ToolCalls
		for k := range calls {
			if calls[k].Name != "todo_write" {
				continue
			}
			if i >= at {
				changed = true
				continue
			}
			var args struct{ Todos []TodoItem }
			if json.Unmarshal([]byte(calls[k].Arguments), &args) == nil && validateTodos(args.Todos) == "" {
				list = args.Todos
			}
		}
	}
	if err := tr.Replace(entries[:at]); err != nil || !changed {
		return err
	}
	return saveTodos(filepath.Join(filepath.Dir(tr.Path()), "todo.json"), list)
}
