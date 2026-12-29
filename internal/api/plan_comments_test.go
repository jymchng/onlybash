package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Comments on lines go with the answer to a plan, and with no other.
func TestPlanCommentsWithTheAnswer(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	if err := mem.CreateAgent(ctx, &core.Agent{ID: "agt_1", Name: "a", Model: "m", Version: 1}); err != nil {
		t.Fatal(err)
	}
	if err := mem.CreateTask(ctx, &core.Task{ID: "tsk_1", AgentID: "agt_1", State: core.TaskRunning, CreatedAt: core.Now()}); err != nil {
		t.Fatal(err)
	}
	for id, kind := range map[string]string{"apr_plan": core.QuestionPlan, "apr_other": ""} {
		if err := mem.CreateApproval(ctx, &core.Approval{ID: id, TaskID: "tsk_1", State: core.ApprovalPending, Kind: core.ApprovalKindQuestion, RequestedAt: core.Now(),
			Questions: []core.Question{{Question: "Go?", Kind: kind, Options: []core.QuestionOption{{Label: "Yes"}, {Label: "No"}}}}}); err != nil {
			t.Fatal(err)
		}
	}
	body := map[string]any{"answers": map[string]string{"Go?": "No"}, "plan_comments": []core.PlanComment{{Line: 1, Quote: "1. edit", Text: "why?"}}}
	if rec := doReq(t, srv.Handler(), "POST", "/v1/approvals/apr_other/answer", body, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("another question: %d", rec.Code)
	}
	if rec := doReq(t, srv.Handler(), "POST", "/v1/approvals/apr_plan/answer", body, nil); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	a, err := mem.GetApproval(ctx, "apr_plan")
	if err != nil || a.Answers[core.PlanCommentsAnswer] != `- Line 1 ("1. edit"): why?` {
		t.Errorf("%v, %v", a, err)
	}
}
