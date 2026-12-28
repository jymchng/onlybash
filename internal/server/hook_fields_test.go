package server

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// What a Stop hook hears of the work that goes on: a command, a subagent and a
// reminder, with the fields of Claude Code's page (hooks, read 2026-12-28).
func TestWhatAStopHookHears(t *testing.T) {
	ended := make(chan struct{})
	long := strings.Repeat("é", 1003)
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		if strings.Contains(req.Messages[0].Content, "look-7741") {
			select {
			case <-ended:
			case <-ctx.Done():
			}
			return answer("seen"), nil
		}
		if len(req.Messages) > 1 {
			return answer("done"), nil
		}
		return answer("", model.ToolCall{ID: "a", Name: "bash", Arguments: `{"command":"sleep 30","description":"tail logs","run_in_background":true}`},
			model.ToolCall{ID: "b", Name: "task", Arguments: `{"agent_id":"Explore","input":"look-7741","description":"look around"}`}), nil
	})
	t.Cleanup(func() { close(ended) })
	w.srv.schedules.start()
	first := waitTask(t, w.srv, w.mustSubmit("", "go", interactive))
	if _, err := w.remind(first.SessionID, runtime.Reminder{Action: "create", Prompt: long, Weekly: "mon,fri 09:05"}); err != nil {
		t.Fatal(err)
	}
	session := &core.Session{ID: first.SessionID}
	f := w.srv.executor.hookFields(first, session, first.SessionID)
	var got map[string]any
	var tasks []map[string]any
	// The subagent starts in the background: the turn can be over before it has a task.
	for end := time.Now().Add(10 * time.Second); len(tasks) < 2 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		got = f.Waiting(t.Context())
		tasks, _ = got["background_tasks"].([]map[string]any)
	}
	if len(tasks) != 2 || f.MainTranscript != "" {
		t.Fatalf("%v %q", got, f.MainTranscript)
	}
	for i, want := range []map[string]any{
		{"type": "shell", "status": "running", "description": "tail logs", "command": "sleep 30"},
		{"type": "subagent", "status": "running", "description": "look around", "agent_type": "Explore"},
	} {
		id, _ := tasks[i]["id"].(string)
		delete(tasks[i], "id")
		if id == "" || len(tasks[i]) != len(want) {
			t.Errorf("%q %v", id, tasks[i])
		}
		for k, v := range want {
			if s, _ := tasks[i][k].(string); !strings.EqualFold(s, v.(string)) {
				t.Errorf("%s: %v, want %v", k, tasks[i][k], v)
			}
		}
	}
	crons, _ := got["session_crons"].([]map[string]any)
	if len(crons) != 1 || crons[0]["schedule"] != "5 9 * * 1,5" || crons[0]["recurring"] != true || crons[0]["prompt"] != strings.Repeat("é", 1000)+"… [+3 chars]" {
		t.Errorf("%v", crons)
	}
	child := w.srv.executor.hookFields(&core.Task{ID: "tsk_x"}, &core.Session{ID: "ses_child"}, first.SessionID)
	if !strings.HasSuffix(child.MainTranscript, filepath.Join(first.SessionID, "memory", "transcript.json")) {
		t.Errorf("%q", child.MainTranscript)
	}
}

func TestScheduleAsCron(t *testing.T) {
	at := time.Date(2026, 12, 31, 23, 5, 0, 0, time.Local)
	for want, s := range map[string]core.Schedule{
		"5 23 31 12 *": {At: &at}, "0 9 * * *": {Daily: "09:00"}, "30 17 * * 0,6": {Weekly: "sat,sun 17:30"},
		"* * * * *": {EverySeconds: 60}, "*/15 * * * *": {EverySeconds: 900}, "0 * * * *": {EverySeconds: 3600}, "0 */6 * * *": {EverySeconds: 6 * 3600},
	} {
		if got := s.Cron(); got != want {
			t.Errorf("%+v: %q, want %q", s, got, want)
		}
	}
	for _, every := range []int64{90, 7 * 60, 5 * 3600, 86400 * 2} {
		if got := (&core.Schedule{EverySeconds: every}).Cron(); got != "" {
			t.Errorf("every %d seconds is no cron expression: %q", every, got)
		}
	}
}
