package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func pendingQuestion(t *testing.T, srv *Server, taskID string) *core.Approval {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if list, _ := srv.Store.ListApprovals(context.Background(), taskID, core.ApprovalPending); len(list) > 0 {
			return list[0]
		}
	}
	t.Fatal("no question")
	return nil
}

// A question with a limit expires in the store and tells the clients, and
// one that was held waits for the answer.
func TestQuestionTimeLimit(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	_, task := seedAgentAndTask(t, srv, "x")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := client.New(ts.URL)
	ctx := context.Background()
	q := core.Question{Question: "ok?", TimeoutSeconds: 1, Options: []core.QuestionOption{{Label: "Yes"}, {Label: "No"}}}

	_, err := exec.questionAsker(task, nil)(ctx, []core.Question{q})
	if !errors.Is(err, runtime.ErrNoAnswer) {
		t.Fatalf("err %v", err)
	}
	if list, _ := srv.Store.ListApprovals(ctx, task.ID, core.ApprovalExpired); len(list) != 1 {
		t.Fatalf("expired: %d", len(list))
	}
	if err := c.HoldQuestion(ctx, "apr_none"); err == nil {
		t.Fatal("held an unknown question")
	}

	got := make(chan error, 1)
	go func() {
		a, err := exec.questionAsker(task, nil)(ctx, []core.Question{q})
		if err == nil && a["ok?"] != "Yes" {
			err = errors.New("wrong answer")
		}
		got <- err
	}()
	id := pendingQuestion(t, srv, task.ID).ID
	if err := c.HoldQuestion(ctx, id); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1300 * time.Millisecond)
	if err := c.AnswerQuestions(ctx, id, map[string]string{"ok?": "Yes"}, ""); err != nil {
		t.Fatalf("answer after the limit: %v", err)
	}
	if err := <-got; err != nil {
		t.Fatal(err)
	}
}

// The call of an MCP server ended while its question was open: the question is
// settled, and the clients are told to close it.
func TestServerQuestionWithdrawn(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	_, task := seedAgentAndTask(t, srv, "x")
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan error, 1)
	go func() {
		_, err := exec.questionAsker(task, nil)(ctx, []core.Question{{Kind: core.QuestionServer, From: "git", Question: "Which?"}})
		got <- err
	}()
	id := pendingQuestion(t, srv, task.ID).ID
	cancel()
	if err := <-got; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ctx = context.Background()
	if a, err := srv.Store.GetApproval(ctx, id); err != nil || a.State != core.ApprovalExpired {
		t.Errorf("approval %+v %v", a, err)
	}
	evs, _ := srv.Store.ListEvents(ctx, task.ID, 0, 0)
	if last := evs[len(evs)-1]; !slices.ContainsFunc(evs, func(e *core.Event) bool { return e.Type == "question.answered" && e.Data["withdrawn"] == true }) {
		t.Errorf("no event, the last is %+v", last)
	}
}

