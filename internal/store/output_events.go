package store

import (
	"sync"

	"github.com/jymchng/onlybash/internal/core"
)

// Live output (tool.output, PRD-048) is several events a second while a
// command runs, each replacing the one before it, and the transcript has the
// result. A store therefore keeps the newest per call (card #136). They are
// not stream frames: those share one bounded tail per task, out of which
// output would push the answer's text.

// keepEndedOutputs is how many finished calls of a task keep their last
// output event, so a reader that wakes, or a server that polls, after the
// call's tool.end still gets the command's last lines.
const keepEndedOutputs = 8

func isOutputEvent(e *core.Event) bool { return e.Type == "tool.output" }

// eventCall is the tool call an event is about, unique across tasks.
func eventCall(e *core.Event) string {
	id, _ := e.Data["tool_call_id"].(string)
	return e.TaskID + "\x00" + id
}

// outputEvents tracks which tool.output events are superseded. The zero
// value is ready to use.
type outputEvents struct {
	mu    sync.Mutex
	tasks map[string]*taskOutputs
}

type taskOutputs struct {
	running map[string]int64 // the newest output event of each running call
	ended   []int64          // of the last finished calls, oldest first
}

// add notes a stored event and returns the sequence of the event of its task
// it makes superfluous, 0 for none.
func (o *outputEvents) add(e *core.Event) (drop int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	t := o.tasks[e.TaskID]
	switch e.Type {
	case "tool.output":
		if t == nil {
			t = &taskOutputs{running: map[string]int64{}}
			if o.tasks == nil {
				o.tasks = map[string]*taskOutputs{}
			}
			o.tasks[e.TaskID] = t
		}
		call := eventCall(e)
		drop = t.running[call]
		t.running[call] = e.Seq
	case "tool.end":
		if t == nil {
			return 0
		}
		call := eventCall(e)
		seq := t.running[call]
		if seq == 0 {
			return 0
		}
		delete(t.running, call)
		t.ended = append(t.ended, seq)
		if len(t.ended) > keepEndedOutputs {
			drop, t.ended = t.ended[0], t.ended[1:]
		}
	case "task.completed", "task.failed", "task.cancelled":
		delete(o.tasks, e.TaskID)
	}
	return drop
}
