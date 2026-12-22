package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// TestTodosCarryAcrossRuns: a list the model records in one run is in the
// next run's system prompt, from the session's todo.json.
func TestTodosCarryAcrossRuns(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("t1", "todo_write", map[string]any{"todos": []map[string]any{
			{"content": "Read the code", "status": "completed", "activeForm": "Reading the code"},
			{"content": "Run the tests", "status": "in_progress", "activeForm": "Running the tests"},
		}})),
		textTurn("recorded", model.Usage{InputTokens: 100, OutputTokens: 10}),
	)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !run.hasEvent("todo.updated") {
		t.Fatalf("missing todo.updated (got %v)", run.eventTypes())
	}
	if _, err := os.Stat(filepath.Join(run.workdir, "memory", "todo.json")); err != nil {
		t.Fatalf("todo.json not written: %v", err)
	}

	// A second run in the same session sees the list in its prompt.
	next := newTestRun(t, textTurn("do the thing", model.Usage{}))
	next.cfg.Workspace = run.workdir // same session folder
	next.cfg.Session = run.cfg.Session
	next.cfg.Task.SessionID = run.cfg.Session.ID
	next.cfg.TranscriptPath = run.cfg.TranscriptPath
	if _, err := next.engine.Run(context.Background(), next.cfg); err != nil {
		t.Fatalf("second Run: %v", err)
	}
	req := next.script.requests[len(next.script.requests)-1]
	// The list travels in the turn context on the newest message, not in
	// the cache-stable system prompt (PRD-044).
	if strings.Contains(req.System, "## Task list") {
		t.Fatalf("system prompt carries the volatile list:\n%s", req.System)
	}
	reminder := req.Messages[len(req.Messages)-1].Reminder
	if !strings.Contains(reminder, "## Task list") || !strings.Contains(reminder, "[in progress] Running the tests") {
		t.Fatalf("second run's turn context lacks the carried list:\n%s", reminder)
	}
}
