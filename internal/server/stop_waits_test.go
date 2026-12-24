package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// A server that has stopped starts nothing more, and nothing it started still
// writes: whoever stopped it may delete its folder.
func TestNothingRunsAfterTheStop(t *testing.T) {
	out := filepath.Join(t.TempDir(), "late")
	srv := budgetServer(t, nil, `,"defaultSessionBudgetUsd":0.5,"budgetExceededCommand":"sleep 0.3; echo x > '`+filepath.ToSlash(out)+`'"`, nil)
	budgetTurn(t, srv, 1, 0, core.ExecutionConfig{})
	if got := budgetTurn(t, srv, 2, 0, core.ExecutionConfig{}); got.State != core.TaskFailed {
		t.Fatalf("%s: the budget is spent", got.State)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/agents/agt_test/tasks", strings.NewReader(`{"input":"x"}`))
	r.Header.Set("Content-Type", "application/json")
	if srv.Handler().ServeHTTP(w, r); w.Code != http.StatusAccepted {
		t.Fatal(w.Code, w.Body)
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("the stop did not wait for budgetExceededCommand: %v", err)
	}
	if n := srv.executor.Active(); n != 0 {
		t.Errorf("%d tasks run", n)
	}
	if err := srv.executor.Run(context.Background(), "tsk_1"); err == nil || !strings.Contains(err.Error(), "stopping") {
		t.Errorf("a task started after the stop: %v", err)
	}
}

// A background subagent outlives its parent's turn, not the server.
func TestStopWaitsForSubagents(t *testing.T) {
	busy, over := make(chan struct{}), make(chan struct{})
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		switch {
		case strings.HasPrefix(req.Messages[0].Content, "Do what the"):
			close(busy)
			<-ctx.Done()
			time.Sleep(100 * time.Millisecond) // still at work when it is told to stop
			close(over)
			return nil, ctx.Err()
		case len(req.Messages) == 1:
			return toolCall("c1", "skill", map[string]any{"name": "probe"}), nil
		}
		return say("ok")
	})
	path := filepath.Join(os.Getenv("ONLYBASH_HOME"), "skills", "probe", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\ndescription: Probe\ncontext: fork\n---\nCount."), 0o600); err != nil {
		t.Fatal(err)
	}
	waitTask(t, w.srv, w.mustSubmit("", "go", map[string]string{InteractiveKey: "true"}))
	select {
	case <-busy:
	case <-time.After(10 * time.Second):
		t.Fatal("no subagent")
	}
	if err := w.srv.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-over:
	default:
		t.Error("the subagent runs on after the stop")
	}
	tasks, err := w.srv.Store.ListTasks(context.Background(), store.TaskFilter{})
	if err != nil || len(tasks) != 2 {
		t.Fatalf("%d tasks %v", len(tasks), err)
	}
	for _, k := range tasks {
		if k.ParentTaskID == "" {
			continue
		}
		// As after a restart that found it running.
		if k.State != core.TaskFailed || !strings.Contains(k.Error, "daemon stopped") {
			t.Errorf("the subagent is %s: %q", k.State, k.Error)
		}
		b, err := os.ReadFile(filepath.Join(w.srv.sessionFolder(k.SessionID), "memory", "transcript.json"))
		if err != nil || !strings.Contains(string(b), "Count.") {
			t.Errorf("its transcript: %s %v", b, err)
		}
	}
}