// Through the API: a blocked command is listed, approved, and runs once.
func TestBlockedCommandApprovedOverTheAPI(t *testing.T) {
	bash := func(id string) model.FakeTurn {
		args, _ := json.Marshal(map[string]any{"command": "rm -rf ob-not-there"})
		return model.FakeTurn{ToolCalls: []model.ToolCall{{ID: id, Name: "bash", Arguments: string(args)}}}
	}
	srv, exec := executorHarness(t, []model.FakeTurn{bash("c1"), {Text: "blocked"}, bash("c2"), bash("c3"), {Text: "done"}})
	agent, first := seedAgentAndTask(t, srv, "clean")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	c := client.New(ts.URL)
	ctx := context.Background()
	ends := func(taskID string) []string {
		waitTask(t, srv, taskID)
		var out []string
		evs, _ := srv.Store.ListEvents(ctx, taskID, 0, 0)
		for _, ev := range evs {
			if ev.Type == "tool.end" {
				s, _ := ev.Data["summary"].(string)
				out = append(out, s)
			}
		}
		return out
	}
	if first.Metadata == nil {
		first.Metadata = map[string]string{}
	}
	first.Metadata[NoApprovalQueueKey] = "true"
	if err := srv.Store.UpdateTask(ctx, first, first.Version); err != nil {
		t.Fatal(err)
	}
	if err := exec.Run(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if out := ends(first.ID); len(out) != 1 || !strings.Contains(out[0], "Auto mode blocked") {
		t.Fatalf("first run: %v", out)
	}
	done, _ := srv.Store.GetTask(ctx, first.ID)
	blocks, err := c.AutoBlocks(ctx, done.SessionID)
	if err != nil || len(blocks) != 1 || blocks[0].Detail != "rm -rf ob-not-there" || !blocks[0].Approvable {
		t.Fatalf("blocks %+v, %v", blocks, err)
	}
	if err := c.ApproveBlock(ctx, done.SessionID, "blk_none", false); err == nil {
		t.Fatal("approved an unknown block")
	}
	if err := c.ApproveBlock(ctx, done.SessionID, blocks[0].ID, false); err != nil {
		t.Fatal(err)
	}
	ref, err := c.SubmitTask(ctx, agent.ID, client.TaskSubmit{SessionID: done.SessionID, Input: "go on", Metadata: map[string]string{NoApprovalQueueKey: "true"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if out := ends(ref.TaskID); len(out) != 2 || strings.Contains(out[0], "blocked") || !strings.Contains(out[1], "Auto mode blocked") {
		t.Fatalf("second run: %v", out)
	}
}

// permissions.denyInsteadOfPrompting takes away everything that waits.
func TestDenyInsteadOfPrompting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	cfg := runtime.Config{
		Task:          &core.Task{},
		Ask:           func(context.Context, []core.Question) (map[string]string, error) { return nil, nil },
		PermissionAsk: func(context.Context, []core.Question) (map[string]string, error) { return nil, nil },
		Approvals:     func(context.Context, *core.Task, string, string) error { return nil },
	}
	apply := func() {
		t.Helper()
		p, err := taskPermissionSettings(cfg.Task)
		if err != nil {
			t.Fatal(err)
		}
		applyPermissionSettings(&cfg, p)
	}
	apply()
	if cfg.NoPrompts || cfg.Ask == nil {
		t.Fatal("on by default")
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"permissions":{"denyInsteadOfPrompting":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	apply()
	if !cfg.NoPrompts || cfg.Ask != nil || cfg.PermissionAsk != nil || cfg.Approvals(context.Background(), cfg.Task, "bash", "x") == nil {
		t.Fatalf("still asks: %+v", cfg.NoPrompts)
	}
}

// A subagent that ended tells its conversation what auto mode blocked in it,
// and nothing of a dangerous removal or of what a deny rule refused.
func TestBlocksOfASubagent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"permissions":{"deny":["Bash(touch no*)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	bash := func(command string) model.FakeTurn {
		args, _ := json.Marshal(map[string]any{"command": command})
		return model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "c", Name: "bash", Arguments: string(args)}}}
	}
	srv, exec := executorHarness(t, []model.FakeTurn{bash("rm -rf ob-not-there"), bash("rm -rf ~"), bash("touch no"), {Text: "blocked"}})
	_, task := seedAgentAndTask(t, srv, "clean")
	task.SessionID = "ses_main"
	task.Metadata = map[string]string{NoApprovalQueueKey: "true"} // refused at once, as for a person at the terminal
	if _, err := exec.delegatorFor(task, 0).Delegate(context.Background(), "helper", "clean"); err != nil {
		t.Fatal(err)
	}
	blocks := srv.modes.AutoBlocks("ses_main")
	if len(blocks) != 1 || blocks[0].Agent != "helper" || blocks[0].Detail != "rm -rf ob-not-there" || blocks[0].Dir == "" {
		t.Fatalf("%+v", blocks)
	}
	evs, _ := srv.Store.ListEvents(context.Background(), task.ID, 0, 0)
	if !slices.ContainsFunc(evs, func(e *core.Event) bool { return e.Type == "subagent.finished" && e.Data["blocked"] == 1 }) {
		t.Error("its end does not say so")
	}
}
