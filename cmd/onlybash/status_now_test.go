package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// `onlybash status` shows every kind of long work in one place, and what each
// of them waits for.
func TestStatusShowsWhatRunsAndWaits(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	soon := now.Add(time.Hour)
	answers := map[string]any{
		"/v1/sessions": map[string]any{"sessions": []core.Session{
			{ID: "ses_1", Title: "fix tests"}, {ID: "ses_2", Title: "limiter"}, {ID: "ses_3", Title: "docs", Goal: &core.SessionGoal{Condition: "all pages read", Status: "active"}},
			{ID: "ses_9", Title: "left", Goal: &core.SessionGoal{Condition: "x", Status: "active"}}}},
		"/v1/tasks": map[string]any{"tasks": []core.Task{
			{ID: "tsk_1", SessionID: "ses_1", State: core.TaskWaitingApproval, Input: "make it green", StartedAt: ago(time.Hour)},
			{ID: "tsk_3", SessionID: "ses_3", State: core.TaskRunning, Input: "read them", StartedAt: ago(4 * time.Minute)},
			{ID: "tsk_4", SessionID: "ses_4", ParentTaskID: "tsk_3", State: core.TaskRunning, StartedAt: ago(time.Minute)},
			{ID: "tsk_5", SessionID: "ses_5", ParentTaskID: "tsk_4", State: core.TaskRunning, StartedAt: ago(time.Minute)},
			{ID: "tsk_6", SessionID: "ses_1", State: core.TaskCompleted, Input: "long ago"}}},
		"/v1/approvals": map[string]any{"approvals": []core.Approval{
			{ID: "apr_1", TaskID: "tsk_1", SessionID: "ses_1", Action: "bash", Detail: "make release", RequestedAt: *ago(12 * time.Minute)}}},
		"/v1/workflow-runs": map[string]any{"workflow_runs": []core.WorkflowRun{
			{ID: "wfr_1", SessionID: "ses_2", State: core.WorkflowPaused, PauseReason: "provider_away", PauseDetail: "No connection", ResumeAt: &soon},
			{ID: "wfr_2", SessionID: "ses_3", State: core.WorkflowPaused, PauseReason: "provider_refused", PauseDetail: "no credit"},
			{ID: "wfr_0", SessionID: "ses_1", State: core.WorkflowCompleted}}},
		"/v1/sessions/ses_3/shells": map[string]any{"shells": []client.Shell{
			{ID: "sh_1", Command: "npm run dev", State: "running", Background: true, StartedAt: *ago(26 * time.Hour)},
			{ID: "sh_2", Command: "over", State: "completed", Background: true}}},
		"/v1/schedules": map[string]any{"schedules": []core.Schedule{
			{ID: "sch_2", Name: "broken", Status: core.SchedulePaused, StatusReason: "3 failures in a row"},
			{ID: "sch_1", Name: "nightly", Status: core.ScheduleActive, NextAt: &soon}}},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if a, ok := answers[r.URL.Path]; ok {
			_ = json.NewEncoder(w).Encode(a)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	var out bytes.Buffer
	printNow(context.Background(), client.New(srv.URL), 1, now, &out)
	at := soon.Local().Format("15:04")
	want := []string{
		"waits for you fix tests · since 12m · onlybash attach ses_1 · allow bash? make release",
		"works         docs · for 4m · 2 agents · read them",
		"goal-max      limiter · goes on by itself at " + at + " · provider away · No connection",
		"goal-max      docs · paused, goes on with: onlybash goal-max resume wfr_2 · provider refused no credit",
		"goal          docs · active · all pages read",
		"goal          left · goes on in its terminal, or with a message after: onlybash --resume ses_9 · x",
		"command       docs · for 1d2h · npm run dev",
		"schedule      nightly · next ",
		"schedule      broken · paused, goes on with: onlybash schedule resume sch_2 · 3 failures in a row",
	}
	rest := out.String()
	for _, w := range want {
		_, after, ok := strings.Cut(rest, w)
		if !ok {
			t.Fatalf("%q is missing or in another place:\n%s", w, out.String())
		}
		rest = after
	}
	if strings.Count(out.String(), "\n") != len(want)+2 {
		t.Errorf("more than that:\n%s", out.String())
	}

	// Nothing, and a daemon that does not answer.
	answers = nil
	out.Reset()
	printNow(context.Background(), client.New(srv.URL), 0, now, &out)
	if !strings.Contains(out.String(), "nothing runs, and nothing waits") {
		t.Error(out.String())
	}
	srv.Close()
	out.Reset()
	printNow(context.Background(), client.New(srv.URL), 0, now, &out)
	if strings.Contains(out.String(), "nothing runs") || !strings.Contains(out.String(), "not read: conversations") {
		t.Error(out.String())
	}
}
