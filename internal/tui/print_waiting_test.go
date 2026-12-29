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

// An administrator's hook that gave no answer is said, whatever the output is.
func TestMissedManagedHookNote(t *testing.T) {
	var out bytes.Buffer
	(&waitingNote{}).see(&Options{Err: &out, OutputFormat: "json"}, &core.Event{Type: "hook.missed",
		Data: map[string]any{"event": "PreToolUse", "source": "managed", "name": "check.sh", "why": "took longer than 5s"}})
	if got := out.String(); got != "Warning: your administrator's PreToolUse hook \"check.sh\" took longer than 5s. The run goes on without it.\n" {
		t.Errorf("%q", got)
	}
}

// Card #P128: what ran past the wait is named, also where stderr is no terminal.
func TestWaitedNote(t *testing.T) {
	var out bytes.Buffer
	(&waitingNote{}).see(&Options{Err: &out}, &core.Event{Type: "run.waited",
		Data: map[string]any{"stopped": []any{"Read the \x1b[31mlogs", ""}, "after_ms": 90000.0}})
	if got := out.String(); got != "Background tasks still running after 1m30s, stopped: Read the logs, a subagent. ONLYBASH_PRINT_BG_WAIT_CEILING_MS changes how long onlybash -p waits (in ms, 0: no limit).\n" {
		t.Errorf("%q", got)
	}
	for set, want := range map[string]string{"": "600000", "0": "0", "1500": "1500", "-3": "600000", "ten": "600000"} {
		t.Setenv("ONLYBASH_PRINT_BG_WAIT_CEILING_MS", set)
		if got := taskMetadata(&Options{PrintResult: true})["background_wait_ms"]; got != want {
			t.Errorf("%q: %q", set, got)
		}
	}
	if got, there := taskMetadata(&Options{})["background_wait_ms"]; there {
		t.Errorf("the terminal has a limit: %q", got)
	}
}
