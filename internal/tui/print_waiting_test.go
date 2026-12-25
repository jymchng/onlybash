package tui

import (
	"bytes"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #P38.
func TestWaitingNote(t *testing.T) {
	var w waitingNote
	var out bytes.Buffer
	o := &Options{Err: &out}
	sub := func(kind, id, about string) {
		w.see(o, &core.Event{Type: "subagent." + kind, Data: map[string]any{"child_task_id": id, "description": about, "agent_name": "helper"}})
	}
	sub("started", "t1", "Read the \x1b[31mlogs")
	sub("started", "t2", "")
	sub("started", "t3", "Count lines")
	sub("finished", "t3", "Count lines")
	if got := w.text(2); got != "Waiting for background work to finish: Read the logs, helper" {
		t.Errorf("%q", got)
	}
	if got := w.text(3); got != "Waiting for background work to finish: Read the logs, helper, 1 task" {
		t.Errorf("%q", got)
	}
	w.see(o, &core.Event{Type: "run.waiting", Data: map[string]any{"count": 2.0}})
	if out.Len() > 0 {
		t.Errorf("written though stderr is no terminal: %q", out.String())
	}
}
