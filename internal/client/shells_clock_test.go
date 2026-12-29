package client

import (
	"encoding/json"
	"testing"
	"time"
)

// Card #493: the time of a background command and of a workflow's agent is what the
// daemon measured, and goes on from there; the clock's times count for older daemons.
func TestShellRan(t *testing.T) {
	const old = `"started_at":"2026-01-01T00:00:00Z"`
	parse := func(text string) (s Shell) {
		if err := json.Unmarshal([]byte(text), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	run := parse(`{` + old + `,"elapsed_ms":5000,"workflow":{"name":"w","agents":[{"id":1,` + old + `,"elapsed_ms":3000}]}}`)
	in := time.Now().Add(10 * time.Second)
	if d := run.Ran(in).Round(time.Second); d != 15*time.Second {
		t.Errorf("running: %s", d)
	}
	if d := run.Workflow.Agents[0].Ran(in).Round(time.Second); d != 13*time.Second {
		t.Errorf("agent: %s", d)
	}
	ended := parse(`{` + old + `,"ended_at":"2025-12-31T23:00:00Z","elapsed_ms":5000}`)
	if d := ended.Ran(in); d != 5*time.Second {
		t.Errorf("ended: %s", d)
	}
	older := parse(`{` + old + `,"ended_at":"2026-01-01T00:00:07Z"}`)
	if d := older.Ran(in); d != 7*time.Second {
		t.Errorf("of an older daemon: %s", d)
	}
}
